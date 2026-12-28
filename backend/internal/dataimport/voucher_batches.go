package dataimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const batchSchema = `
	CREATE TABLE IF NOT EXISTS audit_voucher_batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		mapping_id INTEGER NOT NULL,
		unit_id INTEGER NOT NULL,
		unit_name TEXT NOT NULL,
		ledger_code TEXT NOT NULL COLLATE NOCASE,
		accounting_basis TEXT NOT NULL COLLATE NOCASE,
		book_layer TEXT NOT NULL,
		source_kind TEXT NOT NULL,
		source_ref TEXT NOT NULL,
		source_ledger TEXT NOT NULL,
		source_org TEXT NOT NULL,
		mapping_from TEXT NOT NULL,
		mapping_to TEXT NOT NULL,
		file_name TEXT NOT NULL,
		file_hash BLOB NOT NULL,
		row_count INTEGER NOT NULL,
		debit_total TEXT NOT NULL,
		credit_total TEXT NOT NULL,
		approved_at TEXT NOT NULL,
		approval_reason TEXT NOT NULL,
		UNIQUE (project_id, file_hash),
		FOREIGN KEY (project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE TABLE IF NOT EXISTS audit_voucher_lines (
		batch_id INTEGER NOT NULL REFERENCES audit_voucher_batches(id) ON DELETE RESTRICT,
		file_line INTEGER NOT NULL,
		voucher_date TEXT NOT NULL,
		voucher_no TEXT NOT NULL,
		ordinal TEXT NOT NULL,
		account_code TEXT NOT NULL,
		summary TEXT NOT NULL,
		debit TEXT NOT NULL,
		credit TEXT NOT NULL,
		PRIMARY KEY (batch_id, file_line),
		UNIQUE (batch_id, voucher_date, voucher_no, ordinal)
	);
	CREATE INDEX IF NOT EXISTS audit_voucher_batch_book ON audit_voucher_batches(project_id, unit_id, ledger_code, accounting_basis, book_layer);
`

type VoucherLine struct {
	FileLine    int    `json:"fileLine"`
	VoucherDate string `json:"voucherDate"`
	VoucherNo   string `json:"voucherNo"`
	Ordinal     string `json:"ordinal"`
	AccountCode string `json:"accountCode"`
	Summary     string `json:"summary"`
	Debit       string `json:"debit"`
	Credit      string `json:"credit"`
}

type VoucherBatch struct {
	ID             int64  `json:"id"`
	MappingID      int64  `json:"mappingId"`
	UnitName       string `json:"unitName"`
	LedgerCode     string `json:"ledgerCode"`
	Basis          string `json:"basis"`
	Layer          string `json:"layer"`
	SourceRef      string `json:"sourceRef"`
	FileName       string `json:"fileName"`
	Rows           int    `json:"rows"`
	DebitTotal     string `json:"debitTotal"`
	CreditTotal    string `json:"creditTotal"`
	ApprovedAt     string `json:"approvedAt"`
	ApprovalReason string `json:"approvalReason"`
}

type BatchConfirmation struct {
	BatchID   int64 `json:"batchId"`
	Duplicate bool  `json:"duplicate"`
}

func (s *Store) ConfirmVoucherFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey, reason string) (BatchConfirmation, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return BatchConfirmation{}, errors.New("请填写确认导入的依据。")
	}
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return BatchConfirmation{}, err
	}
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return BatchConfirmation{}, err
	}
	fingerprint := sha256.Sum256(data)
	if reviewKey == "" || reviewKey != source.reviewKey(extension, fingerprint) {
		return BatchConfirmation{}, errors.New("文件或主来源映射已变化，请重新校验。")
	}

	var input []VoucherLine
	report, err := parseVoucherFile(ctx, extension, data, source.Rule, func(line VoucherLine) {
		input = append(input, line)
	})
	if err != nil {
		return BatchConfirmation{}, err
	}
	if report.FailedRows != 0 || len(input) != report.Rows || len(input) == 0 {
		return BatchConfirmation{}, errors.New("批次还有待核对的分录，请修正后重新校验。")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BatchConfirmation{}, err
	}
	defer tx.Rollback()
	current, err := loadBatchSource(ctx, tx, projectID, mappingID)
	if err != nil {
		return BatchConfirmation{}, err
	}
	if current != source {
		return BatchConfirmation{}, errors.New("主来源映射已变化，请重新校验。")
	}

	var batchID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_voucher_batches (
			project_id, mapping_id, unit_id, unit_name, ledger_code, accounting_basis, book_layer,
			source_kind, source_ref, source_ledger, source_org, mapping_from, mapping_to,
			file_name, file_hash, row_count, debit_total, credit_total, approved_at, approval_reason
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, file_hash) DO NOTHING RETURNING id`,
		projectID, mappingID, source.UnitID, source.UnitName, source.LedgerCode, source.Basis, source.Layer,
		source.SourceKind, source.SourceRef, source.SourceLedger, source.Rule.SourceOrganization,
		source.Rule.EffectiveFrom, source.Rule.EffectiveTo, filepath.Base(name), fingerprint[:],
		report.Rows, report.DebitTotal, report.CreditTotal, time.Now().UTC().Format(time.RFC3339Nano), reason).Scan(&batchID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM audit_voucher_batches WHERE project_id = ? AND file_hash = ?`,
			projectID, fingerprint[:]).Scan(&batchID)
		return BatchConfirmation{BatchID: batchID, Duplicate: true}, err
	}
	if err != nil {
		return BatchConfirmation{}, err
	}

	insert, err := tx.PrepareContext(ctx, `INSERT INTO audit_voucher_lines
		(batch_id, file_line, voucher_date, voucher_no, ordinal, account_code, summary, debit, credit)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return BatchConfirmation{}, err
	}
	defer insert.Close()
	seen := make(map[voucherKey]bool)
	for _, line := range input {
		key := voucherKey{date: line.VoucherDate, code: line.VoucherNo}
		if !seen[key] {
			var previous int64
			err := tx.QueryRowContext(ctx, `
				SELECT b.id FROM audit_voucher_batches b JOIN audit_voucher_lines l ON l.batch_id = b.id
				WHERE b.project_id = ? AND b.unit_id = ? AND b.ledger_code = ?
					AND b.accounting_basis = ? AND b.book_layer = ? AND b.id <> ?
					AND l.voucher_date = ? AND l.voucher_no = ? LIMIT 1`,
				projectID, source.UnitID, source.LedgerCode, source.Basis, source.Layer, batchID,
				line.VoucherDate, line.VoucherNo).Scan(&previous)
			if err == nil {
				return BatchConfirmation{}, fmt.Errorf("%s 的凭证「%s」已在批次 #%d 中，本次未导入。", line.VoucherDate, line.VoucherNo, previous)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return BatchConfirmation{}, err
			}
			seen[key] = true
		}
		if _, err := insert.ExecContext(ctx, batchID, line.FileLine, line.VoucherDate, line.VoucherNo,
			line.Ordinal, line.AccountCode, line.Summary, line.Debit, line.Credit); err != nil {
			return BatchConfirmation{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return BatchConfirmation{}, err
	}
	return BatchConfirmation{BatchID: batchID}, nil
}

func (s *Store) ListVoucherBatches(ctx context.Context, projectID int64) ([]VoucherBatch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, mapping_id, unit_name, ledger_code, accounting_basis, book_layer, source_ref, file_name,
			row_count, debit_total, credit_total, approved_at, approval_reason
		FROM audit_voucher_batches WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]VoucherBatch, 0)
	for rows.Next() {
		var batch VoucherBatch
		if err := rows.Scan(&batch.ID, &batch.MappingID, &batch.UnitName, &batch.LedgerCode, &batch.Basis, &batch.Layer, &batch.SourceRef,
			&batch.FileName, &batch.Rows, &batch.DebitTotal, &batch.CreditTotal, &batch.ApprovedAt, &batch.ApprovalReason); err != nil {
			return nil, err
		}
		result = append(result, batch)
	}
	return result, rows.Err()
}

func (s *Store) ListVoucherLines(ctx context.Context, projectID, batchID int64, offset int) ([]VoucherLine, error) {
	if offset < 0 {
		return nil, errors.New("分页位置无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.file_line, l.voucher_date, l.voucher_no, l.ordinal, l.account_code, l.summary, l.debit, l.credit
		FROM audit_voucher_lines l JOIN audit_voucher_batches b ON b.id = l.batch_id
		WHERE b.project_id = ? AND b.id = ? ORDER BY l.file_line LIMIT 100 OFFSET ?`, projectID, batchID, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]VoucherLine, 0)
	for rows.Next() {
		var line VoucherLine
		if err := rows.Scan(&line.FileLine, &line.VoucherDate, &line.VoucherNo, &line.Ordinal, &line.AccountCode, &line.Summary,
			&line.Debit, &line.Credit); err != nil {
			return nil, err
		}
		result = append(result, line)
	}
	return result, rows.Err()
}
