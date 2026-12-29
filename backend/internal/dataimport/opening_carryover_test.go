package dataimport_test

import (
	"bytes"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"

	"github.com/xuri/excelize/v2"
)

func TestOpeningCarryoverPriorityDiscrepancyAndSeparateExports(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "carryover.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "期初衔接测试", 2026)
	if err != nil {
		t.Fatal(err)
	}
	other, err := catalog.Create(ctx, "其他项目", 2026)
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
	mapping, err := org.SaveLedgerMapping(ctx, project.ID, 0, organization.LedgerMappingInput{
		UnitID: unit.ID, LedgerCode: "总账", AccountingBasis: "企业会计准则", BookLayer: "单体账",
		SourceKind: "标准导出", SourceRef: "期初来源", SourceLedger: "GL", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const header = "期间,往来类型,科目编码,客商编码,客商名称,币种,单据编号,原始日期,余额,指定上年单据"
	input := strings.Join([]string{header,
		"上年期末,应收,1122,C001,客商甲,CNY,P1,2024-05-01,100,",
		"上年期末,应收,1122,C001,客商甲,CNY,P2,2023-01-01,60,",
		"上年期末,应收,1122,C001,客商甲,CNY,P3,,5,",
		"本年期初,应收,1122,C001,客商甲,CNY,O2,,110,",
		"本年期初,应收,1122,C001,客商甲,CNY,O1,,60,P2",
		"本年期初,应收,1122,C001,客商甲,CNY,O3,2025-04-01,20,",
		"上年期末,应收,1122,C001,客商甲,USD,P4,2025-01-01,12,",
		"本年期初,应收,1122,C001,客商甲,USD,O4,,12,P4",
		"上年期末,应收,1122,C001,客商甲,CNY,P5,2025-02-01,-10,",
		"本年期初,应收,1122,C001,客商甲,CNY,O5,,-10,P5",
		"上年期末,应收,1122,C001,客商甲,CNY,P6,2023-09-01,20,",
	}, "\n")
	encode := func(data string) string { return base64.StdEncoding.EncodeToString([]byte(data)) }
	if _, err := store.CheckOpeningCarryover(ctx, project.ID, mapping, ".csv", encode(input), true, ""); err == nil {
		t.Fatal("FIFO was enabled without a confirmed basis")
	}
	if _, err := store.CheckOpeningCarryover(ctx, project.ID, mapping, ".csv", encode(strings.Replace(input, "60,P2", "60,P4", 1)), false, ""); err == nil {
		t.Fatal("a cross-currency designated relationship was accepted")
	}
	known, err := store.CheckOpeningCarryover(ctx, project.ID, mapping, ".csv", encode(input), false, "")
	if err != nil || known.Estimated != 0 {
		t.Fatalf("calculated estimates without opt-in: %+v, %v", known, err)
	}
	const basis = "项目组核对后确认按上年原始日期排序"
	review, err := store.CheckOpeningCarryover(ctx, project.ID, mapping, ".csv", encode(input), true, basis)
	if err != nil || review.Groups != 3 || review.Mismatches != 1 || review.Confirmed != 3 || review.Estimated != 2 ||
		review.Pending != 1 || review.Unused != 2 {
		t.Fatalf("unexpected carryover review: %+v, %v", review, err)
	}
	if _, err := store.ConfirmOpeningCarryover(ctx, project.ID, mapping, "衔接.csv", ".csv", encode(input), review.ReviewKey, true, basis+"（变更）"); err == nil {
		t.Fatal("changed assumption accepted without review")
	}
	id, err := store.ConfirmOpeningCarryover(ctx, project.ID, mapping, "衔接.csv", ".csv", encode(input), review.ReviewKey, true, basis)
	if err != nil || id == 0 {
		t.Fatalf("save record: %d, %v", id, err)
	}
	if again, err := store.ConfirmOpeningCarryover(ctx, project.ID, mapping, "衔接副本.csv", ".csv", encode(input), review.ReviewKey, true, basis); err != nil || again != id {
		t.Fatalf("repeat confirmation changed run: %d, %v", again, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	store, err = dataimport.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := store.ListOpeningCarryovers(ctx, project.ID)
	if err != nil || len(runs) != 1 || runs[0].Assumption != basis || runs[0].AuditYear != 2026 {
		t.Fatalf("saved basis and period did not survive reopen: %+v, %v", runs, err)
	}
	differences, err := store.ListCarryoverTotals(ctx, project.ID, id, true, 0)
	if err != nil || len(differences.Records) != 1 {
		t.Fatalf("mismatch was not isolated: %+v, %v", differences, err)
	}
	total := differences.Records[0]
	if total.Previous != "185.00" || total.Opening != "190.00" || total.Difference != "5.00" ||
		total.Confirmed != "60.00" || total.Estimated != "110.00" || total.Pending != "20.00" || total.Unused != "15.00" {
		t.Fatalf("unexpected reconciliation: %+v", total)
	}
	estimate, err := store.ListCarryoverLines(ctx, project.ID, id, "FIFO估算", 0)
	if err != nil || len(estimate.Records) != 2 || estimate.Records[0].PreviousNumber != "P6" ||
		estimate.Records[0].Amount != "20.00" || estimate.Records[1].PreviousNumber != "P1" ||
		estimate.Records[1].PreviousLine != 2 || estimate.Records[1].OpeningLine != 5 || estimate.Records[1].OriginalDate != "2024-05-01" {
		t.Fatalf("designated match did not take priority, or estimate reused missing date: %+v, %v", estimate, err)
	}
	foreign, err := store.ListCarryoverLines(ctx, other.ID, id, "指定匹配", 0)
	if err != nil || len(foreign.Records) != 0 {
		t.Fatalf("cross-project carryover was visible: %+v, %v", foreign, err)
	}
	for category, want := range map[string]int{"指定匹配": 3, "FIFO估算": 2} {
		var output bytes.Buffer
		n, err := store.WriteOpeningCarryover(ctx, project.ID, id, category, &output)
		if err != nil || n != want {
			t.Fatalf("export %s: %d, %v", category, n, err)
		}
		book, err := excelize.OpenReader(&output)
		if err != nil {
			t.Fatal(err)
		}
		rows, rowErr := book.GetRows(category)
		metadata, metaErr := book.GetRows("衔接依据")
		book.Close()
		if rowErr != nil || metaErr != nil || len(rows) != want+1 || len(metadata) < 8 || metadata[0][1] != category {
			t.Fatalf("category %s did not export separately: %+v %+v", category, rows, metadata)
		}
	}
	book := excelize.NewFile()
	defer book.Close()
	for i, record := range strings.Split(input, "\n") {
		fields := strings.Split(record, ",")
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := book.SetSheetRow("Sheet1", cell, &fields); err != nil {
			t.Fatal(err)
		}
	}
	buffer, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	xlsx, err := store.CheckOpeningCarryover(ctx, project.ID, mapping, ".xlsx", base64.StdEncoding.EncodeToString(buffer.Bytes()), true, basis)
	if err != nil || xlsx.CarryoverCounts != review.CarryoverCounts {
		t.Fatalf("XLSX and CSV results differed: %+v, %v", xlsx, err)
	}
}
