package projects_test

import (
	"path/filepath"
	"testing"

	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestProjectCatalogPersistsAcrossOpen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "审计项目.sqlite3")

	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}

	first, err := catalog.Create(ctx, " 华东集团 ", 2025)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if first.ID <= 0 || first.Name != "华东集团" || first.AuditYear != 2025 {
		t.Fatalf("unexpected created project: %+v", first)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err = projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Create(ctx, "华东集团", 2025); err == nil {
		t.Fatal("duplicate project was accepted")
	}
	if _, err := catalog.Create(ctx, "华东集团", 2024); err != nil {
		t.Fatal(err)
	}

	list, err := catalog.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1] != first || list[0].AuditYear != 2024 {
		t.Fatalf("unexpected projects after reopening: %+v", list)
	}
}

func TestDeleteProjectRemovesOnlyConfirmedRecord(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "projects.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}

	keep, err := catalog.Create(ctx, "华东集团", 2024)
	if err != nil {
		t.Fatal(err)
	}
	remove, err := catalog.Create(ctx, "华东集团", 2025)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Delete(ctx, 0, "华远集团", 2025); err == nil {
		t.Fatal("example project deletion was accepted")
	}
	if err := catalog.Delete(ctx, remove.ID, remove.Name, keep.AuditYear); err == nil {
		t.Fatal("deletion with stale project data was accepted")
	}
	if err := catalog.Delete(ctx, remove.ID, remove.Name, remove.AuditYear); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	catalog, err = projects.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	list, err := catalog.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != keep {
		t.Fatalf("unexpected remaining projects: %+v", list)
	}
}
