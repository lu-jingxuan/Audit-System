package dataimport_test

import (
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

func TestAgingCutoffAndOpeningCarryoverReconciliation(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "aging.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "账龄测试", 2026)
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
		SourceKind: "标准导出", SourceRef: "账龄来源", SourceLedger: "GL", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(input string) string { return base64.StdEncoding.EncodeToString([]byte(input)) }
	input := strings.Join([]string{
		"往来类型,科目编码,客商编码,客商名称,币种,单据编号,原始日期,到期日,未清余额,争议",
		"应收,1122,C001,客户甲,CNY,F1,2025-12-31,2026-12-31,60000,否",
		"应收,1122,C001,客户甲,CNY,F2,,2026-12-30,10000,否",
		"应付,2202,C001,客户甲,USD,R1,2023-12-31,2026-12-30,-2000,否",
		"应付,2202,C001,客户甲,USD,R2,2024-02-29,,1000,是",
	}, "\n")
	request := dataimport.AgingRequest{Source: "file", SourceID: mapping, Cutoff: "2026-12-31", FileName: "测试未清.csv", Extension: ".csv", Encoded: encode(input)}
	run, err := store.CreateAgingRun(ctx, project.ID, request)
	if err != nil || run == 0 {
		t.Fatalf("file aging did not save: %d, %v", run, err)
	}
	totals, err := store.ReadAgingTotals(ctx, project.ID, run)
	if err != nil || len(totals) != 2 {
		t.Fatalf("expected separate AR/CNY and AP/USD groups: %+v, %v", totals, err)
	}
	byCurrency := func(values []dataimport.AgingTotals, currency string) dataimport.AgingTotals {
		for _, item := range values {
			if item.Currency == currency {
				return item
			}
		}
		t.Fatalf("no %s group", currency)
		return dataimport.AgingTotals{}
	}
	assertBucket := func(group dataimport.AgingTotals, bucket, amount string) {
		t.Helper()
		for _, item := range group.Buckets {
			if item.Bucket == bucket && item.Amount == amount {
				return
			}
		}
		t.Fatalf("want %s = %s, got %+v", bucket, amount, group.Buckets)
	}
	cny, usd := byCurrency(totals, "CNY"), byCurrency(totals, "USD")
	if cny.Balance != "70000.00" || cny.Overdue != "10000.00" || usd.Balance != "-1000.00" || usd.Overdue != "0.00" {
		t.Fatalf("failed to reconcile unaged/negative amounts or due date boundary: %+v", totals)
	}
	assertBucket(cny, "1至2年", "60000.00")
	assertBucket(cny, "未满1年", "0.00")
	assertBucket(cny, "日期待核", "10000.00")
	assertBucket(usd, "反向余额", "-2000.00")
	assertBucket(usd, "争议余额", "1000.00")
	detail, err := store.ListAgingLines(ctx, project.ID, run, cny.ID, "逾期", 0)
	if err != nil || len(detail.Records) != 1 || detail.Records[0].Number != "F2" || detail.Records[0].FileLine != 3 {
		t.Fatalf("overdue detail did not link to the source line: %+v, %v", detail, err)
	}
	foreign, err := store.ListAgingLines(ctx, other.ID, run, cny.ID, "", 0)
	if err != nil || len(foreign.Records) != 0 {
		t.Fatalf("aging details leaked across projects: %+v, %v", foreign, err)
	}

	book := excelize.NewFile()
	defer book.Close()
	for i, line := range []string{strings.Split(input, "\n")[0], "应收,1122,C001,客户甲,CNY,L1,2024-02-29,,1,否"} {
		fields := strings.Split(line, ",")
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := book.SetSheetRow("Sheet1", cell, &fields); err != nil {
			t.Fatal(err)
		}
	}
	xlsx, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	xlsxRun, err := store.CreateAgingRun(ctx, project.ID, dataimport.AgingRequest{Source: "file", SourceID: mapping, Cutoff: "2025-02-28",
		FileName: "边界日.xlsx", Extension: ".xlsx", Encoded: base64.StdEncoding.EncodeToString(xlsx.Bytes())})
	if err != nil {
		t.Fatal(err)
	}
	xlsxTotals, err := store.ReadAgingTotals(ctx, project.ID, xlsxRun)
	if err != nil || len(xlsxTotals) != 1 {
		t.Fatalf("XLSX report did not load: %+v, %v", xlsxTotals, err)
	}
	assertBucket(xlsxTotals[0], "1至2年", "1.00")
	assertBucket(xlsxTotals[0], "未满1年", "0.00")

	settlement := encode(strings.Join([]string{
		"记录类型,往来类型,科目编码,客商编码,客商名称,币种,编号,日期,金额",
		"单据,应收,1122,C001,客户甲,CNY,D1,2025-12-31,61000",
		"单据,应收,1122,C001,客户甲,CNY,D2,2025-12-31,11000",
		"收付款,应收,1122,C001,客户甲,CNY,P1,2026-01-05,1000",
	}, "\n"))
	review, err := store.CheckSettlementFile(ctx, project.ID, mapping, ".csv", settlement)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := store.ConfirmSettlementFile(ctx, project.ID, mapping, "核销.csv", ".csv", settlement, review.ReviewKey)
	if err != nil {
		t.Fatal(err)
	}
	pay, err := store.ListSettlementItems(ctx, project.ID, scope, "收付款", 0, 0)
	if err != nil || len(pay.Records) != 1 {
		t.Fatalf("payment fixture: %+v, %v", pay, err)
	}
	docs, err := store.ListSettlementItems(ctx, project.ID, scope, "单据", 0, 0)
	if err != nil || len(docs.Records) != 2 || docs.Records[1].Number != "D1" {
		t.Fatalf("document fixture: %+v, %v", docs, err)
	}
	if err := store.AllocateSettlement(ctx, project.ID, pay.Records[0].ID, []dataimport.SettlementInput{{DocumentID: docs.Records[1].ID, Amount: "1000"}}, "已核销"); err != nil {
		t.Fatal(err)
	}
	carryover := encode(strings.Join([]string{
		"期间,往来类型,科目编码,客商编码,客商名称,币种,单据编号,原始日期,余额,指定上年单据",
		"上年期末,应收,1122,C001,客户甲,CNY,OLD1,2025-12-31,20000,",
		"上年期末,应收,1122,C001,客户甲,CNY,OLD2,2024-12-31,40000,",
		"上年期末,应收,1122,C001,客户甲,CNY,OLD3,2025-11-30,10000,",
		"本年期初,应收,1122,C001,客户甲,CNY,D1,,60000,OLD1",
		"本年期初,应收,1122,C001,客户甲,CNY,D2,,10000,OLD3",
	}, "\n"))
	checked, err := store.CheckOpeningCarryover(ctx, project.ID, mapping, ".csv", carryover, true, "已确认")
	if err != nil {
		t.Fatal(err)
	}
	carryID, err := store.ConfirmOpeningCarryover(ctx, project.ID, mapping, "衔接.csv", ".csv", carryover, checked.ReviewKey, true, "已确认")
	if err != nil {
		t.Fatal(err)
	}
	request = dataimport.AgingRequest{Source: "settlement", SourceID: scope, CarryoverID: carryID, Cutoff: "2026-12-31"}
	if _, err := store.CreateAgingRun(ctx, project.ID, request); err == nil {
		t.Fatal("unconfirmed settlement balance snapshot was used")
	}
	request.Confirmed = true
	linked, err := store.CreateAgingRun(ctx, project.ID, request)
	if err != nil {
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
	store, err = dataimport.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	linkedTotals, err := store.ReadAgingTotals(ctx, project.ID, linked)
	if err != nil || len(linkedTotals) != 1 || linkedTotals[0].Balance != "71000.00" {
		t.Fatalf("P18 outstanding balance changed when applying P19 or reopening: %+v, %v", linkedTotals, err)
	}
	assertBucket(linkedTotals[0], "1至2年", "20000.00")
	assertBucket(linkedTotals[0], "2至3年", "40000.00")
	assertBucket(linkedTotals[0], "日期待核", "11000.00")
	inferred, err := store.ListAgingLines(ctx, project.ID, linked, linkedTotals[0].ID, "2至3年", 0)
	if err != nil || len(inferred.Records) != 1 || inferred.Records[0].DateSource != "FIFO估算" || !strings.Contains(inferred.Records[0].CarrySource, "上年行 3") {
		t.Fatalf("carryover evidence not preserved: %+v, %v", inferred, err)
	}
}
