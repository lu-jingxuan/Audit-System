package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

const confirmationVerificationSchema = `
	CREATE TABLE IF NOT EXISTS audit_confirmation_verifications (
		candidate_id INTEGER PRIMARY KEY REFERENCES audit_confirmation_candidates(id) ON DELETE RESTRICT,
		payload TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		verified_at TEXT NOT NULL DEFAULT ''
	);
`

const (
	verificationPending   = "待核验"
	verificationDraft     = "草稿"
	verificationMissing   = "缺项"
	verificationDuplicate = "重复"
	verificationComplete  = "已核验"
)

type ConfirmationVerificationInput struct {
	Recipient         string `json:"recipient"`
	Address           string `json:"address"`
	Contact           string `json:"contact"`
	ContactDetail     string `json:"contactDetail"`
	AccountNumber     string `json:"accountNumber"`
	ConfirmationDate  string `json:"confirmationDate"`
	Matters           string `json:"matters"`
	VerifiedBy        string `json:"verifiedBy"`
	IndependentSource string `json:"independentSource"`
	Evidence          string `json:"evidence"`
}

type ConfirmationVerification struct {
	Candidate  ConfirmationCandidate         `json:"candidate"`
	Fields     ConfirmationVerificationInput `json:"fields"`
	UpdatedAt  string                        `json:"updatedAt"`
	VerifiedAt string                        `json:"verifiedAt"`
	Status     string                        `json:"status"`
	Missing    []string                      `json:"missing"`
	Duplicates []string                      `json:"duplicates"`
}

type ConfirmationVerificationPage struct {
	Records    []ConfirmationVerification `json:"records"`
	Total      int                        `json:"total"`
	Population int                        `json:"population"`
	Verified   int                        `json:"verified"`
	Missing    int                        `json:"missing"`
	Duplicates int                        `json:"duplicates"`
}

func confirmationVerificationCutoff(ctx context.Context, q *sql.Tx, projectID, batchID int64) (string, error) {
	var cutoff, locked string
	err := q.QueryRowContext(ctx, `SELECT cutoff, locked_at FROM audit_confirmation_batches WHERE project_id = ? AND id = ?`,
		projectID, batchID).Scan(&cutoff, &locked)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && locked == "") {
		return "", errors.New("请先锁定当前项目的函证总体。")
	}
	return cutoff, err
}

func readConfirmationVerifications(ctx context.Context, q *sql.Tx, projectID, batchID int64, cutoff string) ([]ConfirmationVerification, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT c.id, c.payload, c.risk, c.reason, v.payload, v.updated_at, v.verified_at
		FROM audit_confirmation_candidates c LEFT JOIN audit_confirmation_verifications v ON v.candidate_id = c.id
		WHERE c.project_id = ? AND c.batch_id = ? AND c.decision = '选入'
		ORDER BY c.id`, projectID, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ConfirmationVerification, 0)
	for rows.Next() {
		var id int64
		var candidate, risk, reason string
		var data, updatedAt, verifiedAt sql.NullString
		if err := rows.Scan(&id, &candidate, &risk, &reason, &data, &updatedAt, &verifiedAt); err != nil {
			return nil, err
		}
		var item ConfirmationVerification
		if err := json.Unmarshal([]byte(candidate), &item.Candidate); err != nil {
			return nil, err
		}
		item.Candidate.ID, item.Candidate.Decision = id, confirmationSelected
		item.Candidate.Risk, item.Candidate.Reason = risk, reason
		item.UpdatedAt, item.VerifiedAt = updatedAt.String, verifiedAt.String
		if data.Valid {
			if err := json.Unmarshal([]byte(data.String), &item.Fields); err != nil {
				return nil, err
			}
		} else {
			item.Fields.Recipient = item.Candidate.Name
			item.Fields.ConfirmationDate = cutoff
			if item.Candidate.Kind == "银行" {
				item.Fields.AccountNumber = item.Candidate.Account
			}
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (f *ConfirmationVerificationInput) normalize() {
	for _, field := range []*string{&f.Recipient, &f.Address, &f.Contact, &f.ContactDetail, &f.AccountNumber,
		&f.ConfirmationDate, &f.Matters, &f.VerifiedBy, &f.IndependentSource, &f.Evidence} {
		*field = strings.TrimSpace(*field)
	}
}

func verificationMissingFields(item ConfirmationVerification, cutoff string) []string {
	f := item.Fields
	result := make([]string, 0)
	for _, field := range []struct{ label, value string }{
		{"对象名称", f.Recipient}, {"地址", f.Address}, {"联系人", f.Contact},
		{"函证事项", f.Matters}, {"核验人", f.VerifiedBy}, {"独立来源", f.IndependentSource}, {"证据编号或位置", f.Evidence},
	} {
		if field.value == "" {
			result = append(result, field.label)
		}
	}
	if item.Candidate.Kind == "银行" {
		account := normalizeVerificationAccount(f.AccountNumber)
		if account != "" && account != normalizeVerificationAccount(item.Candidate.Account) {
			result = append(result, "与锁定选样对象一致的银行账号")
		} else if account == "" {
			result = append(result, "银行账号")
		}
	}
	if _, valid := agingDate(f.ConfirmationDate); !valid {
		result = append(result, "有效的函证基准日")
	} else if f.ConfirmationDate != cutoff {
		result = append(result, "与锁定批次一致的函证基准日")
	}
	return result
}

func normalizeVerificationName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), ""))
}

func normalizeVerificationAccount(value string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '－' {
			return -1
		}
		return r
	}, value))
}

type verificationKey struct {
	unit                                                int64
	kind, name, account, currency, ledger, basis, layer string
}

func confirmationVerificationKey(row ConfirmationVerification) (verificationKey, bool) {
	name := normalizeVerificationName(row.Fields.Recipient)
	if row.UpdatedAt == "" || name == "" {
		return verificationKey{}, false
	}
	item := row.Candidate
	if item.Kind == "银行" {
		account := normalizeVerificationAccount(row.Fields.AccountNumber)
		return verificationKey{kind: item.Kind, name: name, account: account, currency: item.Currency}, account != ""
	}
	// Keep deliberately separate ledger and account scopes independent.
	return verificationKey{unit: item.UnitID, kind: item.Kind, name: name, account: item.Account,
		currency: item.Currency, ledger: strings.ToLower(item.Ledger), basis: strings.ToLower(item.Basis), layer: item.Layer}, true
}

func classifyConfirmationVerifications(rows []ConfirmationVerification, cutoff string) {
	groups := make(map[verificationKey][]int)
	for index, row := range rows {
		if key, ok := confirmationVerificationKey(row); ok {
			groups[key] = append(groups[key], index)
		}
	}
	for index := range rows {
		row := &rows[index]
		row.Missing = verificationMissingFields(*row, cutoff)
		row.Duplicates = make([]string, 0)
		if key, ok := confirmationVerificationKey(*row); ok {
			for _, other := range groups[key] {
				if index != other {
					if len(row.Duplicates) == 5 {
						row.Duplicates = append(row.Duplicates, fmt.Sprintf("另有 %d 项", len(groups[key])-1-len(row.Duplicates)))
						break
					}
					candidate := rows[other].Candidate
					row.Duplicates = append(row.Duplicates, fmt.Sprintf("#%d · %s · %s", candidate.ID, candidate.UnitName, candidate.Name))
				}
			}
		}
		switch {
		case len(row.Duplicates) > 0:
			row.Status = verificationDuplicate
		case row.UpdatedAt == "":
			row.Status = verificationPending
		case len(row.Missing) > 0:
			row.Status = verificationMissing
		case row.VerifiedAt != "":
			row.Status = verificationComplete
		default:
			row.Status = verificationDraft
		}
	}
}

func (s *Store) ListConfirmationVerification(ctx context.Context, projectID, batchID int64, query, status string, offset int) (ConfirmationVerificationPage, error) {
	result := ConfirmationVerificationPage{Records: []ConfirmationVerification{}}
	if offset < 0 || !slices.Contains([]string{"", verificationPending, verificationDraft, verificationMissing, verificationDuplicate, verificationComplete}, status) {
		return result, errors.New("函证核验查询条件无效。")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	cutoff, err := confirmationVerificationCutoff(ctx, tx, projectID, batchID)
	if err != nil {
		return result, err
	}
	rows, err := readConfirmationVerifications(ctx, tx, projectID, batchID, cutoff)
	if err != nil {
		return result, err
	}
	classifyConfirmationVerifications(rows, cutoff)
	result.Population = len(rows)
	query = strings.ToLower(strings.TrimSpace(query))
	for _, row := range rows {
		if len(row.Duplicates) > 0 {
			result.Duplicates++
		}
		if len(row.Missing) > 0 {
			result.Missing++
		}
		if row.Status == verificationComplete {
			result.Verified++
		}
		statusMatches := status == "" || row.Status == status || status == verificationMissing && len(row.Missing) > 0
		item := row.Candidate
		if !statusMatches || !strings.Contains(strings.ToLower(item.UnitName+" "+item.Name+" "+item.Code+" "+item.Account+" "+row.Fields.Recipient), query) {
			continue
		}
		if result.Total >= offset && len(result.Records) < confirmationPageSize {
			result.Records = append(result.Records, row)
		}
		result.Total++
	}
	return result, tx.Commit()
}

func (s *Store) SaveConfirmationVerification(ctx context.Context, projectID, batchID, candidateID int64, expected string, fields ConfirmationVerificationInput, approve bool) error {
	fields.normalize()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cutoff, err := confirmationVerificationCutoff(ctx, tx, projectID, batchID)
	if err != nil {
		return err
	}
	rows, err := readConfirmationVerifications(ctx, tx, projectID, batchID, cutoff)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(rows, func(row ConfirmationVerification) bool { return row.Candidate.ID == candidateID })
	if index < 0 {
		return errors.New("只有已锁定批次中的选入对象可核验。")
	}
	row := &rows[index]
	if row.UpdatedAt != expected {
		return errors.New("核验记录已更新，请关闭并刷新后重试。")
	}
	if !approve && row.UpdatedAt != "" && row.Fields == fields {
		return nil
	}
	row.Fields = fields
	row.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	row.VerifiedAt = ""
	if approve {
		classifyConfirmationVerifications(rows, cutoff)
		if len(row.Missing) > 0 {
			return fmt.Errorf("请补齐或核对：%s。", strings.Join(row.Missing, "、"))
		}
		if len(row.Duplicates) > 0 {
			return fmt.Errorf("存在重复函证对象，请先核对：%s。", strings.Join(row.Duplicates, "；"))
		}
		row.VerifiedAt = row.UpdatedAt
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO audit_confirmation_verifications (candidate_id, payload, updated_at, verified_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(candidate_id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at, verified_at = excluded.verified_at`,
		candidateID, string(data), row.UpdatedAt, row.VerifiedAt); err != nil {
		return err
	}
	return tx.Commit()
}
