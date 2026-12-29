package dataimport

import (
	"context"
	"database/sql"
	"errors"
)

// DeleteSampleRun removes a saved run and its dependent review records in one transaction.
func (s *Store) DeleteSampleRun(ctx context.Context, projectID, runID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var ownedID int64
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM audit_large_sample_runs WHERE project_id = ? AND id = ?`, projectID, runID).Scan(&ownedID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该抽凭清单。")
	}
	if err != nil {
		return err
	}
	for _, statement := range []string{
		"DELETE FROM audit_sample_inspections WHERE sample_id IN (SELECT id FROM audit_large_samples WHERE run_id = ?)",
		"DELETE FROM audit_random_sample_runs WHERE run_id = ?",
		"DELETE FROM audit_large_samples WHERE run_id = ?",
		"DELETE FROM audit_large_sample_runs WHERE id = ?",
	} {
		if _, err := tx.ExecContext(ctx, statement, ownedID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
