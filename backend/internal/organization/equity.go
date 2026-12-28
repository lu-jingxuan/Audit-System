package organization

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"regexp"
	"strings"
	"time"
)

type EquityInput struct {
	HolderID        int64  `json:"holderId"`
	InvesteeID      int64  `json:"investeeId"`
	DirectHolding   string `json:"directHolding"`
	EffectiveFrom   string `json:"effectiveFrom"`
	EffectiveTo     string `json:"effectiveTo"`
	ControlDecision string `json:"controlDecision"`
	ControlBasis    string `json:"controlBasis"`
}

type EquityRelationship struct {
	ID           int64  `json:"id"`
	HolderName   string `json:"holderName"`
	InvesteeName string `json:"investeeName"`
	EquityInput
}

type EquityCycle struct {
	EffectiveOn string   `json:"effectiveOn"`
	Path        []string `json:"path"`
}

type EquityRegister struct {
	Relationships []EquityRelationship `json:"relationships"`
	Cycles        []EquityCycle        `json:"cycles"`
}

const equitySchema = `
	CREATE TABLE IF NOT EXISTS audit_equity_relationships (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		holder_id INTEGER NOT NULL,
		investee_id INTEGER NOT NULL,
		direct_holding TEXT NOT NULL,
		effective_from TEXT NOT NULL,
		effective_to TEXT,
		control_decision TEXT NOT NULL CHECK (control_decision IN ('待判断', '控制', '不控制')),
		control_basis TEXT NOT NULL,
		CHECK (holder_id <> investee_id),
		CHECK (effective_to IS NULL OR effective_from <= effective_to),
		UNIQUE (project_id, holder_id, investee_id, effective_from),
		FOREIGN KEY (project_id, holder_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT,
		FOREIGN KEY (project_id, investee_id) REFERENCES audit_organization_units(project_id, id) ON DELETE RESTRICT
	)`

func (s *Store) ListEquity(ctx context.Context, projectID int64, year int) (EquityRegister, error) {
	if projectID <= 0 {
		return EquityRegister{}, errors.New("请选择本地审计项目。")
	}
	var start, end string
	if year != 0 {
		if year < 1000 || year > 9999 {
			return EquityRegister{}, errors.New("审计年度无效。")
		}
		start, end = fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.holder_id, e.investee_id, holder.name, investee.name, e.direct_holding,
			e.effective_from, COALESCE(e.effective_to, ''), e.control_decision, e.control_basis
		FROM audit_equity_relationships e
		JOIN audit_organization_units holder ON holder.project_id = e.project_id AND holder.id = e.holder_id
		JOIN audit_organization_units investee ON investee.project_id = e.project_id AND investee.id = e.investee_id
		WHERE e.project_id = ? AND (? = '' OR e.effective_from <= ?)
			AND (? = '' OR e.effective_to IS NULL OR e.effective_to >= ?)
		ORDER BY e.effective_from DESC, e.id DESC`, projectID, end, end, start, start)
	if err != nil {
		return EquityRegister{}, fmt.Errorf("list equity relationships: %w", err)
	}
	defer rows.Close()

	relationships := make([]EquityRelationship, 0)
	for rows.Next() {
		var relation EquityRelationship
		if err := rows.Scan(&relation.ID, &relation.HolderID, &relation.InvesteeID,
			&relation.HolderName, &relation.InvesteeName, &relation.DirectHolding,
			&relation.EffectiveFrom, &relation.EffectiveTo, &relation.ControlDecision,
			&relation.ControlBasis); err != nil {
			return EquityRegister{}, err
		}
		relationships = append(relationships, relation)
	}
	if err := rows.Err(); err != nil {
		return EquityRegister{}, err
	}
	return EquityRegister{Relationships: relationships, Cycles: findEquityCycles(relationships, start)}, nil
}

func (s *Store) SaveEquity(ctx context.Context, projectID, id int64, input EquityInput) (int64, error) {
	if projectID <= 0 || id < 0 {
		return 0, errors.New("请选择本地审计项目。")
	}
	if err := validateEquityInput(&input); err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var endpoints int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM audit_organization_units WHERE project_id = ? AND id IN (?, ?)`,
		projectID, input.HolderID, input.InvesteeID).Scan(&endpoints); err != nil {
		return 0, err
	}
	if endpoints != 2 {
		return 0, errors.New("持股双方都必须属于当前项目。")
	}

	var overlap bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM audit_equity_relationships
			WHERE project_id = ? AND holder_id = ? AND investee_id = ? AND id <> ?
			AND (? = '' OR effective_from <= ?)
			AND (effective_to IS NULL OR effective_to >= ?)
		)`, projectID, input.HolderID, input.InvesteeID, id,
		input.EffectiveTo, input.EffectiveTo, input.EffectiveFrom).Scan(&overlap); err != nil {
		return 0, err
	}
	if overlap {
		return 0, errors.New("同一持股双方已有有效期重叠的关系。")
	}

	end := sql.NullString{String: input.EffectiveTo, Valid: input.EffectiveTo != ""}
	if id == 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO audit_equity_relationships
				(project_id, holder_id, investee_id, direct_holding, effective_from, effective_to, control_decision, control_basis)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			projectID, input.HolderID, input.InvesteeID, input.DirectHolding,
			input.EffectiveFrom, end, input.ControlDecision, input.ControlBasis).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, `
			UPDATE audit_equity_relationships
			SET holder_id = ?, investee_id = ?, direct_holding = ?, effective_from = ?, effective_to = ?,
				control_decision = ?, control_basis = ?
			WHERE project_id = ? AND id = ? RETURNING id`,
			input.HolderID, input.InvesteeID, input.DirectHolding, input.EffectiveFrom, end,
			input.ControlDecision, input.ControlBasis, projectID, id).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("该股权关系已不存在，请重新加载。")
	}
	if err != nil {
		return 0, fmt.Errorf("save equity relationship: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

var decimalHolding = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func validateEquityInput(input *EquityInput) error {
	switch {
	case input.HolderID <= 0 || input.InvesteeID <= 0:
		return errors.New("请选择持股方和被投资单位。")
	case input.HolderID == input.InvesteeID:
		return errors.New("持股方和被投资单位必须不同。")
	}
	input.DirectHolding = strings.TrimSpace(input.DirectHolding)

	if !decimalHolding.MatchString(input.DirectHolding) {
		return errors.New("直接持股比例必须为 0 至 100 之间的百分数。")
	}
	whole, fraction, _ := strings.Cut(input.DirectHolding, ".")
	whole = strings.TrimLeft(whole, "0")
	fraction = strings.TrimRight(fraction, "0")
	if len(whole) > 3 || (len(whole) == 3 && (whole != "100" || fraction != "")) {
		return errors.New("直接持股比例必须为 0 至 100 之间的百分数。")
	}
	if whole == "" {
		whole = "0"
	}
	input.DirectHolding = whole
	if fraction != "" {
		input.DirectHolding += "." + fraction
	}

	if !validEquityDate(input.EffectiveFrom) {
		return errors.New("请输入有效的生效日期。")
	}
	if input.EffectiveTo != "" && (!validEquityDate(input.EffectiveTo) || input.EffectiveTo < input.EffectiveFrom) {
		return errors.New("终止日期必须是有效日期，且不能早于生效日期。")
	}

	input.ControlBasis = strings.TrimSpace(input.ControlBasis)
	switch input.ControlDecision {
	case "待判断":
		return nil
	case "控制", "不控制":
		if input.ControlBasis == "" {
			return errors.New("已作出控制判断时，请填写控制依据。")
		}
		return nil
	default:
		return errors.New("请选择控制判断。")
	}
}

func validEquityDate(date string) bool {
	parsed, err := time.Parse(time.DateOnly, date)
	return err == nil && parsed.Year() >= 1000 && parsed.Format(time.DateOnly) == date
}
