package projects

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Project struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	AuditYear int    `json:"auditYear"`
}

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	const schema = `
		CREATE TABLE IF NOT EXISTS audit_projects (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL COLLATE NOCASE CHECK (length(trim(name)) > 0),
			audit_year INTEGER NOT NULL CHECK (audit_year BETWEEN 1000 AND 9999),
			UNIQUE (name, audit_year)
		)`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("prepare project catalog: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) List(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, audit_year FROM audit_projects ORDER BY id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list audit projects: %w", err)
	}
	defer rows.Close()

	list := make([]Project, 0)
	for rows.Next() {
		var project Project
		if err := rows.Scan(&project.ID, &project.Name, &project.AuditYear); err != nil {
			return nil, fmt.Errorf("read audit project: %w", err)
		}
		list = append(list, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read audit projects: %w", err)
	}
	return list, nil
}

func (s *Store) Create(ctx context.Context, name string, year int) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, errors.New("请输入项目名称。")
	}
	if year < 1000 || year > 9999 {
		return Project{}, errors.New("请输入四位数的审计年度。")
	}

	var project Project
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO audit_projects (name, audit_year)
		VALUES (?, ?)
		ON CONFLICT (name, audit_year) DO NOTHING
		RETURNING id, name, audit_year`, name, year).Scan(&project.ID, &project.Name, &project.AuditYear)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, errors.New("该审计年度已存在同名项目。")
	}
	if err != nil {
		return Project{}, fmt.Errorf("create audit project: %w", err)
	}
	return project, nil
}

// Delete removes only the project that was shown in the confirmation.
func (s *Store) Delete(ctx context.Context, id int64, name string, auditYear int) error {
	if id <= 0 {
		return errors.New("示例项目不能删除。")
	}

	result, err := s.db.ExecContext(ctx, `
		DELETE FROM audit_projects WHERE id = ? AND name = ? AND audit_year = ?`,
		id, name, auditYear)
	if err != nil {
		return fmt.Errorf("delete audit project: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("confirm audit project deletion: %w", err)
	}
	if affected == 0 {
		return errors.New("项目已不存在或发生变化，请重新加载列表。")
	}
	return nil
}
