package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"time"
)

const agingSchema = `
	CREATE TABLE IF NOT EXISTS audit_aging_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		mapping_id INTEGER NOT NULL REFERENCES audit_ledger_mappings(id) ON DELETE RESTRICT,
		unit_id INTEGER NOT NULL,
		settlement_id INTEGER REFERENCES audit_settlement_imports(id) ON DELETE RESTRICT,
		carryover_id INTEGER REFERENCES audit_opening_carryover_runs(id) ON DELETE RESTRICT,
		unit_name TEXT NOT NULL,
		ledger TEXT NOT NULL,
		basis TEXT NOT NULL,
		layer TEXT NOT NULL,
		cutoff TEXT NOT NULL,
		source TEXT NOT NULL,
		file_name TEXT NOT NULL,
		saved_at TEXT NOT NULL,
		totals_json TEXT NOT NULL,
		FOREIGN KEY(project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS audit_aging_project ON audit_aging_runs(project_id, id);
	CREATE TABLE IF NOT EXISTS audit_aging_lines (
		run_id INTEGER NOT NULL REFERENCES audit_aging_runs(id) ON DELETE RESTRICT,
		group_id INTEGER NOT NULL,
		line_number INTEGER NOT NULL,
		bucket TEXT NOT NULL,
		payload TEXT NOT NULL,
		PRIMARY KEY(run_id, group_id, line_number)
	);
	CREATE INDEX IF NOT EXISTS audit_aging_bucket ON audit_aging_lines(run_id, group_id, bucket, line_number);
`

type AgingRequest struct {
	Source      string `json:"source"`
	SourceID    int64  `json:"sourceId"`
	CarryoverID int64  `json:"carryoverId"`
	Cutoff      string `json:"cutoff"`
	Confirmed   bool   `json:"confirmed"`
	FileName    string `json:"fileName"`
	Extension   string `json:"extension"`
	Encoded     string `json:"encoded"`
}

type AgingRun struct {
	ID          int64  `json:"id"`
	UnitName    string `json:"unitName"`
	Ledger      string `json:"ledger"`
	Basis       string `json:"basis"`
	Layer       string `json:"layer"`
	Cutoff      string `json:"cutoff"`
	Source      string `json:"source"`
	FileName    string `json:"fileName"`
	CarryoverID int64  `json:"carryoverId"`
	SavedAt     string `json:"savedAt"`
}

type AgingLinePage struct {
	Records []AgingLine `json:"records"`
	HasMore bool        `json:"hasMore"`
}

type agingScope struct {
	mappingID, unitID          int64
	unit, ledger, basis, layer string
}

const agingPageSize = 100

func (s *Store) CreateAgingRun(ctx context.Context, projectID int64, request AgingRequest) (int64, error) {
	cutoff, valid := agingDate(request.Cutoff)
	if !valid {
		return 0, errors.New("请输入有效的账龄基准日。")
	}
	var items []agingInput
	var settlementID, carryoverID sql.NullInt64
	var snapshotName string
	switch request.Source {
	case "file":
		data, err := decodeVoucherFile(request.Encoded)
		if err != nil {
			return 0, err
		}
		snapshotName = filepath.Base(request.FileName)
		items, err = parseAgingFile(ctx, request.Extension, data, snapshotName)
		if err != nil {
			return 0, err
		}
	case "settlement":
		if !request.Confirmed {
			return 0, errors.New("请确认当前核销未清余额对应所选基准日。")
		}
		settlementID = sql.NullInt64{Int64: request.SourceID, Valid: true}
	default:
		return 0, errors.New("请选择账龄数据来源。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var scope agingScope
	if request.Source == "file" {
		source, err := loadBatchSource(ctx, tx, projectID, request.SourceID)
		if err != nil {
			return 0, err
		}
		scope = agingScope{source.MappingID, source.UnitID, source.UnitName, source.LedgerCode, source.Basis, source.Layer}
	} else {
		scope, items, err = loadAgingSettlement(ctx, tx, projectID, request.SourceID)
		if err != nil {
			return 0, err
		}
		if len(items) == 0 {
			return 0, errors.New("所选核销账套期间没有剩余未清单据。")
		}
	}
	if request.CarryoverID != 0 {
		evidence, err := loadAgingCarryover(ctx, tx, projectID, request.CarryoverID, scope, cutoff)
		if err != nil {
			return 0, err
		}
		items, err = applyAgingCarryover(items, evidence)
		if err != nil {
			return 0, err
		}
		carryoverID = sql.NullInt64{Int64: request.CarryoverID, Valid: true}
	}
	groups, err := consolidateAging(ctx, cutoff, items)
	if err != nil {
		return 0, err
	}
	totals := make([]AgingTotals, 0, len(groups))
	for _, group := range groups {
		totals = append(totals, group.AgingTotals)
	}
	summary, err := json.Marshal(totals)
	if err != nil {
		return 0, err
	}

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_aging_runs
			(project_id, mapping_id, unit_id, settlement_id, carryover_id, unit_name, ledger, basis, layer, cutoff, source, file_name, saved_at, totals_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		projectID, scope.mappingID, scope.unitID, settlementID, carryoverID, scope.unit, scope.ledger, scope.basis, scope.layer,
		request.Cutoff, request.Source, snapshotName, time.Now().UTC().Format(time.RFC3339Nano), string(summary)).Scan(&id)
	if err != nil {
		return 0, err
	}
	insert, err := tx.PrepareContext(ctx, `INSERT INTO audit_aging_lines (run_id, group_id, line_number, bucket, payload) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for _, group := range groups {
		for i, line := range group.lines {
			body, err := json.Marshal(line)
			if err != nil {
				return 0, err
			}
			if _, err := insert.ExecContext(ctx, id, group.ID, i+1, line.Bucket, string(body)); err != nil {
				return 0, err
			}
		}
	}
	return id, tx.Commit()
}

func loadAgingSettlement(ctx context.Context, tx *sql.Tx, projectID, id int64) (agingScope, []agingInput, error) {
	var scope agingScope
	var scopeKey string
	err := tx.QueryRowContext(ctx, `
		SELECT mapping_id, unit_id, unit_name, ledger, basis, layer, scope_key
		FROM audit_settlement_imports WHERE project_id = ? AND id = ?`, projectID, id).
		Scan(&scope.mappingID, &scope.unitID, &scope.unit, &scope.ledger, &scope.basis, &scope.layer, &scopeKey)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, nil, errors.New("当前项目中找不到该核销账套期间。")
	}
	if err != nil {
		return scope, nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT i.kind, i.account, i.party_code, i.party_name, i.currency, i.number, i.record_date, b.file_name, i.file_line, i.available_cents
		FROM audit_settlement_items i JOIN audit_settlement_imports b ON b.id = i.import_id AND b.project_id = i.project_id
		WHERE i.project_id = ? AND i.scope_key = ? AND i.record_type = '单据' AND i.available_cents <> '0'
		ORDER BY i.id`, projectID, scopeKey)
	if err != nil {
		return scope, nil, err
	}
	defer rows.Close()
	items := make([]agingInput, 0)
	for rows.Next() {
		var item agingInput
		var cents string
		if err := rows.Scan(&item.Kind, &item.Account, &item.Code, &item.Name, &item.Currency, &item.Number,
			&item.Original, &item.FileName, &item.FileLine, &cents); err != nil {
			return scope, nil, err
		}
		item.amount, err = storedCents(cents)
		if err != nil {
			return scope, nil, err
		}
		item.DateSource = "核销单据日期"
		items = append(items, item)
	}
	return scope, items, rows.Err()
}

func loadAgingCarryover(ctx context.Context, tx *sql.Tx, projectID, id int64, scope agingScope, cutoff time.Time) ([]CarryoverLine, error) {
	var year int
	err := tx.QueryRowContext(ctx, `
		SELECT audit_year FROM audit_opening_carryover_runs
		WHERE project_id = ? AND id = ? AND mapping_id = ? AND unit_id = ? AND ledger = ? AND basis = ? AND layer = ?`,
		projectID, id, scope.mappingID, scope.unitID, scope.ledger, scope.basis, scope.layer).Scan(&year)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("所选上年衔接与当前账龄来源的主来源和账簿口径不一致。")
	}
	if err != nil {
		return nil, err
	}
	if cutoff.Year() < year {
		return nil, errors.New("基准日不能早于所选衔接记录的审计年度 " + strconv.Itoa(year) + "。")
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT payload FROM audit_opening_carryover_rows
		WHERE run_id = ? AND row_type IN (?, ?, ?) ORDER BY row_number`, id, carryoverConfirmed, carryoverEstimate, carryoverPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []CarryoverLine
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var line CarryoverLine
		if err := json.Unmarshal([]byte(payload), &line); err != nil {
			return nil, err
		}
		result = append(result, line)
	}
	return result, rows.Err()
}

func (s *Store) ListAgingRuns(ctx context.Context, projectID int64) ([]AgingRun, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, unit_name, ledger, basis, layer, cutoff, source, file_name, COALESCE(carryover_id, 0), saved_at
		FROM audit_aging_runs WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AgingRun, 0)
	for rows.Next() {
		var run AgingRun
		if err := rows.Scan(&run.ID, &run.UnitName, &run.Ledger, &run.Basis, &run.Layer, &run.Cutoff, &run.Source,
			&run.FileName, &run.CarryoverID, &run.SavedAt); err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

func (s *Store) ReadAgingTotals(ctx context.Context, projectID, id int64) ([]AgingTotals, error) {
	var payload string
	err := s.db.QueryRowContext(ctx, `SELECT totals_json FROM audit_aging_runs WHERE project_id = ? AND id = ?`,
		projectID, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("当前项目中找不到该账龄报告。")
	}
	if err != nil {
		return nil, err
	}
	var result []AgingTotals
	err = json.Unmarshal([]byte(payload), &result)
	return result, err
}

func (s *Store) ListAgingLines(ctx context.Context, projectID, id int64, groupID int, bucket string, offset int) (AgingLinePage, error) {
	result := AgingLinePage{Records: []AgingLine{}}
	if groupID <= 0 || offset < 0 {
		return result, errors.New("账龄明细查询条件无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.payload FROM audit_aging_lines l JOIN audit_aging_runs r ON r.id = l.run_id
		WHERE r.project_id = ? AND r.id = ? AND l.group_id = ?
			AND (? = '' OR l.bucket = ? OR (? = '逾期' AND json_extract(l.payload, '$.dueStatus') = '逾期'))
		ORDER BY l.line_number LIMIT ? OFFSET ?`, projectID, id, groupID, bucket, bucket, bucket, agingPageSize+1, offset)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(result.Records) == agingPageSize {
			result.HasMore = true
			break
		}
		var body string
		if err := rows.Scan(&body); err != nil {
			return result, err
		}
		var line AgingLine
		if err := json.Unmarshal([]byte(body), &line); err != nil {
			return result, err
		}
		result.Records = append(result.Records, line)
	}
	return result, rows.Err()
}
