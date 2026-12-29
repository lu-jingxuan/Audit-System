package dataimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

const confirmationAlternativeSchema = `
	CREATE TABLE IF NOT EXISTS audit_confirmation_alternative_tasks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		batch_id INTEGER NOT NULL,
		candidate_id INTEGER NOT NULL REFERENCES audit_confirmation_candidates(id) ON DELETE RESTRICT,
		letter_id INTEGER NOT NULL REFERENCES audit_confirmation_letters(id) ON DELETE RESTRICT,
		number TEXT NOT NULL,
		unit_name TEXT NOT NULL,
		recipient TEXT NOT NULL,
		currency TEXT NOT NULL,
		amount_cents TEXT NOT NULL,
		covered_cents TEXT NOT NULL DEFAULT '0',
		trigger_type TEXT NOT NULL,
		assertion TEXT NOT NULL,
		cause TEXT NOT NULL,
		procedure TEXT NOT NULL,
		assignee TEXT NOT NULL,
		due_date TEXT NOT NULL,
		must_reply INTEGER NOT NULL CHECK(must_reply IN (0, 1)),
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE(project_id, batch_id, candidate_id, assertion),
		FOREIGN KEY(project_id, batch_id) REFERENCES audit_confirmation_batches(project_id, id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS audit_confirmation_alternative_batch ON audit_confirmation_alternative_tasks(project_id, batch_id, id);
	CREATE TABLE IF NOT EXISTS audit_confirmation_alternative_reviews (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id INTEGER NOT NULL REFERENCES audit_confirmation_alternative_tasks(id) ON DELETE RESTRICT,
		task_version TEXT NOT NULL,
		reviewer TEXT NOT NULL,
		conclusion TEXT NOT NULL,
		evidence TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS audit_confirmation_alternative_review ON audit_confirmation_alternative_reviews(task_id, id);
`

var alternativeAssertions = []string{"存在", "完整性", "权利和义务", "准确性、计价和分摊", "截止", "列报"}

type ConfirmationAlternativeSource struct {
	LetterID    int64  `json:"letterId"`
	Number      string `json:"number"`
	UnitName    string `json:"unitName"`
	Recipient   string `json:"recipient"`
	Balance     string `json:"balance"`
	Trigger     string `json:"trigger"`
	Returned    bool   `json:"returned"`
	candidateID int64
}

type ConfirmationAlternativeSourcePage struct {
	Records []ConfirmationAlternativeSource `json:"records"`
	HasMore bool                            `json:"hasMore"`
}

type ConfirmationAlternativePlan struct {
	Cause     string `json:"cause"`
	Procedure string `json:"procedure"`
	Assignee  string `json:"assignee"`
	DueDate   string `json:"dueDate"`
}

type ConfirmationAlternativeInput struct {
	ConfirmationAlternativePlan
	LetterID  int64  `json:"letterId"`
	Assertion string `json:"assertion"`
	MustReply bool   `json:"mustReply"`
}

type ConfirmationAlternativeTask struct {
	ConfirmationAlternativePlan
	ID         int64  `json:"id"`
	Number     string `json:"number"`
	UnitName   string `json:"unitName"`
	Recipient  string `json:"recipient"`
	Currency   string `json:"currency"`
	Amount     string `json:"amount"`
	Covered    string `json:"covered"`
	Uncovered  string `json:"uncovered"`
	Trigger    string `json:"trigger"`
	Assertion  string `json:"assertion"`
	MustReply  bool   `json:"mustReply"`
	Status     string `json:"status"`
	UpdatedAt  string `json:"updatedAt"`
	ReviewedAt string `json:"reviewedAt"`
}

type ConfirmationAlternativeTaskPage struct {
	Records []ConfirmationAlternativeTask `json:"records"`
	HasMore bool                          `json:"hasMore"`
}

type ConfirmationAlternativeReview struct {
	ID         int64  `json:"id"`
	Reviewer   string `json:"reviewer"`
	Conclusion string `json:"conclusion"`
	Evidence   string `json:"evidence"`
	CreatedAt  string `json:"createdAt"`
}

func readAlternativeSources(ctx context.Context, tx *sql.Tx, projectID, batchID int64) ([]ConfirmationAlternativeSource, error) {
	rows, err := listTrackingLetterRows(ctx, tx, projectID, batchID, "9999-12-31")
	if err != nil {
		return nil, err
	}
	seen := make(map[int64]bool)
	result := make([]ConfirmationAlternativeSource, 0)
	for _, row := range rows {
		if row.SentOn == "" || row.Superseded || seen[row.candidateID] {
			continue
		}
		seen[row.candidateID] = true
		trigger := ""
		switch {
		case row.ReceivedOn == "":
			trigger = "未回函"
		case row.Reliability == "存在疑虑" || row.Reliability == "不可靠":
			trigger = "回函可靠性存疑"
		}
		if trigger != "" {
			result = append(result, ConfirmationAlternativeSource{LetterID: row.ID, Number: row.Number, UnitName: row.UnitName,
				Recipient: row.Recipient, Balance: row.Balance, Trigger: trigger, Returned: row.ReturnedOn != "", candidateID: row.candidateID})
		}
	}
	return result, nil
}

func (s *Store) ListConfirmationAlternativeSources(ctx context.Context, projectID, batchID int64, offset int) (ConfirmationAlternativeSourcePage, error) {
	result := ConfirmationAlternativeSourcePage{Records: []ConfirmationAlternativeSource{}}
	if offset < 0 {
		return result, errors.New("替代测试对象分页位置无效。")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	rows, err := readAlternativeSources(ctx, tx, projectID, batchID)
	if err != nil {
		return result, err
	}
	if offset < len(rows) {
		limit := min(len(rows)-offset, confirmationPageSize)
		result.Records = rows[offset : offset+limit]
		result.HasMore = offset+limit < len(rows)
	}
	return result, tx.Commit()
}

func (p *ConfirmationAlternativePlan) validate() error {
	p.Cause, p.Procedure, p.Assignee = strings.TrimSpace(p.Cause), strings.TrimSpace(p.Procedure), strings.TrimSpace(p.Assignee)
	p.DueDate = strings.TrimSpace(p.DueDate)
	if p.Cause == "" || p.Procedure == "" || p.Assignee == "" {
		return errors.New("请填写未回或存疑原因、拟执行程序和任务负责人。")
	}
	if _, valid := agingDate(p.DueDate); !valid && p.DueDate != "" {
		return errors.New("任务到期日格式无效。")
	}
	return nil
}

func (s *Store) CreateConfirmationAlternative(ctx context.Context, projectID, batchID int64, input ConfirmationAlternativeInput) (int64, error) {
	if err := input.ConfirmationAlternativePlan.validate(); err != nil {
		return 0, err
	}
	if !slices.Contains(alternativeAssertions, input.Assertion) {
		return 0, errors.New("请选择适用的审计认定。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	sources, err := readAlternativeSources(ctx, tx, projectID, batchID)
	if err != nil {
		return 0, err
	}
	index := slices.IndexFunc(sources, func(row ConfirmationAlternativeSource) bool { return row.LetterID == input.LetterID })
	if index < 0 {
		return 0, errors.New("该函件已更新或不属于当前批次的待替代对象，请刷新后重试。")
	}
	source := sources[index]
	currency, balance, ok := strings.Cut(source.Balance, " ")
	if !ok {
		return 0, errors.New("原函币种或金额格式异常。")
	}
	amount, err := confirmationCents(balance)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO audit_confirmation_alternative_tasks
			(project_id,batch_id,candidate_id,letter_id,number,unit_name,recipient,currency,amount_cents,
			trigger_type,assertion,cause,procedure,assignee,due_date,must_reply,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(project_id, batch_id, candidate_id, assertion) DO NOTHING RETURNING id`,
		projectID, batchID, source.candidateID, source.LetterID, source.Number, source.UnitName, source.Recipient, currency,
		amount.Abs(amount).String(), source.Trigger, input.Assertion, input.Cause, input.Procedure, input.Assignee,
		input.DueDate, input.MustReply, now, now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("此对象在本批次已有同一认定的替代任务。")
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (s *Store) UpdateConfirmationAlternative(ctx context.Context, projectID, id int64, expected string, plan ConfirmationAlternativePlan) error {
	if err := plan.validate(); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE audit_confirmation_alternative_tasks SET cause = ?, procedure = ?, assignee = ?, due_date = ?, updated_at = ?
		WHERE project_id = ? AND id = ? AND updated_at = ?`,
		plan.Cause, plan.Procedure, plan.Assignee, plan.DueDate, time.Now().UTC().Format(time.RFC3339Nano), projectID, id, expected)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("任务已更新或不属于当前项目，请刷新后再编辑。")
	}
	return nil
}

func (s *Store) AddConfirmationAlternativeReview(ctx context.Context, projectID, id int64, expected, reviewer, conclusion, evidence string) error {
	reviewer, conclusion, evidence = strings.TrimSpace(reviewer), strings.TrimSpace(conclusion), strings.TrimSpace(evidence)
	if reviewer == "" || conclusion == "" || evidence == "" {
		return errors.New("请填写评估负责人、结论和评估依据。")
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_confirmation_alternative_reviews (task_id, task_version, reviewer, conclusion, evidence, created_at)
		SELECT id, updated_at, ?, ?, ?, ? FROM audit_confirmation_alternative_tasks
		WHERE project_id = ? AND id = ? AND must_reply = 1 AND updated_at = ?`,
		reviewer, conclusion, evidence, time.Now().UTC().Format(time.RFC3339Nano), projectID, id, expected)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("任务已更新或不属于当前项目的必须回函事项，请刷新。")
	}
	return nil
}

const confirmationAlternativeTaskQuery = `
	SELECT t.id,t.number,t.unit_name,t.recipient,t.currency,t.amount_cents,t.covered_cents,t.trigger_type,t.assertion,
		t.cause,t.procedure,t.assignee,t.due_date,t.must_reply,t.updated_at,COALESCE(r.created_at,'')
	FROM audit_confirmation_alternative_tasks t
	LEFT JOIN audit_confirmation_alternative_reviews r ON r.id = (
		SELECT last.id FROM audit_confirmation_alternative_reviews last WHERE last.task_id = t.id AND last.task_version = t.updated_at ORDER BY last.id DESC LIMIT 1
	)
	WHERE t.project_id = ? AND t.batch_id = ?`

func readAlternativeTask(scanner interface{ Scan(...any) error }) (ConfirmationAlternativeTask, error) {
	var row ConfirmationAlternativeTask
	var amount, covered string
	err := scanner.Scan(&row.ID, &row.Number, &row.UnitName, &row.Recipient, &row.Currency, &amount, &covered,
		&row.Trigger, &row.Assertion, &row.Cause, &row.Procedure, &row.Assignee, &row.DueDate, &row.MustReply, &row.UpdatedAt, &row.ReviewedAt)
	if err != nil {
		return row, err
	}
	total, err := storedCents(amount)
	if err != nil {
		return row, err
	}
	evidence, err := storedCents(covered)
	if err != nil {
		return row, err
	}
	remaining := new(big.Int).Sub(total, evidence)
	if remaining.Sign() < 0 {
		return row, fmt.Errorf("「%s」任务的已覆盖金额超过待查金额。", row.Number)
	}
	row.Amount, row.Covered, row.Uncovered = formatMoney(total), formatMoney(evidence), formatMoney(remaining)
	switch {
	case row.MustReply && row.ReviewedAt == "":
		row.Status = "待负责人评估"
	case row.MustReply:
		row.Status = "已评估 · 仍须回函"
	case total.Sign() > 0 && remaining.Sign() == 0:
		row.Status = "覆盖待复核"
	default:
		row.Status = "待执行"
	}
	return row, nil
}

func (s *Store) ListConfirmationAlternativeTasks(ctx context.Context, projectID, batchID int64, offset int) (ConfirmationAlternativeTaskPage, error) {
	result := ConfirmationAlternativeTaskPage{Records: []ConfirmationAlternativeTask{}}
	if offset < 0 {
		return result, errors.New("替代测试任务分页位置无效。")
	}
	rows, err := s.db.QueryContext(ctx, confirmationAlternativeTaskQuery+` ORDER BY t.id DESC LIMIT ? OFFSET ?`,
		projectID, batchID, confirmationPageSize+1, offset)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(result.Records) == confirmationPageSize {
			result.HasMore = true
			break
		}
		task, err := readAlternativeTask(rows)
		if err != nil {
			return result, err
		}
		result.Records = append(result.Records, task)
	}
	return result, rows.Err()
}

func (s *Store) ListConfirmationAlternativeReviews(ctx context.Context, projectID, id int64) ([]ConfirmationAlternativeReview, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.reviewer, r.conclusion, r.evidence, r.created_at
		FROM audit_confirmation_alternative_reviews r JOIN audit_confirmation_alternative_tasks t ON t.id = r.task_id
		WHERE t.project_id = ? AND t.id = ? ORDER BY r.id DESC`, projectID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ConfirmationAlternativeReview, 0)
	for rows.Next() {
		var review ConfirmationAlternativeReview
		if err := rows.Scan(&review.ID, &review.Reviewer, &review.Conclusion, &review.Evidence, &review.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, review)
	}
	return result, rows.Err()
}
