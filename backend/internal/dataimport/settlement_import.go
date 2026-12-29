package dataimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"path/filepath"
	"strings"
	"time"
)

const settlementSchema = `
	CREATE TABLE IF NOT EXISTS audit_settlement_imports (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		mapping_id INTEGER NOT NULL REFERENCES audit_ledger_mappings(id) ON DELETE RESTRICT,
		unit_id INTEGER NOT NULL,
		scope_key TEXT NOT NULL,
		unit_name TEXT NOT NULL,
		ledger TEXT NOT NULL,
		basis TEXT NOT NULL,
		layer TEXT NOT NULL,
		start_date TEXT NOT NULL,
		end_date TEXT NOT NULL,
		file_name TEXT NOT NULL,
		review_key TEXT NOT NULL,
		UNIQUE(project_id, review_key),
		FOREIGN KEY(project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS audit_settlement_import_scope ON audit_settlement_imports(project_id, scope_key, id);
	CREATE TABLE IF NOT EXISTS audit_settlement_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		import_id INTEGER NOT NULL REFERENCES audit_settlement_imports(id) ON DELETE RESTRICT,
		project_id INTEGER NOT NULL,
		scope_key TEXT NOT NULL,
		file_line INTEGER NOT NULL,
		record_type TEXT NOT NULL CHECK(record_type IN ('单据', '收付款')),
		kind TEXT NOT NULL CHECK(kind IN ('应收', '应付')),
		account TEXT NOT NULL,
		party_code TEXT NOT NULL,
		party_name TEXT NOT NULL,
		currency TEXT NOT NULL,
		number TEXT NOT NULL,
		record_date TEXT NOT NULL,
		amount_cents TEXT NOT NULL,
		available_cents TEXT NOT NULL,
		UNIQUE(project_id, scope_key, record_type, kind, account, party_code, currency, number, record_date)
	);
	CREATE INDEX IF NOT EXISTS audit_settlement_item_list ON audit_settlement_items(project_id, scope_key, record_type, id);
	CREATE TABLE IF NOT EXISTS audit_settlement_allocations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		payment_id INTEGER NOT NULL REFERENCES audit_settlement_items(id) ON DELETE RESTRICT,
		document_id INTEGER NOT NULL REFERENCES audit_settlement_items(id) ON DELETE RESTRICT,
		amount_cents TEXT NOT NULL,
		note TEXT NOT NULL,
		created_at TEXT NOT NULL,
		reversed_at TEXT NOT NULL DEFAULT '',
		reversal_reason TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS audit_settlement_payment_allocations ON audit_settlement_allocations(payment_id, id);
`

type SettlementScope struct {
	ID        int64  `json:"id"`
	UnitName  string `json:"unitName"`
	Ledger    string `json:"ledger"`
	Basis     string `json:"basis"`
	Layer     string `json:"layer"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

type SettlementReview struct {
	Documents     int    `json:"documents"`
	Payments      int    `json:"payments"`
	ReviewKey     string `json:"reviewKey"`
	ExistingScope int64  `json:"existingScope"`
}

type settlementImportLine struct {
	fileLine                                                      int
	recordType, kind, account, code, name, currency, number, date string
	amount                                                        *big.Int
}

var settlementColumns = []string{"记录类型", "往来类型", "科目编码", "客商编码", "客商名称", "币种", "编号", "日期", "金额"}

func parseSettlementFile(ctx context.Context, extension string, data []byte) ([]settlementImportLine, error) {
	return readAccountingFile(ctx, extension, data, "核销明细", parseSettlementRows)
}

func parseSettlementRows(ctx context.Context, header []string, next func() ([]string, int, error)) ([]settlementImportLine, error) {
	positions := make(map[string]int, len(header))
	for i, label := range header {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, found := positions[label]; found {
			return nil, fmt.Errorf("核销明细表头有重复列：%s。", label)
		}
		positions[label] = i
	}
	for _, label := range settlementColumns {
		if _, found := positions[label]; !found {
			return nil, fmt.Errorf("核销明细表缺少必填列：%s。", label)
		}
	}
	type sourceKey struct{ recordType, kind, account, code, currency, number, date string }
	seen := make(map[sourceKey]bool)
	var result []settlementImportLine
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
		field := func(label string) string {
			if index := positions[label]; index < len(row) {
				return strings.TrimSpace(row[index])
			}
			return ""
		}
		item := settlementImportLine{fileLine: line, recordType: field("记录类型"), kind: field("往来类型"),
			account: field("科目编码"), code: field("客商编码"), name: field("客商名称"),
			currency: strings.ToUpper(field("币种")), number: field("编号"), date: field("日期")}
		if item.recordType != "单据" && item.recordType != "收付款" {
			return nil, fmt.Errorf("第 %d 行记录类型须为单据或收付款。", line)
		}
		if item.kind != "应收" && item.kind != "应付" {
			return nil, fmt.Errorf("第 %d 行往来类型须为应收或应付。", line)
		}
		if item.account == "" || item.code == "" || item.name == "" || item.number == "" || !currencyCode.MatchString(item.currency) {
			return nil, fmt.Errorf("第 %d 行请填写科目、客商、编号及三字母币种代码。", line)
		}
		date, err := time.Parse(time.DateOnly, item.date)
		if err != nil || date.Format(time.DateOnly) != item.date || date.Year() == 0 {
			return nil, fmt.Errorf("第 %d 行日期须为 YYYY-MM-DD。", line)
		}
		var valid bool
		item.amount, valid = parseMoney(field("金额"))
		if !valid || item.amount.Sign() <= 0 {
			return nil, fmt.Errorf("第 %d 行金额须大于 0，最多两位小数。", line)
		}
		key := sourceKey{item.recordType, item.kind, item.account, item.code, item.currency, item.number, item.date}
		if seen[key] {
			return nil, fmt.Errorf("第 %d 行编号「%s」在同一客商、科目、币种及日期内重复。", line, item.number)
		}
		seen[key] = true
		result = append(result, item)
	}
	if len(result) == 0 {
		return nil, errors.New("表头下没有核销明细。")
	}
	return result, nil
}

func settlementScopeKey(source batchSource) string {
	key, _ := json.Marshal([]any{source.MappingID, source.UnitID, strings.ToLower(source.LedgerCode), strings.ToLower(source.Basis),
		source.Layer, source.Rule.EffectiveFrom, source.Rule.EffectiveTo})
	return string(key)
}

func (s *Store) CheckSettlementFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (SettlementReview, error) {
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return SettlementReview{}, err
	}
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return SettlementReview{}, err
	}
	lines, err := parseSettlementFile(ctx, extension, data)
	if err != nil {
		return SettlementReview{}, err
	}
	review := SettlementReview{ReviewKey: source.reviewKey("settlement:"+extension, sha256.Sum256(data))}
	for _, item := range lines {
		if item.recordType == "单据" {
			review.Documents++
		} else {
			review.Payments++
		}
	}
	err = s.db.QueryRowContext(ctx, `
		SELECT MIN(scope.id) FROM audit_settlement_imports matched
		JOIN audit_settlement_imports scope ON scope.project_id = matched.project_id AND scope.scope_key = matched.scope_key
		WHERE matched.project_id = ? AND matched.review_key = ? GROUP BY matched.id`, projectID, review.ReviewKey).Scan(&review.ExistingScope)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return review, err
}

func (s *Store) ConfirmSettlementFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string) (int64, error) {
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return 0, err
	}
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return 0, err
	}
	if reviewKey != source.reviewKey("settlement:"+extension, sha256.Sum256(data)) {
		return 0, errors.New("文件或主来源映射已变化，请重新校验核销明细。")
	}
	lines, err := parseSettlementFile(ctx, extension, data)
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
		return 0, errors.New("主来源映射已变化，请重新校验核销明细。")
	}
	scopeKey := settlementScopeKey(source)
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_settlement_imports
			(project_id, mapping_id, unit_id, scope_key, unit_name, ledger, basis, layer, start_date, end_date, file_name, review_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, review_key) DO NOTHING RETURNING id`,
		projectID, mappingID, source.UnitID, scopeKey, source.UnitName, source.LedgerCode, source.Basis, source.Layer,
		source.Rule.EffectiveFrom, source.Rule.EffectiveTo, filepath.Base(name), reviewKey).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	existing := errors.Is(err, sql.ErrNoRows)
	var scopeID int64
	if err := tx.QueryRowContext(ctx, `SELECT MIN(id) FROM audit_settlement_imports WHERE project_id = ? AND scope_key = ?`,
		projectID, scopeKey).Scan(&scopeID); err != nil {
		return 0, err
	}
	if existing {
		return scopeID, nil
	}
	insert, err := tx.PrepareContext(ctx, `
		INSERT INTO audit_settlement_items (import_id, project_id, scope_key, file_line, record_type, kind,
			account, party_code, party_name, currency, number, record_date, amount_cents, available_cents)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, scope_key, record_type, kind, account, party_code, currency, number, record_date) DO NOTHING`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for _, item := range lines {
		amount := item.amount.String()
		result, err := insert.ExecContext(ctx, id, projectID, scopeKey, item.fileLine, item.recordType, item.kind, item.account,
			item.code, item.name, item.currency, item.number, item.date, amount, amount)
		if err != nil {
			return 0, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		if count == 0 {
			return 0, fmt.Errorf("第 %d 行编号「%s」已在该账套期间存在，本次文件未导入。", item.fileLine, item.number)
		}
	}
	return scopeID, tx.Commit()
}

func (s *Store) ListSettlementScopes(ctx context.Context, projectID int64) ([]SettlementScope, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.unit_name, i.ledger, i.basis, i.layer, i.start_date, i.end_date FROM audit_settlement_imports i
		JOIN (SELECT MIN(id) AS id FROM audit_settlement_imports WHERE project_id = ? GROUP BY scope_key) current ON current.id = i.id
		ORDER BY i.id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]SettlementScope, 0)
	for rows.Next() {
		var scope SettlementScope
		if err := rows.Scan(&scope.ID, &scope.UnitName, &scope.Ledger, &scope.Basis, &scope.Layer, &scope.StartDate, &scope.EndDate); err != nil {
			return nil, err
		}
		result = append(result, scope)
	}
	return result, rows.Err()
}
