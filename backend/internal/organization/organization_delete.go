package organization

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func (s *Store) DeleteUnit(ctx context.Context, projectID, unitID int64) error {
	var deletedID int64
	err := s.db.QueryRowContext(ctx, `
		DELETE FROM audit_organization_units WHERE project_id = ? AND id = ? RETURNING id`,
		projectID, unitID).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该组织，请刷新后重试。")
	}
	var dbError *sqlite.Error
	if errors.As(err, &dbError) && dbError.Code()&0xff == sqlite3.SQLITE_CONSTRAINT {
		return errors.New("该组织仍有下属组织或被股权关系、合并范围、账套映射或导入数据引用，无法删除。")
	}
	return err
}

func (s *Store) DeleteEquity(ctx context.Context, projectID, relationshipID int64) error {
	var deletedID int64
	err := s.db.QueryRowContext(ctx, `
		DELETE FROM audit_equity_relationships WHERE project_id = ? AND id = ? RETURNING id`,
		projectID, relationshipID).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前项目中找不到该股权关系，请刷新后重试。")
	}
	return err
}

func (s *Store) DeleteScope(ctx context.Context, projectID, nodeID, versionID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var ownedVersion int64
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM audit_scope_versions
		WHERE project_id = ? AND node_id = ? AND id = ?`, projectID, nodeID, versionID).Scan(&ownedVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("当前节点中找不到该范围版本，请刷新后重试。")
	}
	if err != nil {
		return err
	}
	var parentName string
	var parentVersion int
	err = tx.QueryRowContext(ctx, `
        SELECT u.name, v.version_number
        FROM audit_scope_members m
        JOIN audit_scope_versions v ON v.project_id = m.project_id AND v.id = m.version_id
        JOIN audit_organization_units u ON u.project_id = v.project_id AND u.id = v.node_id
        WHERE m.project_id = ? AND m.linked_version_id = ?
        ORDER BY v.id DESC LIMIT 1`, projectID, ownedVersion).Scan(&parentName, &parentVersion)
	if err == nil {
		return fmt.Errorf("该范围仍被「%s」的 V%d 范围引用，请先处理上级范围。", parentName, parentVersion)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM audit_scope_members WHERE project_id = ? AND version_id = ?`, projectID, versionID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM audit_scope_versions WHERE project_id = ? AND node_id = ? AND id = ?`, projectID, nodeID, versionID); err != nil {
		return err
	}
	return tx.Commit()
}
