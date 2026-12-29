package dataimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

const openingCarryoverSchema = `
	CREATE TABLE IF NOT EXISTS audit_opening_carryover_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		mapping_id INTEGER NOT NULL REFERENCES audit_ledger_mappings(id) ON DELETE RESTRICT,
		unit_id INTEGER NOT NULL,
		unit_name TEXT NOT NULL,
		ledger TEXT NOT NULL,
		basis TEXT NOT NULL,
		layer TEXT NOT NULL,
		audit_year INTEGER NOT NULL,
		file_name TEXT NOT NULL,
		saved_at TEXT NOT NULL,
		fifo INTEGER NOT NULL CHECK(fifo IN (0, 1)),
		assumption TEXT NOT NULL,
		review_key TEXT NOT NULL,
		counts_json TEXT NOT NULL,
		UNIQUE(project_id, review_key),
		FOREIGN KEY(project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE TABLE IF NOT EXISTS audit_opening_carryover_rows (
		run_id INTEGER NOT NULL REFERENCES audit_opening_carryover_runs(id) ON DELETE RESTRICT,
		row_type TEXT NOT NULL,
		row_number INTEGER NOT NULL,
		payload TEXT NOT NULL,
		PRIMARY KEY(run_id, row_type, row_number)
	);
`

const carryoverTotalCategory = "核对汇总"

type CarryoverCounts struct {
	Groups     int `json:"groups"`
	Mismatches int `json:"mismatches"`
	Confirmed  int `json:"confirmed"`
	Estimated  int `json:"estimated"`
	Pending    int `json:"pending"`
	Unused     int `json:"unused"`
}

type CarryoverReview struct {
	CarryoverCounts
	ReviewKey  string `json:"reviewKey"`
	ExistingID int64  `json:"existingId"`
}

type CarryoverRun struct {
	CarryoverCounts
	ID         int64  `json:"id"`
	UnitName   string `json:"unitName"`
	Ledger     string `json:"ledger"`
	Basis      string `json:"basis"`
	Layer      string `json:"layer"`
	AuditYear  int    `json:"auditYear"`
	FileName   string `json:"fileName"`
	SavedAt    string `json:"savedAt"`
	FIFO       bool   `json:"fifo"`
	Assumption string `json:"assumption"`
}

type CarryoverTotalsPage struct {
	Records []CarryoverTotal `json:"records"`
	HasMore bool             `json:"hasMore"`
}

type CarryoverLinesPage struct {
	Records []CarryoverLine `json:"records"`
	HasMore bool            `json:"hasMore"`
}

type preparedCarryover struct {
	year       int
	source     batchSource
	assumption string
	result     carryoverResult
	review     CarryoverReview
}

func (s *Store) prepareOpeningCarryover(ctx context.Context, projectID, mappingID int64, extension, encoded string, fifo bool, assumption string) (preparedCarryover, error) {
	var result preparedCarryover
	assumption = strings.TrimSpace(assumption)
	if fifo && assumption == "" {
		return result, errors.New("请填写已确认的先进先出推算依据。")
	}
	if !fifo {
		assumption = ""
	}
	result.assumption = assumption
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return result, err
	}
	result.source = source
	if err := s.db.QueryRowContext(ctx, `SELECT audit_year FROM audit_projects WHERE id = ?`, projectID).Scan(&result.year); err != nil {
		return result, err
	}
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return result, err
	}
	lines, err := parseCarryoverFile(ctx, extension, data, result.year)
	if err != nil {
		return result, err
	}
	result.result, err = reconcileCarryover(lines, fifo)
	if err != nil {
		return result, err
	}
	key, err := json.Marshal([]any{sha256.Sum256(data), result.year, fifo, assumption})
	if err != nil {
		return result, err
	}
	result.review.ReviewKey = source.reviewKey("opening-carryover:"+extension, sha256.Sum256(key))
	result.review.Groups = len(result.result.Totals)
	for _, entry := range result.result.Totals {
		if entry.Difference != "0.00" {
			result.review.Mismatches++
		}
	}
	for _, line := range result.result.Lines {
		switch line.Method {
		case carryoverConfirmed:
			result.review.Confirmed++
		case carryoverEstimate:
			result.review.Estimated++
		case carryoverPending:
			result.review.Pending++
		case carryoverUnused:
			result.review.Unused++
		}
	}
	return result, nil
}

func (s *Store) CheckOpeningCarryover(ctx context.Context, projectID, mappingID int64, extension, encoded string, fifo bool, assumption string) (CarryoverReview, error) {
	prepared, err := s.prepareOpeningCarryover(ctx, projectID, mappingID, extension, encoded, fifo, assumption)
	if err != nil {
		return CarryoverReview{}, err
	}
	review := prepared.review
	err = s.db.QueryRowContext(ctx, `SELECT id FROM audit_opening_carryover_runs WHERE project_id = ? AND review_key = ?`,
		projectID, review.ReviewKey).Scan(&review.ExistingID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return review, err
}

func (s *Store) ConfirmOpeningCarryover(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string, fifo bool, assumption string) (int64, error) {
	prepared, err := s.prepareOpeningCarryover(ctx, projectID, mappingID, extension, encoded, fifo, assumption)
	if err != nil {
		return 0, err
	}
	if prepared.review.ReviewKey != reviewKey {
		return 0, errors.New("文件、主来源或推算依据已变化，请重新核对。")
	}
	source := prepared.source
	counts, err := json.Marshal(prepared.review.CarryoverCounts)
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
		return 0, errors.New("主来源映射已变化，请重新核对。")
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_opening_carryover_runs
			(project_id, mapping_id, unit_id, unit_name, ledger, basis, layer, audit_year, file_name, saved_at, fifo, assumption, review_key, counts_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, review_key) DO NOTHING RETURNING id`,
		projectID, mappingID, source.UnitID, source.UnitName, source.LedgerCode, source.Basis, source.Layer, prepared.year,
		filepath.Base(name), time.Now().UTC().Format(time.RFC3339Nano), fifo, prepared.assumption, reviewKey, string(counts)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM audit_opening_carryover_runs WHERE project_id = ? AND review_key = ?`, projectID, reviewKey).Scan(&id)
		return id, err
	}
	if err != nil {
		return 0, err
	}
	insert, err := tx.PrepareContext(ctx, `INSERT INTO audit_opening_carryover_rows (run_id, row_type, row_number, payload) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for i, row := range prepared.result.Totals {
		if err := saveCarryoverRow(ctx, insert, id, carryoverTotalCategory, i+1, row); err != nil {
			return 0, err
		}
	}
	for i, row := range prepared.result.Lines {
		if err := saveCarryoverRow(ctx, insert, id, row.Method, i+1, row); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func saveCarryoverRow(ctx context.Context, insert *sql.Stmt, runID int64, category string, number int, row any) error {
	payload, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = insert.ExecContext(ctx, runID, category, number, string(payload))
	return err
}

func (s *Store) ListOpeningCarryovers(ctx context.Context, projectID int64) ([]CarryoverRun, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, unit_name, ledger, basis, layer, audit_year, file_name, saved_at, fifo, assumption, counts_json
		FROM audit_opening_carryover_runs WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CarryoverRun, 0)
	for rows.Next() {
		var run CarryoverRun
		var counts string
		if err := rows.Scan(&run.ID, &run.UnitName, &run.Ledger, &run.Basis, &run.Layer, &run.AuditYear, &run.FileName,
			&run.SavedAt, &run.FIFO, &run.Assumption, &counts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(counts), &run.CarryoverCounts); err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

func (s *Store) ListCarryoverTotals(ctx context.Context, projectID, id int64, onlyDifferences bool, offset int) (CarryoverTotalsPage, error) {
	result, more, err := loadCarryoverPage[CarryoverTotal](ctx, s.db, projectID, id, carryoverTotalCategory, onlyDifferences, offset)
	return CarryoverTotalsPage{Records: result, HasMore: more}, err
}

func (s *Store) ListCarryoverLines(ctx context.Context, projectID, id int64, category string, offset int) (CarryoverLinesPage, error) {
	switch category {
	case carryoverConfirmed, carryoverEstimate, carryoverPending, carryoverUnused:
	default:
		return CarryoverLinesPage{}, errors.New("衔接明细类别无效。")
	}
	result, more, err := loadCarryoverPage[CarryoverLine](ctx, s.db, projectID, id, category, false, offset)
	return CarryoverLinesPage{Records: result, HasMore: more}, err
}

const carryoverPageSize = 100

func loadCarryoverPage[T any](ctx context.Context, db *sql.DB, projectID, id int64, category string, onlyDifferences bool, offset int) ([]T, bool, error) {
	if offset < 0 {
		return nil, false, errors.New("期初衔接分页位置无效。")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT row.payload FROM audit_opening_carryover_rows row
		JOIN audit_opening_carryover_runs run ON run.id = row.run_id
		WHERE run.project_id = ? AND run.id = ? AND row.row_type = ?
		  AND (NOT ? OR json_extract(row.payload, '$.difference') <> '0.00')
		ORDER BY row.row_number LIMIT ? OFFSET ?`, projectID, id, category, onlyDifferences, carryoverPageSize+1, offset)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	result := make([]T, 0)
	for rows.Next() {
		if len(result) == carryoverPageSize {
			return result, true, nil
		}
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, false, err
		}
		var row T
		if err := json.Unmarshal([]byte(payload), &row); err != nil {
			return nil, false, err
		}
		result = append(result, row)
	}
	return result, false, rows.Err()
}
