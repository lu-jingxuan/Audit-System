package organization

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const scopeSchema = `
	CREATE TABLE IF NOT EXISTS audit_scope_versions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		node_id INTEGER NOT NULL,
		audit_year INTEGER NOT NULL,
		version_number INTEGER NOT NULL,
		confirmed_by TEXT NOT NULL DEFAULT '',
		confirmed_at TEXT NOT NULL DEFAULT '',
		UNIQUE (project_id, node_id, audit_year, version_number),
		UNIQUE (project_id, id),
		FOREIGN KEY (project_id, node_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE TABLE IF NOT EXISTS audit_scope_members (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		version_id INTEGER NOT NULL,
		unit_id INTEGER NOT NULL,
		unit_name TEXT NOT NULL,
		input_kind TEXT NOT NULL CHECK (input_kind IN ('standalone', 'subgroup')),
		included INTEGER NOT NULL CHECK (included IN (0, 1)),
		effective_from TEXT NOT NULL,
		effective_to TEXT NOT NULL,
		basis TEXT NOT NULL,
		linked_version_id INTEGER,
		FOREIGN KEY (project_id, version_id) REFERENCES audit_scope_versions(project_id, id) ON DELETE RESTRICT,
		FOREIGN KEY (project_id, linked_version_id) REFERENCES audit_scope_versions(project_id, id) ON DELETE RESTRICT,
		FOREIGN KEY (project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS audit_scope_members_version ON audit_scope_members(project_id, version_id, id);
`

const (
	scopeStandalone = "standalone"
	scopeSubgroup   = "subgroup"
)

type ScopeMemberInput struct {
	UnitID        int64  `json:"unitId"`
	InputKind     string `json:"inputKind"`
	Included      bool   `json:"included"`
	EffectiveFrom string `json:"effectiveFrom"`
	EffectiveTo   string `json:"effectiveTo"`
	Basis         string `json:"basis"`
}

type ScopeMember struct {
	ID               int64  `json:"id"`
	UnitName         string `json:"unitName"`
	LinkedVersion    int64  `json:"linkedVersionId"`
	LinkedVersionNum int    `json:"linkedVersionNumber"`
	ScopeMemberInput
}

type ScopeVersion struct {
	ID          int64         `json:"id"`
	Number      int           `json:"number"`
	AuditYear   int           `json:"auditYear"`
	ConfirmedBy string        `json:"confirmedBy"`
	ConfirmedAt string        `json:"confirmedAt"`
	Members     []ScopeMember `json:"members"`
}

type scopeQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) ListScopes(ctx context.Context, projectID, nodeID int64) ([]ScopeVersion, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	unitScope, err := loadScopeUnits(ctx, tx, projectID, nodeID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, version_number, confirmed_by, confirmed_at FROM audit_scope_versions
		WHERE project_id = ? AND node_id = ? AND audit_year = ? ORDER BY version_number DESC`,
		projectID, nodeID, unitScope.year)
	if err != nil {
		return nil, err
	}

	versions := make([]ScopeVersion, 0)
	for rows.Next() {
		version := ScopeVersion{AuditYear: unitScope.year}
		if err := rows.Scan(&version.ID, &version.Number, &version.ConfirmedBy, &version.ConfirmedAt); err != nil {
			rows.Close()
			return nil, err
		}
		versions = append(versions, version)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range versions {
		versions[i].Members, err = listScopeMembers(ctx, tx, projectID, versions[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return versions, tx.Commit()
}

func (s *Store) SaveScope(ctx context.Context, projectID, nodeID, baseVersion int64, input []ScopeMemberInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	units, err := loadScopeUnits(ctx, tx, projectID, nodeID)
	if err != nil {
		return 0, err
	}
	latest, number, err := latestScope(ctx, tx, projectID, nodeID, units.year)
	if err != nil {
		return 0, err
	}
	if latest != baseVersion {
		return 0, errors.New("合并范围版本已变化，请重新加载。")
	}
	for i := range input {
		input[i].Basis = strings.TrimSpace(input[i].Basis)
	}
	if err := validateScopeMembers(units, nodeID, input); err != nil {
		return 0, err
	}

	var id int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO audit_scope_versions (project_id, node_id, audit_year, version_number)
		VALUES (?, ?, ?, ?) RETURNING id`, projectID, nodeID, units.year, number+1).Scan(&id); err != nil {
		return 0, err
	}
	for _, member := range input {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO audit_scope_members (
				project_id, version_id, unit_id, unit_name, input_kind, included, effective_from, effective_to, basis
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			projectID, id, member.UnitID, units.byID[member.UnitID].Name, member.InputKind, member.Included,
			member.EffectiveFrom, member.EffectiveTo, member.Basis); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func (s *Store) ConfirmScope(ctx context.Context, projectID, nodeID, versionID int64, reviewer string) error {
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return errors.New("请输入确认人。")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	units, err := loadScopeUnits(ctx, tx, projectID, nodeID)
	if err != nil {
		return err
	}
	latest, _, err := latestScope(ctx, tx, projectID, nodeID, units.year)
	if err != nil {
		return err
	}
	if versionID <= 0 || latest != versionID {
		return errors.New("只能确认最新的合并范围草稿。")
	}

	var confirmedBy string
	if err := tx.QueryRowContext(ctx, `SELECT confirmed_by FROM audit_scope_versions WHERE id = ?`, versionID).Scan(&confirmedBy); err != nil {
		return err
	}
	if confirmedBy != "" {
		return errors.New("该版本已确认。")
	}
	members, err := listScopeMembers(ctx, tx, projectID, versionID)
	if err != nil {
		return err
	}
	if err := validateScopeCoverage(units, nodeID, members); err != nil {
		return err
	}

	for i := range members {
		member := &members[i]
		if !member.Included || member.InputKind != scopeSubgroup {
			continue
		}
		if err := tx.QueryRowContext(ctx, `
			SELECT id FROM audit_scope_versions WHERE project_id = ? AND audit_year = ? AND node_id = ?
				AND confirmed_by <> '' ORDER BY version_number DESC LIMIT 1`, projectID, units.year, member.UnitID).Scan(&member.LinkedVersion); errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("子集团「%s」还没有已确认的合并范围。", member.UnitName)
		} else if err != nil {
			return err
		}
	}

	leaves, err := expandScope(ctx, tx, projectID, nodeID, units.period, members,
		[]scopePathEntry{{id: nodeID, label: units.byID[nodeID].Name}})
	if err != nil {
		return err
	}
	if err := validateScopeInputs(members, leaves); err != nil {
		return err
	}

	for _, member := range members {
		if member.LinkedVersion != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE audit_scope_members SET linked_version_id = ? WHERE id = ? AND version_id = ?`,
				member.LinkedVersion, member.ID, versionID); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audit_scope_versions SET confirmed_by = ?, confirmed_at = ? WHERE id = ?`,
		reviewer, time.Now().UTC().Format(time.RFC3339Nano), versionID); err != nil {
		return err
	}
	return tx.Commit()
}

func latestScope(ctx context.Context, q scopeQuery, projectID, nodeID int64, year int) (id int64, number int, err error) {
	err = q.QueryRowContext(ctx, `SELECT id, version_number FROM audit_scope_versions
		WHERE project_id = ? AND node_id = ? AND audit_year = ? ORDER BY version_number DESC LIMIT 1`,
		projectID, nodeID, year).Scan(&id, &number)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func listScopeMembers(ctx context.Context, q scopeQuery, projectID, versionID int64) ([]ScopeMember, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT m.id, m.unit_id, m.unit_name, m.input_kind, m.included,
			m.effective_from, m.effective_to, m.basis, COALESCE(m.linked_version_id, 0), COALESCE(v.version_number, 0)
		FROM audit_scope_members m
		LEFT JOIN audit_scope_versions v ON v.project_id = m.project_id AND v.id = m.linked_version_id
		WHERE m.project_id = ? AND m.version_id = ? ORDER BY m.id`, projectID, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := make([]ScopeMember, 0)
	for rows.Next() {
		var member ScopeMember
		if err := rows.Scan(&member.ID, &member.UnitID, &member.UnitName, &member.InputKind, &member.Included,
			&member.EffectiveFrom, &member.EffectiveTo, &member.Basis, &member.LinkedVersion, &member.LinkedVersionNum); err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, rows.Err()
}
