package dataimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"math/rand"
	"strconv"
	"strings"
)

const randomSampleSchema = `
 CREATE TABLE IF NOT EXISTS audit_random_sample_runs (
  run_id INTEGER PRIMARY KEY REFERENCES audit_large_sample_runs(id) ON DELETE RESTRICT,
  algorithm TEXT NOT NULL,
  population_json TEXT NOT NULL
 )
`

const randomAlgorithm = "fisher-yates/go-rand-v1"

type RandomSampleCriteria struct {
	UnitID     int64  `json:"unitId"`
	LedgerCode string `json:"ledgerCode"`
	StartDate  string `json:"startDate"`
	EndDate    string `json:"endDate"`
	Seed       string `json:"seed"`
	Count      int    `json:"count"`
	Reason     string `json:"reason"`
}

type RandomSamplePreview struct {
	LargeSamplePage
	PopulationCount int    `json:"populationCount"`
	Algorithm       string `json:"algorithm"`
}

type RandomSampleRun struct {
	ID              int64                `json:"id"`
	CreatedAt       string               `json:"createdAt"`
	Criteria        RandomSampleCriteria `json:"criteria"`
	PopulationCount int                  `json:"populationCount"`
	Algorithm       string               `json:"algorithm"`
}

func drawRandomSamples(population []LargeVoucherSample, criteria RandomSampleCriteria) ([]LargeVoucherSample, error) {
	seed, err := strconv.ParseInt(strings.TrimSpace(criteria.Seed), 10, 64)
	if err != nil {
		return nil, errors.New("随机种子须为有效的整数。")
	}
	if criteria.Count <= 0 {
		return nil, errors.New("样本数须大于零。")
	}
	if criteria.Count > len(population) {
		return nil, errors.New("样本数超过候选总体。")
	}
	pool := append([]LargeVoucherSample(nil), population...)
	rng := rand.New(rand.NewSource(seed))
	for i := 0; i < criteria.Count; i++ {
		j := i + rng.Intn(len(pool)-i)
		pool[i], pool[j] = pool[j], pool[i]
	}
	return pool[:criteria.Count], nil
}

func collectRandomSamples(ctx context.Context, q voucherQueryer, projectID int64, criteria RandomSampleCriteria) ([]LargeVoucherSample, RandomSamplePreview, error) {
	var population []LargeVoucherSample
	seen := make(map[voucherSampleKey]bool)
	filter := VoucherFilter{UnitID: criteria.UnitID, LedgerCode: criteria.LedgerCode, StartDate: criteria.StartDate, EndDate: criteria.EndDate}
	err := visitVoucherMatches(ctx, q, projectID, filter, func(row VoucherMatch, _ int64, _, _ *big.Int) {
		key := voucherSampleKey{row.BatchID, voucherKey{row.VoucherDate, row.VoucherNo}}
		if seen[key] {
			return
		}
		seen[key] = true
		population = append(population, LargeVoucherSample{BatchID: row.BatchID, UnitName: row.UnitName, LedgerCode: row.LedgerCode, FileName: row.FileName, VoucherDate: row.VoucherDate, VoucherNo: row.VoucherNo, Hits: []LargeSampleHit{{VoucherLine: row.VoucherLine}}})
	})
	if err != nil {
		return nil, RandomSamplePreview{}, err
	}
	selected, err := drawRandomSamples(population, criteria)
	if err != nil {
		return nil, RandomSamplePreview{}, err
	}
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	for _, value := range []any{randomAlgorithm, criteria, population} {
		if err := encoder.Encode(value); err != nil {
			return nil, RandomSamplePreview{}, err
		}
	}
	page := LargeSamplePage{Samples: selected, Total: len(selected), Coverage: make([]LargeSampleCoverage, 0), Snapshot: hex.EncodeToString(digest.Sum(nil))}
	return population, RandomSamplePreview{LargeSamplePage: page, PopulationCount: len(population), Algorithm: randomAlgorithm}, nil
}

func (s *Store) PreviewRandomSamples(ctx context.Context, projectID int64, criteria RandomSampleCriteria, offset int) (RandomSamplePreview, error) {
	if offset < 0 {
		return RandomSamplePreview{}, errors.New("分页位置无效。")
	}
	_, result, err := collectRandomSamples(ctx, s.db, projectID, criteria)
	if err != nil {
		return result, err
	}
	start := min(offset, result.Total)
	result.Samples = result.Samples[start:min(start+voucherSearchPageSize, result.Total)]
	return result, nil
}

func (s *Store) SaveRandomSamples(ctx context.Context, projectID int64, criteria RandomSampleCriteria, snapshot string) (int64, error) {
	if strings.TrimSpace(criteria.Reason) == "" {
		return 0, errors.New("请填写抽凭理由。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	population, result, err := collectRandomSamples(ctx, tx, projectID, criteria)
	if err != nil {
		return 0, err
	}
	if snapshot == "" || result.Snapshot != snapshot {
		return 0, errors.New("总体或抽样条件已变化，请重新生成。")
	}
	id, err := persistSampleRun(ctx, tx, projectID, criteria, result.LargeSamplePage)
	if err != nil {
		return 0, err
	}
	frozen, err := json.Marshal(population)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_random_sample_runs(run_id,algorithm,population_json) VALUES(?,?,?) ON CONFLICT(run_id) DO NOTHING`, id, randomAlgorithm, string(frozen)); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (s *Store) ListRandomSampleRuns(ctx context.Context, projectID int64) ([]RandomSampleRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.created_at,r.criteria_json,x.algorithm,json_array_length(x.population_json)
 FROM audit_large_sample_runs r JOIN audit_random_sample_runs x ON x.run_id=r.id WHERE r.project_id=? ORDER BY r.id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RandomSampleRun, 0)
	for rows.Next() {
		var run RandomSampleRun
		var criteria string
		if err := rows.Scan(&run.ID, &run.CreatedAt, &criteria, &run.Algorithm, &run.PopulationCount); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(criteria), &run.Criteria); err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

func (s *Store) VerifyRandomSampleRun(ctx context.Context, projectID, runID int64) (bool, error) {
	var rawCriteria, rawPopulation, algorithm string
	err := s.db.QueryRowContext(ctx, `SELECT r.criteria_json,x.population_json,x.algorithm FROM audit_large_sample_runs r
 JOIN audit_random_sample_runs x ON x.run_id=r.id WHERE r.id=? AND r.project_id=?`, runID, projectID).Scan(&rawCriteria, &rawPopulation, &algorithm)
	if err != nil {
		return false, err
	}
	if algorithm != randomAlgorithm {
		return false, errors.New("无法识别此清单的抽样算法版本。")
	}
	var criteria RandomSampleCriteria
	var population []LargeVoucherSample
	if err := json.Unmarshal([]byte(rawCriteria), &criteria); err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(rawPopulation), &population); err != nil {
		return false, err
	}
	selected, err := drawRandomSamples(population, criteria)
	if err != nil {
		return false, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT candidate_json FROM audit_large_samples WHERE run_id=? ORDER BY id`, runID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var actual string
		if err := rows.Scan(&actual); err != nil {
			return false, err
		}
		if i >= len(selected) {
			return false, nil
		}
		expected, err := json.Marshal(selected[i])
		if err != nil {
			return false, err
		}
		if actual != string(expected) {
			return false, nil
		}
		i++
	}
	return i == len(selected), rows.Err()
}
