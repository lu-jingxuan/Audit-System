package organization_test

import (
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestLedgerMappingSourceConflictsAndCoverage(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ledger-mappings.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	projectsStore, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projectsStore.Create(ctx, "集团项目", 2026)
	if err != nil {
		t.Fatal(err)
	}
	other, err := projectsStore.Create(ctx, "另一项目", 2026)
	if err != nil {
		t.Fatal(err)
	}
	org, err := organization.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}

	unit := func(projectID int64, name string) int64 {
		t.Helper()
		row, err := org.Save(ctx, projectID, 0, organization.UnitInput{Code: name, Name: name, Kind: "单体公司"})
		if err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	a, b, external := unit(project.ID, "甲公司"), unit(project.ID, "乙公司"), unit(other.ID, "其他项目单位")
	save := func(projectID, id int64, input organization.LedgerMappingInput) int64 {
		t.Helper()
		saved, err := org.SaveLedgerMapping(ctx, projectID, id, input)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	reject := func(id int64, input organization.LedgerMappingInput, want string) {
		t.Helper()
		if _, err := org.SaveLedgerMapping(ctx, project.ID, id, input); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q, got %v", want, err)
		}
	}

	primary := organization.LedgerMappingInput{
		UnitID: a, LedgerCode: "总账", AccountingBasis: "企业会计准则", BookLayer: "单体账",
		SourceKind: "只读直连", SourceRef: "总部财务系统", SourceLedger: "GL-1", SourceOrg: "A",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-06-30", SourceRole: "主来源",
	}
	firstID := save(project.ID, 0, primary)

	backup := primary
	backup.SourceKind, backup.SourceRef, backup.SourceRole = "备份恢复", "年末备份", "备选来源"
	backup.EffectiveTo = "2026-12-31"
	backupID := save(project.ID, 0, backup)
	backup.SourceRole = "主来源"
	reject(backupID, backup, "主来源冲突")

	checkCoverage := func(want bool) {
		t.Helper()
		got, err := org.ListLedgerMappings(ctx, project.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range got {
			if row.ID == backupID {
				if row.PrimaryCovered != want || row.SourceRole != "备选来源" {
					t.Fatalf("unexpected backup coverage: %+v", row)
				}
				return
			}
		}
		t.Fatal("backup mapping missing")
	}
	checkCoverage(false)

	secondHalf := primary
	secondHalf.EffectiveFrom, secondHalf.EffectiveTo = "2026-07-01", "2026-12-31"
	save(project.ID, 0, secondHalf)
	checkCoverage(true)

	otherOrg := primary
	otherOrg.UnitID, otherOrg.SourceOrg = b, ""
	reject(0, otherOrg, "一账套多组织")
	otherOrg.SourceOrg = "A"
	reject(0, otherOrg, "来源重复")
	otherOrg.SourceOrg = "B"
	save(project.ID, 0, otherOrg)

	parallel := primary
	parallel.AccountingBasis, parallel.SourceLedger = "IFRS", "GL-IFRS"
	save(project.ID, 0, parallel)

	consolidated := primary
	consolidated.BookLayer, consolidated.SourceLedger = "客户合并账", "CONSOL"
	save(project.ID, 0, consolidated)

	foreign := primary
	foreign.UnitID = external
	reject(0, foreign, "当前项目")
	save(other.ID, 0, foreign)
	if _, err := org.SaveLedgerMapping(ctx, other.ID, firstID, foreign); err == nil {
		t.Fatal("another project was allowed to update the mapping")
	}

	modified := primary
	modified.SourceRef = "总部只读副本"
	if id := save(project.ID, firstID, modified); id != firstID {
		t.Fatal("editing replaced the original mapping ID")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	org, err = organization.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	checkCoverage(true)

	got, err := org.ListLedgerMappings(ctx, project.ID)
	if err != nil || len(got) != 6 {
		t.Fatalf("unexpected records after reopening: %+v, %v", got, err)
	}
	for _, row := range got {
		if row.ID == firstID && row.SourceRef != modified.SourceRef {
			t.Fatalf("the edited mapping was not persisted: %+v", row)
		}
	}
	isolated, err := org.ListLedgerMappings(ctx, other.ID)
	if err != nil || len(isolated) != 1 || isolated[0].UnitID != external {
		t.Fatalf("unexpected records in other project: %+v, %v", isolated, err)
	}
}
