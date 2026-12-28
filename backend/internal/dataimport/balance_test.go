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

const balanceHeader = "科目编码,科目名称,期初借方余额,期初贷方余额,本期借方发生额,本期贷方发生额,期末借方余额,期末贷方余额"

func TestBalanceImportReconcilesAndOpensOnlyMappedVouchers(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "科目余额.sqlite3")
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
	org, err := organization.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	saveVoucher := func(code, amount string) (int64, int64) {
		t.Helper()
		unit, err := org.Save(ctx, project.ID, 0, organization.UnitInput{Code: code, Name: code, Kind: "单体公司"})
		if err != nil {
			t.Fatal(err)
		}
		mapping, err := org.SaveLedgerMapping(ctx, project.ID, 0, organization.LedgerMappingInput{
			UnitID: unit.ID, LedgerCode: "总账", AccountingBasis: "企业会计准则", BookLayer: "单体账",
			SourceKind: "标准导出", SourceRef: "总部导出", SourceLedger: "GL", SourceOrg: code,
			EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31", SourceRole: "主来源",
		})
		if err != nil {
			t.Fatal(err)
		}
		v := encode(headers + "2026-01-02,V1,1," + code + ",1001," + amount + ",0\n2026-01-02,V1,2," + code + ",6001,0," + amount + "\n")
		review, err := checks.Check(ctx, project.ID, mapping, v)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := checks.ConfirmVoucherFile(ctx, project.ID, mapping, "凭证.csv", ".csv", v, review.ReviewKey, "已核对")
		if err != nil {
			t.Fatal(err)
		}
		return mapping, saved.BatchID
	}
	mapping, voucher := saveVoucher("A", "100.24")
	saveVoucher("B", "990.00")
	good := encode(balanceHeader + "\n1001,库存现金,10,0,100.25,0,110.25,0\n9999,未核对科目,0,0,1,0,1,0\n")
	bad := encode(balanceHeader + "\n1001,库存现金,10,0,100.25,0,110.24,0\n")
	if _, err := checks.CheckBalances(ctx, project.ID, mapping, ".csv", bad); err == nil || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatalf("incorrect closing balance accepted: %v", err)
	}

	book := excelize.NewFile()
	defer book.Close()
	var cells []any
	for _, cell := range strings.Split(balanceHeader, ",") {
		cells = append(cells, cell)
	}
	values := []any{"1001", "库存现金", 10, 0, 100.25, 0, 110.25, 0}
	if err := book.SetSheetRow("Sheet1", "A1", &cells); err != nil {
		t.Fatal(err)
	}
	if err := book.SetSheetRow("Sheet1", "A2", &values); err != nil {
		t.Fatal(err)
	}
	buffer, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	xlsx, err := checks.CheckBalances(ctx, project.ID, mapping, ".xlsx", base64.StdEncoding.EncodeToString(buffer.Bytes()))
	if err != nil || xlsx.Rows != 1 {
		t.Fatalf("xlsx balance check failed: %+v, %v", xlsx, err)
	}

	review, err := checks.CheckBalances(ctx, project.ID, mapping, ".csv", good)
	if err != nil || review.Rows != 2 {
		t.Fatalf("balance check failed: %+v, %v", review, err)
	}
	if _, err := checks.ConfirmBalances(ctx, project.ID, mapping, "余额.csv", ".csv", good, "invalid"); err == nil {
		t.Fatal("unreviewed balance was accepted")
	}
	batch, err := checks.ConfirmBalances(ctx, project.ID, mapping, "余额.csv", ".csv", good, review.ReviewKey)
	if err != nil {
		t.Fatal(err)
	}
	again, err := checks.ConfirmBalances(ctx, project.ID, mapping, "重复文件.csv", ".csv", good, review.ReviewKey)
	if err != nil || again != batch {
		t.Fatalf("duplicate was not idempotent: %d, %v", again, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	checks, err = dataimport.Open(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	result, err := checks.LinkBalanceVouchers(ctx, project.ID, batch, "1001", 0)
	if err != nil || result.TotalRows != 1 || result.VoucherDebit != "100.24" ||
		result.DebitDifference != "0.01" || result.Lines[0].BatchID != voucher {
		t.Fatalf("unexpected balance reconciliation: %+v, %v", result, err)
	}
	detail, err := checks.GetVoucherDetail(ctx, project.ID, result.Lines[0].BatchID, result.Lines[0].FileLine)
	if err != nil || len(detail.Lines) != 2 {
		t.Fatalf("could not link full voucher: %+v, %v", detail, err)
	}
	empty, err := checks.LinkBalanceVouchers(ctx, project.ID, batch, "9999", 0)
	if err != nil || empty.TotalRows != 0 || empty.DebitDifference != "" {
		t.Fatalf("missing vouchers misrepresented: %+v, %v", empty, err)
	}
	if _, err := checks.LinkBalanceVouchers(ctx, other.ID, batch, "1001", 0); err == nil {
		t.Fatal("cross-project balance was exposed")
	}
}
