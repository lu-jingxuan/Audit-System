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

func TestSettlementAllocationAndReversalUpdateBothBalances(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "settlement.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "核销测试集团", 2026)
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
		SourceKind: "标准导出", SourceRef: "核销来源", SourceLedger: "GL", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const header = "记录类型,往来类型,科目编码,客商编码,客商名称,币种,编号,日期,金额"
	docs := strings.Join([]string{header,
		"单据,应收,1122,C001,客户甲,CNY,D1,2025-12-01,15000",
		"单据,应收,1122,C001,客户甲,CNY,D2,2026-01-10,8000",
		"单据,应收,1122,C002,客户乙,CNY,D3,2026-01-12,3500",
		"单据,应收,1122,C001,客户甲,USD,D4,2026-01-13,100",
		"单据,应付,2202,C001,客户甲,CNY,D5,2026-01-15,100",
	}, "\n")
	encodedDocs := base64.StdEncoding.EncodeToString([]byte(docs))
	review, err := store.CheckSettlementFile(ctx, project.ID, mapping, ".csv", encodedDocs)
	if err != nil || review.Documents != 5 || review.Payments != 0 {
		t.Fatalf("unexpected document review: %+v, %v", review, err)
	}
	if _, err := store.ConfirmSettlementFile(ctx, project.ID, mapping, "单据.csv", ".csv", encodedDocs, "stale"); err == nil {
		t.Fatal("an unreviewed file imported")
	}
	scope, err := store.ConfirmSettlementFile(ctx, project.ID, mapping, "单据.csv", ".csv", encodedDocs, review.ReviewKey)
	if err != nil || scope <= 0 {
		t.Fatalf("document import: %d, %v", scope, err)
	}
	repeat, err := store.CheckSettlementFile(ctx, project.ID, mapping, ".csv", encodedDocs)
	if err != nil || repeat.ExistingScope != scope {
		t.Fatalf("same file was not detected: %+v, %v", repeat, err)
	}
	if identical, err := store.ConfirmSettlementFile(ctx, project.ID, mapping, "单据副本.csv", ".csv", encodedDocs, repeat.ReviewKey); err != nil || identical != scope {
		t.Fatalf("same file did not reuse scope: %d, %v", identical, err)
	}

	book := excelize.NewFile()
	defer book.Close()
	for i, row := range []string{header,
		"收付款,应收,1122,C001,客户甲,CNY,P1,2026-05-01,20000",
		"收付款,应收,1122,C001,客户甲,CNY,P2,2026-05-02,8000",
		"收付款,应付,2202,C001,客户甲,CNY,P3,2026-05-03,100",
	} {
		fields := strings.Split(row, ",")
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
	encodedPayments := base64.StdEncoding.EncodeToString(buffer.Bytes())
	review, err = store.CheckSettlementFile(ctx, project.ID, mapping, ".xlsx", encodedPayments)
	if err != nil || review.Payments != 3 || review.Documents != 0 {
		t.Fatalf("unexpected payment review: %+v, %v", review, err)
	}
	if paymentScope, err := store.ConfirmSettlementFile(ctx, project.ID, mapping, "收付款.xlsx", ".xlsx", encodedPayments, review.ReviewKey); err != nil || paymentScope != scope {
		t.Fatalf("separate file did not match scope: %d, %v", paymentScope, err)
	}

	scopes, err := store.ListSettlementScopes(ctx, project.ID)
	if err != nil || len(scopes) != 1 || scopes[0].ID != scope || scopes[0].UnitName != "甲公司" {
		t.Fatalf("separate imports did not appear as one selectable scope: %+v, %v", scopes, err)
	}
	index := func(recordType string, paymentID int64) map[string]dataimport.SettlementItem {
		t.Helper()
		page, err := store.ListSettlementItems(ctx, project.ID, scope, recordType, paymentID, 0)
		if err != nil {
			t.Fatal(err)
		}
		result := make(map[string]dataimport.SettlementItem)
		for _, item := range page.Records {
			result[item.Number] = item
		}
		return result
	}
	checkBalance := func(recordType, number, want string) {
		t.Helper()
		if item := index(recordType, 0)[number]; item.Available != want {
			t.Fatalf("balance of %s: got %q, want %q", number, item.Available, want)
		}
	}
	reject := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("wanted error containing %q, got %v", want, err)
		}
	}
	payments := index("收付款", 0)
	documents := index("单据", 0)
	if matched := index("单据", payments["P1"].ID); len(matched) != 2 || matched["D1"].FileLine != 2 || matched["D2"].FileName != "单据.csv" {
		t.Fatalf("matching crossed party, currency, direction, or lost source: %+v", matched)
	}
	p1, p2 := payments["P1"].ID, payments["P2"].ID
	d1, d2 := documents["D1"].ID, documents["D2"].ID

	reject(store.AllocateSettlement(ctx, project.ID, p1, []dataimport.SettlementInput{{DocumentID: d1, Amount: "15000"}, {DocumentID: d2, Amount: "10000"}}, ""), "20000.00")
	reject(store.AllocateSettlement(ctx, project.ID, p1, []dataimport.SettlementInput{{DocumentID: d1, Amount: "500"}, {DocumentID: d2, Amount: "8000.01"}}, ""), "未清额")
	reject(store.AllocateSettlement(ctx, other.ID, p1, []dataimport.SettlementInput{{DocumentID: d1, Amount: "1"}}, ""), "当前项目")
	reject(store.AllocateSettlement(ctx, project.ID, p1, []dataimport.SettlementInput{{DocumentID: documents["D4"].ID, Amount: "1"}}, ""), "币种")
	checkBalance("收付款", "P1", "20000.00")
	checkBalance("单据", "D1", "15000.00")
	checkBalance("单据", "D2", "8000.00")
	empty, err := store.ListSettlementHistory(ctx, project.ID, p1, 0)
	if err != nil || len(empty.Records) != 0 {
		t.Fatalf("rejected allocation wrote history: %+v, %v", empty, err)
	}

	if err := store.AllocateSettlement(ctx, project.ID, p1, []dataimport.SettlementInput{{DocumentID: d1, Amount: "12000"}, {DocumentID: d2, Amount: "8000"}}, "一对多"); err != nil {
		t.Fatal(err)
	}
	if err := store.AllocateSettlement(ctx, project.ID, p2, []dataimport.SettlementInput{{DocumentID: d1, Amount: "1000"}}, "分批收款"); err != nil {
		t.Fatal(err)
	}
	checkBalance("收付款", "P1", "0.00")
	checkBalance("单据", "D1", "2000.00")
	checkBalance("单据", "D2", "0.00")
	if err := store.AllocateSettlement(ctx, project.ID, payments["P3"].ID, []dataimport.SettlementInput{{DocumentID: documents["D5"].ID, Amount: "20.01"}}, "应付核销"); err != nil {
		t.Fatal(err)
	}
	checkBalance("单据", "D5", "79.99")

	log, err := store.ListSettlementHistory(ctx, project.ID, p1, 0)
	if err != nil || len(log.Records) != 2 || log.Records[1].DocumentNumber != "D1" {
		t.Fatalf("unexpected allocation history: %+v, %v", log, err)
	}
	allocation := log.Records[1].ID
	reject(store.ReverseSettlement(ctx, other.ID, allocation, "越权冲回"), "当前项目")
	reject(store.ReverseSettlement(ctx, project.ID, allocation, ""), "冲回原因")
	if err := store.ReverseSettlement(ctx, project.ID, allocation, "款项分配更正"); err != nil {
		t.Fatal(err)
	}
	reject(store.ReverseSettlement(ctx, project.ID, allocation, "重复"), "已冲回")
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
	checkBalance("收付款", "P1", "12000.00")
	checkBalance("单据", "D1", "14000.00")
	checkBalance("单据", "D2", "0.00")
	log, err = store.ListSettlementHistory(ctx, project.ID, p1, 0)
	if err != nil || len(log.Records) != 2 || log.Records[1].ReversalReason != "款项分配更正" || log.Records[1].ReversedAt == "" {
		t.Fatalf("reversal history did not survive reopen: %+v, %v", log, err)
	}
}
