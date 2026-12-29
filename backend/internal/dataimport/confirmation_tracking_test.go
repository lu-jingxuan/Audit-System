package dataimport_test

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"

	"github.com/xuri/excelize/v2"
)

func TestConfirmationTracksDispatchChasesBalanceChangesAndIndependentReplyStates(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "tracking.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "收发跟踪测试", 2026)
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
	unit, err := org.Save(ctx, project.ID, 0, organization.UnitInput{Code: "HQ", Name: "示例公司", Kind: "单体公司"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const cutoff = "2026-12-31"
	batch, err := store.CreateConfirmationBatch(ctx, project.ID, "年报函证", cutoff, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddConfirmationCandidate(ctx, project.ID, batch, dataimport.ConfirmationManual{
		UnitID: unit.ID, Kind: "应收", Code: "C1", Name: "示例客户", Account: "1122", Currency: "CNY", Balance: "70000",
	}); err != nil {
		t.Fatal(err)
	}
	candidates, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{}, 0)
	if err != nil || len(candidates.Records) != 1 {
		t.Fatalf("unexpected population: %+v, %v", candidates, err)
	}
	candidate := candidates.Records[0].ID
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, []int64{candidate}, false, "选入", "", "确认余额"); err != nil {
		t.Fatal(err)
	}
	if err := store.LockConfirmationBatch(ctx, project.ID, batch); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, candidate, "", dataimport.ConfirmationVerificationInput{
		Recipient: "示例客户", Address: "测试地址", Contact: "收件人", ConfirmationDate: cutoff, Matters: "确认应收余额",
		VerifiedBy: "测试员", IndependentSource: "独立通信录", Evidence: "REF-1",
	}, true); err != nil {
		t.Fatal(err)
	}
	ids, err := store.CreateConfirmationLetters(ctx, project.ID, batch, []int64{candidate}, "auto")
	if err != nil || len(ids) != 1 {
		t.Fatalf("unexpected letters: %+v, %v", ids, err)
	}
	first := ids[0]
	reject := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q, got %v", want, err)
		}
	}
	record := func(id int64, event dataimport.ConfirmationTrackingInput) {
		t.Helper()
		event.Actor = "测试人员"
		if err := store.AddConfirmationTrackingEvent(ctx, project.ID, id, event); err != nil {
			t.Fatal(err)
		}
	}
	load := func(date string, due bool) dataimport.ConfirmationTrackingPage {
		t.Helper()
		page, err := store.ListConfirmationTracking(ctx, project.ID, batch, unit.ID, date, due, 0)
		if err != nil || page.Population != 1 {
			t.Fatalf("unexpected tracking page: %+v, %v", page, err)
		}
		return page
	}
	receive := dataimport.ConfirmationTrackingInput{Kind: "收件", Date: "2027-01-21", Actor: "经办", Channel: "邮寄回函", Evidence: "RCV-1"}
	reject(store.AddConfirmationTrackingEvent(ctx, project.ID, first, receive), "先登记寄发")
	dispatch := dataimport.ConfirmationTrackingInput{Kind: "寄发", Date: "2027-01-05", Actor: "经办",
		DueDate: "2027-01-10", Channel: "邮寄", TrackingNumber: "MAIL-1"}
	record(first, dispatch)
	reject(store.AddConfirmationTrackingEvent(ctx, project.ID, first, dispatch), "已登记寄发")
	if page := load("2027-01-09", true); page.Total != 0 {
		t.Fatalf("chase queue included a letter before due day: %+v", page)
	}
	record(first, dataimport.ConfirmationTrackingInput{Kind: "催办", Date: "2027-01-10", Note: "第一次跟进"})
	record(first, dataimport.ConfirmationTrackingInput{Kind: "催办", Date: "2027-01-11", Note: "第二次跟进"})
	if page := load("2027-01-11", true); page.Total != 1 || page.Records[0].Chases != 2 || page.SentObjects != 1 {
		t.Fatalf("repeated chase changed the population or due queue: %+v", page)
	}
	record(first, dataimport.ConfirmationTrackingInput{Kind: "退回", Date: "2027-01-11", Note: "退回待核对"})
	record(first, dataimport.ConfirmationTrackingInput{Kind: "余额变动", Date: "2027-01-11", Amount: "65000", Note: "期后核对发现差异"})
	page := load("2027-01-11", false)
	if page.Assessments != 1 || page.Records[0].ReturnedOn != "2027-01-11" || page.Records[0].Balance != "CNY 70000.00" || page.Records[0].CurrentBalance != "65000.00" ||
		page.Records[0].BalanceDifference != "-5000.00" {
		t.Fatalf("balance change replaced the original or omitted the assessment: %+v", page)
	}
	record(first, dataimport.ConfirmationTrackingInput{Kind: "评估补函", Date: "2027-01-12", Outcome: "需补发", Note: "项目组确认补发"})
	second, err := store.ReissueConfirmationLetter(ctx, project.ID, first, "tracking-test-reissue")
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Date, dispatch.DueDate, dispatch.TrackingNumber = "2027-01-13", "2027-01-20", "MAIL-2"
	record(second, dispatch)
	page = load("2027-01-20", true)
	if page.Total != 1 || page.Records[0].ID != second || page.Records[0].OriginalNumber == "" || page.Assessments != 0 {
		t.Fatalf("new dispatch did not supersede original in due queue: %+v", page)
	}
	verifyAlternativeTask(t, ctx, store, db, project.ID, other.ID, batch, first, second)
	record(second, receive)
	page = load("2027-01-21", false)
	if page.DueLetters != 0 || page.ReceivedObjects != 1 || page.Records[0].ReceivedOn == "" || page.Records[0].Match != "" || page.Records[0].Reliability != "" {
		t.Fatalf("receipt was incorrectly treated as a match or reliability evaluation: %+v", page)
	}
	record(second, dataimport.ConfirmationTrackingInput{Kind: "可靠性评价", Date: "2027-01-21", Outcome: "可靠",
		Channel: "邮寄原件", Source: "独立地址来源", Evidence: "RCV-1", Note: "核对原件和传递路径"})
	if page := load("2027-01-21", false); page.Records[0].Reliability != "可靠" || page.Records[0].Match != "" {
		t.Fatalf("reliability evaluation changed match status: %+v", page)
	}
	record(second, dataimport.ConfirmationTrackingInput{Kind: "金额核对", Date: "2027-01-22", Amount: "65000"})
	_, err = store.GetConfirmationLetter(ctx, other.ID, second)
	reject(err, "当前项目")
	reject(store.AddConfirmationTrackingEvent(ctx, other.ID, second, receive), "当前项目")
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
	page = load("2027-01-22", false)
	if page.Records[0].Match != "不符" || page.Records[0].ReplyDifference != "-5000.00" || page.Records[0].Reliability != "可靠" ||
		page.SentObjects != 1 || page.ReceivedObjects != 1 {
		t.Fatalf("independent historical states lost on reopen: %+v", page)
	}
	history, err := store.ListConfirmationTrackingEvents(ctx, project.ID, first)
	if err != nil || len(history) != 6 || history[1].Kind != "催办" || history[2].Kind != "催办" {
		t.Fatalf("original history not retained: %+v, %v", history, err)
	}
	reject(store.DeleteConfirmationBatch(ctx, project.ID, batch), "已有收发记录")
	checkConfirmationAdjustments(t, store, ctx, project.ID, other.ID, batch, second)
	if sources, err := store.ListConfirmationAlternativeSources(ctx, project.ID, batch, 0); err != nil || len(sources.Records) != 0 {
		t.Fatalf("reliably received letter should leave the alternative source list: %+v, %v", sources, err)
	}
	record(second, dataimport.ConfirmationTrackingInput{Kind: "可靠性评价", Date: "2027-01-24", Outcome: "存在疑虑",
		Channel: "转交邮件", Source: "传递路径有疑问", Evidence: "RCV-2", Note: "来源需进一步核对"})
	if sources, err := store.ListConfirmationAlternativeSources(ctx, project.ID, batch, 0); err != nil ||
		len(sources.Records) != 1 || sources.Records[0].Trigger != "回函可靠性存疑" {
		t.Fatalf("questionable reply should be eligible: %+v, %v", sources, err)
	}
}

func checkConfirmationAdjustments(t *testing.T, store *dataimport.Store, ctx context.Context, projectID, otherID, batchID, letterID int64) {
	t.Helper()
	page, err := store.ListConfirmationDifferences(ctx, projectID, batchID, false, 0)
	if err != nil || len(page.Records) != 1 {
		t.Fatalf("expected the received and mismatched letter: %+v, %v", page, err)
	}
	first := page.Records[0]
	if first.OriginalAmount != "70000.00" || first.ReplyAmount != "65000.00" ||
		first.Difference != "5000.00" || first.Remaining != "5000.00" || first.Currency != "CNY" {
		t.Fatalf("difference was not original minus reply: %+v", first)
	}
	newLine := dataimport.ConfirmationAdjustmentInput{
		Category: "时间差", Amount: "+3000", Explanation: "付款在途", Actor: "测试经办",
	}
	if err := store.AddConfirmationAdjustment(ctx, projectID, first.ID, newLine); err == nil || !strings.Contains(err.Error(), "证据") {
		t.Fatalf("an unsupported adjustment was accepted: %v", err)
	}
	newLine.Evidence = "REF-ADJ-1"
	if err := store.AddConfirmationAdjustment(ctx, otherID, first.ID, newLine); err == nil {
		t.Fatal("cross-project adjustment succeeded")
	}
	if err := store.AddConfirmationAdjustment(ctx, projectID, first.ID, newLine); err != nil {
		t.Fatal(err)
	}
	detail, err := store.GetConfirmationDifference(ctx, projectID, first.ID)
	if err != nil || detail.Summary.Explained != "3000.00" || detail.Summary.Remaining != "2000.00" {
		t.Fatalf("unexplained amount was not retained: %+v, %v", detail, err)
	}
	newLine.Amount, newLine.Category, newLine.Evidence = "-1000", "未入账", "REF-ADJ-2"
	if err := store.AddConfirmationAdjustment(ctx, projectID, first.ID, newLine); err != nil {
		t.Fatal(err)
	}
	newLine.Amount, newLine.Evidence = "5000", "REF-ADJ-3"
	if err := store.AddConfirmationAdjustment(ctx, projectID, first.ID, newLine); err != nil {
		t.Fatal(err)
	}
	detail, err = store.GetConfirmationDifference(ctx, projectID, first.ID)
	if err != nil || len(detail.Adjustments) != 3 || detail.Summary.Remaining != "-2000.00" {
		t.Fatalf("overexplained residual was hidden or clamped: %+v, %v", detail, err)
	}
	cancelled := detail.Adjustments[2].ID
	if err := store.VoidConfirmationAdjustment(ctx, projectID, first.ID, cancelled, "复核人", "录入有误"); err != nil {
		t.Fatal(err)
	}
	detail, err = store.GetConfirmationDifference(ctx, projectID, first.ID)
	if err != nil || detail.Summary.Remaining != "3000.00" || detail.Adjustments[2].VoidReason != "录入有误" {
		t.Fatalf("void should restore the amount and preserve the record: %+v, %v", detail, err)
	}
	var output bytes.Buffer
	if _, err := store.WriteConfirmationDifference(ctx, projectID, first.ID, &output); err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(&output)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	amount, err := book.GetCellValue("回函差异调节", "B13")
	rows, rowErr := book.GetRows("逐笔调节及证据")
	if err != nil || rowErr != nil || amount != "3000.00" || len(rows) != 4 ||
		rows[1][3] != "REF-ADJ-1" || rows[3][6] != "已撤销" {
		t.Fatalf("xlsx omitted remaining amount, evidence or void: %s %+v, %v %v", amount, rows, err, rowErr)
	}
	err = store.AddConfirmationTrackingEvent(ctx, projectID, letterID, dataimport.ConfirmationTrackingInput{
		Kind: "金额核对", Date: "2027-01-23", Amount: "68000", Actor: "复核人",
	})
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.ListConfirmationDifferences(ctx, projectID, batchID, false, 0)
	if err != nil || len(latest.Records) != 1 || latest.Records[0].ID == first.ID || latest.Records[0].Remaining != "2000.00" {
		t.Fatalf("newer check inherited old adjustments: %+v, %v", latest, err)
	}
	history, err := store.ListConfirmationDifferences(ctx, projectID, batchID, true, 0)
	if err != nil || len(history.Records) != 2 || !history.Records[1].Historical || history.Records[1].Remaining != "3000.00" {
		t.Fatalf("historical reconciliation was lost: %+v, %v", history, err)
	}
	if err := store.AddConfirmationAdjustment(ctx, projectID, first.ID, newLine); err == nil {
		t.Fatal("historical result accepted a new adjustment")
	}
}

func verifyAlternativeTask(t *testing.T, ctx context.Context, store *dataimport.Store, db *sql.DB, projectID, otherID, batch, oldLetter, activeLetter int64) {
	t.Helper()
	sources, err := store.ListConfirmationAlternativeSources(ctx, projectID, batch, 0)
	if err != nil || len(sources.Records) != 1 || sources.Records[0].LetterID != activeLetter || sources.Records[0].Trigger != "未回函" {
		t.Fatalf("source should use only the active dispatched letter: %+v, %v", sources, err)
	}
	input := dataimport.ConfirmationAlternativeInput{
		LetterID: oldLetter, Assertion: "存在", MustReply: true,
		ConfirmationAlternativePlan: dataimport.ConfirmationAlternativePlan{
			Cause: "多次催办未回", Procedure: "核对期后收款凭证", Assignee: "测试负责人", DueDate: "2027-02-01",
		},
	}
	if _, err := store.CreateConfirmationAlternative(ctx, projectID, batch, input); err == nil {
		t.Fatal("superseded source could create a task")
	}
	input.LetterID = activeLetter
	if _, err := store.CreateConfirmationAlternative(ctx, otherID, batch, input); err == nil {
		t.Fatal("another project could create a task")
	}
	id, err := store.CreateConfirmationAlternative(ctx, projectID, batch, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateConfirmationAlternative(ctx, projectID, batch, input); err == nil {
		t.Fatal("same assertion was planned twice for one object")
	}
	load := func() dataimport.ConfirmationAlternativeTask {
		t.Helper()
		tasks, err := store.ListConfirmationAlternativeTasks(ctx, projectID, batch, 0)
		if err != nil || len(tasks.Records) != 1 {
			t.Fatalf("unexpected task list: %+v, %v", tasks, err)
		}
		return tasks.Records[0]
	}
	task := load()
	if task.Status != "待负责人评估" || task.Uncovered != "70000.00" || task.Assignee != input.Assignee {
		t.Fatalf("must-reply task was not assigned or retained: %+v", task)
	}
	// Model a subsequent evidence module recording full coverage without closing the task.
	if _, err := db.ExecContext(ctx, "UPDATE audit_confirmation_alternative_tasks SET covered_cents = amount_cents WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	task = load()
	if task.Covered != "70000.00" || task.Uncovered != "0.00" || task.Status != "待负责人评估" {
		t.Fatalf("full alternative coverage incorrectly cleared mandatory review: %+v", task)
	}
	if err := store.AddConfirmationAlternativeReview(ctx, otherID, id, task.UpdatedAt, "测试负责人", "继续催函", "评估记录 A"); err == nil {
		t.Fatal("other project evaluated the task")
	}
	if err := store.AddConfirmationAlternativeReview(ctx, projectID, id, task.UpdatedAt, "测试负责人", "继续催函", "评估记录 A"); err != nil {
		t.Fatal(err)
	}
	reviewed := load()
	if reviewed.Status != "已评估 · 仍须回函" || reviewed.ReviewedAt == "" {
		t.Fatalf("review lifted the positive-reply requirement: %+v", reviewed)
	}
	amended := input.ConfirmationAlternativePlan
	amended.Procedure = "另核对送货单"
	if err := store.UpdateConfirmationAlternative(ctx, projectID, id, task.UpdatedAt, amended); err != nil {
		t.Fatal(err)
	}
	if err := store.AddConfirmationAlternativeReview(ctx, projectID, id, task.UpdatedAt, "测试负责人", "提交过期方案", "旧依据"); err == nil {
		t.Fatal("stale plan version was evaluated")
	}
	if after := load(); after.Status != "待负责人评估" || after.Procedure != amended.Procedure {
		t.Fatalf("changed plan kept a previous review: %+v", after)
	}
	historical, err := store.ListConfirmationAlternativeReviews(ctx, projectID, id)
	if err != nil || len(historical) != 1 || historical[0].Evidence != "评估记录 A" {
		t.Fatalf("review history was lost: %+v, %v", historical, err)
	}
}
