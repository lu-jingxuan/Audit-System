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

func TestCounterpartyImportSeparatesDirectionsCurrenciesAndSources(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "counterparties.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "实体集团", 2026)
	if err != nil {
		t.Fatal(err)
	}
	other, err := catalog.Create(ctx, "外部项目", 2026)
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
		SourceKind: "标准导出", SourceRef: "往来来源", SourceLedger: "GL", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}

	content := strings.Join([]string{
		"往来类型,科目编码,客商编码,客商名称,币种,期初借方余额,期初贷方余额,本期借方发生额,本期贷方发生额,期末借方余额,期末贷方余额,调整净额,坏账准备,列报净额",
		"应收,1122,001,同名公司,CNY,100,0,50,30,120,0,5,10,115",
		"应收,1122,001,同名公司,CNY,0,0,0.01,0,0.01,0,0,0,0",
		"应付,2202,001,同名公司,CNY,0,80,20,35,0,95,0,0,95",
		"应收,1122,002,同名公司,USD,0,0,0,10,0,10,0,0,",
	}, "\n")
	encode := func(input string) string { return base64.StdEncoding.EncodeToString([]byte(input)) }
	if _, err := store.CheckCounterpartyFile(ctx, project.ID, mapping, ".csv", encode(strings.Replace(content, "120,0,5", "121,0,5", 1))); err == nil || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatalf("unbalanced row was accepted: %v", err)
	}
	review, err := store.CheckCounterpartyFile(ctx, project.ID, mapping, ".csv", encode(content))
	if err != nil || review.Rows != 4 || review.ExistingBatch != 0 {
		t.Fatalf("unexpected validation: %+v, %v", review, err)
	}
	if _, err := store.ConfirmCounterpartyFile(ctx, project.ID, mapping, "往来.csv", ".csv", encode(content), "invalid"); err == nil {
		t.Fatal("unreviewed import was accepted")
	}
	batch, err := store.ConfirmCounterpartyFile(ctx, project.ID, mapping, "往来.csv", ".csv", encode(content), review.ReviewKey)
	if err != nil || batch == 0 {
		t.Fatalf("save batch: %d, %v", batch, err)
	}
	if again, err := store.ConfirmCounterpartyFile(ctx, project.ID, mapping, "重复.csv", ".csv", encode(content), review.ReviewKey); err != nil || again != batch {
		t.Fatalf("repeat import did not reuse original batch: %d, %v", again, err)
	}
	if err := store.DeleteUnusedLedgerMapping(ctx, project.ID, mapping); err == nil || !strings.Contains(err.Error(), "往来明细") {
		t.Fatalf("imported mapping not protected: %v", err)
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
	batches, err := store.ListCounterpartyBatches(ctx, project.ID)
	if err != nil || len(batches) != 1 || batches[0].Rows != 4 || len(batches[0].Accounts) != 3 {
		t.Fatalf("unexpected batch or account currency totals: %+v, %v", batches, err)
	}
	var cny, usd dataimport.CounterpartyAccount
	for _, account := range batches[0].Accounts {
		if account.Kind == "应收" && account.Currency == "CNY" {
			cny = account
		}
		if account.Kind == "应收" && account.Currency == "USD" {
			usd = account
		}
	}
	if cny.Closing != "120.01" || cny.Net != "115.01" || cny.Difference != "0.01" || usd.ReverseClosing != "-10.00" {
		t.Fatalf("incorrect gross/net reconciliation: %+v", cny)
	}
	payables, err := store.ListCounterpartySummary(ctx, project.ID, batch, "应付", "", 0)
	if err != nil || len(payables.Records) != 1 || payables.Records[0].Code != "001" || payables.Records[0].Closing != "95.00" {
		t.Fatalf("customer and supplier amounts were netted: %+v, %v", payables, err)
	}
	reversed, err := store.ListCounterpartySummary(ctx, project.ID, batch, "应收", "reverse", 0)
	if err != nil || len(reversed.Records) != 1 || reversed.Records[0].Currency != "USD" || reversed.Records[0].Closing != "-10.00" ||
		!reversed.Records[0].SharedName || reversed.Records[0].Reported != "" {
		t.Fatalf("reverse balance or shared-name flag lost: %+v, %v", reversed, err)
	}
	flagged, err := store.ListCounterpartySummary(ctx, project.ID, batch, "应收", "name", 0)
	if err != nil || len(flagged.Records) != 2 || flagged.Records[0].Code != "001" || flagged.Records[0].Rows != 2 {
		t.Fatalf("same-name codes were merged or contribution rows lost: %+v, %v", flagged, err)
	}
	id := flagged.Records[0].ID
	lines, err := store.ListCounterpartySource(ctx, project.ID, batch, id, 0)
	if err != nil || len(lines.Records) != 2 || lines.Records[0].FileLine != 2 || lines.Records[1].FileLine != 3 {
		t.Fatalf("source file line numbers lost: %+v, %v", lines, err)
	}
	foreign, err := store.ListCounterpartySource(ctx, other.ID, batch, id, 0)
	if err != nil || len(foreign.Records) != 0 {
		t.Fatalf("source leaked across projects: %+v, %v", foreign, err)
	}

	book := excelize.NewFile()
	defer book.Close()
	for i, line := range strings.Split(content, "\n") {
		cells := strings.Split(line, ",")
		anchor, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := book.SetSheetRow("Sheet1", anchor, &cells); err != nil {
			t.Fatal(err)
		}
	}
	data, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	xlsx, err := store.CheckCounterpartyFile(ctx, project.ID, mapping, ".xlsx", base64.StdEncoding.EncodeToString(data.Bytes()))
	if err != nil || xlsx.Rows != 4 {
		t.Fatalf("unexpected XLSX review: %+v, %v", xlsx, err)
	}
}
