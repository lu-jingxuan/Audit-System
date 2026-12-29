package dataimport

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) DeleteConfirmationBatch(ctx context.Context, projectID, batchID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var hasTracking bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM audit_confirmation_letters l JOIN audit_confirmation_tracking t ON t.letter_id = l.id
			WHERE l.project_id = b.project_id AND l.batch_id = b.id
		)
		FROM audit_confirmation_batches b WHERE b.project_id = ? AND b.id = ?`, projectID, batchID).Scan(&hasTracking)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该函证批次，请刷新后重试。")
	}
	if err != nil {
		return err
	}
	if hasTracking {
		return errors.New("该批次已有收发记录，无法删除。")
	}
	// Supplemental drafts reference their original, so remove them before the originals.
	for _, statement := range []string{
		"DELETE FROM audit_confirmation_letters WHERE project_id = ? AND batch_id = ? AND original_id IS NOT NULL",
		"DELETE FROM audit_confirmation_letters WHERE project_id = ? AND batch_id = ?",
		"DELETE FROM audit_confirmation_verifications WHERE candidate_id IN (SELECT id FROM audit_confirmation_candidates WHERE project_id = ? AND batch_id = ?)",
		"DELETE FROM audit_confirmation_candidates WHERE project_id = ? AND batch_id = ?",
		"DELETE FROM audit_confirmation_batches WHERE project_id = ? AND id = ?",
	} {
		if _, err := tx.ExecContext(ctx, statement, projectID, batchID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
