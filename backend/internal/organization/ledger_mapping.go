package organization

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const ledgerMappingSchema = `
	CREATE TABLE IF NOT EXISTS audit_ledger_mappings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		unit_id INTEGER NOT NULL,
		ledger_code TEXT NOT NULL,
		accounting_basis TEXT NOT NULL,
		book_layer TEXT NOT NULL CHECK (book_layer IN ('单体账', '客户合并账', '客户抵销账')),
		source_kind TEXT NOT NULL CHECK (source_kind IN ('只读直连', '备份恢复', '标准导出')),
		source_ref TEXT NOT NULL,
		source_ledger TEXT NOT NULL,
		source_org TEXT NOT NULL,
		effective_from TEXT NOT NULL,
		effective_to TEXT NOT NULL,
		source_role TEXT NOT NULL CHECK (source_role IN ('主来源', '备选来源')),
		CHECK (effective_from <= effective_to),
		FOREIGN KEY (project_id, unit_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	);
	CREATE INDEX IF NOT EXISTS audit_ledger_mappings_project ON audit_ledger_mappings(project_id, unit_id, id);
`

type LedgerMappingInput struct {
	UnitID          int64  `json:"unitId"`
	LedgerCode      string `json:"ledgerCode"`
	AccountingBasis string `json:"accountingBasis"`
	BookLayer       string `json:"bookLayer"`
	SourceKind      string `json:"sourceKind"`
	SourceRef       string `json:"sourceRef"`
	SourceLedger    string `json:"sourceLedger"`
	SourceOrg       string `json:"sourceOrg"`
	EffectiveFrom   string `json:"effectiveFrom"`
	EffectiveTo     string `json:"effectiveTo"`
	SourceRole      string `json:"sourceRole"`
}

type LedgerMapping struct {
	ID             int64  `json:"id"`
	UnitName       string `json:"unitName"`
	PrimaryCovered bool   `json:"primaryCovered"`
	LedgerMappingInput
}

func (m LedgerMappingInput) period() scopePeriod {
	return scopePeriod{from: m.EffectiveFrom, to: m.EffectiveTo}
}

type logicalLedger struct {
	unitID int64
	code   string
	basis  string
	layer  string
}

func (m LedgerMappingInput) logicalKey() logicalLedger {
	return logicalLedger{m.UnitID, strings.ToLower(m.LedgerCode), strings.ToLower(m.AccountingBasis), m.BookLayer}
}

func (s *Store) ListLedgerMappings(ctx context.Context, projectID int64) ([]LedgerMapping, error) {
	list, err := listLedgerMappings(ctx, s.db.QueryContext, projectID)
	if err != nil {
		return nil, err
	}
	primaries := make(map[logicalLedger][]scopePeriod)
	for _, row := range list {
		if row.SourceRole == "主来源" {
			key := row.logicalKey()
			primaries[key] = append(primaries[key], row.period())
		}
	}
	for i := range list {
		row := &list[i]
		row.PrimaryCovered = row.SourceRole == "主来源" || coversLedgerPeriod(row.period(), primaries[row.logicalKey()])
	}
	return list, nil
}

func listLedgerMappings(ctx context.Context, query func(context.Context, string, ...any) (*sql.Rows, error), projectID int64) ([]LedgerMapping, error) {
	rows, err := query(ctx, `
		SELECT m.id, m.unit_id, u.name, m.ledger_code, m.accounting_basis, m.book_layer, m.source_kind,
			m.source_ref, m.source_ledger, m.source_org, m.effective_from, m.effective_to, m.source_role
		FROM audit_ledger_mappings m
		JOIN audit_organization_units u ON u.project_id = m.project_id AND u.id = m.unit_id
		WHERE m.project_id = ? ORDER BY u.name, m.ledger_code, m.effective_from, m.id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list ledger mappings: %w", err)
	}
	defer rows.Close()

	list := make([]LedgerMapping, 0)
	for rows.Next() {
		var row LedgerMapping
		if err := rows.Scan(&row.ID, &row.UnitID, &row.UnitName, &row.LedgerCode, &row.AccountingBasis, &row.BookLayer,
			&row.SourceKind, &row.SourceRef, &row.SourceLedger, &row.SourceOrg,
			&row.EffectiveFrom, &row.EffectiveTo, &row.SourceRole); err != nil {
			return nil, err
		}
		list = append(list, row)
	}
	return list, rows.Err()
}

func (s *Store) SaveLedgerMapping(ctx context.Context, projectID, id int64, input LedgerMappingInput) (int64, error) {
	if projectID <= 0 || id < 0 {
		return 0, errors.New("请选择本地审计项目。")
	}
	if err := validateLedgerMapping(&input); err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var year int
	if err := tx.QueryRowContext(ctx, `
		SELECT p.audit_year FROM audit_projects p JOIN audit_organization_units u ON u.project_id = p.id
		WHERE p.id = ? AND u.id = ?`, projectID, input.UnitID).Scan(&year); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errors.New("映射单位必须属于当前项目。")
		}
		return 0, err
	}
	if input.EffectiveFrom < fmt.Sprintf("%04d-01-01", year) || input.EffectiveTo > fmt.Sprintf("%04d-12-31", year) {
		return 0, errors.New("映射期间必须在项目审计年度内。")
	}

	list, err := listLedgerMappings(ctx, tx.QueryContext, projectID)
	if err != nil {
		return 0, err
	}
	if err := checkLedgerConflicts(id, input, list); err != nil {
		return 0, err
	}

	fields := []any{input.UnitID, input.LedgerCode, input.AccountingBasis, input.BookLayer,
		input.SourceKind, input.SourceRef, input.SourceLedger, input.SourceOrg,
		input.EffectiveFrom, input.EffectiveTo, input.SourceRole}
	if id == 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO audit_ledger_mappings (
				unit_id, ledger_code, accounting_basis, book_layer, source_kind, source_ref,
				source_ledger, source_org, effective_from, effective_to, source_role, project_id
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, append(fields, projectID)...).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, `
			UPDATE audit_ledger_mappings SET unit_id = ?, ledger_code = ?, accounting_basis = ?, book_layer = ?,
				source_kind = ?, source_ref = ?, source_ledger = ?, source_org = ?, effective_from = ?, effective_to = ?, source_role = ?
			WHERE project_id = ? AND id = ? RETURNING id`, append(fields, projectID, id)...).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("该账套映射已不存在，请重新加载。")
	}
	if err != nil {
		return 0, fmt.Errorf("save ledger mapping: %w", err)
	}
	return id, tx.Commit()
}

func validateLedgerMapping(input *LedgerMappingInput) error {
	input.LedgerCode = strings.TrimSpace(input.LedgerCode)
	input.AccountingBasis = strings.TrimSpace(input.AccountingBasis)
	input.SourceRef = strings.TrimSpace(input.SourceRef)
	input.SourceLedger = strings.TrimSpace(input.SourceLedger)
	input.SourceOrg = strings.TrimSpace(input.SourceOrg)
	switch {
	case input.UnitID <= 0:
		return errors.New("请选择映射单位。")
	case input.LedgerCode == "" || input.AccountingBasis == "":
		return errors.New("请输入账簿编号和会计基础。")
	case input.BookLayer != "单体账" && input.BookLayer != "客户合并账" && input.BookLayer != "客户抵销账":
		return errors.New("请选择账套层级。")
	case input.SourceKind != "只读直连" && input.SourceKind != "备份恢复" && input.SourceKind != "标准导出":
		return errors.New("请选择账套来源方式。")
	case input.SourceRef == "" || input.SourceLedger == "":
		return errors.New("请输入来源标识和源账套编号。")
	case input.SourceRole != "主来源" && input.SourceRole != "备选来源":
		return errors.New("请选择主来源或备选来源。")
	case !validEquityDate(input.EffectiveFrom) || !validEquityDate(input.EffectiveTo) || input.EffectiveFrom > input.EffectiveTo:
		return errors.New("请输入有效的映射起止期间。")
	}
	return nil
}

func checkLedgerConflicts(id int64, input LedgerMappingInput, list []LedgerMapping) error {
	for _, existing := range list {
		if existing.ID == id {
			continue
		}
		overlap, exists := input.period().intersect(existing.period())
		if !exists {
			continue
		}
		if input.SourceRole == "主来源" && existing.SourceRole == "主来源" && input.logicalKey() == existing.logicalKey() {
			return fmt.Errorf("主来源冲突：%s的「%s」在 %s 至 %s 已有主来源「%s」。请调整期间或将其中一条设为备选来源。",
				existing.UnitName, existing.LedgerCode, overlap.from, overlap.to, existing.SourceRef)
		}
		if input.SourceKind != existing.SourceKind || !strings.EqualFold(input.SourceRef, existing.SourceRef) ||
			!strings.EqualFold(input.SourceLedger, existing.SourceLedger) {
			continue
		}
		if input.SourceOrg == "" || existing.SourceOrg == "" {
			if input.UnitID != existing.UnitID {
				return fmt.Errorf("一账套多组织：源账套「%s」已映射到「%s」。跨单位复用前，须为各条映射填写不同的源核算组织编号。",
					existing.SourceLedger, existing.UnitName)
			}
		} else if !strings.EqualFold(input.SourceOrg, existing.SourceOrg) {
			continue
		}
		return fmt.Errorf("来源重复：源账套「%s」的同一核算组织已用于「%s」的账簿「%s」，重叠期间为 %s 至 %s。",
			existing.SourceLedger, existing.UnitName, existing.LedgerCode, overlap.from, overlap.to)
	}
	return nil
}

func coversLedgerPeriod(target scopePeriod, candidates []scopePeriod) bool {
	clipped := make([]scopePeriod, 0, len(candidates))
	for _, candidate := range candidates {
		if overlap, ok := target.intersect(candidate); ok {
			clipped = append(clipped, overlap)
		}
	}
	return coversScopePeriod(target, clipped)
}
