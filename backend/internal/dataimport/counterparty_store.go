package dataimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
)

const counterpartySchema = `
	CREATE TABLE IF NOT EXISTS audit_counterparty_batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		mapping_id INTEGER NOT NULL REFERENCES audit_ledger_mappings(id) ON DELETE RESTRICT,
		unit_id INTEGER NOT NULL,
		unit_name TEXT NOT NULL,
		ledger_code TEXT NOT NULL,
		basis TEXT NOT NULL,
		layer TEXT NOT NULL,
		start_date TEXT NOT NULL,
		end_date TEXT NOT NULL,
		file_name TEXT NOT NULL,
		file_hash BLOB NOT NULL,
	source_key TEXT NOT NULL,
		row_count INTEGER NOT NULL,
		totals_json TEXT NOT NULL,
		UNIQUE(project_id, mapping_id, source_key),
		FOREIGN KEY(project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE TABLE IF NOT EXISTS audit_counterparty_groups (
		batch_id INTEGER NOT NULL REFERENCES audit_counterparty_batches(id) ON DELETE RESTRICT,
		group_id INTEGER NOT NULL,
		payload TEXT NOT NULL,
		PRIMARY KEY(batch_id, group_id)
	);
	CREATE TABLE IF NOT EXISTS audit_counterparty_lines (
		batch_id INTEGER NOT NULL,
		group_id INTEGER NOT NULL,
		file_line INTEGER NOT NULL,
		payload TEXT NOT NULL,
		PRIMARY KEY(batch_id, group_id, file_line),
		FOREIGN KEY(batch_id, group_id) REFERENCES audit_counterparty_groups(batch_id, group_id) ON DELETE RESTRICT
	);
`

type CounterpartyBatch struct {
	ID        int64                 `json:"id"`
	UnitName  string                `json:"unitName"`
	Ledger    string                `json:"ledger"`
	Basis     string                `json:"basis"`
	Layer     string                `json:"layer"`
	StartDate string                `json:"startDate"`
	EndDate   string                `json:"endDate"`
	FileName  string                `json:"fileName"`
	Rows      int                   `json:"rows"`
	Accounts  []CounterpartyAccount `json:"accounts"`
}

type CounterpartyPage struct {
	Records []CounterpartySummary `json:"records"`
	HasMore bool                  `json:"hasMore"`
}

type CounterpartyLinePage struct {
	Records []CounterpartyLine `json:"records"`
	HasMore bool               `json:"hasMore"`
}

const counterpartyPageSize = 100

func (s *Store) CheckCounterpartyFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (BalanceReview, error) {
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return BalanceReview{}, err
	}
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return BalanceReview{}, err
	}
	groups, err := parseCounterpartyFile(ctx, extension, data)
	if err != nil {
		return BalanceReview{}, err
	}
	fingerprint := sha256.Sum256(data)
	result := BalanceReview{ReviewKey: source.reviewKey("counterparty:"+strings.ToLower(extension), fingerprint)}
	for _, group := range groups {
		result.Rows += len(group.lines)
	}
	err = s.db.QueryRowContext(ctx, `
		SELECT id FROM audit_counterparty_batches WHERE project_id = ? AND mapping_id = ? AND source_key = ?`,
		projectID, mappingID, result.ReviewKey).Scan(&result.ExistingBatch)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return result, err
}

func (s *Store) ConfirmCounterpartyFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string) (int64, error) {
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return 0, err
	}
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return 0, err
	}
	fingerprint := sha256.Sum256(data)
	if reviewKey != source.reviewKey("counterparty:"+strings.ToLower(extension), fingerprint) {
		return 0, errors.New("文件或主来源映射已变化，请重新校验往来明细。")
	}
	groups, err := parseCounterpartyFile(ctx, extension, data)
	if err != nil {
		return 0, err
	}
	totalRows := 0
	for _, group := range groups {
		totalRows += len(group.lines)
	}
	totals, err := json.Marshal(counterpartyAccountTotals(groups))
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
		return 0, errors.New("主来源映射已变化，请重新校验往来明细。")
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_counterparty_batches
			(project_id, mapping_id, unit_id, unit_name, ledger_code, basis, layer, start_date, end_date,
			 file_name, file_hash, source_key, row_count, totals_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, mapping_id, source_key) DO NOTHING RETURNING id`,
		projectID, mappingID, source.UnitID, source.UnitName, source.LedgerCode, source.Basis, source.Layer,
		source.Rule.EffectiveFrom, source.Rule.EffectiveTo, filepath.Base(name), fingerprint[:], reviewKey, totalRows, string(totals)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
			SELECT id FROM audit_counterparty_batches WHERE project_id = ? AND mapping_id = ? AND source_key = ?`,
			projectID, mappingID, reviewKey).Scan(&id)
		return id, err
	}
	if err != nil {
		return 0, err
	}
	insertGroup, err := tx.PrepareContext(ctx, `INSERT INTO audit_counterparty_groups (batch_id, group_id, payload) VALUES (?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer insertGroup.Close()
	insertLine, err := tx.PrepareContext(ctx, `INSERT INTO audit_counterparty_lines (batch_id, group_id, file_line, payload) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer insertLine.Close()
	for _, group := range groups {
		body, err := json.Marshal(group.summary)
		if err != nil {
			return 0, err
		}
		if _, err := insertGroup.ExecContext(ctx, id, group.summary.ID, string(body)); err != nil {
			return 0, err
		}
		for _, line := range group.lines {
			body, err := json.Marshal(line)
			if err != nil {
				return 0, err
			}
			if _, err := insertLine.ExecContext(ctx, id, group.summary.ID, line.FileLine, string(body)); err != nil {
				return 0, err
			}
		}
	}
	return id, tx.Commit()
}

func (s *Store) ListCounterpartyBatches(ctx context.Context, projectID int64) ([]CounterpartyBatch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, unit_name, ledger_code, basis, layer, start_date, end_date, file_name, row_count, totals_json
		FROM audit_counterparty_batches WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CounterpartyBatch, 0)
	for rows.Next() {
		var batch CounterpartyBatch
		var accounts string
		if err := rows.Scan(&batch.ID, &batch.UnitName, &batch.Ledger, &batch.Basis, &batch.Layer, &batch.StartDate,
			&batch.EndDate, &batch.FileName, &batch.Rows, &accounts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(accounts), &batch.Accounts); err != nil {
			return nil, err
		}
		result = append(result, batch)
	}
	return result, rows.Err()
}

func (s *Store) ListCounterpartySummary(ctx context.Context, projectID, batchID int64, kind, flag string, offset int) (CounterpartyPage, error) {
	if offset < 0 || (kind != "" && kind != "应收" && kind != "应付") ||
		(flag != "" && flag != "reverse" && flag != "name") {
		return CounterpartyPage{}, errors.New("往来筛选条件无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.payload FROM audit_counterparty_groups g
		JOIN audit_counterparty_batches b ON b.id = g.batch_id
		WHERE b.project_id = ? AND b.id = ?
			AND (? = '' OR json_extract(g.payload, '$.kind') = ?)
			AND (? = '' OR (? = 'reverse' AND json_extract(g.payload, '$.reverse') = 1)
		                OR (? = 'name' AND json_extract(g.payload, '$.sharedName') = 1))
		ORDER BY g.group_id LIMIT ? OFFSET ?`, projectID, batchID, kind, kind, flag, flag, flag, counterpartyPageSize+1, offset)
	if err != nil {
		return CounterpartyPage{}, err
	}
	records, more, err := readCounterpartyPage[CounterpartySummary](rows)
	return CounterpartyPage{Records: records, HasMore: more}, err
}

func (s *Store) ListCounterpartySource(ctx context.Context, projectID, batchID int64, groupID, offset int) (CounterpartyLinePage, error) {
	if offset < 0 || groupID <= 0 {
		return CounterpartyLinePage{}, errors.New("往来来源明细的定位无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.payload FROM audit_counterparty_lines l
		JOIN audit_counterparty_batches b ON b.id = l.batch_id
		WHERE b.project_id = ? AND b.id = ? AND l.group_id = ?
		ORDER BY l.file_line LIMIT ? OFFSET ?`, projectID, batchID, groupID, counterpartyPageSize+1, offset)
	if err != nil {
		return CounterpartyLinePage{}, err
	}
	records, more, err := readCounterpartyPage[CounterpartyLine](rows)
	return CounterpartyLinePage{Records: records, HasMore: more}, err
}

func readCounterpartyPage[T any](rows *sql.Rows) ([]T, bool, error) {
	defer rows.Close()
	result := make([]T, 0)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, false, err
		}
		if len(result) == counterpartyPageSize {
			return result, true, nil
		}
		var row T
		if err := json.Unmarshal([]byte(payload), &row); err != nil {
			return nil, false, err
		}
		result = append(result, row)
	}
	return result, false, rows.Err()
}
