package dataimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (s *Store) DeleteVoucherBatch(ctx context.Context, projectID, batchID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var ownedBatch int64
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM audit_voucher_batches WHERE project_id = ? AND id = ?`,
		projectID, batchID).Scan(&ownedBatch)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该凭证批次，请刷新后重试。")
	}
	if err != nil {
		return err
	}

	var runID int64
	err = tx.QueryRowContext(ctx, `
		SELECT r.id
		FROM audit_large_sample_runs r
		WHERE r.project_id = ? AND (
			EXISTS (SELECT 1 FROM audit_large_samples s WHERE s.run_id = r.id AND s.batch_id = ?)
			OR EXISTS (
				SELECT 1 FROM audit_random_sample_runs x, json_each(x.population_json) p
				WHERE x.run_id = r.id AND json_extract(p.value, '$.batchId') = ?
			)
		)
		ORDER BY r.id DESC LIMIT 1`, projectID, ownedBatch, ownedBatch).Scan(&runID)
	if err == nil {
		return fmt.Errorf("该批次已被抽凭清单 #%d 或其随机选样总体引用，无法删除。", runID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM audit_voucher_lines WHERE batch_id = ?`, ownedBatch); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM audit_voucher_batches WHERE project_id = ? AND id = ?`, projectID, ownedBatch); err != nil {
		return err
	}
	return tx.Commit()
}
