package dataimport

import (
	"context"
	"database/sql"
	"errors"
)

// DeleteUnusedLedgerMapping preserves mappings referenced by confirmed import batches.
func (s *Store) DeleteUnusedLedgerMapping(ctx context.Context, projectID, mappingID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var inUse bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM audit_voucher_batches v WHERE v.project_id = m.project_id AND v.mapping_id = m.id)
		    OR EXISTS (SELECT 1 FROM audit_balance_batches b WHERE b.project_id = m.project_id AND b.mapping_id = m.id)
		    OR EXISTS (SELECT 1 FROM audit_counterparty_batches c WHERE c.project_id = m.project_id AND c.mapping_id = m.id)
		    OR EXISTS (SELECT 1 FROM audit_settlement_imports x WHERE x.project_id = m.project_id AND x.mapping_id = m.id)
		    OR EXISTS (SELECT 1 FROM audit_opening_carryover_runs o WHERE o.project_id = m.project_id AND o.mapping_id = m.id)
		    OR EXISTS (SELECT 1 FROM audit_aging_runs a WHERE a.project_id = m.project_id AND a.mapping_id = m.id)
		FROM audit_ledger_mappings m WHERE m.project_id = ? AND m.id = ?`, projectID, mappingID).Scan(&inUse)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该账套映射，请刷新后重试。")
	}
	if err != nil {
		return err
	}
	if inUse {
		return errors.New("该映射已有入库凭证、科目余额、往来明细、核销资料、期初衔接记录或账龄报告，无法删除。")
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM audit_ledger_mappings WHERE project_id = ? AND id = ?`, projectID, mappingID); err != nil {
		return err
	}
	return tx.Commit()
}
