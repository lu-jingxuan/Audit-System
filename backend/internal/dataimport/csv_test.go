package dataimport_test

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

const headers = "凭证日期,凭证编号,分录序号,源核算组织,科目编码,借方金额,贷方金额\n"

func TestCSVChecksIndividualVoucherAndKeepsUnassignedRows(t *testing.T) {
	contents := "\ufeff" + headers +
		"2026-01-01,V1,1,A,1001,100.00,0\n2026-01-01,V1,2,A,6001,0,100.00\n" +
		"2026-01-02,V2,1,A,1001,2.01,0\n2026-01-02,V2,2,A,6001,0,2.00\n" +
		"2026-01-03,V3,1,A,1001,2.00,0\n2026-01-03,V3,2,A,6001,0,2.01\n" +
		"2026-01-04,V4,1,B,1001,5,0\n2026-01-04,V4,2,A,6001,0,5\n"
	rule := dataimport.Rule{SourceOrganization: "A", EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31"}
	report, err := dataimport.CheckCSV(t.Context(), []byte(contents), rule)
	if err != nil {
		t.Fatal(err)
	}
	if report.Rows != 8 || report.PassedRows != 2 || report.FailedRows != 6 || report.UnassignedRows != 1 ||
		report.DebitTotal != "109.01" || report.CreditTotal != "109.01" {
		t.Fatalf("unexpected report: %+v", report)
	}
	for _, voucher := range []string{"V2", "V3"} {
		found := false
		for _, issue := range report.Issues {
			found = found || (issue.Voucher == voucher && strings.Contains(issue.Reason, "借贷不平"))
		}
		if !found {
			t.Fatalf("missing voucher-level discrepancy for %s: %+v", voucher, report.Issues)
		}
	}

	badRows := headers + "2026-01-02,V5,1,A,1001,1.00,\n2026-01-02,V5,1,A,6001,0,1.00\n"
	bad, err := dataimport.CheckCSV(t.Context(), []byte(badRows), rule)
	if err != nil || bad.PassedRows != 0 || !strings.Contains(bad.Issues[0].Reason, "零请填写 0") ||
		!strings.Contains(bad.Issues[1].Reason, "分录序号重复") {
		t.Fatalf("unexpected missing amount or duplicate-line result: %+v, %v", bad, err)
	}
}

func TestCSVFingerprintPersistsAndRequiresCurrentPrimaryMapping(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "csv-checks.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	projectsStore, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projectsStore.Create(ctx, "甲集团", 2026)
	if err != nil {
		t.Fatal(err)
	}
	other, err := projectsStore.Create(ctx, "乙集团", 2026)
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
	input := organization.LedgerMappingInput{
		UnitID: unit.ID, LedgerCode: "总账", AccountingBasis: "企业会计准则", BookLayer: "单体账",
		SourceKind: "标准导出", SourceRef: "标准导出 A", SourceLedger: "001", SourceOrg: "A",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31", SourceRole: "主来源",
	}
	primary, err := org.SaveLedgerMapping(ctx, project.ID, 0, input)
	if err != nil {
		t.Fatal(err)
	}
	input.SourceRole, input.SourceRef = "备选来源", "标准导出 B"
	backup, err := org.SaveLedgerMapping(ctx, project.ID, 0, input)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(headers +
		"2026-01-01,V1,1,A,1001,1,0\n2026-01-01,V1,2,A,6001,0,1\n"))
	if _, err := checks.Check(ctx, other.ID, primary, encoded); err == nil {
		t.Fatal("cross-project mapping was accepted")
	}
	if _, err := checks.Check(ctx, project.ID, backup, encoded); err == nil {
		t.Fatal("backup mapping was accepted")
	}
	first, err := checks.Check(ctx, project.ID, primary, encoded)
	if err != nil || first.DuplicateFile || first.PassedRows != 2 {
		t.Fatalf("unexpected first check: %+v, %v", first, err)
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
	second, err := checks.Check(ctx, project.ID, primary, encoded)
	if err != nil || !second.DuplicateFile || second.PassedRows != 2 {
		t.Fatalf("unexpected check after reopening: %+v, %v", second, err)
	}
	var fingerprints int
	if err := reopened.QueryRowContext(ctx, "SELECT count(*) FROM audit_csv_checks").Scan(&fingerprints); err != nil || fingerprints != 1 {
		t.Fatalf("expected one fingerprint, got %d: %v", fingerprints, err)
	}

	firstBatch, err := checks.ConfirmVoucherFile(ctx, project.ID, primary, "凭证.csv", ".csv", encoded, second.ReviewKey, "已和导出文件核对")
	if err != nil || firstBatch.Duplicate || firstBatch.BatchID <= 0 {
		t.Fatalf("unexpected import: %+v, %v", firstBatch, err)
	}
	retry, err := checks.ConfirmVoucherFile(ctx, project.ID, primary, "同一文件.csv", ".csv", encoded, second.ReviewKey, "重复确认")
	if err != nil || !retry.Duplicate || retry.BatchID != firstBatch.BatchID {
		t.Fatalf("unexpected retry: %+v, %v", retry, err)
	}
	if _, err = checks.ConfirmVoucherFile(ctx, project.ID, primary, "未复核.csv", ".csv", encoded, "bad-key", "已核对"); err == nil {
		t.Fatal("an invalid review key was accepted")
	}

	overlap := base64.StdEncoding.EncodeToString([]byte(headers +
		"2026-01-01,V2,1,A,1001,2,0\n2026-01-01,V2,2,A,6001,0,2\n" +
		"2026-01-01,V1,1,A,1001,3,0\n2026-01-01,V1,2,A,6001,0,3\n"))
	review, err := checks.Check(ctx, project.ID, primary, overlap)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = checks.ConfirmVoucherFile(ctx, project.ID, primary, "有重叠.csv", ".csv", overlap, review.ReviewKey, "已核对"); err == nil ||
		!strings.Contains(err.Error(), "本次未导入") {
		t.Fatalf("expected overlapping voucher rejection: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	finalDB, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer finalDB.Close()
	checks, err = dataimport.Open(ctx, finalDB)
	if err != nil {
		t.Fatal(err)
	}
	batches, err := checks.ListVoucherBatches(ctx, project.ID)
	if err != nil || len(batches) != 1 || batches[0].ApprovalReason != "已和导出文件核对" {
		t.Fatalf("unexpected active batches: %+v, %v", batches, err)
	}
	lines, err := checks.ListVoucherLines(ctx, project.ID, firstBatch.BatchID, 0)
	if err != nil || len(lines) != 2 || lines[0].FileLine != 2 || lines[0].Debit != "1.00" {
		t.Fatalf("unexpected saved voucher lines: %+v, %v", lines, err)
	}
	lines, err = checks.ListVoucherLines(ctx, other.ID, firstBatch.BatchID, 0)
	if err != nil || len(lines) != 0 {
		t.Fatalf("cross-project voucher query returned: %+v, %v", lines, err)
	}
	// The first voucher spans two list pages. The same number is also reused
	// on a different date inside the batch, and earlier in another batch.
	var longFile strings.Builder
	longFile.WriteString(headers)
	longFile.WriteString("2026-02-01,V1,1,A,1001,99.99,0\n")
	for i := 2; i <= 50; i++ {
		fmt.Fprintf(&longFile, "2026-02-01,V%d,1,A,1001,1,0\n2026-02-01,V%d,2,A,6001,0,1\n", i, i)
	}
	longFile.WriteString("2026-02-02,V1,1,A,1001,7,0\n2026-02-02,V1,2,A,6001,0,7\n")
	longFile.WriteString("2026-02-01,V1,2,A,6001,0,99.99\n")
	longEncoded := base64.StdEncoding.EncodeToString([]byte(longFile.String()))
	longReview, err := checks.Check(ctx, project.ID, primary, longEncoded)
	if err != nil || longReview.PassedRows != 102 {
		t.Fatalf("unexpected long batch review: %+v, %v", longReview, err)
	}
	longBatch, err := checks.ConfirmVoucherFile(ctx, project.ID, primary, "分页联查测试.csv", ".csv", longEncoded, longReview.ReviewKey, "核对文件")
	if err != nil {
		t.Fatal(err)
	}
	page, err := checks.ListVoucherLines(ctx, project.ID, longBatch.BatchID, 100)
	if err != nil || len(page) != 2 || page[1].FileLine != 103 {
		t.Fatalf("expected target on second page: %+v, %v", page, err)
	}
	detail, err := checks.GetVoucherDetail(ctx, project.ID, longBatch.BatchID, page[1].FileLine)
	if err != nil || detail.VoucherDate != "2026-02-01" || detail.VoucherNo != "V1" ||
		len(detail.Lines) != 2 || detail.Lines[0].FileLine != 2 || detail.Lines[1].FileLine != 103 ||
		detail.DebitTotal != "99.99" || detail.CreditTotal != "99.99" {
		t.Fatalf("unexpected complete voucher: %+v, %v", detail, err)
	}
	sameNumber, err := checks.GetVoucherDetail(ctx, project.ID, longBatch.BatchID, 101)
	if err != nil || sameNumber.VoucherDate != "2026-02-02" || len(sameNumber.Lines) != 2 || sameNumber.DebitTotal != "7.00" {
		t.Fatalf("same number was not separated by date: %+v, %v", sameNumber, err)
	}
	previous, err := checks.GetVoucherDetail(ctx, project.ID, firstBatch.BatchID, 2)
	if err != nil || previous.DebitTotal != "1.00" || previous.VoucherNo != "V1" {
		t.Fatalf("same number was not separated by batch: %+v, %v", previous, err)
	}
	if _, err := checks.GetVoucherDetail(ctx, other.ID, longBatch.BatchID, 103); err == nil {
		t.Fatal("another project could open the voucher")
	}
	if _, err := checks.GetVoucherDetail(ctx, project.ID, longBatch.BatchID, 999); err == nil {
		t.Fatal("nonexistent row unexpectedly resolved")
	}
	withIssues := base64.StdEncoding.EncodeToString([]byte(headers +
		"2026-01-01,V3,1,A,1001,1.01,0\n2026-01-01,V3,2,A,6001,0,1.00\n" +
		"2026-01-01,V4,1,OTHER,1001,1,0\n"))
	if _, err = checks.CheckNamedVoucherFile(ctx, project.ID, primary, "异常文件.csv", ".csv", withIssues); err != nil {
		t.Fatal(err)
	}
	if _, err = checks.CheckNamedVoucherFile(ctx, project.ID, primary, "缺列.csv", ".csv",
		base64.StdEncoding.EncodeToString([]byte("错误表头\n"))); err == nil {
		t.Fatal("missing columns were accepted")
	}
	if err := finalDB.Close(); err != nil {
		t.Fatal(err)
	}
	historyDB, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer historyDB.Close()
	checks, err = dataimport.Open(ctx, historyDB)
	if err != nil {
		t.Fatal(err)
	}
	history, err := checks.ListVoucherChecks(ctx, project.ID, 0)
	if err != nil || len(history.Records) != 2 || history.HasMore {
		t.Fatalf("unexpected check history: %+v, %v", history, err)
	}
	if history.Records[0].FileName != "缺列.csv" || !strings.Contains(history.Records[0].Problem, "缺少必填列") {
		t.Fatalf("failed attempt was not recorded: %+v", history.Records[0])
	}
	savedCheck := history.Records[1]
	if savedCheck.FileName != "异常文件.csv" || savedCheck.UnitName != "甲公司" ||
		savedCheck.Report.UnassignedRows != 1 || savedCheck.Report.FailedRows != 3 ||
		savedCheck.Report.ReviewKey != "" || len(savedCheck.Report.Issues) != 2 {
		t.Fatalf("incomplete restored check: %+v", savedCheck)
	}
	otherHistory, err := checks.ListVoucherChecks(ctx, other.ID, 0)
	if err != nil || len(otherHistory.Records) != 0 {
		t.Fatalf("other project unexpectedly has check history: %+v, %v", otherHistory, err)
	}
	org, err = organization.Open(ctx, historyDB)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := org.Save(ctx, project.ID, 0, organization.UnitInput{Code: "B", Name: "乙公司", Kind: "单体公司"})
	if err != nil {
		t.Fatal(err)
	}
	branchMapping, err := org.SaveLedgerMapping(ctx, project.ID, 0, organization.LedgerMappingInput{
		UnitID: branch.ID, LedgerCode: "平行账簿", AccountingBasis: "企业会计准则", BookLayer: "单体账",
		SourceKind: "标准导出", SourceRef: "分部文件", SourceLedger: "B-GL", SourceOrg: "B", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	branchFile := base64.StdEncoding.EncodeToString([]byte(strings.TrimSuffix(headers, "\n") + ",摘要\n" +
		"2026-02-02,V1,1,B,1001,50.32,0,Target 100%\n" +
		"2026-02-02,V1,2,B,6001,0,50.32,Target 100x\n"))
	branchReview, err := checks.Check(ctx, project.ID, branchMapping, branchFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = checks.ConfirmVoucherFile(ctx, project.ID, branchMapping, "分部凭证.csv", ".csv", branchFile, branchReview.ReviewKey, "来源已核对"); err != nil {
		t.Fatal(err)
	}

	february := dataimport.VoucherFilter{StartDate: "2026-02-01", EndDate: "2026-02-28"}
	search, err := checks.SearchVouchers(ctx, project.ID, february, 100)
	if err != nil || search.Total != 104 || len(search.Rows) != 4 || len(search.Summary) != 2 {
		t.Fatalf("unexpected full search and page: %+v, %v", search, err)
	}
	wantTotals := map[string]string{"甲公司": "155.99", "乙公司": "50.32"}
	for _, row := range search.Summary {
		if row.DebitTotal != wantTotals[row.UnitName] || row.CreditTotal != wantTotals[row.UnitName] {
			t.Fatalf("summary must cover all pages independently per unit: %+v", row)
		}
	}
	combined := dataimport.VoucherFilter{
		UnitID: branch.ID, LedgerCode: "平行", StartDate: "2026-02-02", EndDate: "2026-02-02",
		AccountCode: "1001", VoucherNo: "V1", Summary: "target 100%", AmountFrom: "50.32", AmountTo: "50.32",
	}
	matched, err := checks.SearchVouchers(ctx, project.ID, combined, 0)
	if err != nil || matched.Total != 1 || len(matched.Rows) != 1 || matched.Rows[0].UnitName != "乙公司" || matched.Summary[0].CreditTotal != "0.00" {
		t.Fatalf("combined filters did not identify exactly one row: %+v, %v", matched, err)
	}
	voucher, err := checks.GetVoucherDetail(ctx, project.ID, matched.Rows[0].BatchID, matched.Rows[0].FileLine)
	if err != nil || len(voucher.Lines) != 2 || voucher.DebitTotal != "50.32" {
		t.Fatalf("search result did not resolve the complete voucher: %+v, %v", voucher, err)
	}
	combined.AmountFrom, combined.AmountTo = "50.33", "55"
	excluded, err := checks.SearchVouchers(ctx, project.ID, combined, 0)
	if err != nil || excluded.Total != 0 {
		t.Fatalf("search amount bounds ignored cents: %+v, %v", excluded, err)
	}
	if _, err = checks.SearchVouchers(ctx, project.ID, dataimport.VoucherFilter{AmountFrom: "-1"}, 0); err == nil {
		t.Fatal("negative amount bound was accepted")
	}
	isolated, err := checks.SearchVouchers(ctx, other.ID, february, 0)
	if err != nil || isolated.Total != 0 {
		t.Fatalf("other project unexpectedly has voucher search results: %+v, %v", isolated, err)
	}

}
