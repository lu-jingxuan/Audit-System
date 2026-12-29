package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
)

const confirmationDifferenceSchema = `
	CREATE TABLE IF NOT EXISTS audit_confirmation_adjustments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		match_id INTEGER NOT NULL REFERENCES audit_confirmation_tracking(id) ON DELETE RESTRICT,
		category TEXT NOT NULL CHECK(category IN ('时间差','未入账','争议','其他')),
		amount_cents TEXT NOT NULL,
		explanation TEXT NOT NULL,
		evidence TEXT NOT NULL,
		actor TEXT NOT NULL,
		created_at TEXT NOT NULL,
		voided_at TEXT NOT NULL DEFAULT '',
		voided_by TEXT NOT NULL DEFAULT '',
		void_reason TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS audit_confirmation_adjustment_match ON audit_confirmation_adjustments(match_id, id);
`

type ConfirmationDifference struct {
	ID              int64  `json:"id"`
	LetterID        int64  `json:"letterId"`
	Number          string `json:"number"`
	UnitName        string `json:"unitName"`
	Recipient       string `json:"recipient"`
	Currency        string `json:"currency"`
	OriginalAmount  string `json:"originalAmount"`
	ReplyAmount     string `json:"replyAmount"`
	Difference      string `json:"difference"`
	Explained       string `json:"explained"`
	Remaining       string `json:"remaining"`
	ReceivedOn      string `json:"receivedOn"`
	ReceiptEvidence string `json:"receiptEvidence"`
	MatchDate       string `json:"matchDate"`
	Historical      bool   `json:"historical"`
}

type ConfirmationDifferencePage struct {
	Records []ConfirmationDifference `json:"records"`
	HasMore bool                     `json:"hasMore"`
}

type ConfirmationAdjustmentInput struct {
	Category    string `json:"category"`
	Amount      string `json:"amount"`
	Explanation string `json:"explanation"`
	Evidence    string `json:"evidence"`
	Actor       string `json:"actor"`
}

type ConfirmationAdjustment struct {
	ID int64 `json:"id"`
	ConfirmationAdjustmentInput
	CreatedAt  string `json:"createdAt"`
	VoidedAt   string `json:"voidedAt"`
	VoidedBy   string `json:"voidedBy"`
	VoidReason string `json:"voidReason"`
}

type ConfirmationDifferenceDetail struct {
	Summary     ConfirmationDifference   `json:"summary"`
	Adjustments []ConfirmationAdjustment `json:"adjustments"`
}

const confirmationDifferenceQuery = `
	SELECT m.id AS match_id, l.id AS letter_id, l.number, l.payload, m.amount, receipt.event_date, receipt.evidence, m.event_date,
		EXISTS (SELECT 1 FROM audit_confirmation_tracking next
			WHERE next.letter_id = l.id AND next.id > m.id AND next.kind IN ('收件','金额核对')) AS historical
	FROM audit_confirmation_tracking m
	JOIN audit_confirmation_letters l ON l.id = m.letter_id
	JOIN audit_confirmation_tracking receipt ON receipt.id = (
		SELECT r.id FROM audit_confirmation_tracking r
		WHERE r.letter_id = l.id AND r.kind = '收件' AND r.id < m.id ORDER BY r.id DESC LIMIT 1
	)
	WHERE l.project_id = ? AND m.kind = '金额核对' AND m.outcome = '不符'`

func readConfirmationDifference(scanner interface{ Scan(...any) error }) (ConfirmationDifference, error) {
	var row ConfirmationDifference
	var payload string
	err := scanner.Scan(&row.ID, &row.LetterID, &row.Number, &payload, &row.ReplyAmount,
		&row.ReceivedOn, &row.ReceiptEvidence, &row.MatchDate, &row.Historical)
	if err != nil {
		return row, err
	}
	var letter ConfirmationLetter
	if err := json.Unmarshal([]byte(payload), &letter.Snapshot); err != nil {
		return row, err
	}
	row.UnitName, row.Recipient = letter.Snapshot.UnitName, letter.Snapshot.Recipient
	var found bool
	row.Currency, row.OriginalAmount, found = strings.Cut(frozenLetterBalance(letter), " ")
	if !found {
		return row, errors.New("原函金额格式异常。")
	}
	original, err := confirmationCents(row.OriginalAmount)
	if err != nil {
		return row, err
	}
	reply, err := confirmationCents(row.ReplyAmount)
	if err != nil {
		return row, err
	}
	row.Difference = formatMoney(original.Sub(original, reply))
	row.Explained, row.Remaining = "0.00", row.Difference
	return row, nil
}

func applyConfirmationAdjustments(row *ConfirmationDifference, explained *big.Int) error {
	total, err := confirmationCents(row.Difference)
	if err != nil {
		return err
	}
	row.Explained = formatMoney(explained)
	row.Remaining = formatMoney(total.Sub(total, explained))
	return nil
}

func loadConfirmationDifference(ctx context.Context, tx *sql.Tx, projectID, matchID int64) (ConfirmationDifference, error) {
	result, err := readConfirmationDifference(tx.QueryRowContext(ctx, confirmationDifferenceQuery+` AND m.id = ?`, projectID, matchID))
	if errors.Is(err, sql.ErrNoRows) {
		return result, errors.New("当前项目中找不到该笔不符回函。")
	}
	return result, err
}

func (s *Store) ListConfirmationDifferences(ctx context.Context, projectID, batchID int64, includeHistory bool, offset int) (ConfirmationDifferencePage, error) {
	result := ConfirmationDifferencePage{Records: []ConfirmationDifference{}}
	if offset < 0 {
		return result, errors.New("差异调节查询的分页位置无效。")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT * FROM (`+confirmationDifferenceQuery+` AND l.batch_id = ?)
		WHERE ? OR NOT historical ORDER BY historical, match_id DESC LIMIT ? OFFSET ?`,
		projectID, batchID, includeHistory, confirmationPageSize+1, offset)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		if len(result.Records) == confirmationPageSize {
			result.HasMore = true
			break
		}
		row, err := readConfirmationDifference(rows)
		if err != nil {
			return result, err
		}
		result.Records = append(result.Records, row)
		ids = append(ids, row.ID)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}
	if len(ids) == 0 {
		return result, tx.Commit()
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return result, err
	}
	amounts, err := tx.QueryContext(ctx, `
		SELECT match_id, amount_cents FROM audit_confirmation_adjustments
		WHERE voided_at = '' AND match_id IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return result, err
	}
	defer amounts.Close()
	totals := make(map[int64]*big.Int)
	for amounts.Next() {
		var id int64
		var cents string
		if err := amounts.Scan(&id, &cents); err != nil {
			return result, err
		}
		amount, ok := new(big.Int).SetString(cents, 10)
		if !ok {
			return result, errors.New("已保存的调节金额格式异常。")
		}
		if totals[id] == nil {
			totals[id] = new(big.Int)
		}
		totals[id].Add(totals[id], amount)
	}
	if err := amounts.Err(); err != nil {
		return result, err
	}
	for i := range result.Records {
		row := &result.Records[i]
		if total := totals[row.ID]; total != nil {
			if err := applyConfirmationAdjustments(row, total); err != nil {
				return result, err
			}
		}
	}
	return result, tx.Commit()
}

func (s *Store) GetConfirmationDifference(ctx context.Context, projectID, matchID int64) (ConfirmationDifferenceDetail, error) {
	result := ConfirmationDifferenceDetail{Adjustments: []ConfirmationAdjustment{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	result.Summary, err = loadConfirmationDifference(ctx, tx, projectID, matchID)
	if err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, category, amount_cents, explanation, evidence, actor, created_at, voided_at, voided_by, void_reason
		FROM audit_confirmation_adjustments WHERE match_id = ? ORDER BY id`, matchID)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	var total big.Int
	for rows.Next() {
		var item ConfirmationAdjustment
		var cents string
		if err := rows.Scan(&item.ID, &item.Category, &cents, &item.Explanation, &item.Evidence, &item.Actor,
			&item.CreatedAt, &item.VoidedAt, &item.VoidedBy, &item.VoidReason); err != nil {
			return result, err
		}
		amount, valid := new(big.Int).SetString(cents, 10)
		if !valid {
			return result, errors.New("已保存的调节金额格式异常。")
		}
		item.Amount = formatMoney(amount)
		if item.VoidedAt == "" {
			total.Add(&total, amount)
		}
		result.Adjustments = append(result.Adjustments, item)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if err := applyConfirmationAdjustments(&result.Summary, &total); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Store) AddConfirmationAdjustment(ctx context.Context, projectID, matchID int64, input ConfirmationAdjustmentInput) error {
	if !slices.Contains([]string{"时间差", "未入账", "争议", "其他"}, input.Category) {
		return errors.New("请选择有效的调节类型。")
	}
	amountText := strings.TrimSpace(input.Amount)
	if len(amountText) > 1 && amountText[0] == '+' && amountText[1] >= '0' && amountText[1] <= '9' {
		amountText = amountText[1:]
	}
	amount, valid := parseMoney(amountText)
	if !valid || amount.Sign() == 0 {
		return errors.New("请输入带方向的非零调节金额，最多两位小数。")
	}
	input.Actor, input.Explanation, input.Evidence = strings.TrimSpace(input.Actor), strings.TrimSpace(input.Explanation), strings.TrimSpace(input.Evidence)
	if input.Actor == "" || input.Explanation == "" || input.Evidence == "" {
		return errors.New("每笔调节须填写经办人、差异说明及证据编号或存放位置。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, err := loadConfirmationDifference(ctx, tx, projectID, matchID)
	if err != nil {
		return err
	}
	if row.Historical {
		return errors.New("回函核对已有更新，请在当前差异记录中登记调节。")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO audit_confirmation_adjustments (match_id, category, amount_cents, explanation, evidence, actor, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, matchID, input.Category, amount.String(), input.Explanation, input.Evidence, input.Actor,
		time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) VoidConfirmationAdjustment(ctx context.Context, projectID, matchID, adjustmentID int64, actor, reason string) error {
	actor, reason = strings.TrimSpace(actor), strings.TrimSpace(reason)
	if actor == "" || reason == "" {
		return errors.New("请填写撤销人和撤销原因。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, err := loadConfirmationDifference(ctx, tx, projectID, matchID)
	if err != nil {
		return err
	}
	if row.Historical {
		return errors.New("历史差异记录已保留，只能查看。")
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE audit_confirmation_adjustments SET voided_at = ?, voided_by = ?, void_reason = ?
		WHERE match_id = ? AND id = ? AND voided_at = ''`,
		time.Now().UTC().Format(time.RFC3339Nano), actor, reason, matchID, adjustmentID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("该调节记录已撤销或不属于当前差异。")
	}
	return tx.Commit()
}
