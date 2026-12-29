package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

const confirmationSchema = `
	CREATE TABLE IF NOT EXISTS audit_confirmation_batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL REFERENCES audit_projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		cutoff TEXT NOT NULL,
		created_at TEXT NOT NULL,
		locked_at TEXT NOT NULL DEFAULT '',
		UNIQUE(project_id, name, cutoff),
		UNIQUE(project_id, id)
	);
	CREATE TABLE IF NOT EXISTS audit_confirmation_candidates (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		batch_id INTEGER NOT NULL,
		unit_id INTEGER NOT NULL,
		payload TEXT NOT NULL,
		decision TEXT NOT NULL DEFAULT '待决定' CHECK(decision IN ('待决定','选入','排除')),
		risk TEXT NOT NULL DEFAULT '待判断' CHECK(risk IN ('待判断','常规','高风险')),
		reason TEXT NOT NULL DEFAULT '',
		FOREIGN KEY(project_id, batch_id) REFERENCES audit_confirmation_batches(project_id, id) ON DELETE RESTRICT,
		FOREIGN KEY(project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS audit_confirmation_candidate_batch ON audit_confirmation_candidates(project_id, batch_id, id);
`

type ConfirmationBatch struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Cutoff    string `json:"cutoff"`
	CreatedAt string `json:"createdAt"`
	LockedAt  string `json:"lockedAt"`
}

type ConfirmationManual struct {
	UnitID   int64  `json:"unitId"`
	Kind     string `json:"kind"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Account  string `json:"account"`
	Currency string `json:"currency"`
	Balance  string `json:"balance"`
	Turnover string `json:"turnover"`
}

type ConfirmationFilter struct {
	Query       string `json:"query"`
	Kind        string `json:"kind"`
	Decision    string `json:"decision"`
	Risk        string `json:"risk"`
	MinBalance  string `json:"minBalance"`
	MinTurnover string `json:"minTurnover"`
	MinAging    int    `json:"minAging"`
}

type ConfirmationPage struct {
	Records []ConfirmationCandidate `json:"records"`
	Total   int                     `json:"total"`
}

type ConfirmationCoverageLine struct {
	UnitName       string `json:"unitName"`
	Kind           string `json:"kind"`
	Currency       string `json:"currency"`
	Ledger         string `json:"ledger"`
	Basis          string `json:"basis"`
	Layer          string `json:"layer"`
	Total          int    `json:"total"`
	Selected       int    `json:"selected"`
	Population     string `json:"population"`
	SelectedAmount string `json:"selectedAmount"`
	Coverage       string `json:"coverage"`
}

type ConfirmationCoverage struct {
	Total    int                        `json:"total"`
	Selected int                        `json:"selected"`
	Excluded int                        `json:"excluded"`
	Pending  int                        `json:"pending"`
	Lines    []ConfirmationCoverageLine `json:"lines"`
}

const confirmationPageSize = 100

func (s *Store) CreateConfirmationBatch(ctx context.Context, projectID int64, name, cutoff string, counterpartyIDs, agingIDs []int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("请输入函证批次名称。")
	}
	if _, valid := agingDate(cutoff); !valid {
		return 0, errors.New("请选择有效的函证基准日。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := collectConfirmationCandidates(ctx, tx, projectID, cutoff, counterpartyIDs, agingIDs)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_confirmation_batches (project_id, name, cutoff, created_at)
		VALUES (?, ?, ?, ?) ON CONFLICT(project_id, name, cutoff) DO NOTHING RETURNING id`,
		projectID, name, cutoff, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("当前项目在该基准日已使用此批次名称。")
	}
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		if err := insertConfirmationCandidate(ctx, tx, projectID, id, row); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func insertConfirmationCandidate(ctx context.Context, tx *sql.Tx, projectID, batchID int64, row ConfirmationCandidate) error {
	payload, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO audit_confirmation_candidates (project_id, batch_id, unit_id, payload) VALUES (?, ?, ?, ?)`,
		projectID, batchID, row.UnitID, string(payload))
	return err
}

func validateOpenConfirmationBatch(ctx context.Context, tx *sql.Tx, projectID, batchID int64) error {
	var locked string
	err := tx.QueryRowContext(ctx, `SELECT locked_at FROM audit_confirmation_batches WHERE project_id = ? AND id = ?`,
		projectID, batchID).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该函证批次。")
	}
	if err != nil {
		return err
	}
	if locked != "" {
		return errors.New("该函证总体已锁定，不能修改。")
	}
	return nil
}

func (s *Store) AddConfirmationCandidate(ctx context.Context, projectID, batchID int64, input ConfirmationManual) error {
	row := ConfirmationCandidate{
		UnitID: input.UnitID, Kind: strings.TrimSpace(input.Kind), Code: strings.TrimSpace(input.Code), Name: strings.TrimSpace(input.Name),
		Account: strings.TrimSpace(input.Account), Currency: strings.ToUpper(strings.TrimSpace(input.Currency)), Sources: "手工登记",
	}
	if !slices.Contains([]string{"应收", "应付", "银行", "集团内部"}, row.Kind) {
		return errors.New("请选择有效的函证对象类型。")
	}
	if row.Code == "" || row.Name == "" || row.Account == "" || !currencyCode.MatchString(row.Currency) {
		return errors.New("请填写对象名称、编码、账户或科目，以及三字母币种。")
	}
	balance, ok := parseMoney(strings.TrimSpace(input.Balance))
	if !ok {
		return errors.New("请填写余额，最多两位小数；零余额填 0。")
	}
	row.Balance = formatMoney(balance)
	if strings.TrimSpace(input.Turnover) != "" {
		turnover, ok := parseMoney(strings.TrimSpace(input.Turnover))
		if !ok || turnover.Sign() < 0 {
			return errors.New("发生额须为非负金额，最多两位小数。")
		}
		row.Turnover = formatMoney(turnover)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := validateOpenConfirmationBatch(ctx, tx, projectID, batchID); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT name FROM audit_organization_units WHERE project_id = ? AND id = ?`, projectID, row.UnitID).Scan(&row.UnitName)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("单位须属于当前项目。")
	}
	if err != nil {
		return err
	}
	var duplicate bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM audit_confirmation_candidates
			WHERE project_id = ? AND batch_id = ? AND unit_id = ?
				AND json_extract(payload, '$.kind') = ? AND json_extract(payload, '$.code') = ?
				AND json_extract(payload, '$.account') = ? AND json_extract(payload, '$.currency') = ?)`,
		projectID, batchID, row.UnitID, row.Kind, row.Code, row.Account, row.Currency).Scan(&duplicate)
	if err != nil {
		return err
	}
	if duplicate {
		return errors.New("该单位、对象、账户和币种已在当前总体中。")
	}
	if err := insertConfirmationCandidate(ctx, tx, projectID, batchID, row); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetConfirmationDecision(ctx context.Context, projectID, batchID int64, ids []int64, allPending bool, decision, risk, reason string) error {
	reason = strings.TrimSpace(reason)
	if !slices.Contains([]string{confirmationPending, confirmationSelected, confirmationExcluded}, decision) ||
		!slices.Contains([]string{"", "待判断", "常规", "高风险"}, risk) {
		return errors.New("请选择有效的选样决定和风险等级。")
	}
	if decision != confirmationPending && reason == "" {
		return errors.New("请填写选入或排除理由。")
	}
	ids = uniqueConfirmationIDs(ids)
	if (allPending && (len(ids) != 0 || decision != confirmationExcluded || risk != "")) ||
		(!allPending && (len(ids) == 0 || len(ids) > confirmationPageSize)) {
		return errors.New("请选择要处理的函证对象。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := validateOpenConfirmationBatch(ctx, tx, projectID, batchID); err != nil {
		return err
	}
	if allPending {
		if _, err := tx.ExecContext(ctx, `
			UPDATE audit_confirmation_candidates SET decision = ?, reason = ?
			WHERE project_id = ? AND batch_id = ? AND decision = '待决定'`, decision, reason, projectID, batchID); err != nil {
			return err
		}
	} else {
		encodedIDs, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		updated, err := tx.ExecContext(ctx, `
			UPDATE audit_confirmation_candidates SET decision = ?, risk = COALESCE(NULLIF(?, ''), risk), reason = ?
			WHERE project_id = ? AND batch_id = ? AND id IN (SELECT value FROM json_each(?))`,
			decision, risk, reason, projectID, batchID, string(encodedIDs))
		if err != nil {
			return err
		}
		count, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if count != int64(len(ids)) {
			return errors.New("部分对象不属于当前函证批次，本次修改未保存。")
		}
	}
	return tx.Commit()
}

func (s *Store) LockConfirmationBatch(ctx context.Context, projectID, batchID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := validateOpenConfirmationBatch(ctx, tx, projectID, batchID); err != nil {
		return err
	}
	var selected, pending int
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(CASE WHEN decision = '选入' THEN 1 END), COUNT(CASE WHEN decision = '待决定' THEN 1 END)
		FROM audit_confirmation_candidates WHERE project_id = ? AND batch_id = ?`, projectID, batchID).Scan(&selected, &pending)
	if err != nil {
		return err
	}
	if pending != 0 || selected == 0 {
		return errors.New("锁定前须至少选入一个对象，并处理全部待决定对象。")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audit_confirmation_batches SET locked_at = ? WHERE project_id = ? AND id = ?`,
		time.Now().UTC().Format(time.RFC3339Nano), projectID, batchID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListConfirmationBatches(ctx context.Context, projectID int64) ([]ConfirmationBatch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, cutoff, created_at, locked_at FROM audit_confirmation_batches WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ConfirmationBatch, 0)
	for rows.Next() {
		var item ConfirmationBatch
		if err := rows.Scan(&item.ID, &item.Name, &item.Cutoff, &item.CreatedAt, &item.LockedAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) walkConfirmationCandidates(ctx context.Context, projectID, batchID int64, visit func(ConfirmationCandidate) error) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, payload, decision, risk, reason FROM audit_confirmation_candidates
		WHERE project_id = ? AND batch_id = ? ORDER BY id`, projectID, batchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var payload, decision, risk, reason string
		if err := rows.Scan(&id, &payload, &decision, &risk, &reason); err != nil {
			return err
		}
		var row ConfirmationCandidate
		if err := json.Unmarshal([]byte(payload), &row); err != nil {
			return err
		}
		row.ID, row.Decision, row.Risk, row.Reason = id, decision, risk, reason
		if err := visit(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) ListConfirmationCandidates(ctx context.Context, projectID, batchID int64, filter ConfirmationFilter, offset int) (ConfirmationPage, error) {
	if offset < 0 || filter.MinAging < 0 || filter.MinAging > 4 {
		return ConfirmationPage{}, errors.New("函证筛选条件无效。")
	}
	minBalance, err := confirmationThreshold(filter.MinBalance)
	if err != nil {
		return ConfirmationPage{}, err
	}
	minTurnover, err := confirmationThreshold(filter.MinTurnover)
	if err != nil {
		return ConfirmationPage{}, err
	}
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	result := ConfirmationPage{Records: []ConfirmationCandidate{}}
	err = s.walkConfirmationCandidates(ctx, projectID, batchID, func(row ConfirmationCandidate) error {
		if filter.Kind != "" && filter.Kind != row.Kind || filter.Decision != "" && filter.Decision != row.Decision ||
			filter.Risk != "" && filter.Risk != row.Risk || row.AgingBand < filter.MinAging ||
			!strings.Contains(strings.ToLower(row.UnitName+" "+row.Name+" "+row.Code+" "+row.Account), query) {
			return nil
		}
		balance, err := confirmationCents(row.Balance)
		if err != nil {
			return err
		}
		if minBalance != nil && balance.Abs(balance).Cmp(minBalance) < 0 {
			return nil
		}
		if minTurnover != nil {
			if row.Turnover == "" {
				return nil
			}
			turnover, err := confirmationCents(row.Turnover)
			if err != nil {
				return err
			}
			if turnover.Cmp(minTurnover) < 0 {
				return nil
			}
		}
		if result.Total >= offset && len(result.Records) < confirmationPageSize {
			result.Records = append(result.Records, row)
		}
		result.Total++
		return nil
	})
	return result, err
}

func confirmationThreshold(text string) (*big.Int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	result, ok := parseMoney(text)
	if !ok || result.Sign() < 0 {
		return nil, fmt.Errorf("筛选金额「%s」须为非负金额，最多两位小数。", text)
	}
	return result, nil
}

func (s *Store) ReadConfirmationCoverage(ctx context.Context, projectID, batchID int64) (ConfirmationCoverage, error) {
	type amounts struct {
		line        ConfirmationCoverageLine
		all, picked big.Int
	}
	type coverageKey struct {
		unitID                               int64
		kind, currency, ledger, basis, layer string
	}
	byKey := make(map[coverageKey]*amounts)
	order := make([]*amounts, 0)
	result := ConfirmationCoverage{Lines: []ConfirmationCoverageLine{}}
	err := s.walkConfirmationCandidates(ctx, projectID, batchID, func(row ConfirmationCandidate) error {
		key := coverageKey{row.UnitID, row.Kind, row.Currency, strings.ToLower(row.Ledger), strings.ToLower(row.Basis), row.Layer}
		group := byKey[key]
		if group == nil {
			group = &amounts{line: ConfirmationCoverageLine{UnitName: row.UnitName, Kind: row.Kind, Currency: row.Currency,
				Ledger: row.Ledger, Basis: row.Basis, Layer: row.Layer}}
			byKey[key] = group
			order = append(order, group)
		}
		balance, err := confirmationCents(row.Balance)
		if err != nil {
			return err
		}
		balance.Abs(balance)
		result.Total++
		group.line.Total++
		group.all.Add(&group.all, balance)
		switch row.Decision {
		case confirmationSelected:
			result.Selected++
			group.line.Selected++
			group.picked.Add(&group.picked, balance)
		case confirmationExcluded:
			result.Excluded++
		default:
			result.Pending++
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	for _, item := range order {
		item.line.Population, item.line.SelectedAmount = formatMoney(&item.all), formatMoney(&item.picked)
		if item.all.Sign() > 0 {
			var percentage, remainder big.Int
			percentage.Mul(&item.picked, big.NewInt(10000))
			percentage.QuoRem(&percentage, &item.all, &remainder)
			if remainder.Lsh(&remainder, 1).Cmp(&item.all) >= 0 {
				percentage.Add(&percentage, big.NewInt(1))
			}
			item.line.Coverage = formatMoney(&percentage) + "%"
		}
		result.Lines = append(result.Lines, item.line)
	}
	return result, nil
}
