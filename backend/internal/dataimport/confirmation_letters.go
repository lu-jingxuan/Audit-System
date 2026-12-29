package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const confirmationLettersSchema = `
	CREATE TABLE IF NOT EXISTS audit_confirmation_letters (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		batch_id INTEGER NOT NULL,
		candidate_id INTEGER NOT NULL REFERENCES audit_confirmation_candidates(id) ON DELETE RESTRICT,
		original_id INTEGER REFERENCES audit_confirmation_letters(id) ON DELETE RESTRICT,
		request_key TEXT,
		number TEXT NOT NULL DEFAULT '',
		template TEXT NOT NULL,
		created_at TEXT NOT NULL,
		verification_version TEXT NOT NULL,
		payload TEXT NOT NULL DEFAULT '{}',
		UNIQUE(project_id, number),
		UNIQUE(project_id, request_key),
		FOREIGN KEY(project_id, batch_id) REFERENCES audit_confirmation_batches(project_id, id) ON DELETE RESTRICT
	);
	CREATE UNIQUE INDEX IF NOT EXISTS audit_original_letter ON audit_confirmation_letters(candidate_id) WHERE original_id IS NULL;
	CREATE INDEX IF NOT EXISTS audit_confirmation_letter_batch ON audit_confirmation_letters(project_id, batch_id, id);
`

type ConfirmationLetterField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type ConfirmationLetterSnapshot struct {
	Title        string                    `json:"title"`
	Recipient    string                    `json:"recipient"`
	UnitName     string                    `json:"unitName"`
	Kind         string                    `json:"kind"`
	Introduction string                    `json:"introduction"`
	Fields       []ConfirmationLetterField `json:"fields"`
	Reply        string                    `json:"reply"`
	Signature    string                    `json:"signature"`
}

type ConfirmationLetter struct {
	ID             int64                      `json:"id"`
	CandidateID    int64                      `json:"candidateId"`
	OriginalID     int64                      `json:"originalId"`
	OriginalNumber string                     `json:"originalNumber"`
	Number         string                     `json:"number"`
	Template       string                     `json:"template"`
	CreatedAt      string                     `json:"createdAt"`
	Snapshot       ConfirmationLetterSnapshot `json:"snapshot"`
}

type ConfirmationLetterPage struct {
	Records []ConfirmationLetter `json:"records"`
	HasMore bool                 `json:"hasMore"`
}

func loadLetterCandidates(ctx context.Context, tx *sql.Tx, projectID, batchID int64) (string, map[int64]ConfirmationVerification, error) {
	cutoff, err := confirmationVerificationCutoff(ctx, tx, projectID, batchID)
	if err != nil {
		return "", nil, err
	}
	rows, err := readConfirmationVerifications(ctx, tx, projectID, batchID, cutoff)
	if err != nil {
		return "", nil, err
	}
	classifyConfirmationVerifications(rows, cutoff)
	ready := make(map[int64]ConfirmationVerification)
	for _, row := range rows {
		if row.Status == verificationComplete {
			ready[row.Candidate.ID] = row
		}
	}
	return cutoff, ready, nil
}

func (s *Store) CreateConfirmationLetters(ctx context.Context, projectID, batchID int64, candidateIDs []int64, template string) ([]int64, error) {
	ids := uniqueConfirmationIDs(candidateIDs)
	if len(ids) == 0 || len(ids) > confirmationPageSize {
		return nil, errors.New("每次请选择 1 至 100 个已核验对象。")
	}
	if template != "auto" && template != "bank" && template != "trade" {
		return nil, errors.New("请选择适用的函件模板。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cutoff, ready, err := loadLetterCandidates(ctx, tx, projectID, batchID)
	if err != nil {
		return nil, err
	}
	result := make([]int64, 0, len(ids))
	for _, candidateID := range ids {
		var id int64
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM audit_confirmation_letters WHERE project_id = ? AND batch_id = ? AND candidate_id = ? AND original_id IS NULL`,
			projectID, batchID, candidateID).Scan(&id)
		if err == nil {
			result = append(result, id)
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		row, ok := ready[candidateID]
		if !ok {
			return nil, errors.New("所选批次有对象尚未通过信息核验，请刷新后重试。")
		}
		id, err = insertConfirmationLetter(ctx, tx, projectID, batchID, cutoff, row, template, 0, "", "")
		if err != nil {
			return nil, err
		}
		result = append(result, id)
	}
	return result, tx.Commit()
}

func (s *Store) ReissueConfirmationLetter(ctx context.Context, projectID, letterID int64, requestKey string) (int64, error) {
	requestKey = strings.TrimSpace(requestKey)
	if requestKey == "" || len(requestKey) > 100 {
		return 0, errors.New("补发请求无效，请重新打开函件。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var batchID, candidateID, originalID int64
	var originalNumber, template string
	err = tx.QueryRowContext(ctx, `
		SELECT l.batch_id, l.candidate_id, root.id, root.number, l.template
		FROM audit_confirmation_letters l JOIN audit_confirmation_letters root ON root.id = COALESCE(l.original_id, l.id)
		WHERE l.project_id = ? AND l.id = ?`, projectID, letterID).
		Scan(&batchID, &candidateID, &originalID, &originalNumber, &template)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("当前项目中找不到该函件。")
	}
	if err != nil {
		return 0, err
	}
	var existingID, existingOriginal int64
	err = tx.QueryRowContext(ctx, `SELECT id, original_id FROM audit_confirmation_letters WHERE project_id = ? AND request_key = ?`,
		projectID, requestKey).Scan(&existingID, &existingOriginal)
	if err == nil {
		if existingOriginal != originalID {
			return 0, errors.New("补发请求与原函不一致，请重新打开函件。")
		}
		return existingID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	cutoff, ready, err := loadLetterCandidates(ctx, tx, projectID, batchID)
	if err != nil {
		return 0, err
	}
	row, ok := ready[candidateID]
	if !ok {
		return 0, errors.New("该对象的当前信息尚未通过核验。")
	}
	id, err := insertConfirmationLetter(ctx, tx, projectID, batchID, cutoff, row, template, originalID, originalNumber, requestKey)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func insertConfirmationLetter(ctx context.Context, tx *sql.Tx, projectID, batchID int64, cutoff string, row ConfirmationVerification,
	template string, originalID int64, originalNumber, requestKey string,
) (int64, error) {
	templateForKind, prefix := "trade", "WL"
	if row.Candidate.Kind == "银行" {
		templateForKind, prefix = "bank", "YH"
	}
	if template != "auto" && template != templateForKind {
		return 0, fmt.Errorf("「%s」应使用%s询证函模板。", row.Candidate.Name, row.Candidate.Kind)
	}
	template = templateForKind
	var unitCode string
	if err := tx.QueryRowContext(ctx, `SELECT code FROM audit_organization_units WHERE project_id = ? AND id = ?`,
		projectID, row.Candidate.UnitID).Scan(&unitCode); err != nil {
		return 0, err
	}
	var id int64
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	err := tx.QueryRowContext(ctx, `
		INSERT INTO audit_confirmation_letters (project_id, batch_id, candidate_id, original_id, request_key, template, created_at, verification_version)
		VALUES (?, ?, ?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, ?) RETURNING id`,
		projectID, batchID, row.Candidate.ID, originalID, requestKey, template, createdAt, row.UpdatedAt).Scan(&id)
	if err != nil {
		return 0, err
	}
	number := fmt.Sprintf("HX-%s-%s-%s-%d-%06d", cutoff[:4], letterUnitCode(unitCode, row.Candidate.UnitID), prefix, batchID, id)
	snapshot := confirmationLetterContent(row, number, originalNumber, template)
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audit_confirmation_letters SET number = ?, payload = ? WHERE id = ?`, number, string(payload), id); err != nil {
		return 0, err
	}
	return id, nil
}

func letterUnitCode(source string, unitID int64) string {
	result := strings.Map(func(ch rune) rune {
		if ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
			return ch
		}
		return -1
	}, strings.ToUpper(source))
	if result == "" {
		return fmt.Sprintf("U%d", unitID)
	}
	return result[:min(len(result), 14)]
}

func confirmationLetterContent(row ConfirmationVerification, number, originalNumber, template string) ConfirmationLetterSnapshot {
	f, c := row.Fields, row.Candidate
	result := ConfirmationLetterSnapshot{Recipient: f.Recipient, UnitName: c.UnitName, Kind: c.Kind}
	result.Title = "往来询证函草稿"
	result.Introduction = "为核对往来余额，请贵单位根据贵方记录核对下列金额和事项。"
	if template == "bank" {
		result.Title = "银行询证函草稿"
		result.Introduction = "为核对银行账户信息，请贵行根据贵行记录核对下列账户、余额和事项。"
	}
	result.Fields = []ConfirmationLetterField{{"函号", number}, {"被审计单位", c.UnitName}, {"收件地址", f.Address}, {"收件联系人", f.Contact}}
	if originalNumber != "" {
		result.Fields = append(result.Fields, ConfirmationLetterField{"关联原函", originalNumber})
	}
	if f.ContactDetail != "" {
		result.Fields = append(result.Fields, ConfirmationLetterField{"收件联系方式", f.ContactDetail})
	}
	if f.AccountNumber != "" {
		accountLabel := "对方账号"
		if template == "bank" {
			accountLabel = "银行账号"
		}
		result.Fields = append(result.Fields, ConfirmationLetterField{accountLabel, f.AccountNumber})
	}
	result.Fields = append(result.Fields, ConfirmationLetterField{"函证基准日", f.ConfirmationDate}, ConfirmationLetterField{"函证类型", c.Kind},
		ConfirmationLetterField{"账面余额", c.Currency + " " + c.Balance}, ConfirmationLetterField{"函证事项", f.Matters})
	result.Reply = "请在回函中注明函号，说明是否相符。如有差异，请列明差异金额及原因。回函联系人及地址由项目组填写。"
	result.Signature = "被审计单位授权签署人及日期"
	return result
}

const confirmationLetterQuery = `
	SELECT l.id, l.candidate_id, COALESCE(l.original_id, 0), COALESCE(o.number, ''), l.number, l.template, l.created_at, l.payload
	FROM audit_confirmation_letters l LEFT JOIN audit_confirmation_letters o ON o.id = l.original_id`

func readConfirmationLetter(scanner interface{ Scan(...any) error }) (ConfirmationLetter, error) {
	var result ConfirmationLetter
	var payload string
	err := scanner.Scan(&result.ID, &result.CandidateID, &result.OriginalID, &result.OriginalNumber, &result.Number, &result.Template, &result.CreatedAt, &payload)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal([]byte(payload), &result.Snapshot)
	return result, err
}

func (s *Store) GetConfirmationLetter(ctx context.Context, projectID, id int64) (ConfirmationLetter, error) {
	letter, err := readConfirmationLetter(s.db.QueryRowContext(ctx, confirmationLetterQuery+` WHERE l.project_id = ? AND l.id = ?`, projectID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return letter, errors.New("当前项目中找不到该函件。")
	}
	return letter, err
}

func (s *Store) ListConfirmationLetters(ctx context.Context, projectID, batchID int64, offset int) (ConfirmationLetterPage, error) {
	result := ConfirmationLetterPage{Records: []ConfirmationLetter{}}
	if offset < 0 {
		return result, errors.New("函件查询的分页位置无效。")
	}
	rows, err := s.db.QueryContext(ctx, confirmationLetterQuery+`
		WHERE l.project_id = ? AND l.batch_id = ? ORDER BY l.id DESC LIMIT ? OFFSET ?`, projectID, batchID, confirmationPageSize+1, offset)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(result.Records) == confirmationPageSize {
			result.HasMore = true
			break
		}
		record, err := readConfirmationLetter(rows)
		if err != nil {
			return result, err
		}
		result.Records = append(result.Records, record)
	}
	return result, rows.Err()
}
