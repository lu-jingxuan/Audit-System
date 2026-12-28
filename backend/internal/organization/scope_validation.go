package organization

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type scopePeriod struct {
	from string
	to   string
}

func (p scopePeriod) intersect(other scopePeriod) (scopePeriod, bool) {
	overlap := scopePeriod{from: max(p.from, other.from), to: min(p.to, other.to)}
	return overlap, overlap.from <= overlap.to
}

func (m ScopeMemberInput) period() scopePeriod {
	return scopePeriod{from: m.EffectiveFrom, to: m.EffectiveTo}
}

type scopeUnits struct {
	year   int
	period scopePeriod
	byID   map[int64]Unit
}

func loadScopeUnits(ctx context.Context, q scopeQuery, projectID, nodeID int64) (scopeUnits, error) {
	var units scopeUnits
	if err := q.QueryRowContext(ctx, `SELECT audit_year FROM audit_projects WHERE id = ?`, projectID).Scan(&units.year); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return units, errors.New("请选择本地审计项目。")
		}
		return units, err
	}

	list, err := listUnits(ctx, q.QueryContext, projectID)
	if err != nil {
		return units, err
	}
	units.byID = make(map[int64]Unit, len(list))
	for _, unit := range list {
		units.byID[unit.ID] = unit
	}
	if _, found := units.byID[nodeID]; !found {
		return units, errors.New("合并节点必须属于当前项目。")
	}
	units.period = scopePeriod{from: fmt.Sprintf("%04d-01-01", units.year), to: fmt.Sprintf("%04d-12-31", units.year)}
	return units, nil
}

func validateScopeMembers(units scopeUnits, nodeID int64, input []ScopeMemberInput) error {
	seen := make(map[int64][]scopePeriod)
	for _, member := range input {
		unit, exists := units.byID[member.UnitID]
		if !exists {
			return errors.New("范围成员必须属于当前项目。")
		}
		if member.InputKind != scopeStandalone && member.InputKind != scopeSubgroup {
			return errors.New("请选择单体或子集团合并结果。")
		}
		if member.UnitID == nodeID && member.InputKind != scopeStandalone {
			return errors.New("本节点只能按单体登记。")
		}
		p := member.period()
		if !validEquityDate(p.from) || !validEquityDate(p.to) || p.from < units.period.from || p.to > units.period.to || p.from > p.to {
			return fmt.Errorf("「%s」的起止日期须在审计年度内，且开始日期不能晚于结束日期。", unit.Name)
		}
		for _, existing := range seen[member.UnitID] {
			if _, overlap := existing.intersect(p); overlap {
				return fmt.Errorf("「%s」在同一合并范围内的期间重叠。", unit.Name)
			}
		}
		seen[member.UnitID] = append(seen[member.UnitID], p)
	}
	return nil
}

func validateScopeCoverage(units scopeUnits, nodeID int64, members []ScopeMember) error {
	input := make([]ScopeMemberInput, 0, len(members))
	for _, member := range members {
		input = append(input, member.ScopeMemberInput)
	}
	if err := validateScopeMembers(units, nodeID, input); err != nil {
		return err
	}
	periods := make(map[int64][]scopePeriod)
	for _, member := range members {
		if member.Basis == "" {
			return fmt.Errorf("请填写「%s」的纳入依据或排除原因。", member.UnitName)
		}
		periods[member.UnitID] = append(periods[member.UnitID], member.period())
	}
	var expected []int64
	for id, unit := range units.byID {
		if id == nodeID || unit.ParentID == nodeID {
			expected = append(expected, id)
		}
	}
	slices.Sort(expected)
	for _, id := range expected {
		if !coversScopePeriod(units.period, periods[id]) {
			return fmt.Errorf("「%s」在审计年度内有未登记纳入或排除的期间。", units.byID[id].Name)
		}
	}
	return nil
}

func coversScopePeriod(target scopePeriod, periods []scopePeriod) bool {
	slices.SortFunc(periods, func(a, b scopePeriod) int { return strings.Compare(a.from, b.from) })
	next := target.from
	for _, p := range periods {
		if p.from > next {
			return false
		}
		if p.to >= target.to {
			return true
		}
		if p.to >= next {
			end, _ := time.Parse(time.DateOnly, p.to)
			next = end.AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
	return false
}

type scopePathEntry struct {
	id    int64
	label string
}

type scopeLeaf struct {
	id     int64
	period scopePeriod
	path   string
}

func expandScope(ctx context.Context, q scopeQuery, projectID, nodeID int64, effective scopePeriod, members []ScopeMember, path []scopePathEntry) ([]scopeLeaf, error) {
	var leaves []scopeLeaf
	for _, member := range members {
		period, intersects := member.period().intersect(effective)
		if !member.Included || !intersects {
			continue
		}
		names := make([]string, 0, len(path)+1)
		for _, step := range path {
			names = append(names, step.label)
		}
		if member.UnitID == nodeID {
			names[len(names)-1] += "本部"
		} else {
			names = append(names, member.UnitName)
		}
		currentPath := strings.Join(names, " → ")
		if member.InputKind == scopeStandalone {
			leaves = append(leaves, scopeLeaf{id: member.UnitID, period: period, path: currentPath})
			continue
		}
		if slices.ContainsFunc(path, func(step scopePathEntry) bool { return step.id == member.UnitID }) {
			return nil, fmt.Errorf("合并节点存在循环：%s。", currentPath)
		}
		if member.LinkedVersion == 0 {
			return nil, fmt.Errorf("「%s」缺少已确认的子集团范围版本。", member.UnitName)
		}
		child, err := listScopeMembers(ctx, q, projectID, member.LinkedVersion)
		if err != nil {
			return nil, err
		}
		inputs, err := expandScope(ctx, q, projectID, member.UnitID, period, child,
			append(path, scopePathEntry{id: member.UnitID, label: member.UnitName}))
		if err != nil {
			return nil, err
		}

		inputPeriods := make([]scopePeriod, 0, len(inputs))
		for _, input := range inputs {
			inputPeriods = append(inputPeriods, input.period)
		}
		if !coversScopePeriod(period, inputPeriods) {
			return nil, fmt.Errorf("子集团「%s」在 %s 至 %s 的纳入期间有未覆盖的单体输入。", member.UnitName, period.from, period.to)
		}
		leaves = append(leaves, inputs...)
	}
	return leaves, nil
}

func validateScopeInputs(members []ScopeMember, leaves []scopeLeaf) error {
	if len(leaves) == 0 {
		return errors.New("请至少纳入一项实际的单体输入。")
	}
	previous := make(map[int64][]scopeLeaf)
	excluded := make(map[int64][]scopePeriod)
	for _, member := range members {
		if !member.Included {
			excluded[member.UnitID] = append(excluded[member.UnitID], member.period())
		}
	}
	for _, leaf := range leaves {
		for _, other := range previous[leaf.id] {
			if overlap, repeated := leaf.period.intersect(other.period); repeated {
				return fmt.Errorf("单体重复计入：%s；%s（%s 至 %s）。", other.path, leaf.path, overlap.from, overlap.to)
			}
		}
		for _, omitted := range excluded[leaf.id] {
			if overlap, contradiction := leaf.period.intersect(omitted); contradiction {
				return fmt.Errorf("已排除的单体仍经「%s」计入（%s 至 %s）。", leaf.path, overlap.from, overlap.to)
			}
		}
		previous[leaf.id] = append(previous[leaf.id], leaf)
	}
	return nil
}
