package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
)

type BalanceVoucherLine struct {
	BatchID int64 `json:"batchId"`
	VoucherLine
}

type BalanceLink struct {
	AccountCode      string               `json:"accountCode"`
	BalanceDebit     string               `json:"balanceDebit"`
	BalanceCredit    string               `json:"balanceCredit"`
	VoucherDebit     string               `json:"voucherDebit"`
	VoucherCredit    string               `json:"voucherCredit"`
	DebitDifference  string               `json:"debitDifference"`
	CreditDifference string               `json:"creditDifference"`
	TotalRows        int                  `json:"totalRows"`
	Lines            []BalanceVoucherLine `json:"lines"`
}

func (s *Store) ListBalanceBatches(ctx context.Context, projectID int64) ([]BalanceBatch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, unit_name, ledger_code, basis, layer, file_name, effective_from, effective_to, row_count
		FROM audit_balance_batches WHERE project_id = ? ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]BalanceBatch, 0)
	for rows.Next() {
		var batch BalanceBatch
		if err := rows.Scan(&batch.ID, &batch.UnitName, &batch.Ledger, &batch.Basis, &batch.Layer,
			&batch.FileName, &batch.StartDate, &batch.EndDate, &batch.Rows); err != nil {
			return nil, err
		}
		result = append(result, batch)
	}
	return result, rows.Err()
}

func (s *Store) ListBalanceRows(ctx context.Context, projectID, batchID int64, offset int) ([]BalanceRow, error) {
	if offset < 0 {
		return nil, errors.New("分页位置无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.payload FROM audit_balance_lines l JOIN audit_balance_batches b ON b.id = l.batch_id
		WHERE b.project_id = ? AND b.id = ? ORDER BY l.file_line LIMIT 100 OFFSET ?`, projectID, batchID, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]BalanceRow, 0)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var row BalanceRow
		if err := json.Unmarshal([]byte(payload), &row); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (s *Store) LinkBalanceVouchers(ctx context.Context, projectID, batchID int64, account string, offset int) (BalanceLink, error) {
	var result BalanceLink
	if offset < 0 {
		return result, errors.New("分页位置无效。")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var payload string
	err = tx.QueryRowContext(ctx, `
		SELECT l.payload FROM audit_balance_lines l JOIN audit_balance_batches b ON b.id = l.batch_id
		WHERE b.project_id = ? AND b.id = ? AND l.account_code = ?`, projectID, batchID, account).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return result, errors.New("当前项目中找不到该科目余额。")
	}
	if err != nil {
		return result, err
	}
	var balance BalanceRow
	if err := json.Unmarshal([]byte(payload), &balance); err != nil {
		return result, err
	}
	result = BalanceLink{AccountCode: balance.Code, BalanceDebit: balance.Debit, BalanceCredit: balance.Credit,
		Lines: make([]BalanceVoucherLine, 0, 100)}

	rows, err := tx.QueryContext(ctx, `
		SELECT v.id, l.file_line, l.voucher_date, l.voucher_no, l.ordinal, l.account_code, l.summary, l.debit, l.credit
		FROM audit_balance_batches b
		JOIN audit_voucher_batches v ON v.project_id = b.project_id AND v.mapping_id = b.mapping_id
			AND v.unit_id = b.unit_id AND v.ledger_code = b.ledger_code AND v.accounting_basis = b.basis
			AND v.book_layer = b.layer AND v.source_kind = b.source_kind AND v.source_ref = b.source_ref
			AND v.source_ledger = b.source_ledger AND v.source_org = b.source_org
		JOIN audit_voucher_lines l ON l.batch_id = v.id AND l.account_code = ?
			AND l.voucher_date BETWEEN b.effective_from AND b.effective_to
		WHERE b.project_id = ? AND b.id = ? ORDER BY l.voucher_date, v.id, l.file_line`, account, projectID, batchID)
	if err != nil {
		return BalanceLink{}, err
	}
	defer rows.Close()

	var debit, credit big.Int
	for rows.Next() {
		var line BalanceVoucherLine
		if err := rows.Scan(&line.BatchID, &line.FileLine, &line.VoucherDate, &line.VoucherNo, &line.Ordinal,
			&line.AccountCode, &line.Summary, &line.Debit, &line.Credit); err != nil {
			return BalanceLink{}, err
		}
		d, dok := storedBalanceCents(line.Debit)
		c, cok := storedBalanceCents(line.Credit)
		if !dok || !cok {
			return BalanceLink{}, errors.New("保存的凭证金额格式异常。")
		}
		debit.Add(&debit, d)
		credit.Add(&credit, c)
		if result.TotalRows >= offset && len(result.Lines) < cap(result.Lines) {
			result.Lines = append(result.Lines, line)
		}
		result.TotalRows++
	}
	if err := rows.Err(); err != nil {
		return BalanceLink{}, err
	}
	rows.Close()
	if result.TotalRows > 0 {
		bd, dok := storedBalanceCents(balance.Debit)
		bc, cok := storedBalanceCents(balance.Credit)
		if !dok || !cok {
			return BalanceLink{}, errors.New("保存的余额发生额格式异常。")
		}
		result.VoucherDebit, result.VoucherCredit = formatMoney(&debit), formatMoney(&credit)
		result.DebitDifference = formatMoney(bd.Sub(bd, &debit))
		result.CreditDifference = formatMoney(bc.Sub(bc, &credit))
	}
	return result, tx.Commit()
}

func storedBalanceCents(value string) (*big.Int, bool) {
	return new(big.Int).SetString(strings.Replace(value, ".", "", 1), 10)
}
