package dataimport

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"time"
)

const voucherSearchPageSize = 100

type VoucherFilter struct {
	UnitID      int64  `json:"unitId"`
	LedgerCode  string `json:"ledgerCode"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	AccountCode string `json:"accountCode"`
	VoucherNo   string `json:"voucherNo"`
	Summary     string `json:"summary"`
	AmountFrom  string `json:"amountFrom"`
	AmountTo    string `json:"amountTo"`
}

type VoucherMatch struct {
	BatchID    int64  `json:"batchId"`
	UnitName   string `json:"unitName"`
	LedgerCode string `json:"ledgerCode"`
	Basis      string `json:"basis"`
	Layer      string `json:"layer"`
	FileName   string `json:"fileName"`
	VoucherLine
}

type VoucherSearchTotal struct {
	UnitName    string `json:"unitName"`
	LedgerCode  string `json:"ledgerCode"`
	Basis       string `json:"basis"`
	Layer       string `json:"layer"`
	Rows        int    `json:"rows"`
	DebitTotal  string `json:"debitTotal"`
	CreditTotal string `json:"creditTotal"`
}

type VoucherSearchResult struct {
	Rows    []VoucherMatch       `json:"rows"`
	Total   int                  `json:"total"`
	Summary []VoucherSearchTotal `json:"summary"`
}

type voucherSummaryKey struct {
	id                   int64
	ledger, basis, layer string
}

type voucherSummary struct {
	VoucherSearchTotal
	debit, credit big.Int
}

func (s *Store) SearchVouchers(ctx context.Context, projectID int64, filter VoucherFilter, offset int) (VoucherSearchResult, error) {
	result := VoucherSearchResult{Rows: make([]VoucherMatch, 0, voucherSearchPageSize), Summary: make([]VoucherSearchTotal, 0)}
	if offset < 0 {
		return result, errors.New("分页位置无效。")
	}
	totals := make(map[voucherSummaryKey]*voucherSummary)
	var order []*voucherSummary
	err := visitVoucherMatches(ctx, s.db, projectID, filter, func(row VoucherMatch, unitID int64, debit, credit *big.Int) {
		key := voucherSummaryKey{id: unitID, ledger: strings.ToLower(row.LedgerCode), basis: strings.ToLower(row.Basis), layer: row.Layer}
		total := totals[key]
		if total == nil {
			total = &voucherSummary{VoucherSearchTotal: VoucherSearchTotal{
				UnitName: row.UnitName, LedgerCode: row.LedgerCode, Basis: row.Basis, Layer: row.Layer,
			}}
			totals[key] = total
			order = append(order, total)
		}
		total.Rows++
		total.debit.Add(&total.debit, debit)
		total.credit.Add(&total.credit, credit)
		if result.Total >= offset && len(result.Rows) < voucherSearchPageSize {
			result.Rows = append(result.Rows, row)
		}
		result.Total++
	})
	if err != nil {
		return VoucherSearchResult{}, err
	}
	for _, item := range order {
		item.DebitTotal = formatMoney(&item.debit)
		item.CreditTotal = formatMoney(&item.credit)
		result.Summary = append(result.Summary, item.VoucherSearchTotal)
	}
	return result, nil
}

type voucherQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func visitVoucherMatches(ctx context.Context, db voucherQueryer, projectID int64, filter VoucherFilter, visit func(VoucherMatch, int64, *big.Int, *big.Int)) error {
	if projectID <= 0 || filter.UnitID < 0 {
		return errors.New("请选择有效项目和单位。")
	}
	filter.StartDate, filter.EndDate = strings.TrimSpace(filter.StartDate), strings.TrimSpace(filter.EndDate)
	for _, date := range []string{filter.StartDate, filter.EndDate} {
		if date != "" {
			parsed, err := time.Parse(time.DateOnly, date)
			if err != nil || parsed.Format(time.DateOnly) != date {
				return errors.New("凭证日期须为 YYYY-MM-DD。")
			}
		}
	}
	if filter.StartDate != "" && filter.EndDate != "" && filter.StartDate > filter.EndDate {
		return errors.New("开始日期不能晚于结束日期。")
	}
	minimum, err := optionalVoucherAmount(filter.AmountFrom)
	if err != nil {
		return err
	}
	maximum, err := optionalVoucherAmount(filter.AmountTo)
	if err != nil {
		return err
	}
	if minimum != nil && maximum != nil && minimum.Cmp(maximum) > 0 {
		return errors.New("最低金额不能大于最高金额。")
	}

	query := `
		SELECT b.id, b.unit_id, b.unit_name, b.ledger_code, b.accounting_basis, b.book_layer, b.file_name,
			l.file_line, l.voucher_date, l.voucher_no, l.ordinal, l.account_code, l.summary, l.debit, l.credit
		FROM audit_voucher_batches b JOIN audit_voucher_lines l ON l.batch_id = b.id
		WHERE b.project_id = ?`
	params := []any{projectID}
	if filter.UnitID != 0 {
		query += " AND b.unit_id = ?"
		params = append(params, filter.UnitID)
	}
	for _, bound := range []struct{ predicate, value string }{
		{" AND l.voucher_date >= ?", filter.StartDate},
		{" AND l.voucher_date <= ?", filter.EndDate},
		{" AND instr(lower(b.ledger_code), lower(?)) > 0", filter.LedgerCode},
		{" AND instr(lower(l.account_code), lower(?)) > 0", filter.AccountCode},
		{" AND instr(lower(l.voucher_no), lower(?)) > 0", filter.VoucherNo},
		{" AND instr(lower(l.summary), lower(?)) > 0", filter.Summary},
	} {
		if value := strings.TrimSpace(bound.value); value != "" {
			query += bound.predicate
			params = append(params, value)
		}
	}

	rows, err := db.QueryContext(ctx, query+" ORDER BY l.voucher_date DESC, b.id DESC, l.file_line", params...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var row VoucherMatch
		var unitID int64
		if err := rows.Scan(&row.BatchID, &unitID, &row.UnitName, &row.LedgerCode, &row.Basis, &row.Layer, &row.FileName,
			&row.FileLine, &row.VoucherDate, &row.VoucherNo, &row.Ordinal, &row.AccountCode, &row.Summary, &row.Debit, &row.Credit); err != nil {
			return err
		}
		debit, debitOK := storedBalanceCents(row.Debit)
		credit, creditOK := storedBalanceCents(row.Credit)
		if !debitOK || !creditOK {
			return errors.New("已保存的凭证金额格式异常。")
		}
		if minimum != nil || maximum != nil {
			var amount, absCredit big.Int
			amount.Abs(debit)
			absCredit.Abs(credit)
			if amount.Cmp(&absCredit) < 0 {
				amount.Set(&absCredit)
			}
			if (minimum != nil && amount.Cmp(minimum) < 0) || (maximum != nil && amount.Cmp(maximum) > 0) {
				continue
			}
		}

		visit(row, unitID, debit, credit)
	}
	return rows.Err()
}

func optionalVoucherAmount(raw string) (*big.Int, error) {
	if value := strings.TrimSpace(raw); value != "" {
		amount, ok := parseMoney(value)
		if !ok || amount.Sign() < 0 {
			return nil, errors.New("金额范围须填写非负数字，最多两位小数。")
		}
		return amount, nil
	}
	return nil, nil
}
