package organization_test

import (
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestConsolidationScopeFourLevelsFreezeAndPreventDoubleCount(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "scopes.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "甲集团", 2026)
	if err != nil {
		t.Fatal(err)
	}
	other, err := catalog.Create(ctx, "其他项目", 2026)
	if err != nil {
		t.Fatal(err)
	}

	store, err := organization.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	unit := func(projectID int64, name string, parent int64) int64 {
		t.Helper()
		result, err := store.Save(ctx, projectID, 0, organization.UnitInput{Code: name, Name: name, Kind: "单体公司", ParentID: parent})
		if err != nil {
			t.Fatal(err)
		}
		return result.ID
	}
	a := unit(project.ID, "甲", 0)
	b, c := unit(project.ID, "乙", a), unit(project.ID, "丙", a)
	d := unit(project.ID, "丁", b)
	e := unit(project.ID, "戊", d)
	foreign := unit(other.ID, "外部项目单位", 0)

	member := func(id int64, kind string) organization.ScopeMemberInput {
		return organization.ScopeMemberInput{UnitID: id, InputKind: kind, Included: true,
			EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31", Basis: "项目组核对本期范围"}
	}
	save := func(node, base int64, input ...organization.ScopeMemberInput) int64 {
		t.Helper()
		version, err := store.SaveScope(ctx, project.ID, node, base, input)
		if err != nil {
			t.Fatal(err)
		}
		return version
	}
	confirm := func(node, version int64) {
		t.Helper()
		if err := store.ConfirmScope(ctx, project.ID, node, version, "复核人张"); err != nil {
			t.Fatal(err)
		}
	}
	checkMessage := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("wanted %q, got %v", want, err)
		}
	}

	dMissing := save(d, 0, member(d, "standalone"))
	checkMessage(store.ConfirmScope(ctx, project.ID, d, dMissing, "复核人张"), "「戊」")
	dReady := save(d, dMissing, member(d, "standalone"), member(e, "standalone"))
	checkMessage(store.ConfirmScope(ctx, project.ID, d, dReady, ""), "确认人")

	bUnready := save(b, 0, member(b, "standalone"), member(d, "subgroup"))
	checkMessage(store.ConfirmScope(ctx, project.ID, b, bUnready, "复核人张"), "还没有已确认")
	confirm(d, dReady)
	bDuplicate := save(b, bUnready, member(b, "standalone"), member(d, "subgroup"), member(e, "standalone"))
	checkMessage(store.ConfirmScope(ctx, project.ID, b, bDuplicate, "复核人张"), "单体重复计入")
	bReady := save(b, bDuplicate, member(b, "standalone"), member(d, "subgroup"))
	confirm(b, bReady)

	cStart := member(c, "standalone")
	cStart.EffectiveTo = "2026-06-29"
	cEnd := member(c, "standalone")
	cEnd.EffectiveFrom = "2026-07-01"
	cEnd.Included = false
	cEnd.Basis = "已处置"
	aGap := save(a, 0, member(a, "standalone"), member(b, "subgroup"), cStart, cEnd)
	checkMessage(store.ConfirmScope(ctx, project.ID, a, aGap, "复核人张"), "「丙」")
	cStart.EffectiveTo = "2026-06-30"
	aReady := save(a, aGap, member(a, "standalone"), member(b, "subgroup"), cStart, cEnd)
	confirm(a, aReady)
	_, err = store.SaveScope(ctx, project.ID, a, aGap, nil)
	checkMessage(err, "版本已变化")
	_, err = store.SaveScope(ctx, project.ID, a, aReady, []organization.ScopeMemberInput{member(foreign, "standalone")})
	checkMessage(err, "当前项目")
	_, err = store.SaveScope(ctx, project.ID, a, aReady, []organization.ScopeMemberInput{member(c, "standalone"), cEnd})
	checkMessage(err, "期间重叠")

	// Confirming a newer child version never rewrites the parent's approved inputs.
	bNew := save(b, bReady, member(b, "standalone"), member(d, "subgroup"))
	confirm(b, bNew)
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
	versions, err := store.ListScopes(ctx, project.ID, a)
	if err != nil || len(versions) != 2 {
		t.Fatalf("reopen approved scope: %+v, %v", versions, err)
	}
	approved := versions[0]
	if approved.ID != aReady || approved.ConfirmedBy != "复核人张" || approved.ConfirmedAt == "" ||
		len(approved.Members) != 4 || approved.Members[1].LinkedVersion != bReady || approved.Members[1].LinkedVersionNum != 3 {
		t.Fatalf("unexpected frozen scope after reopen: %+v", approved)
	}
	if versions[1].ConfirmedAt != "" {
		t.Fatal("a failed confirmation marked a draft as approved")
	}
	_, err = store.ListScopes(ctx, other.ID, a)
	checkMessage(err, "当前项目")
	checkMessage(store.DeleteScope(ctx, other.ID, a, aGap), "找不到")
	checkMessage(store.DeleteScope(ctx, project.ID, b, aGap), "找不到")
	checkMessage(store.DeleteScope(ctx, project.ID, b, bReady), "「甲」")
	checkMessage(store.DeleteUnit(ctx, project.ID, a), "仍有下属")
	free := unit(project.ID, "未引用节点", 0)
	freeDraft := save(free, 0, member(free, "standalone"))
	checkMessage(store.DeleteUnit(ctx, project.ID, free), "引用")
	if err := store.DeleteScope(ctx, project.ID, free, freeDraft); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteUnit(ctx, project.ID, free); err != nil {
		t.Fatalf("draft removal did not release the node and member references: %v", err)
	}
	if err := store.DeleteScope(ctx, project.ID, a, aGap); err != nil {
		t.Fatal(err)
	}
	versions, err = store.ListScopes(ctx, project.ID, a)
	if err != nil || len(versions) != 1 || versions[0].ID != aReady || versions[0].Members[1].LinkedVersion != bReady {
		t.Fatalf("draft removal changed confirmed inputs: %+v, %v", versions, err)
	}
	if err := store.DeleteScope(ctx, project.ID, a, aReady); err != nil {
		t.Fatalf("unreferenced confirmed scope could not be deleted: %v", err)
	}
	if err := store.DeleteScope(ctx, project.ID, b, bReady); err != nil {
		t.Fatalf("deleting parent range did not release the child range: %v", err)
	}
	versions, err = store.ListScopes(ctx, project.ID, b)
	if err != nil || len(versions) != 3 || versions[0].ID != bNew || len(versions[0].Members) != 2 {
		t.Fatalf("deleting confirmed range changed another version: %+v, %v", versions, err)
	}
}
