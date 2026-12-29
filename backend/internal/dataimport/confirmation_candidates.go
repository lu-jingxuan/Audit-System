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
)

const (
	confirmationPending  = "待决定"
	confirmationSelected = "选入"
	confirmationExcluded = "排除"
)

type ConfirmationCandidate struct {
	ID        int64  `json:"id"`
	UnitID    int64  `json:"unitId"`
	UnitName  string `json:"unitName"`
	Kind      string `json:"kind"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Account   string `json:"account"`
	Currency  string `json:"currency"`
	Ledger    string `json:"ledger"`
	Basis     string `json:"basis"`
	Layer     string `json:"layer"`
	Balance   string `json:"balance"`
	Turnover  string `json:"turnover"`
	AgingBand int    `json:"agingBand"`
	Sources   string `json:"sources"`
	Decision  string `json:"decision"`
	Risk      string `json:"risk"`
	Reason    string `json:"reason"`
}

type confirmationKey struct {
	unitID                                              int64
	kind, code, account, currency, ledger, basis, layer string
}

type confirmationScopeKey struct {
	unitID               int64
	ledger, basis, layer string
}

type agingCandidate struct {
	candidate ConfirmationCandidate
	balance   big.Int
}

func confirmationIdentity(row ConfirmationCandidate) confirmationKey {
	return confirmationKey{row.UnitID, row.Kind, row.Code, row.Account, row.Currency,
		strings.ToLower(row.Ledger), strings.ToLower(row.Basis), row.Layer}
}

func confirmationCents(text string) (*big.Int, error) {
	amount, ok := new(big.Int).SetString(strings.Replace(text, ".", "", 1), 10)
	if !ok || !strings.Contains(text, ".") {
		return nil, errors.New("来源数据的金额格式异常。")
	}
	return amount, nil
}

func collectConfirmationCandidates(ctx context.Context, tx *sql.Tx, projectID int64, cutoff string, counterpartyIDs, agingIDs []int64) ([]ConfirmationCandidate, error) {
	result := make([]ConfirmationCandidate, 0)
	byIdentity := make(map[confirmationKey]int)
	counters := make(map[confirmationScopeKey]bool)
	agingScopes := make(map[confirmationScopeKey]bool)
	for _, id := range uniqueConfirmationIDs(counterpartyIDs) {
		rows, err := confirmationFromCounterparty(ctx, tx, projectID, cutoff, id, counters)
		if err != nil {
			return nil, err
		}
		for _, candidate := range rows {
			identity := confirmationIdentity(candidate)
			byIdentity[identity] = len(result)
			result = append(result, candidate)
		}
	}
	for _, id := range uniqueConfirmationIDs(agingIDs) {
		rows, err := confirmationFromAging(ctx, tx, projectID, cutoff, id, agingScopes)
		if err != nil {
			return nil, err
		}
		for _, candidate := range rows {
			identity := confirmationIdentity(candidate)
			if index, exists := byIdentity[identity]; exists {
				result[index].AgingBand = candidate.AgingBand
				result[index].Sources += " · " + candidate.Sources
				continue
			}
			byIdentity[identity] = len(result)
			result = append(result, candidate)
		}
	}
	slices.SortFunc(result, func(a, b ConfirmationCandidate) int {
		return slices.Compare([]string{a.UnitName, a.Kind, a.Name, a.Code, a.Account, a.Currency, a.Ledger, a.Basis, a.Layer},
			[]string{b.UnitName, b.Kind, b.Name, b.Code, b.Account, b.Currency, b.Ledger, b.Basis, b.Layer})
	})
	return result, nil
}

func uniqueConfirmationIDs(ids []int64) []int64 {
	result := slices.Clone(ids)
	slices.Sort(result)
	return slices.Compact(result)
}

func registerConfirmationScope(cutoff, end string, row ConfirmationCandidate, visited map[confirmationScopeKey]bool) error {
	if cutoff != end {
		return fmt.Errorf("「%s · %s」的数据日期为 %s，与函证基准日不一致。", row.UnitName, row.Ledger, end)
	}
	key := confirmationScopeKey{row.UnitID, strings.ToLower(row.Ledger), strings.ToLower(row.Basis), row.Layer}
	if visited[key] {
		return fmt.Errorf("「%s · %s」在相同口径下只可选择一份同类来源。", row.UnitName, row.Ledger)
	}
	visited[key] = true
	return nil
}

func confirmationFromCounterparty(ctx context.Context, tx *sql.Tx, projectID int64, cutoff string, id int64, visited map[confirmationScopeKey]bool) ([]ConfirmationCandidate, error) {
	var base ConfirmationCandidate
	var end string
	err := tx.QueryRowContext(ctx, `
		SELECT unit_id, unit_name, ledger_code, basis, layer, end_date FROM audit_counterparty_batches
		WHERE project_id = ? AND id = ?`, projectID, id).Scan(&base.UnitID, &base.UnitName, &base.Ledger, &base.Basis, &base.Layer, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("当前项目中找不到该往来明细批次。")
	}
	if err != nil {
		return nil, err
	}
	if err := registerConfirmationScope(cutoff, end, base, visited); err != nil {
		return nil, err
	}
	base.Sources = fmt.Sprintf("往来明细 #%d", id)
	rows, err := tx.QueryContext(ctx, `SELECT payload FROM audit_counterparty_groups WHERE batch_id = ? ORDER BY group_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ConfirmationCandidate, 0)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var group CounterpartySummary
		if err := json.Unmarshal([]byte(payload), &group); err != nil {
			return nil, err
		}
		debit, err := confirmationCents(group.Debit)
		if err != nil {
			return nil, err
		}
		credit, err := confirmationCents(group.Credit)
		if err != nil {
			return nil, err
		}
		row := base
		row.Kind, row.Code, row.Name, row.Account, row.Currency = group.Kind, group.Code, group.Name, group.Account, group.Currency
		row.Balance, row.Turnover = group.Closing, formatMoney(debit.Add(debit, credit))
		result = append(result, row)
	}
	return result, rows.Err()
}

func confirmationFromAging(ctx context.Context, tx *sql.Tx, projectID int64, cutoff string, id int64, visited map[confirmationScopeKey]bool) ([]ConfirmationCandidate, error) {
	var base ConfirmationCandidate
	var end string
	err := tx.QueryRowContext(ctx, `
		SELECT unit_id, unit_name, ledger, basis, layer, cutoff FROM audit_aging_runs
		WHERE project_id = ? AND id = ?`, projectID, id).Scan(&base.UnitID, &base.UnitName, &base.Ledger, &base.Basis, &base.Layer, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("当前项目中找不到该账龄报告。")
	}
	if err != nil {
		return nil, err
	}
	if err := registerConfirmationScope(cutoff, end, base, visited); err != nil {
		return nil, err
	}
	base.Sources = fmt.Sprintf("账龄报告 #%d", id)
	rows, err := tx.QueryContext(ctx, `SELECT payload FROM audit_aging_lines WHERE run_id = ? ORDER BY group_id, line_number`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	grouped := make(map[confirmationKey]*agingCandidate)
	order := make([]*agingCandidate, 0)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var line AgingLine
		if err := json.Unmarshal([]byte(payload), &line); err != nil {
			return nil, err
		}
		row := base
		row.Kind, row.Code, row.Name, row.Account, row.Currency = line.Kind, line.Code, line.Name, line.Account, line.Currency
		key := confirmationIdentity(row)
		group := grouped[key]
		if group == nil {
			group = &agingCandidate{candidate: row}
			grouped[key] = group
			order = append(order, group)
		}
		amount, err := confirmationCents(line.Amount)
		if err != nil {
			return nil, err
		}
		group.balance.Add(&group.balance, amount)
		switch line.Bucket {
		case "未满1年":
			group.candidate.AgingBand = max(group.candidate.AgingBand, 1)
		case "1至2年":
			group.candidate.AgingBand = max(group.candidate.AgingBand, 2)
		case "2至3年":
			group.candidate.AgingBand = max(group.candidate.AgingBand, 3)
		case "满3年":
			group.candidate.AgingBand = max(group.candidate.AgingBand, 4)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]ConfirmationCandidate, 0, len(order))
	for _, group := range order {
		group.candidate.Balance = formatMoney(&group.balance)
		result = append(result, group.candidate)
	}
	return result, nil
}
