package organization_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestEquityRegisterPeriodsAndConcurrentCyclePaths(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "equity.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "甲集团项目", 2025)
	if err != nil {
		t.Fatal(err)
	}
	other, err := catalog.Create(ctx, "另一集团项目", 2025)
	if err != nil {
		t.Fatal(err)
	}
	store, err := organization.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	unit := func(projectID int64, name string) int64 {
		t.Helper()
		v, err := store.Save(ctx, projectID, 0, organization.UnitInput{Code: name, Name: name, Kind: "单体公司"})
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	a, b, c, d := unit(project.ID, "甲"), unit(project.ID, "乙"), unit(project.ID, "丙"), unit(project.ID, "丁")
	foreign := unit(other.ID, "外部项目单位")

	relation := func(holder, investee int64, share, from, to string) organization.EquityInput {
		return organization.EquityInput{HolderID: holder, InvesteeID: investee, DirectHolding: share,
			EffectiveFrom: from, EffectiveTo: to, ControlDecision: "待判断"}
	}
	save := func(id int64, input organization.EquityInput) int64 {
		t.Helper()
		result, err := store.SaveEquity(ctx, project.ID, id, input)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	reject := func(input organization.EquityInput, message string) {
		t.Helper()
		if _, err := store.SaveEquity(ctx, project.ID, 0, input); err == nil || !strings.Contains(err.Error(), message) {
			t.Fatalf("expected error containing %q, got %v", message, err)
		}
	}

	save(0, relation(a, b, "0055.000", "2024-01-01", "2024-12-31"))
	currentAB := relation(a, b, "60.012300", "2025-01-01", "")
	abID := save(0, currentAB)
	currentAB.ControlDecision = "控制"
	reject(currentAB, "控制依据")
	currentAB.ControlBasis = "股东协议和董事会任免权记录"
	if save(abID, currentAB) != abID {
		t.Fatal("editing replaced the existing record")
	}

	save(0, relation(d, b, "15", "2025-04-01", ""))
	save(0, relation(b, c, "100", "2025-01-01", ""))
	save(0, relation(c, a, "10", "2026-04-01", ""))
	// Opposite directions inside the same year do not count as a simultaneous cycle.
	save(0, relation(a, d, "5", "2025-01-01", "2025-02-01"))
	save(0, relation(d, a, "5", "2025-12-01", "2025-12-31"))
	reject(relation(a, b, "61", "2024-12-31", "2025-01-01"), "有效期重叠")
	reject(relation(a, foreign, "1", "2025-01-01", ""), "当前项目")
	reject(relation(a, a, "1", "2025-01-01", ""), "必须不同")
	reject(relation(a, c, "100.0001", "2025-01-01", ""), "直接持股")
	reject(relation(a, c, "10", "2025-02-30", ""), "生效日期")
	reject(relation(a, c, "10", "2025-03-01", "2025-02-28"), "终止日期")

	year25, err := store.ListEquity(ctx, project.ID, 2025)
	if err != nil {
		t.Fatal(err)
	}
	if len(year25.Relationships) != 5 || len(year25.Cycles) != 0 {
		t.Fatalf("unexpected 2025 register: %+v", year25)
	}
	holdersOfB := 0
	for _, row := range year25.Relationships {
		if row.InvesteeID == b {
			holdersOfB++
		}
		if row.ID == abID && (row.DirectHolding != "60.0123" || row.ControlBasis != currentAB.ControlBasis || row.ControlDecision != "控制") {
			t.Fatalf("incorrect normalized holding or decision: %+v", row)
		}
	}
	if holdersOfB != 2 {
		t.Fatalf("expected two independent holders of 乙, got %d", holdersOfB)
	}
	year24, err := store.ListEquity(ctx, project.ID, 2024)
	if err != nil || len(year24.Relationships) != 1 || year24.Relationships[0].DirectHolding != "55" {
		t.Fatalf("unexpected 2024 register: %+v, %v", year24, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	store, err = organization.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	year26, err := store.ListEquity(ctx, project.ID, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(year26.Relationships) != 4 || len(year26.Cycles) != 1 ||
		year26.Cycles[0].EffectiveOn != "2026-04-01" ||
		!slices.Equal(year26.Cycles[0].Path, []string{"甲", "乙", "丙", "甲"}) {
		t.Fatalf("expected only the simultaneous holding cycle after reopening: %+v", year26)
	}
	isolated, err := store.ListEquity(ctx, other.ID, 0)
	if err != nil || len(isolated.Relationships) != 0 {
		t.Fatalf("unexpected cross-project equity records: %+v, %v", isolated, err)
	}
	if err := store.DeleteEquity(ctx, other.ID, abID); err == nil {
		t.Fatal("another project removed an equity relationship")
	}
	if err := store.DeleteUnit(ctx, other.ID, a); err == nil {
		t.Fatal("another project removed a unit")
	}
	if err := store.DeleteUnit(ctx, project.ID, a); err == nil || !strings.Contains(err.Error(), "股权关系") {
		t.Fatalf("referenced unit was not protected: %v", err)
	}
	if err := store.DeleteEquity(ctx, project.ID, abID); err != nil {
		t.Fatal(err)
	}
	after, err := store.ListEquity(ctx, project.ID, 2025)
	if err != nil || len(after.Relationships) != 4 {
		t.Fatalf("unexpected equity register after delete: %+v, %v", after, err)
	}
	if slices.ContainsFunc(after.Relationships, func(item organization.EquityRelationship) bool { return item.ID == abID }) {
		t.Fatal("deleted equity record is still listed")
	}
}
