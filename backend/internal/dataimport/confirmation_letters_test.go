package dataimport_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestConfirmationLettersFreezeNumberContentAndReissue(t *testing.T) {
	ctx := t.Context()
	db, err := storage.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "函件测试", 2026)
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
	for _, row := range []dataimport.ConfirmationManual{
		{UnitID: unit.ID, Kind: "银行", Code: "B1", Name: "示例银行", Account: "0001", Currency: "CNY", Balance: "500.55"},
		{UnitID: unit.ID, Kind: "应收", Code: "C1", Name: "示例客户", Account: "1122", Currency: "CNY", Balance: "80"},
		{UnitID: unit.ID, Kind: "应付", Code: "C2", Name: "未核验对象", Account: "2202", Currency: "CNY", Balance: "50"},
	} {
		if err := store.AddConfirmationCandidate(ctx, project.ID, batch, row); err != nil {
			t.Fatal(err)
		}
	}
	objects, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{}, 0)
	if err != nil || len(objects.Records) != 3 {
		t.Fatalf("unexpected population: %+v, %v", objects, err)
	}
	bank, trade, pending := objects.Records[0].ID, objects.Records[1].ID, objects.Records[2].ID
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, []int64{bank, trade, pending}, false, "选入", "", "测试"); err != nil {
		t.Fatal(err)
	}
	if err := store.LockConfirmationBatch(ctx, project.ID, batch); err != nil {
		t.Fatal(err)
	}
	input := dataimport.ConfirmationVerificationInput{
		Recipient: "示例银行", Address: "原地址 A&<路>", Contact: "联系人甲", AccountNumber: "0001", ConfirmationDate: cutoff,
		Matters: "期末账户余额", VerifiedBy: "示例核验员", IndependentSource: "内部来源证据", Evidence: "仅内部可见的编号",
	}
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, bank, "", input, true); err != nil {
		t.Fatal(err)
	}
	tradeInput := input
	tradeInput.Recipient, tradeInput.AccountNumber, tradeInput.Matters = "示例客户", "", "应收账款余额"
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, trade, "", tradeInput, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateConfirmationLetters(ctx, project.ID, batch, []int64{bank, pending}, "auto"); err == nil {
		t.Fatal("unverified candidate was accepted")
	}
	before, err := store.ListConfirmationLetters(ctx, project.ID, batch, 0)
	if err != nil || len(before.Records) != 0 {
		t.Fatalf("failed generation left a partial batch: %+v, %v", before, err)
	}
	if _, err := store.CreateConfirmationLetters(ctx, project.ID, batch, []int64{trade}, "bank"); err == nil {
		t.Fatal("wrong template accepted")
	}
	ids, err := store.CreateConfirmationLetters(ctx, project.ID, batch, []int64{bank, trade}, "auto")
	if err != nil || len(ids) != 2 {
		t.Fatalf("generate drafts: %+v, %v", ids, err)
	}
	original, err := store.GetConfirmationLetter(ctx, project.ID, ids[0])
	if err != nil || original.Number == "" || original.Snapshot.Title != "银行询证函草稿" || original.OriginalID != 0 {
		t.Fatalf("unexpected bank draft: %+v, %v", original, err)
	}
	tradeLetter, err := store.GetConfirmationLetter(ctx, project.ID, ids[1])
	if err != nil || tradeLetter.Snapshot.Title != "往来询证函草稿" || tradeLetter.Number == original.Number {
		t.Fatalf("unexpected trade draft: %+v, %v", tradeLetter, err)
	}

	var first bytes.Buffer
	if _, err := store.WriteConfirmationLetterDocx(ctx, project.ID, original.ID, &first); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(first.Bytes()), int64(first.Len()))
	if err != nil {
		t.Fatal(err)
	}
	xmlBody := ""
	for _, item := range archive.File {
		if item.Name != "word/document.xml" {
			continue
		}
		reader, err := item.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		xmlBody = string(body)
		decoder := xml.NewDecoder(bytes.NewReader(body))
		for {
			_, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("invalid Word XML: %v", err)
			}
		}
	}
	if !strings.Contains(xmlBody, original.Number) || !strings.Contains(xmlBody, "A&amp;&lt;路&gt;") ||
		!strings.Contains(xmlBody, "CNY 500.55") || strings.Contains(xmlBody, input.Evidence) {
		t.Fatalf("draft did not preserve values or exposed internal evidence: %s", xmlBody)
	}

	verified, err := store.ListConfirmationVerification(ctx, project.ID, batch, "", "已核验", 0)
	if err != nil || len(verified.Records) != 2 {
		t.Fatalf("verified rows: %+v, %v", verified, err)
	}
	input.Address = "核验后新地址"
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, bank, verified.Records[0].UpdatedAt, input, true); err != nil {
		t.Fatal(err)
	}
	same, err := store.CreateConfirmationLetters(ctx, project.ID, batch, []int64{bank}, "auto")
	if err != nil || len(same) != 1 || same[0] != original.ID {
		t.Fatalf("repeat generation renumbered the original: %+v, %v", same, err)
	}
	var reprint bytes.Buffer
	if _, err := store.WriteConfirmationLetterDocx(ctx, project.ID, original.ID, &reprint); err != nil || !bytes.Equal(reprint.Bytes(), first.Bytes()) {
		t.Fatalf("reprinted document changed after editing verification: %v", err)
	}
	reissueID, err := store.ReissueConfirmationLetter(ctx, project.ID, original.ID, "request-001")
	if err != nil || reissueID == original.ID {
		t.Fatalf("could not reissue: %d, %v", reissueID, err)
	}
	again, err := store.ReissueConfirmationLetter(ctx, project.ID, original.ID, "request-001")
	if err != nil || again != reissueID {
		t.Fatalf("retry duplicated replayed request: %d, %v", again, err)
	}
	reissued, err := store.GetConfirmationLetter(ctx, project.ID, reissueID)
	if err != nil || reissued.OriginalID != original.ID || reissued.OriginalNumber != original.Number || reissued.Number == original.Number {
		t.Fatalf("reissue did not retain original reference and independent number: %+v, %v", reissued, err)
	}
	matchedAddress := false
	for _, field := range reissued.Snapshot.Fields {
		matchedAddress = matchedAddress || field.Label == "收件地址" && field.Value == input.Address
	}
	if !matchedAddress {
		t.Fatal("reissue did not use latest verified address")
	}
	var foreign bytes.Buffer
	if _, err := store.WriteConfirmationLetterDocx(ctx, other.ID, original.ID, &foreign); err == nil || foreign.Len() != 0 {
		t.Fatal("cross-project export exposed a letter")
	}
	if err := store.DeleteConfirmationBatch(ctx, other.ID, batch); err == nil {
		t.Fatal("another project deleted the batch")
	}
	if err := store.DeleteConfirmationBatch(ctx, project.ID, batch); err != nil {
		t.Fatalf("delete locked batch with original, supplemental, and verification records: %v", err)
	}
	if _, err := store.GetConfirmationLetter(ctx, project.ID, original.ID); err == nil {
		t.Fatal("original draft was not removed")
	}
	if _, err := store.GetConfirmationLetter(ctx, project.ID, reissueID); err == nil {
		t.Fatal("supplemental draft was not removed")
	}
	if page, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{}, 0); err != nil || page.Total != 0 {
		t.Fatalf("deleted batch still has candidates: %+v, %v", page, err)
	}
	if units, err := org.List(ctx, project.ID); err != nil || len(units) != 1 || units[0].ID != unit.ID {
		t.Fatalf("batch deletion removed source organization: %+v, %v", units, err)
	}
	emptyBatch, err := store.CreateConfirmationBatch(ctx, project.ID, "误建草稿", cutoff, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteConfirmationBatch(ctx, project.ID, emptyBatch); err != nil {
		t.Fatalf("delete empty draft: %v", err)
	}
	if batches, err := store.ListConfirmationBatches(ctx, project.ID); err != nil || len(batches) != 0 {
		t.Fatalf("deleted batches still listed: %+v, %v", batches, err)
	}
}
