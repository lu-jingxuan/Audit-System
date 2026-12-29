package dataimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"time"
)

const samplingSchema = `
	CREATE TABLE IF NOT EXISTS audit_large_sample_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL REFERENCES audit_projects(id) ON DELETE RESTRICT,
		snapshot TEXT NOT NULL,
		created_at TEXT NOT NULL,
		criteria_json TEXT NOT NULL,
		coverage_json TEXT NOT NULL,
		sample_count INTEGER NOT NULL,
		hit_count INTEGER NOT NULL,
		UNIQUE(project_id, snapshot)
	);
	CREATE TABLE IF NOT EXISTS audit_large_samples (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		run_id INTEGER NOT NULL REFERENCES audit_large_sample_runs(id) ON DELETE RESTRICT,
		batch_id INTEGER NOT NULL REFERENCES audit_voucher_batches(id) ON DELETE RESTRICT,
		candidate_json TEXT NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		note_at TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE IF NOT EXISTS audit_sample_inspections (
        sample_id INTEGER PRIMARY KEY REFERENCES audit_large_samples(id) ON DELETE RESTRICT,
        payload TEXT NOT NULL,
        updated_at TEXT NOT NULL
    );
    CREATE INDEX IF NOT EXISTS audit_large_sample_items ON audit_large_samples(run_id, id);
`

type LargeSampleCriteria struct {
	UnitID     int64  `json:"unitId"`
	LedgerCode string `json:"ledgerCode"`
	StartDate  string `json:"startDate"`
	EndDate    string `json:"endDate"`
	Direction  string `json:"direction"`
	Threshold  string `json:"threshold"`
	Reason     string `json:"reason"`
}

type LargeSampleHit struct {
	Amount string `json:"amount"`
	VoucherLine
}

type LargeVoucherSample struct {
	ID             int64             `json:"id"`
	BatchID        int64             `json:"batchId"`
	UnitName       string            `json:"unitName"`
	LedgerCode     string            `json:"ledgerCode"`
	FileName       string            `json:"fileName"`
	VoucherDate    string            `json:"voucherDate"`
	VoucherNo      string            `json:"voucherNo"`
	CoverageAmount string            `json:"coverageAmount"`
	Hits           []LargeSampleHit  `json:"hits"`
	Note           string            `json:"note"`
	NoteAt         string            `json:"noteAt"`
	Inspection     *SampleInspection `json:"inspection"`
}

type LargeSampleCoverage struct {
	UnitName   string `json:"unitName"`
	LedgerCode string `json:"ledgerCode"`
	Basis      string `json:"basis"`
	Layer      string `json:"layer"`
	Amount     string `json:"amount"`
}

type LargeSamplePage struct {
	Samples  []LargeVoucherSample  `json:"samples"`
	Coverage []LargeSampleCoverage `json:"coverage"`
	Total    int                   `json:"total"`
	HitCount int                   `json:"hitCount"`
	Snapshot string                `json:"snapshot"`
}

type LargeSampleRun struct {
	ID        int64               `json:"id"`
	CreatedAt string              `json:"createdAt"`
	Criteria  LargeSampleCriteria `json:"criteria"`
	Total     int                 `json:"total"`
}

type voucherSampleKey struct {
	batchID int64
	voucherKey
}

func collectLargeSamples(ctx context.Context, q voucherQueryer, projectID int64, criteria LargeSampleCriteria) (LargeSamplePage, error) {
	threshold, err := optionalVoucherAmount(criteria.Threshold)
	if err != nil || threshold == nil || threshold.Sign() <= 0 {
		return LargeSamplePage{}, errors.New("请输入大于零的大额门槛，最多两位小数。")
	}
	if criteria.Direction != "借方" && criteria.Direction != "贷方" {
		return LargeSamplePage{}, errors.New("请选择借方或贷方作为抽凭口径。")
	}

	page := LargeSamplePage{Samples: make([]LargeVoucherSample, 0), Coverage: make([]LargeSampleCoverage, 0)}
	indexes := make(map[voucherSampleKey]int)
	var amounts []big.Int
	coverageIndexes := make(map[voucherSummaryKey]int)
	var coverageAmounts []big.Int
	filter := VoucherFilter{UnitID: criteria.UnitID, LedgerCode: criteria.LedgerCode,
		StartDate: criteria.StartDate, EndDate: criteria.EndDate}
	err = visitVoucherMatches(ctx, q, projectID, filter, func(row VoucherMatch, unitID int64, debit, credit *big.Int) {
		var amount big.Int
		if criteria.Direction == "借方" {
			amount.Abs(debit)
		} else {
			amount.Abs(credit)
		}
		if amount.Cmp(threshold) < 0 {
			return
		}

		key := voucherSampleKey{row.BatchID, voucherKey{row.VoucherDate, row.VoucherNo}}
		index, found := indexes[key]
		if !found {
			index = len(page.Samples)
			indexes[key] = index
			page.Samples = append(page.Samples, LargeVoucherSample{
				BatchID: row.BatchID, UnitName: row.UnitName, LedgerCode: row.LedgerCode,
				FileName: row.FileName, VoucherDate: row.VoucherDate, VoucherNo: row.VoucherNo,
			})
			amounts = append(amounts, big.Int{})
		}
		page.Samples[index].Hits = append(page.Samples[index].Hits,
			LargeSampleHit{Amount: formatMoney(&amount), VoucherLine: row.VoucherLine})
		amounts[index].Add(&amounts[index], &amount)
		page.HitCount++

		group := voucherSummaryKey{id: unitID, ledger: strings.ToLower(row.LedgerCode), basis: strings.ToLower(row.Basis), layer: row.Layer}
		coverageIndex, covered := coverageIndexes[group]
		if !covered {
			coverageIndex = len(page.Coverage)
			coverageIndexes[group] = coverageIndex
			page.Coverage = append(page.Coverage, LargeSampleCoverage{
				UnitName: row.UnitName, LedgerCode: row.LedgerCode, Basis: row.Basis, Layer: row.Layer,
			})
			coverageAmounts = append(coverageAmounts, big.Int{})
		}
		coverageAmounts[coverageIndex].Add(&coverageAmounts[coverageIndex], &amount)
	})
	if err != nil {
		return LargeSamplePage{}, err
	}
	for i := range page.Samples {
		page.Samples[i].CoverageAmount = formatMoney(&amounts[i])
	}
	for i := range page.Coverage {
		page.Coverage[i].Amount = formatMoney(&coverageAmounts[i])
	}
	page.Total = len(page.Samples)
	digest := sha256.New()
	if err := json.NewEncoder(digest).Encode(criteria); err != nil {
		return LargeSamplePage{}, err
	}
	if err := json.NewEncoder(digest).Encode(page.Samples); err != nil {
		return LargeSamplePage{}, err
	}
	page.Snapshot = hex.EncodeToString(digest.Sum(nil))
	return page, nil
}

func (s *Store) PreviewLargeSamples(ctx context.Context, projectID int64, criteria LargeSampleCriteria, offset int) (LargeSamplePage, error) {
	if offset < 0 {
		return LargeSamplePage{}, errors.New("分页位置无效。")
	}
	page, err := collectLargeSamples(ctx, s.db, projectID, criteria)
	if err != nil {
		return page, err
	}
	start := min(offset, page.Total)
	page.Samples = page.Samples[start:min(start+voucherSearchPageSize, page.Total)]
	return page, nil
}

func (s *Store) SaveLargeSamples(ctx context.Context, projectID int64, criteria LargeSampleCriteria, snapshot string) (int64, error) {
	if strings.TrimSpace(criteria.Reason) == "" {
		return 0, errors.New("请填写抽凭理由。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	page, err := collectLargeSamples(ctx, tx, projectID, criteria)
	if err != nil {
		return 0, err
	}
	if snapshot == "" || snapshot != page.Snapshot {
		return 0, errors.New("凭证或抽凭条件已变化，请重新生成候选。")
	}
	if page.Total == 0 {
		return 0, errors.New("没有命中样本可保存。")
	}
	id, err := persistSampleRun(ctx, tx, projectID, criteria, page)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func persistSampleRun(ctx context.Context, tx *sql.Tx, projectID int64, criteria any, page LargeSamplePage) (int64, error) {
	snapshot := page.Snapshot
	params, err := json.Marshal(criteria)
	if err != nil {
		return 0, err
	}
	coverage, err := json.Marshal(page.Coverage)
	if err != nil {
		return 0, err
	}
	var runID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_large_sample_runs (project_id, snapshot, created_at, criteria_json, coverage_json, sample_count, hit_count)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(project_id, snapshot) DO NOTHING RETURNING id`,
		projectID, snapshot, time.Now().UTC().Format(time.RFC3339Nano), string(params), string(coverage), page.Total, page.HitCount).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM audit_large_sample_runs WHERE project_id = ? AND snapshot = ?`,
			projectID, snapshot).Scan(&runID)
		return runID, err
	}
	if err != nil {
		return 0, err
	}

	insert, err := tx.PrepareContext(ctx, `
		INSERT INTO audit_large_samples (run_id, batch_id, candidate_json) VALUES (?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for _, sample := range page.Samples {
		payload, err := json.Marshal(sample)
		if err != nil {
			return 0, err
		}
		if _, err := insert.ExecContext(ctx, runID, sample.BatchID, string(payload)); err != nil {
			return 0, err
		}
	}
	return runID, nil
}

func (s *Store) ListLargeSampleRuns(ctx context.Context, projectID int64) ([]LargeSampleRun, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, created_at, criteria_json, sample_count FROM audit_large_sample_runs
		WHERE project_id = ? AND NOT EXISTS (SELECT 1 FROM audit_random_sample_runs x WHERE x.run_id = audit_large_sample_runs.id) ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]LargeSampleRun, 0)
	for rows.Next() {
		var run LargeSampleRun
		var data string
		if err := rows.Scan(&run.ID, &run.CreatedAt, &data, &run.Total); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &run.Criteria); err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

func (s *Store) ListLargeSamples(ctx context.Context, projectID, runID int64, offset int) (LargeSamplePage, error) {
	if offset < 0 {
		return LargeSamplePage{}, errors.New("分页位置无效。")
	}
	page := LargeSamplePage{Samples: make([]LargeVoucherSample, 0, voucherSearchPageSize)}
	var coverage string
	err := s.db.QueryRowContext(ctx, `
		SELECT coverage_json, sample_count, hit_count FROM audit_large_sample_runs WHERE project_id = ? AND id = ?`,
		projectID, runID).Scan(&coverage, &page.Total, &page.HitCount)
	if errors.Is(err, sql.ErrNoRows) {
		return page, errors.New("当前项目中找不到该抽凭清单。")
	}
	if err != nil {
		return page, err
	}
	if err := json.Unmarshal([]byte(coverage), &page.Coverage); err != nil {
		return page, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.candidate_json, i.note, i.note_at, x.payload FROM audit_large_samples i
		JOIN audit_large_sample_runs r ON r.id = i.run_id
		LEFT JOIN audit_sample_inspections x ON x.sample_id = i.id
		WHERE r.project_id = ? AND r.id = ? ORDER BY i.id LIMIT ? OFFSET ?`,
		projectID, runID, voucherSearchPageSize, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var payload, note, noteAt string
		var inspection sql.NullString
		if err := rows.Scan(&id, &payload, &note, &noteAt, &inspection); err != nil {
			return page, err
		}
		var sample LargeVoucherSample
		if err := json.Unmarshal([]byte(payload), &sample); err != nil {
			return page, err
		}
		sample.ID, sample.Note, sample.NoteAt = id, note, noteAt
		if inspection.Valid {
			if err := json.Unmarshal([]byte(inspection.String), &sample.Inspection); err != nil {
				return page, err
			}
		}
		page.Samples = append(page.Samples, sample)
	}
	return page, rows.Err()
}

func (s *Store) SaveLargeSampleNote(ctx context.Context, projectID, runID, sampleID int64, previous, note string) (string, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var savedAt string
	err := s.db.QueryRowContext(ctx, `
		UPDATE audit_large_samples SET note = ?, note_at = ?
		WHERE id = ? AND run_id = ? AND note_at = ? AND EXISTS (
			SELECT 1 FROM audit_large_sample_runs WHERE id = ? AND project_id = ?
		) RETURNING note_at`, strings.TrimSpace(note), now, sampleID, runID, previous, runID, projectID).Scan(&savedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("样本已变化或不在当前项目，请刷新后重试。")
	}
	return savedAt, err
}
