package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

func (s *Store) ListConfirmationTracking(ctx context.Context, projectID, batchID, unitID int64, asOf string, dueOnly bool, offset int) (ConfirmationTrackingPage, error) {
	result := ConfirmationTrackingPage{Records: []ConfirmationTrackingRow{}}
	if _, valid := agingDate(asOf); !valid || offset < 0 || unitID < 0 {
		return result, errors.New("函证跟踪筛选条件无效。")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_confirmation_candidates 
		WHERE project_id = ? AND batch_id = ? AND decision = '选入'`, projectID, batchID).Scan(&result.Population); err != nil {
		return result, err
	}
	rows, err := listTrackingLetterRows(ctx, tx, projectID, batchID, asOf)
	if err != nil {
		return result, err
	}
	sent, received := make(map[int64]bool), make(map[int64]bool)
	for _, row := range rows {
		if row.SentOn != "" {
			sent[row.candidateID] = true
		}
		if row.ReceivedOn != "" {
			received[row.candidateID] = true
		}
		if row.Due {
			result.DueLetters++
		}
		if row.BalanceDifference != "" && row.BalanceDifference != "0.00" && row.Assessment == "" {
			result.Assessments++
		}
	}
	result.SentObjects, result.ReceivedObjects = len(sent), len(received)
	if dueOnly {
		slices.SortStableFunc(rows, func(a, b *ConfirmationTrackingRow) int {
			if order := strings.Compare(a.UnitName, b.UnitName); order != 0 {
				return order
			}
			return strings.Compare(a.DueDate, b.DueDate)
		})
	}
	for _, row := range rows {
		if unitID != 0 && row.UnitID != unitID || dueOnly && !row.Due {
			continue
		}
		if result.Total >= offset && len(result.Records) < confirmationPageSize {
			result.Records = append(result.Records, *row)
		}
		result.Total++
	}
	return result, tx.Commit()
}

func listTrackingLetterRows(ctx context.Context, tx *sql.Tx, projectID, batchID int64, asOf string) ([]*ConfirmationTrackingRow, error) {
	records, err := tx.QueryContext(ctx, `
		SELECT l.id, c.unit_id, l.number, COALESCE(o.number, ''), l.candidate_id, COALESCE(l.original_id, l.id), l.payload
		FROM audit_confirmation_letters l JOIN audit_confirmation_candidates c ON l.candidate_id = c.id
		LEFT JOIN audit_confirmation_letters o ON o.id = l.original_id
		WHERE l.project_id = ? AND l.batch_id = ? ORDER BY l.id DESC`, projectID, batchID)
	if err != nil {
		return nil, err
	}
	defer records.Close()
	result := make([]*ConfirmationTrackingRow, 0)
	byID := make(map[int64]*ConfirmationTrackingRow)
	for records.Next() {
		var row ConfirmationTrackingRow
		var payload string
		if err := records.Scan(&row.ID, &row.UnitID, &row.Number, &row.OriginalNumber, &row.candidateID, &row.rootID, &payload); err != nil {
			return nil, err
		}
		var letter ConfirmationLetter
		if err := json.Unmarshal([]byte(payload), &letter.Snapshot); err != nil {
			return nil, err
		}
		row.UnitName, row.Recipient, row.Balance = letter.Snapshot.UnitName, letter.Snapshot.Recipient, frozenLetterBalance(letter)
		result = append(result, &row)
		byID[row.ID] = &row
	}
	if err := records.Err(); err != nil {
		return nil, err
	}
	if err := records.Close(); err != nil {
		return nil, err
	}
	events, err := tx.QueryContext(ctx, confirmationTrackingEventQuery+`
		WHERE l.project_id = ? AND l.batch_id = ? ORDER BY t.id`, projectID, batchID)
	if err != nil {
		return nil, err
	}
	defer events.Close()
	receivedByAsOf := make(map[int64]bool)
	for events.Next() {
		event, err := scanTrackingEvent(events)
		if err != nil {
			return nil, err
		}
		if row := byID[event.LetterID]; row != nil {
			row.apply(event)
			if event.Kind == "收件" && event.Date <= asOf {
				receivedByAsOf[event.LetterID] = true
			}
		}
	}
	if err := events.Err(); err != nil {
		return nil, err
	}
	latest := make(map[int64]int64)
	for _, row := range result {
		if row.SentOn != "" && row.SentOn <= asOf {
			latest[row.rootID] = max(latest[row.rootID], row.ID)
		}
	}
	for _, row := range result {
		row.Superseded = latest[row.rootID] > row.ID && row.SentOn != "" && row.SentOn <= asOf
		row.Due = !row.Superseded && row.SentOn != "" && row.SentOn <= asOf && row.DueDate != "" &&
			row.DueDate <= asOf && !receivedByAsOf[row.ID]
	}
	return result, nil
}
