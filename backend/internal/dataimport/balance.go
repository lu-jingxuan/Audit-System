package dataimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const balanceSchema = `
	CREATE TABLE IF NOT EXISTS audit_balance_batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		mapping_id INTEGER NOT NULL,
		unit_id INTEGER NOT NULL,
		unit_name TEXT NOT NULL,
		ledger_code TEXT NOT NULL,
		basis TEXT NOT NULL,
		layer TEXT NOT NULL,
		source_kind TEXT NOT NULL,
		source_ref TEXT NOT NULL,
		source_ledger TEXT NOT NULL,
		source_org TEXT NOT NULL,
		effective_from TEXT NOT NULL,
		effective_to TEXT NOT NULL,
		file_name TEXT NOT NULL,
		file_hash BLOB NOT NULL,
		row_count INTEGER NOT NULL,
		UNIQUE(project_id, mapping_id, file_hash),
		FOREIGN KEY(project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE TABLE IF NOT EXISTS audit_balance_lines (
		batch_id INTEGER NOT NULL REFERENCES audit_balance_batches(id) ON DELETE RESTRICT,
		account_code TEXT NOT NULL,
		file_line INTEGER NOT NULL,
		payload TEXT NOT NULL,
		PRIMARY KEY(batch_id, account_code)
	);
	CREATE INDEX IF NOT EXISTS audit_balance_batch_line ON audit_balance_lines(batch_id, file_line);
`

var balanceColumns = []string{"科目编码", "科目名称", "期初借方余额", "期初贷方余额", "本期借方发生额", "本期贷方发生额", "期末借方余额", "期末贷方余额"}

type BalanceRow struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	FileLine   int    `json:"fileLine"`
	OpenDebit  string `json:"openDebit"`
	OpenCredit string `json:"openCredit"`
	Debit      string `json:"debit"`
	Credit     string `json:"credit"`
	EndDebit   string `json:"endDebit"`
	EndCredit  string `json:"endCredit"`
}

type BalanceBatch struct {
	ID        int64  `json:"id"`
	UnitName  string `json:"unitName"`
	Ledger    string `json:"ledger"`
	Basis     string `json:"basis"`
	Layer     string `json:"layer"`
	FileName  string `json:"fileName"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Rows      int    `json:"rows"`
}

type BalanceReview struct {
	Rows          int    `json:"rows"`
	ReviewKey     string `json:"reviewKey"`
	ExistingBatch int64  `json:"existingBatch"`
}

func parseBalanceFile(ctx context.Context, extension string, data []byte) ([]BalanceRow, error) {
	return readAccountingFile(ctx, extension, data, "余额", validateBalanceRows)
}

func readAccountingFile[T any](ctx context.Context, extension string, data []byte, label string,
	validate func(context.Context, []string, func() ([]string, int, error)) ([]T, error),
) ([]T, error) {
	if len(data) == 0 || len(data) > MaxCSVSize {
		return nil, errors.New("请选择非空且不超过 10 MB 的" + label + "文件。")
	}

	switch strings.ToLower(extension) {
	case ".csv":
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		if !utf8.Valid(data) {
			return nil, errors.New("请将" + label + "文件另存为 CSV UTF-8。")
		}
		reader := csv.NewReader(bytes.NewReader(data))
		reader.FieldsPerRecord = -1
		header, err := reader.Read()
		if err != nil {
			return nil, errors.New("无法读取" + label + "文件表头。")
		}
		return validate(ctx, header, func() ([]string, int, error) {
			row, err := reader.Read()
			if errors.Is(err, io.EOF) {
				return nil, 0, err
			}
			if err != nil {
				var parseErr *csv.ParseError
				if errors.As(err, &parseErr) {
					return nil, parseErr.Line, fmt.Errorf("CSV 第 %d 行格式有误。", parseErr.Line)
				}
				return nil, 0, err
			}
			line, _ := reader.FieldPos(0)
			return row, line, nil
		})
	case ".xlsx":
		book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
			RawCellValue: true, UnzipSizeLimit: 128 << 20, UnzipXMLSizeLimit: 8 << 20,
		})
		if err != nil {
			return nil, errors.New("无法打开 XLSX " + label + "文件。")
		}
		defer book.Close()
		sheet := book.GetSheetName(0)
		if sheet == "" {
			return nil, errors.New("XLSX 中没有可读取的首个工作表。")
		}
		rows, err := book.Rows(sheet)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		if !rows.Next() {
			return nil, errors.New("XLSX 首个工作表没有表头。")
		}
		header, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		line := 1
		return validate(ctx, header, func() ([]string, int, error) {
			for rows.Next() {
				line++
				row, err := rows.Columns()
				if err != nil {
					return nil, line, fmt.Errorf("无法读取 XLSX 第 %d 行。", line)
				}
				if strings.TrimSpace(strings.Join(row, "")) == "" {
					continue
				}
				if len(row) < len(header) {
					row = append(row, make([]string, len(header)-len(row))...)
				}
				return row, line, nil
			}
			if err := rows.Error(); err != nil {
				return nil, line, errors.New("XLSX " + label + "表读取失败。")
			}
			return nil, line, io.EOF
		})
	default:
		return nil, errors.New("请选择 CSV 或 XLSX " + label + "文件。")
	}
}

func validateBalanceRows(ctx context.Context, header []string, next func() ([]string, int, error)) ([]BalanceRow, error) {
	positions := make(map[string]int)
	for i, column := range header {
		column = strings.TrimSpace(column)
		if _, exists := positions[column]; exists {
			return nil, fmt.Errorf("余额表头有重复列：%s。", column)
		}
		positions[column] = i
	}
	for _, column := range balanceColumns {
		if _, found := positions[column]; !found {
			return nil, fmt.Errorf("余额表缺少必填列：%s。", column)
		}
	}

	seen := make(map[string]bool)
	var result []BalanceRow
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, line, err := next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(row) != len(header) {
			return nil, fmt.Errorf("第 %d 行的字段数与表头不一致。", line)
		}
		code := strings.TrimSpace(row[positions[balanceColumns[0]]])
		name := strings.TrimSpace(row[positions[balanceColumns[1]]])
		if code == "" || name == "" {
			return nil, fmt.Errorf("第 %d 行的科目编码和名称均不能为空。", line)
		}
		if seen[code] {
			return nil, fmt.Errorf("第 %d 行的科目「%s」重复。", line, code)
		}
		seen[code] = true

		var amounts [6]*big.Int
		for i, column := range balanceColumns[2:] {
			value, ok := parseMoney(strings.TrimSpace(row[positions[column]]))
			if !ok {
				return nil, fmt.Errorf("第 %d 行「%s」须为金额，最多两位小数，零填 0。", line, column)
			}
			amounts[i] = value
		}
		var expected, closing big.Int
		expected.Sub(amounts[0], amounts[1])
		expected.Add(&expected, amounts[2])
		expected.Sub(&expected, amounts[3])
		closing.Sub(amounts[4], amounts[5])
		if expected.Cmp(&closing) != 0 {
			return nil, fmt.Errorf("第 %d 行科目「%s」余额不平：复算期末净额 %s，表中期末净额 %s。",
				line, code, formatMoney(&expected), formatMoney(&closing))
		}
		result = append(result, BalanceRow{Code: code, Name: name, FileLine: line,
			OpenDebit: formatMoney(amounts[0]), OpenCredit: formatMoney(amounts[1]),
			Debit: formatMoney(amounts[2]), Credit: formatMoney(amounts[3]),
			EndDebit: formatMoney(amounts[4]), EndCredit: formatMoney(amounts[5])})
	}
	if len(result) == 0 {
		return nil, errors.New("表头下没有科目余额记录。")
	}
	return result, nil
}

func (s *Store) CheckBalances(ctx context.Context, projectID, mappingID int64, extension, encoded string) (BalanceReview, error) {
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return BalanceReview{}, err
	}
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return BalanceReview{}, err
	}
	rows, err := parseBalanceFile(ctx, extension, data)
	if err != nil {
		return BalanceReview{}, err
	}
	fingerprint := sha256.Sum256(data)
	result := BalanceReview{Rows: len(rows), ReviewKey: source.reviewKey(extension, fingerprint)}
	err = s.db.QueryRowContext(ctx, `SELECT id FROM audit_balance_batches WHERE project_id = ? AND mapping_id = ? AND file_hash = ?`,
		projectID, mappingID, fingerprint[:]).Scan(&result.ExistingBatch)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return result, err
}

func (s *Store) ConfirmBalances(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string) (int64, error) {
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return 0, err
	}
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return 0, err
	}
	fingerprint := sha256.Sum256(data)
	if reviewKey == "" || reviewKey != source.reviewKey(extension, fingerprint) {
		return 0, errors.New("文件或主来源映射已变化，请重新校验余额表。")
	}
	rows, err := parseBalanceFile(ctx, extension, data)
	if err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	current, err := loadBatchSource(ctx, tx, projectID, mappingID)
	if err != nil {
		return 0, err
	}
	if current != source {
		return 0, errors.New("主来源映射已变化，请重新校验余额表。")
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_balance_batches (project_id, mapping_id, unit_id, unit_name, ledger_code, basis, layer,
			source_kind, source_ref, source_ledger, source_org, effective_from, effective_to, file_name, file_hash, row_count)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, mapping_id, file_hash) DO NOTHING RETURNING id`,
		projectID, mappingID, source.UnitID, source.UnitName, source.LedgerCode, source.Basis, source.Layer,
		source.SourceKind, source.SourceRef, source.SourceLedger, source.Rule.SourceOrganization,
		source.Rule.EffectiveFrom, source.Rule.EffectiveTo, filepath.Base(name), fingerprint[:], len(rows)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM audit_balance_batches WHERE project_id = ? AND mapping_id = ? AND file_hash = ?`,
			projectID, mappingID, fingerprint[:]).Scan(&id)
		return id, err
	}
	if err != nil {
		return 0, err
	}

	insert, err := tx.PrepareContext(ctx, `INSERT INTO audit_balance_lines (batch_id, account_code, file_line, payload) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for _, row := range rows {
		payload, err := json.Marshal(row)
		if err != nil {
			return 0, err
		}
		if _, err := insert.ExecContext(ctx, id, row.Code, row.FileLine, string(payload)); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}
