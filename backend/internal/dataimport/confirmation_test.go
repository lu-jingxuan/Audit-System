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
)

func TestConfirmationSelectionSourcesCoverageAndLock(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "confirmations.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "函证测试集团", 2026)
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
		SourceKind: "标准导出", SourceRef: "函证来源", SourceLedger: "GL", SourceRole: "主来源",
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
	reject := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %q, got %v", want, err)
		}
	}
	counterparty := encode("往来类型,科目编码,客商编码,客商名称,币种,期初借方余额,期初贷方余额,本期借方发生额,本期贷方发生额,期末借方余额,期末贷方余额\n应收,1122,C001,客户甲,CNY,50,0,60,10,100,0\n")
	review, err := store.CheckCounterpartyFile(ctx, project.ID, mapping, ".csv", counterparty)
	if err != nil {
		t.Fatal(err)
	}
	counterpartyID, err := store.ConfirmCounterpartyFile(ctx, project.ID, mapping, "往来.csv", ".csv", counterparty, review.ReviewKey)
	if err != nil {
		t.Fatal(err)
	}
	agingID, err := store.CreateAgingRun(ctx, project.ID, dataimport.AgingRequest{
		Source: "file", SourceID: mapping, Cutoff: "2026-12-31", FileName: "账龄.csv", Extension: ".csv", Encoded: encode(strings.Join([]string{
			"往来类型,科目编码,客商编码,客商名称,币种,单据编号,原始日期,未清余额",
			"应收,1122,C001,客户甲,CNY,D1,2024-12-31,80",
			"应收,1122,C020,客户乙,CNY,D2,2026-09-30,20",
		}, "\n")),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateConfirmationBatch(ctx, project.ID, "日期不符", "2026-12-30", []int64{counterpartyID}, []int64{agingID})
	reject(err, "基准日不一致")

	batch, err := store.CreateConfirmationBatch(ctx, project.ID, "集团年报函证", "2026-12-31", []int64{counterpartyID}, []int64{agingID})
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{}, 0)
	if err != nil || items.Total != 2 {
		t.Fatalf("P17 and P20 should yield two unique candidates: %+v, %v", items, err)
	}
	qualified, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{Kind: "应收", MinAging: 3, MinBalance: "100", MinTurnover: "70"}, 0)
	if err != nil || qualified.Total != 1 || qualified.Records[0].Code != "C001" || qualified.Records[0].Balance != "100.00" ||
		!strings.Contains(qualified.Records[0].Sources, "账龄报告") {
		t.Fatalf("aging and turnover filters or source merge incorrect: %+v, %v", qualified, err)
	}
	customerID := qualified.Records[0].ID
	reject(store.SetConfirmationDecision(ctx, project.ID, batch, []int64{customerID}, false, "选入", "高风险", ""), "理由")
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, []int64{customerID}, false, "选入", "高风险", "账龄超过两年"); err != nil {
		t.Fatal(err)
	}
	high, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{Risk: "高风险"}, 0)
	if err != nil || high.Total != 1 || high.Records[0].ID != customerID {
		t.Fatalf("risk filter did not retain the tagged candidate: %+v, %v", high, err)
	}
	bank := dataimport.ConfirmationManual{UnitID: unit.ID, Kind: "银行", Code: "B01", Name: "银行甲", Account: "0001", Currency: "CNY", Balance: "0", Turnover: "5000000"}
	if err := store.AddConfirmationCandidate(ctx, project.ID, batch, bank); err != nil {
		t.Fatal(err)
	}
	reject(store.AddConfirmationCandidate(ctx, project.ID, batch, bank), "已在")
	bank.Account, bank.Balance = "0002", "200"
	if err := store.AddConfirmationCandidate(ctx, project.ID, batch, bank); err != nil {
		t.Fatal(err)
	}
	banks, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{Kind: "银行"}, 0)
	if err != nil || banks.Total != 2 || banks.Records[0].Balance != "0.00" ||
		banks.Records[0].Account != "0001" || banks.Records[1].Account != "0002" {
		t.Fatalf("accounts not listed separately or zero balance lost: %+v, %v", banks, err)
	}
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, []int64{banks.Records[0].ID}, false, "选入", "常规", "零余额大额交易"); err != nil {
		t.Fatal(err)
	}
	reject(store.LockConfirmationBatch(ctx, project.ID, batch), "待决定")
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, nil, true, "排除", "", "剩余对象经复核排除"); err != nil {
		t.Fatal(err)
	}
	coverage, err := store.ReadConfirmationCoverage(ctx, project.ID, batch)
	if err != nil || coverage.Total != 4 || coverage.Selected != 2 || coverage.Excluded != 2 || coverage.Pending != 0 {
		t.Fatalf("unexpected population summary: %+v, %v", coverage, err)
	}
	for _, row := range coverage.Lines {
		if row.Kind == "应收" && (row.Population != "120.00" || row.SelectedAmount != "100.00" || row.Coverage != "83.33%") {
			t.Fatalf("coverage denominator was not kept within the same scope: %+v", row)
		}
	}
	if err := store.LockConfirmationBatch(ctx, project.ID, batch); err != nil {
		t.Fatal(err)
	}
	reject(store.SetConfirmationDecision(ctx, project.ID, batch, []int64{customerID}, false, "排除", "", "修改"), "已锁定")
	reject(store.AddConfirmationCandidate(ctx, project.ID, batch, bank), "已锁定")
	reject(store.LockConfirmationBatch(ctx, other.ID, batch), "当前项目")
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
	batches, err := store.ListConfirmationBatches(ctx, project.ID)
	if err != nil || len(batches) != 1 || batches[0].LockedAt == "" {
		t.Fatalf("locked batch did not survive reopening: %+v, %v", batches, err)
	}
	foreign, err := store.ListConfirmationCandidates(ctx, other.ID, batch, dataimport.ConfirmationFilter{}, 0)
	if err != nil || foreign.Total != 0 {
		t.Fatalf("confirmation data leaked across projects: %+v, %v", foreign, err)
	}
}
