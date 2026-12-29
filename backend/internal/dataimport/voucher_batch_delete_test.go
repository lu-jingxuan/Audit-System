package dataimport_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestDeleteVoucherBatchProtectsSavedSamplesAndAllowsReimport(t *testing.T) {
	ctx := t.Context()
	db, err := storage.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	projects, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Create(ctx, "测试集团", 2026)
	if err != nil {
		t.Fatal(err)
	}
	other, err := projects.Create(ctx, "其他项目", 2026)
	if err != nil {
		t.Fatal(err)
	}
	org, err := organization.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	unit, err := org.Save(ctx, project.ID, 0, organization.UnitInput{Code: "A", Name: "甲公司", Kind: "单体公司"})
	if err != nil {
		t.Fatal(err)
	}
	mappingID, err := org.SaveLedgerMapping(ctx, project.ID, 0, organization.LedgerMappingInput{
		UnitID: unit.ID, LedgerCode: "总账", AccountingBasis: "企业会计准则", BookLayer: "单体账",
		SourceKind: "标准导出", SourceRef: "测试来源", SourceLedger: "GL", SourceOrg: "A", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	importBatch := func(number string, previouslyChecked bool) int64 {
		t.Helper()
		data := headers + fmt.Sprintf("2026-01-01,%s,1,A,1122,10,0\n2026-01-01,%s,2,A,6001,0,10\n", number, number)
		encoded := base64.StdEncoding.EncodeToString([]byte(data))
		review, err := store.Check(ctx, project.ID, mappingID, encoded)
		if err != nil || review.DuplicateFile != previouslyChecked || review.ExistingBatchID != 0 {
			t.Fatalf("unexpected review before import: %+v, %v", review, err)
		}
		result, err := store.ConfirmVoucherFile(ctx, project.ID, mappingID, number+".csv", ".csv", encoded, review.ReviewKey, "测试来源")
		if err != nil || result.Duplicate || result.BatchID <= 0 {
			t.Fatalf("unexpected import result: %+v, %v", result, err)
		}
		return result.BatchID
	}
	first, second := importBatch("V1", false), importBatch("V2", false)
	if err := store.DeleteVoucherBatch(ctx, other.ID, first); err == nil {
		t.Fatal("cross-project delete was accepted")
	}

	criteria := dataimport.RandomSampleCriteria{Count: 1, Seed: "42", Reason: "冻结两个批次"}
	preview, err := store.PreviewRandomSamples(ctx, project.ID, criteria, 0)
	if err != nil || len(preview.Samples) != 1 || preview.PopulationCount != 2 {
		t.Fatalf("unexpected random population: %+v, %v", preview, err)
	}
	runID, err := store.SaveRandomSamples(ctx, project.ID, criteria, preview.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{first, second} {
		err := store.DeleteVoucherBatch(ctx, project.ID, id)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("#%d", runID)) {
			t.Fatalf("batch %d in saved sample or its population was not protected: %v", id, err)
		}
	}
	if err := store.DeleteSampleRun(ctx, project.ID, runID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteVoucherBatch(ctx, project.ID, first); err != nil {
		t.Fatal(err)
	}
	batches, err := store.ListVoucherBatches(ctx, project.ID)
	if err != nil || len(batches) != 1 || batches[0].ID != second || batches[0].Rows != 2 {
		t.Fatalf("unexpected batches after delete: %+v, %v", batches, err)
	}
	rows, err := store.ListVoucherLines(ctx, project.ID, first, 0)
	if err != nil || len(rows) != 0 {
		t.Fatalf("deleted batch still has visible lines: %+v, %v", rows, err)
	}
	search, err := store.SearchVouchers(ctx, project.ID, dataimport.VoucherFilter{}, 0)
	if err != nil || search.Total != 2 {
		t.Fatalf("deleted batch still affects search: %+v, %v", search, err)
	}
	if reimported := importBatch("V1", true); reimported == first || reimported == second {
		t.Fatal("reimport did not create a new batch")
	}
}
