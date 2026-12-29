package dataimport_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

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
	unusedMapping, err := org.SaveLedgerMapping(ctx, project.ID, 0, organization.LedgerMappingInput{
		UnitID: branch.ID, LedgerCode: "未用账簿", AccountingBasis: "企业会计准则", BookLayer: "单体账",
		SourceKind: "标准导出", SourceRef: "未用文件", SourceLedger: "B-UNUSED", SourceOrg: "B", SourceRole: "主来源",
		EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.DeleteUnusedLedgerMapping(ctx, other.ID, unusedMapping); err == nil {
		t.Fatal("another project removed a mapping")
	}
	if err := checks.DeleteUnusedLedgerMapping(ctx, project.ID, unusedMapping); err != nil {
		t.Fatal(err)
	}
	if err := checks.DeleteUnusedLedgerMapping(ctx, project.ID, unusedMapping); err == nil {
		t.Fatal("removed mapping still exists")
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

	if err := checks.DeleteUnusedLedgerMapping(ctx, project.ID, branchMapping); err == nil || !strings.Contains(err.Error(), "已有入库凭证") {
		t.Fatalf("mapping referenced by a voucher batch was not protected: %v", err)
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
	p13 := base64.StdEncoding.EncodeToString([]byte(headers +
		"2026-03-01,S1,1,B,1122,60000,0\n2026-03-01,S1,2,B,6001,0,50000\n2026-03-01,S1,3,B,2221,0,10000\n" +
		"2026-03-02,S2,1,B,1122,9999.99,0\n2026-03-02,S2,2,B,6001,0,9999.99\n"))
	p13Review, err := checks.Check(ctx, project.ID, branchMapping, p13)
	if err != nil || p13Review.PassedRows != 5 {
		t.Fatalf("unexpected sampling fixture: %+v, %v", p13Review, err)
	}
	if _, err := checks.ConfirmVoucherFile(ctx, project.ID, branchMapping, "P13.csv", ".csv", p13, p13Review.ReviewKey, "抽凭测试"); err != nil {
		t.Fatal(err)
	}
	criteria := dataimport.LargeSampleCriteria{UnitID: branch.ID, LedgerCode: "平行账簿", StartDate: "2026-03-01", EndDate: "2026-03-31",
		Direction: "贷方", Threshold: "10000.00", Reason: "核对大额贷方分录"}
	samplePage, err := checks.PreviewLargeSamples(ctx, project.ID, criteria, 0)
	if err != nil || samplePage.Total != 1 || samplePage.HitCount != 2 || len(samplePage.Coverage) != 1 ||
		samplePage.Coverage[0].Amount != "60000.00" || len(samplePage.Samples[0].Hits) != 2 ||
		samplePage.Samples[0].Hits[0].FileLine != 3 || samplePage.Samples[0].Hits[1].FileLine != 4 {
		t.Fatalf("threshold did not deduplicate by voucher and count only selected credit lines: %+v, %v", samplePage, err)
	}
	hit := samplePage.Samples[0]
	full, err := checks.GetVoucherDetail(ctx, project.ID, hit.BatchID, hit.Hits[0].FileLine)
	if err != nil || len(full.Lines) != 3 || full.DebitTotal != "60000.00" {
		t.Fatalf("complete voucher linkage failed: %+v, %v", full, err)
	}
	run, err := checks.SaveLargeSamples(ctx, project.ID, criteria, samplePage.Snapshot)
	if err != nil || run <= 0 {
		t.Fatalf("save sample run: %d, %v", run, err)
	}
	again, err := checks.SaveLargeSamples(ctx, project.ID, criteria, samplePage.Snapshot)
	if err != nil || again != run {
		t.Fatalf("duplicate save did not reuse the original run: %d, %v", again, err)
	}
	saved, err := checks.ListLargeSamples(ctx, project.ID, run, 0)
	if err != nil || saved.Total != 1 || saved.Samples[0].CoverageAmount != "60000.00" {
		t.Fatalf("unexpected saved sample: %+v, %v", saved, err)
	}
	id := saved.Samples[0].ID
	if saved.Samples[0].Inspection != nil {
		t.Fatal("sample without a check should remain pending")
	}
	inspection := dataimport.SampleInspection{
		FileLines: []int{full.Lines[0].FileLine, full.Lines[0].FileLine},
		Examiner:  "测试人员", Date: "2026-04-01", Steps: "核对合同、发票及记账金额",
		Conclusion: "未见差异", Evidence: []dataimport.SampleEvidence{{Kind: "合同", Reference: "HT-1", Missing: true}},
	}
	missing, err := checks.SaveSampleInspection(ctx, project.ID, run, id, inspection)
	if err != nil || missing.Status != "待补件" || len(missing.FileLines) != 1 {
		t.Fatalf("inspection should flag missing evidence and deduplicate lines: %+v, %v", missing, err)
	}
	if _, err := checks.SaveSampleInspection(ctx, project.ID, run, id, inspection); err == nil {
		t.Fatal("stale inspection could replace newer record")
	}
	if _, err := checks.SaveSampleInspection(ctx, other.ID, run, id, missing); err == nil {
		t.Fatal("other project could update inspection")
	}
	missing.FileLines = []int{999999}
	if _, err := checks.SaveSampleInspection(ctx, project.ID, run, id, missing); err == nil {
		t.Fatal("line outside the sampled voucher was accepted")
	}
	missing.FileLines = []int{full.Lines[0].FileLine}
	missing.Evidence[0].Missing = false
	completed, err := checks.SaveSampleInspection(ctx, project.ID, run, id, missing)
	if err != nil || completed.Status != "已查" {
		t.Fatalf("supplied evidence should clear missing status: %+v, %v", completed, err)
	}
	if _, err := checks.SaveLargeSampleNote(ctx, project.ID, run, id, "", "已查看，待补合同"); err != nil {
		t.Fatal(err)
	}
	if _, err := checks.SaveLargeSampleNote(ctx, project.ID, run, id, "", "过时窗口"); err == nil {
		t.Fatal("stale note update was accepted")
	}
	if _, err := checks.ListLargeSamples(ctx, other.ID, run, 0); err == nil {
		t.Fatal("other project could read the sample")
	}
	if _, err := checks.SaveLargeSamples(ctx, project.ID, criteria, "expired"); err == nil {
		t.Fatal("expired candidate snapshot was accepted")
	}
	if err := historyDB.Close(); err != nil {
		t.Fatal(err)
	}
	sampleDB, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer sampleDB.Close()
	checks, err = dataimport.Open(ctx, sampleDB)
	if err != nil {
		t.Fatal(err)
	}
	reopenedSamples, err := checks.ListLargeSamples(ctx, project.ID, run, 0)
	if err != nil || reopenedSamples.Total != 1 || reopenedSamples.Samples[0].Note != "已查看，待补合同" {
		t.Fatalf("sample notes not persisted: %+v, %v", reopenedSamples, err)
	}

	if inspection := reopenedSamples.Samples[0].Inspection; inspection == nil || inspection.Status != "已查" || inspection.Evidence[0].Reference != "HT-1" {
		t.Fatalf("inspection or evidence did not survive reopen: %+v", inspection)
	}

	randomCriteria := dataimport.RandomSampleCriteria{StartDate: "2026-02-01", EndDate: "2026-02-28",
		Seed: "9223372036854775807", Count: 10, Reason: "测试固定总体"}
	preview, err := checks.PreviewRandomSamples(ctx, project.ID, randomCriteria, 0)
	if err != nil || preview.PopulationCount != 52 || preview.Total != 10 {
		t.Fatalf("unexpected random preview: %+v, %v", preview, err)
	}
	same, err := checks.PreviewRandomSamples(ctx, project.ID, randomCriteria, 0)
	if err != nil || same.Snapshot != preview.Snapshot {
		t.Fatalf("same seed did not reproduce: %+v, %v", same, err)
	}
	keys := make(map[string]bool)
	for _, row := range preview.Samples {
		key := fmt.Sprint(row.BatchID, "/", row.VoucherDate, "/", row.VoucherNo)
		if keys[key] {
			t.Fatal("duplicate voucher in random sample")
		}
		keys[key] = true
	}
	tooLarge := randomCriteria
	tooLarge.Count = 53
	if _, err := checks.PreviewRandomSamples(ctx, project.ID, tooLarge, 0); err == nil {
		t.Fatal("oversized sample was accepted")
	}
	randomID, err := checks.SaveRandomSamples(ctx, project.ID, randomCriteria, preview.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	randomSaved, err := checks.ListLargeSamples(ctx, project.ID, randomID, 0)
	if err != nil || len(randomSaved.Samples) == 0 {
		t.Fatalf("read saved random samples: %+v, %v", randomSaved, err)
	}
	randomSample := randomSaved.Samples[0]
	inspection.FileLines = []int{randomSample.Hits[0].FileLine}
	inspection.Evidence = nil
	if record, err := checks.SaveSampleInspection(ctx, project.ID, randomID, randomSample.ID, inspection); err != nil || record.Status != "待补件" {
		t.Fatalf("record inspection for random sample: %+v, %v", record, err)
	}
	if verified, err := checks.VerifyRandomSampleRun(ctx, project.ID, randomID); err != nil || !verified {
		t.Fatalf("could not reproduce saved draw: %v, %v", verified, err)
	}
	if _, err := checks.VerifyRandomSampleRun(ctx, other.ID, randomID); err == nil {
		t.Fatal("another project could reproduce a sampling run")
	}
	marchCriteria := dataimport.RandomSampleCriteria{
		UnitID: branch.ID, LedgerCode: criteria.LedgerCode, StartDate: criteria.StartDate, EndDate: criteria.EndDate,
		Seed: "15", Count: 2, Reason: "三月随机选样",
	}
	march, err := checks.PreviewRandomSamples(ctx, project.ID, marchCriteria, 0)
	if err != nil {
		t.Fatal(err)
	}
	marchID, err := checks.SaveRandomSamples(ctx, project.ID, marchCriteria, march.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var workbook bytes.Buffer
	count, err := checks.WriteSampleWorkpapers(ctx, project.ID, []int64{run, marchID, run}, &workbook)
	if err != nil || count != 2 {
		t.Fatalf("expected 2 unique samples across 3 occurrences: %d, %v", count, err)
	}
	book, err := excelize.OpenReader(&workbook)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	listing, err := book.GetRows("抽凭清单")
	if err != nil || len(listing) != 3 {
		t.Fatalf("expected 2 listing rows plus header: %+v, %v", listing, err)
	}
	inspections, err := book.GetRows("凭证检查表")
	if err != nil || len(inspections) != len(listing) {
		t.Fatalf("expected one check row per unique sample: %+v, %v", inspections, err)
	}
	summary, err := book.GetRows("公司科目汇总")
	if err != nil || len(summary) != 4 {
		t.Fatalf("expected 3 account rows: %+v, %v", summary, err)
	}
	for i, row := range listing[1:] {
		checked := inspections[i+1]
		if row[0] != checked[0] {
			t.Fatalf("check row is missing the matching sample number: %v, %v", row, checked)
		}
		switch row[6] {
		case "S1":
			if len(row) < 12 || !strings.Contains(row[10], "贷方 60000.00") || !strings.Contains(row[11], "三月随机选样") {
				t.Fatalf("deduplication lost a source or included the debit side: %v", row)
			}
			if len(checked) < 18 || checked[9] != "已查" || checked[14] != "未见差异" || !strings.Contains(checked[17], "HT-1") {
				t.Fatalf("registered inspection and evidence were not transferred: %v", checked)
			}
		case "S2":
			if len(checked) != 10 || checked[9] != "待查" || !strings.Contains(row[3], "1122") {
				t.Fatalf("unchecked sample needs blank human fields and all random voucher accounts: %v, %v", row, checked)
			}
		default:
			t.Fatalf("unexpected voucher %q", row[6])
		}
	}
	workbook.Reset()
	if _, err := checks.WriteSampleWorkpapers(ctx, other.ID, []int64{run, marchID}, &workbook); err == nil || workbook.Len() != 0 {
		t.Fatal("another project could export the selected sample runs")
	}

	largeRuns, err := checks.ListLargeSampleRuns(ctx, project.ID)
	if err != nil || len(largeRuns) != 1 || largeRuns[0].ID != run {
		t.Fatalf("large selection list changed: %+v, %v", largeRuns, err)
	}

	if err := checks.DeleteSampleRun(ctx, other.ID, run); err == nil {
		t.Fatal("another project could delete a saved sample run")
	}
	if err := checks.DeleteSampleRun(ctx, project.ID, run); err != nil {
		t.Fatal(err)
	}
	if _, err := checks.ListLargeSamples(ctx, project.ID, run, 0); err == nil {
		t.Fatal("deleted large run is still readable")
	}
	var leftovers int
	if err := sampleDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_sample_inspections WHERE sample_id = ?", id).Scan(&leftovers); err != nil || leftovers != 0 {
		t.Fatalf("deleted run left an inspection behind: %d, %v", leftovers, err)
	}
	if voucher, err := checks.GetVoucherDetail(ctx, project.ID, hit.BatchID, hit.Hits[0].FileLine); err != nil || len(voucher.Lines) != 3 {
		t.Fatalf("deleting a sample run affected its source voucher: %+v, %v", voucher, err)
	}
	if matched, err := checks.VerifyRandomSampleRun(ctx, project.ID, marchID); err != nil || !matched {
		t.Fatalf("deleting a run affected the other run containing the same voucher: %v, %v", matched, err)
	}
	if err := checks.DeleteSampleRun(ctx, project.ID, randomID); err != nil {
		t.Fatal(err)
	}
	if _, err := checks.VerifyRandomSampleRun(ctx, project.ID, randomID); err == nil {
		t.Fatal("deleted random run is still reproducible")
	}
	randomRuns, err := checks.ListRandomSampleRuns(ctx, project.ID)
	if err != nil || len(randomRuns) != 1 || randomRuns[0].ID != marchID {
		t.Fatalf("random run index changed unexpectedly: %+v, %v", randomRuns, err)
	}
}
