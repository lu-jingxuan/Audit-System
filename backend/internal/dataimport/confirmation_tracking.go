package dataimport

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

const confirmationTrackingSchema = `
	CREATE TABLE IF NOT EXISTS audit_confirmation_tracking (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		letter_id INTEGER NOT NULL REFERENCES audit_confirmation_letters(id) ON DELETE RESTRICT,
		kind TEXT NOT NULL CHECK(kind IN ('寄发','退回','收件','催办','金额核对','可靠性评价','余额变动','评估补函')),
		event_date TEXT NOT NULL,
		actor TEXT NOT NULL,
		due_date TEXT NOT NULL,
		tracking_number TEXT NOT NULL,
		channel TEXT NOT NULL,
		source TEXT NOT NULL,
		evidence TEXT NOT NULL,
		note TEXT NOT NULL,
		amount TEXT NOT NULL,
		difference TEXT NOT NULL,
		outcome TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS audit_confirmation_tracking_letter ON audit_confirmation_tracking(letter_id, id);
	CREATE UNIQUE INDEX IF NOT EXISTS audit_confirmation_tracking_dispatch ON audit_confirmation_tracking(letter_id) WHERE kind = '寄发';
`

type ConfirmationTrackingInput struct {
	Kind           string `json:"kind"`
	Date           string `json:"date"`
	Actor          string `json:"actor"`
	DueDate        string `json:"dueDate"`
	TrackingNumber string `json:"trackingNumber"`
	Channel        string `json:"channel"`
	Source         string `json:"source"`
	Evidence       string `json:"evidence"`
	Note           string `json:"note"`
	Amount         string `json:"amount"`
	Outcome        string `json:"outcome"`
}

type ConfirmationTrackingEvent struct {
	ConfirmationTrackingInput
	ID         int64  `json:"id"`
	LetterID   int64  `json:"letterId"`
	Difference string `json:"difference"`
	CreatedAt  string `json:"createdAt"`
}

type ConfirmationTrackingRow struct {
	ID                  int64  `json:"id"`
	UnitID              int64  `json:"unitId"`
	UnitName            string `json:"unitName"`
	Recipient           string `json:"recipient"`
	Number              string `json:"number"`
	OriginalNumber      string `json:"originalNumber"`
	Balance             string `json:"balance"`
	SentOn              string `json:"sentOn"`
	DueDate             string `json:"dueDate"`
	TrackingNumber      string `json:"trackingNumber"`
	ReturnedOn          string `json:"returnedOn"`
	ReceivedOn          string `json:"receivedOn"`
	Match               string `json:"match"`
	ReplyAmount         string `json:"replyAmount"`
	ReplyDifference     string `json:"replyDifference"`
	Reliability         string `json:"reliability"`
	CurrentBalance      string `json:"currentBalance"`
	BalanceDifference   string `json:"balanceDifference"`
	Assessment          string `json:"assessment"`
	Chases              int    `json:"chases"`
	Due                 bool   `json:"due"`
	Superseded          bool   `json:"superseded"`
	candidateID, rootID int64
	lastBalanceChange   string
}

type ConfirmationTrackingPage struct {
	Records         []ConfirmationTrackingRow `json:"records"`
	Total           int                       `json:"total"`
	Population      int                       `json:"population"`
	SentObjects     int                       `json:"sentObjects"`
	ReceivedObjects int                       `json:"receivedObjects"`
	DueLetters      int                       `json:"dueLetters"`
	Assessments     int                       `json:"assessments"`
}

var trackingEvents = []string{"寄发", "退回", "收件", "催办", "金额核对", "可靠性评价", "余额变动", "评估补函"}

const confirmationTrackingEventQuery = `
	SELECT t.id, t.letter_id, t.kind, t.event_date, t.actor, t.due_date, t.tracking_number, t.channel,
		t.source, t.evidence, t.note, t.amount, t.difference, t.outcome, t.created_at
	FROM audit_confirmation_tracking t JOIN audit_confirmation_letters l ON l.id = t.letter_id`

func scanTrackingEvent(scanner interface{ Scan(...any) error }) (ConfirmationTrackingEvent, error) {
	var event ConfirmationTrackingEvent
	err := scanner.Scan(&event.ID, &event.LetterID, &event.Kind, &event.Date, &event.Actor, &event.DueDate, &event.TrackingNumber,
		&event.Channel, &event.Source, &event.Evidence, &event.Note, &event.Amount, &event.Difference, &event.Outcome, &event.CreatedAt)
	return event, err
}

func (row *ConfirmationTrackingRow) apply(event ConfirmationTrackingEvent) {
	switch event.Kind {
	case "寄发":
		row.SentOn, row.DueDate, row.TrackingNumber = event.Date, event.DueDate, event.TrackingNumber
	case "退回":
		row.ReturnedOn = event.Date
	case "收件":
		row.ReceivedOn = event.Date
		row.Match, row.ReplyAmount, row.ReplyDifference, row.Reliability = "", "", "", ""
	case "催办":
		row.Chases++
	case "金额核对":
		row.Match, row.ReplyAmount, row.ReplyDifference = event.Outcome, event.Amount, event.Difference
	case "可靠性评价":
		row.Reliability = event.Outcome
	case "余额变动":
		row.lastBalanceChange = event.Date
		row.CurrentBalance, row.BalanceDifference = event.Amount, event.Difference
		row.Assessment = ""
	case "评估补函":
		row.Assessment = event.Outcome
	}
}

func frozenLetterBalance(letter ConfirmationLetter) string {
	for _, item := range letter.Snapshot.Fields {
		if item.Label == "账面余额" {
			return item.Value
		}
	}
	return ""
}

func (input *ConfirmationTrackingInput) normalize() {
	for _, field := range []*string{&input.Kind, &input.Date, &input.Actor, &input.DueDate, &input.TrackingNumber,
		&input.Channel, &input.Source, &input.Evidence, &input.Note, &input.Amount, &input.Outcome} {
		*field = strings.TrimSpace(*field)
	}
}

func (s *Store) AddConfirmationTrackingEvent(ctx context.Context, projectID, id int64, input ConfirmationTrackingInput) error {
	input.normalize()
	if !slices.Contains(trackingEvents, input.Kind) {
		return errors.New("请选择有效的收发记录类型。")
	}
	if _, valid := agingDate(input.Date); !valid || input.Actor == "" {
		return errors.New("请填写有效的记录日期和经办人。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	letter, err := readConfirmationLetter(tx.QueryRowContext(ctx, confirmationLetterQuery+` WHERE l.project_id = ? AND l.id = ?`, projectID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该函件。")
	}
	if err != nil {
		return err
	}
	var batchID int64
	var verificationVersion string
	if err := tx.QueryRowContext(ctx, `
		SELECT batch_id, verification_version FROM audit_confirmation_letters WHERE project_id = ? AND id = ?`,
		projectID, id).Scan(&batchID, &verificationVersion); err != nil {
		return err
	}
	events, err := readTrackingEvents(ctx, tx, projectID, id)
	if err != nil {
		return err
	}
	state := ConfirmationTrackingRow{Balance: frozenLetterBalance(letter)}
	for _, event := range events {
		state.apply(event)
	}
	if input.Kind == "寄发" {
		if state.SentOn != "" {
			return errors.New("该函号已登记寄发。补发请使用独立的补发函号。")
		}
		if _, valid := agingDate(input.DueDate); !valid || input.DueDate < input.Date {
			return errors.New("请输入有效的回函到期日，到期日须等于或晚于寄发日。")
		}
		if input.Channel == "" || (input.TrackingNumber == "" && input.Evidence == "") {
			return errors.New("请填写寄发方式和运单号或寄发凭证编号。")
		}
		_, eligible, err := loadLetterCandidates(ctx, tx, projectID, batchID)
		if err != nil {
			return err
		}
		row, found := eligible[letter.CandidateID]
		if !found || row.UpdatedAt != verificationVersion {
			return errors.New("当前核验未通过或资料已更新，请用最新核验资料生成补发草稿。")
		}
	} else if state.SentOn == "" || input.Date < state.SentOn {
		return errors.New("请先登记寄发，后续记录日期不得早于寄发日。")
	}
	difference, err := prepareTrackingEvent(&input, state)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO audit_confirmation_tracking
			(letter_id, kind, event_date, actor, due_date, tracking_number, channel, source, evidence, note, amount, difference, outcome, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, input.Kind, input.Date, input.Actor, input.DueDate, input.TrackingNumber, input.Channel, input.Source,
		input.Evidence, input.Note, input.Amount, difference, input.Outcome, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}

func prepareTrackingEvent(input *ConfirmationTrackingInput, state ConfirmationTrackingRow) (string, error) {
	switch input.Kind {
	case "退回", "催办":
		if input.Note == "" {
			return "", errors.New("请填写退回原因或催办记录。")
		}
	case "收件":
		if input.Channel == "" || input.Evidence == "" {
			return "", errors.New("请填写回函接收方式和证据编号或存放位置。")
		}
		if state.ReceivedOn != "" && input.Date < state.ReceivedOn {
			return "", errors.New("本次收件日期不能早于上次收件日期。")
		}
	case "金额核对", "可靠性评价":
		if state.ReceivedOn == "" || input.Date < state.ReceivedOn {
			return "", errors.New("请先登记收件，核对及评价日期不得早于本次收件日。")
		}
		if input.Kind == "可靠性评价" {
			if !slices.Contains([]string{"可靠", "存在疑虑", "不可靠"}, input.Outcome) ||
				input.Channel == "" || input.Source == "" || input.Evidence == "" || input.Note == "" {
				return "", errors.New("请填写可靠性结论、传递方式、独立来源、证据及评价依据。")
			}
			break
		}
		difference, err := trackingDifference(input, state.Balance)
		if err != nil {
			return "", err
		}
		input.Outcome = "相符"
		if difference != "0.00" {
			input.Outcome = "不符"
		}
		return difference, nil
	case "余额变动":
		if input.Note == "" {
			return "", errors.New("请填写余额变动说明。")
		}
		if state.lastBalanceChange != "" && input.Date < state.lastBalanceChange {
			return "", errors.New("本次余额变动日期不能早于上次变动。")
		}
		return trackingDifference(input, state.Balance)
	case "评估补函":
		if state.lastBalanceChange == "" || state.BalanceDifference == "0.00" || input.Date < state.lastBalanceChange {
			return "", errors.New("请先登记本次余额差异，再填写补函评估。")
		}
		if !slices.Contains([]string{"需补发", "无需补发"}, input.Outcome) || input.Note == "" {
			return "", errors.New("请选择补函结论并填写依据。")
		}
	}
	return "", nil
}

func trackingDifference(input *ConfirmationTrackingInput, original string) (string, error) {
	amount, ok := parseMoney(input.Amount)
	if !ok {
		return "", errors.New("请填写对应币种的金额，最多两位小数，零填 0。")
	}
	_, originalAmount, exists := strings.Cut(original, " ")
	if !exists {
		return "", errors.New("原函金额格式异常。")
	}
	book, err := confirmationCents(originalAmount)
	if err != nil {
		return "", err
	}
	input.Amount = formatMoney(amount)
	return formatMoney(amount.Sub(amount, book)), nil
}

func readTrackingEvents(ctx context.Context, tx *sql.Tx, projectID, id int64) ([]ConfirmationTrackingEvent, error) {
	rows, err := tx.QueryContext(ctx, confirmationTrackingEventQuery+` WHERE l.project_id = ? AND l.id = ? ORDER BY t.id`, projectID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ConfirmationTrackingEvent, 0)
	for rows.Next() {
		event, err := scanTrackingEvent(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	return result, rows.Err()
}

func (s *Store) ListConfirmationTrackingEvents(ctx context.Context, projectID, id int64) ([]ConfirmationTrackingEvent, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := readTrackingEvents(ctx, tx, projectID, id)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}
