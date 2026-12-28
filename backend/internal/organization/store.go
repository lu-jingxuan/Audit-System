package organization

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type UnitInput struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Region   string `json:"region"`
	ParentID int64  `json:"parentId"`
}

type Unit struct {
	ID int64 `json:"id"`
	UnitInput
}

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	const schema = `
		CREATE TABLE IF NOT EXISTS audit_organization_units (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL REFERENCES audit_projects(id) ON DELETE RESTRICT,
			code TEXT NOT NULL COLLATE NOCASE,
			name TEXT NOT NULL,
			kind TEXT NOT NULL CHECK (kind IN ('集团主体', '子集团', '单体公司')),
			region TEXT NOT NULL,
			parent_id INTEGER,
			UNIQUE (project_id, id),
			UNIQUE (project_id, code),
			FOREIGN KEY (project_id, parent_id)
				REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
		)`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("prepare organization catalog: %w", err)
	}
	if _, err := db.ExecContext(ctx, equitySchema); err != nil {
		return nil, fmt.Errorf("prepare equity register: %w", err)
	}
	if _, err := db.ExecContext(ctx, scopeSchema); err != nil {
		return nil, fmt.Errorf("prepare consolidation scope register: %w", err)
	}
	if _, err := db.ExecContext(ctx, ledgerMappingSchema); err != nil {
		return nil, fmt.Errorf("prepare ledger mappings: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) List(ctx context.Context, projectID int64) ([]Unit, error) {
	return listUnits(ctx, s.db.QueryContext, projectID)
}

func listUnits(ctx context.Context, query func(context.Context, string, ...any) (*sql.Rows, error), projectID int64) ([]Unit, error) {
	rows, err := query(ctx, `
		SELECT id, code, name, kind, region, COALESCE(parent_id, 0)
		FROM audit_organization_units WHERE project_id = ? ORDER BY id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list organization units: %w", err)
	}
	defer rows.Close()
	units := make([]Unit, 0)
	for rows.Next() {
		var unit Unit
		if err := rows.Scan(&unit.ID, &unit.Code, &unit.Name, &unit.Kind, &unit.Region, &unit.ParentID); err != nil {
			return nil, err
		}
		units = append(units, unit)
	}
	return units, rows.Err()
}

func (s *Store) HasUnits(ctx context.Context, projectID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM audit_organization_units WHERE project_id = ?
	)`, projectID).Scan(&exists)
	return exists, err
}

func (s *Store) Save(ctx context.Context, projectID int64, id int64, input UnitInput) (Unit, error) {
	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)
	input.Region = strings.TrimSpace(input.Region)
	switch {
	case projectID <= 0:
		return Unit{}, errors.New("请选择本地审计项目。")
	case id < 0 || input.ParentID < 0:
		return Unit{}, errors.New("组织编号无效。")
	case input.Code == "" || input.Name == "":
		return Unit{}, errors.New("请输入组织编号和名称。")
	case input.Kind != "集团主体" && input.Kind != "子集团" && input.Kind != "单体公司":
		return Unit{}, errors.New("请选择组织类型。")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Unit{}, err
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM audit_projects WHERE id = ?)`, projectID).Scan(&exists); err != nil {
		return Unit{}, err
	}
	if !exists {
		return Unit{}, errors.New("该项目已不存在。")
	}

	units, err := listUnits(ctx, tx.QueryContext, projectID)
	if err != nil {
		return Unit{}, err
	}
	byID := make(map[int64]Unit, len(units))
	for _, unit := range units {
		byID[unit.ID] = unit
		if unit.ID != id && strings.EqualFold(unit.Code, input.Code) {
			return Unit{}, errors.New("该项目已使用此组织编号。")
		}
	}
	if _, ok := byID[id]; id != 0 && !ok {
		return Unit{}, errors.New("该组织已不存在，请重新加载。")
	}
	if err := checkParent(byID, id, input); err != nil {
		return Unit{}, err
	}

	var parent sql.NullInt64
	if input.ParentID != 0 {
		parent = sql.NullInt64{Int64: input.ParentID, Valid: true}
	}
	if id == 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO audit_organization_units (project_id, code, name, kind, region, parent_id)
			VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
			projectID, input.Code, input.Name, input.Kind, input.Region, parent).Scan(&id)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE audit_organization_units SET code = ?, name = ?, kind = ?, region = ?, parent_id = ?
			WHERE project_id = ? AND id = ?`, input.Code, input.Name, input.Kind, input.Region, parent, projectID, id)
	}
	if err != nil {
		return Unit{}, fmt.Errorf("save organization unit: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Unit{}, err
	}
	return Unit{ID: id, UnitInput: input}, nil
}

func checkParent(byID map[int64]Unit, id int64, input UnitInput) error {
	path := []string{input.Name}
	seen := make(map[int64]bool)
	for parent := input.ParentID; parent != 0; {
		if parent == id {
			return fmt.Errorf("存在循环引用：%s。", strings.Join(append(path, input.Name), " → "))
		}
		unit, ok := byID[parent]
		if !ok {
			return errors.New("上级组织必须属于当前项目。")
		}
		path = append(path, unit.Name)
		if seen[parent] {
			return fmt.Errorf("现有上级链包含循环：%s。", strings.Join(path, " → "))
		}
		seen[parent] = true
		parent = unit.ParentID
	}
	return nil
}
