package organization_test

import (
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestOrganizationFourLevelsAndProjectIsolation(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "审计项目.sqlite3")

	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	first, err := catalog.Create(ctx, "主集团项目", 2025)
	if err != nil {
		t.Fatal(err)
	}
	other, err := catalog.Create(ctx, "独立项目", 2025)
	if err != nil {
		t.Fatal(err)
	}

	groups, err := organization.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	create := func(projectID int64, code, name, kind string, parentID int64) organization.Unit {
		t.Helper()
		unit, err := groups.Save(ctx, projectID, 0, organization.UnitInput{
			Code: code, Name: name, Kind: kind, ParentID: parentID,
		})
		if err != nil {
			t.Fatal(err)
		}
		return unit
	}

	a := create(first.ID, "A", "甲集团", "集团主体", 0)
	b := create(first.ID, "B", "乙", "子集团", a.ID)
	c := create(first.ID, "C", "丙", "单体公司", a.ID)
	d := create(first.ID, "D", "丁", "子集团", b.ID)
	e := create(first.ID, "E", "戊", "单体公司", d.ID)
	otherRoot := create(other.ID, "A", "独立总部", "集团主体", 0)

	cyclic := a.UnitInput
	cyclic.ParentID = e.ID
	if _, err := groups.Save(ctx, first.ID, a.ID, cyclic); err == nil ||
		!strings.Contains(err.Error(), "甲集团 → 戊 → 丁 → 乙 → 甲集团") {
		t.Fatalf("expected cycle path, got %v", err)
	}

	crossProject := b.UnitInput
	crossProject.ParentID = otherRoot.ID
	if _, err := groups.Save(ctx, first.ID, b.ID, crossProject); err == nil ||
		!strings.Contains(err.Error(), "必须属于当前项目") {
		t.Fatalf("expected cross-project parent rejection, got %v", err)
	}
	if _, err := groups.Save(ctx, other.ID, e.ID, e.UnitInput); err == nil {
		t.Fatal("other project was allowed to edit an organization")
	}

	duplicate := c.UnitInput
	duplicate.Code = a.Code
	if _, err := groups.Save(ctx, first.ID, c.ID, duplicate); err == nil {
		t.Fatal("duplicate code was accepted")
	}

	edit := d.UnitInput
	edit.Name = "丁子集团"
	edit.Region = "华东"
	updated, err := groups.Save(ctx, first.ID, d.ID, edit)
	if err != nil || updated.ID != d.ID {
		t.Fatalf("edit did not preserve organization identity: %+v, %v", updated, err)
	}
	if err := catalog.Delete(ctx, first.ID, first.Name, first.AuditYear); err == nil {
		t.Fatal("a project with organization records was deleted")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	groups, err = organization.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	got, err := groups.List(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0].ParentID != 0 || got[1].ParentID != a.ID ||
		got[2].ParentID != a.ID || got[3] != updated || got[4].ParentID != d.ID {
		t.Fatalf("unexpected reopened organization tree: %+v", got)
	}
	isolated, err := groups.List(ctx, other.ID)
	if err != nil || len(isolated) != 1 || isolated[0] != otherRoot {
		t.Fatalf("unexpected records in other project: %+v, %v", isolated, err)
	}
}
