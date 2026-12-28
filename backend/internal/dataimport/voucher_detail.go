package dataimport

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

type VoucherDetail struct {
	BatchID     int64         `json:"batchId"`
	VoucherDate string        `json:"voucherDate"`
	VoucherNo   string        `json:"voucherNo"`
	Lines       []VoucherLine `json:"lines"`
	DebitTotal  string        `json:"debitTotal"`
	CreditTotal string        `json:"creditTotal"`
}

func (s *Store) GetVoucherDetail(ctx context.Context, projectID, batchID int64, fileLine int) (VoucherDetail, error) {
	if projectID <= 0 || batchID <= 0 || fileLine <= 0 {
		return VoucherDetail{}, errors.New("请选择有效的凭证分录。")
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT l.file_line, l.voucher_date, l.voucher_no, l.ordinal, l.account_code, l.summary, l.debit, l.credit
		FROM audit_voucher_batches b
		JOIN audit_voucher_lines anchor ON anchor.batch_id = b.id AND anchor.file_line = ?
		JOIN audit_voucher_lines l ON l.batch_id = b.id
			AND l.voucher_date = anchor.voucher_date AND l.voucher_no = anchor.voucher_no
		WHERE b.project_id = ? AND b.id = ?
		ORDER BY l.file_line`, fileLine, projectID, batchID)
	if err != nil {
		return VoucherDetail{}, fmt.Errorf("read voucher detail: %w", err)
	}
	defer rows.Close()

	detail := VoucherDetail{BatchID: batchID, Lines: make([]VoucherLine, 0)}
	var totalDebit, totalCredit big.Int
	for rows.Next() {
		var line VoucherLine
		if err := rows.Scan(&line.FileLine, &line.VoucherDate, &line.VoucherNo, &line.Ordinal,
			&line.AccountCode, &line.Summary, &line.Debit, &line.Credit); err != nil {
			return VoucherDetail{}, err
		}
		// Import persists canonical decimal strings with exactly two decimal places.
		debit, validDebit := new(big.Int).SetString(strings.Replace(line.Debit, ".", "", 1), 10)
		credit, validCredit := new(big.Int).SetString(strings.Replace(line.Credit, ".", "", 1), 10)
		if !validDebit || !validCredit {
			return VoucherDetail{}, errors.New("保存的凭证金额格式异常。")
		}
		totalDebit.Add(&totalDebit, debit)
		totalCredit.Add(&totalCredit, credit)
		detail.Lines = append(detail.Lines, line)
	}
	if err := rows.Err(); err != nil {
		return VoucherDetail{}, err
	}
	if len(detail.Lines) == 0 {
		return VoucherDetail{}, errors.New("当前项目的该批次中找不到这条凭证分录。")
	}
	detail.VoucherDate = detail.Lines[0].VoucherDate
	detail.VoucherNo = detail.Lines[0].VoucherNo
	detail.DebitTotal = formatMoney(&totalDebit)
	detail.CreditTotal = formatMoney(&totalCredit)
	return detail, nil
}
