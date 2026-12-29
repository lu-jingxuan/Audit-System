package dataimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

const settlementPageSize = 100

type SettlementItem struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Account   string `json:"account"`
	PartyCode string `json:"partyCode"`
	PartyName string `json:"partyName"`
	Currency  string `json:"currency"`
	Number    string `json:"number"`
	Date      string `json:"date"`
	FileName  string `json:"fileName"`
	FileLine  int    `json:"fileLine"`
	Amount    string `json:"amount"`
	Available string `json:"available"`
}

type SettlementPage struct {
	Records []SettlementItem `json:"records"`
	HasMore bool             `json:"hasMore"`
}

type SettlementInput struct {
	DocumentID int64  `json:"documentId"`
	Amount     string `json:"amount"`
}

type SettlementAllocation struct {
	ID             int64  `json:"id"`
	DocumentNumber string `json:"documentNumber"`
	DocumentDate   string `json:"documentDate"`
	Amount         string `json:"amount"`
	Note           string `json:"note"`
	CreatedAt      string `json:"createdAt"`
	ReversedAt     string `json:"reversedAt"`
	ReversalReason string `json:"reversalReason"`
}

type SettlementHistory struct {
	Records []SettlementAllocation `json:"records"`
	HasMore bool                   `json:"hasMore"`
}

type storedSettlementItem struct {
	kind, account, partyCode, currency, scopeKey, number string
	amount, available                                    *big.Int
}

func storedCents(text string) (*big.Int, error) {
	value, ok := new(big.Int).SetString(text, 10)
	if !ok || value.Sign() < 0 {
		return nil, errors.New("已保存的核销金额格式异常。")
	}
	return value, nil
}

func loadSettlementItem(ctx context.Context, tx *sql.Tx, projectID, id int64, recordType string) (storedSettlementItem, error) {
	var result storedSettlementItem
	var amount, available string
	err := tx.QueryRowContext(ctx, `
		SELECT kind, account, party_code, currency, scope_key, number, amount_cents, available_cents
		FROM audit_settlement_items WHERE project_id = ? AND id = ? AND record_type = ?`, projectID, id, recordType).
		Scan(&result.kind, &result.account, &result.partyCode, &result.currency, &result.scopeKey, &result.number, &amount, &available)
	if errors.Is(err, sql.ErrNoRows) {
		return result, errors.New("当前项目中找不到对应的核销记录，请刷新。")
	}
	if err != nil {
		return result, err
	}
	result.amount, err = storedCents(amount)
	if err != nil {
		return result, err
	}
	result.available, err = storedCents(available)
	return result, err
}

func (s *Store) ListSettlementItems(ctx context.Context, projectID, scopeID int64, recordType string, paymentID int64, offset int) (SettlementPage, error) {
	if offset < 0 || paymentID < 0 || (recordType != "单据" && recordType != "收付款") || (paymentID != 0 && recordType != "单据") {
		return SettlementPage{}, errors.New("核销查询条件无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.kind, i.account, i.party_code, i.party_name, i.currency, i.number, i.record_date,
		       b.file_name, i.file_line, i.amount_cents, i.available_cents
		FROM audit_settlement_items i
		JOIN audit_settlement_imports b ON b.id = i.import_id AND b.project_id = i.project_id
		JOIN audit_settlement_imports scope ON scope.id = ? AND scope.project_id = i.project_id AND scope.scope_key = i.scope_key
		WHERE i.project_id = ? AND i.record_type = ?
		  AND (? = 0 OR EXISTS (
		    SELECT 1 FROM audit_settlement_items p
		    WHERE p.project_id = i.project_id AND p.id = ? AND p.record_type = '收付款' AND p.scope_key = i.scope_key
		      AND p.kind = i.kind AND p.account = i.account AND p.party_code = i.party_code AND p.currency = i.currency
		  ))
		ORDER BY i.id DESC LIMIT ? OFFSET ?`, scopeID, projectID, recordType, paymentID, paymentID, settlementPageSize+1, offset)
	if err != nil {
		return SettlementPage{}, err
	}
	defer rows.Close()
	result := SettlementPage{Records: make([]SettlementItem, 0)}
	for rows.Next() {
		if len(result.Records) == settlementPageSize {
			result.HasMore = true
			break
		}
		var item SettlementItem
		var amount, available string
		if err := rows.Scan(&item.ID, &item.Kind, &item.Account, &item.PartyCode, &item.PartyName, &item.Currency, &item.Number,
			&item.Date, &item.FileName, &item.FileLine, &amount, &available); err != nil {
			return SettlementPage{}, err
		}
		original, err := storedCents(amount)
		if err != nil {
			return SettlementPage{}, err
		}
		remaining, err := storedCents(available)
		if err != nil {
			return SettlementPage{}, err
		}
		item.Amount, item.Available = formatMoney(original), formatMoney(remaining)
		result.Records = append(result.Records, item)
	}
	return result, rows.Err()
}

func (s *Store) AllocateSettlement(ctx context.Context, projectID, paymentID int64, entries []SettlementInput, note string) error {
	if len(entries) == 0 || len(entries) > settlementPageSize {
		return errors.New("每次请选择 1 至 100 张单据进行核销。")
	}
	note = strings.TrimSpace(note)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	payment, err := loadSettlementItem(ctx, tx, projectID, paymentID, "收付款")
	if err != nil {
		return err
	}
	type preparedEntry struct {
		id                int64
		amount, remaining *big.Int
	}
	prepared := make([]preparedEntry, 0, len(entries))
	seen := make(map[int64]bool)
	var total big.Int
	for _, entry := range entries {
		amount, valid := parseMoney(strings.TrimSpace(entry.Amount))
		if !valid || amount.Sign() <= 0 {
			return errors.New("分配金额须大于 0，最多两位小数。")
		}
		if seen[entry.DocumentID] {
			return errors.New("同一单据在本次分配中只能出现一次。")
		}
		seen[entry.DocumentID] = true
		total.Add(&total, amount)
		prepared = append(prepared, preparedEntry{id: entry.DocumentID, amount: amount})
	}
	if total.Cmp(payment.available) > 0 {
		return fmt.Errorf("本次分配 %s，超过款项可分配额 %s。", formatMoney(&total), formatMoney(payment.available))
	}
	for i := range prepared {
		entry := &prepared[i]
		document, err := loadSettlementItem(ctx, tx, projectID, entry.id, "单据")
		if err != nil {
			return err
		}
		if document.scopeKey != payment.scopeKey || document.kind != payment.kind || document.account != payment.account ||
			document.partyCode != payment.partyCode || document.currency != payment.currency {
			return errors.New("单据须与款项属于同一账套期间、往来方向、科目、客商及币种。")
		}
		if entry.amount.Cmp(document.available) > 0 {
			return fmt.Errorf("分配金额 %s 超过单据「%s」的未清额 %s。",
				formatMoney(entry.amount), document.number, formatMoney(document.available))
		}
		entry.remaining = new(big.Int).Sub(document.available, entry.amount)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, entry := range prepared {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO audit_settlement_allocations (payment_id, document_id, amount_cents, note, created_at)
			VALUES (?, ?, ?, ?, ?)`, paymentID, entry.id, entry.amount.String(), note, now); err != nil {
			return err
		}
		if err := updateSettlementAvailable(ctx, tx, projectID, entry.id, entry.remaining); err != nil {
			return err
		}
	}
	if err := updateSettlementAvailable(ctx, tx, projectID, paymentID, payment.available.Sub(payment.available, &total)); err != nil {
		return err
	}
	return tx.Commit()
}

func updateSettlementAvailable(ctx context.Context, tx *sql.Tx, projectID, id int64, amount *big.Int) error {
	_, err := tx.ExecContext(ctx, `UPDATE audit_settlement_items SET available_cents = ? WHERE project_id = ? AND id = ?`,
		amount.String(), projectID, id)
	return err
}

func (s *Store) ListSettlementHistory(ctx context.Context, projectID, paymentID int64, offset int) (SettlementHistory, error) {
	if offset < 0 {
		return SettlementHistory{}, errors.New("核销记录分页位置无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, d.number, d.record_date, a.amount_cents, a.note, a.created_at, a.reversed_at, a.reversal_reason
		FROM audit_settlement_allocations a JOIN audit_settlement_items p ON p.id = a.payment_id
		JOIN audit_settlement_items d ON d.id = a.document_id AND d.project_id = p.project_id
		WHERE p.project_id = ? AND p.id = ? ORDER BY a.id DESC LIMIT ? OFFSET ?`,
		projectID, paymentID, settlementPageSize+1, offset)
	if err != nil {
		return SettlementHistory{}, err
	}
	defer rows.Close()
	result := SettlementHistory{Records: make([]SettlementAllocation, 0)}
	for rows.Next() {
		if len(result.Records) == settlementPageSize {
			result.HasMore = true
			break
		}
		var item SettlementAllocation
		var amount string
		if err := rows.Scan(&item.ID, &item.DocumentNumber, &item.DocumentDate, &amount, &item.Note, &item.CreatedAt,
			&item.ReversedAt, &item.ReversalReason); err != nil {
			return SettlementHistory{}, err
		}
		value, err := storedCents(amount)
		if err != nil {
			return SettlementHistory{}, err
		}
		item.Amount = formatMoney(value)
		result.Records = append(result.Records, item)
	}
	return result, rows.Err()
}

func (s *Store) ReverseSettlement(ctx context.Context, projectID, allocationID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errors.New("请填写冲回原因。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var paymentID, documentID int64
	var amountText, reversedAt string
	err = tx.QueryRowContext(ctx, `
		SELECT a.payment_id, a.document_id, a.amount_cents, a.reversed_at
		FROM audit_settlement_allocations a JOIN audit_settlement_items p ON p.id = a.payment_id
		WHERE p.project_id = ? AND a.id = ?`, projectID, allocationID).Scan(&paymentID, &documentID, &amountText, &reversedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该核销记录，请刷新。")
	}
	if err != nil {
		return err
	}
	if reversedAt != "" {
		return errors.New("该核销记录已冲回。")
	}
	amount, err := storedCents(amountText)
	if err != nil {
		return err
	}
	payment, err := loadSettlementItem(ctx, tx, projectID, paymentID, "收付款")
	if err != nil {
		return err
	}
	document, err := loadSettlementItem(ctx, tx, projectID, documentID, "单据")
	if err != nil {
		return err
	}
	payment.available.Add(payment.available, amount)
	document.available.Add(document.available, amount)
	if payment.available.Cmp(payment.amount) > 0 || document.available.Cmp(document.amount) > 0 {
		return errors.New("冲回后的余额超过原始金额，请核对核销记录。")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audit_settlement_allocations SET reversed_at = ?, reversal_reason = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339Nano), reason, allocationID); err != nil {
		return err
	}
	if err := updateSettlementAvailable(ctx, tx, projectID, paymentID, payment.available); err != nil {
		return err
	}
	if err := updateSettlementAvailable(ctx, tx, projectID, documentID, document.available); err != nil {
		return err
	}
	return tx.Commit()
}
