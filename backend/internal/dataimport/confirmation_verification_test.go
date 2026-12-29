package dataimport_test

import (
	"path/filepath"
	"strings"
	"testing"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

func TestConfirmationVerificationDraftDuplicatesAndApproval(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "verification.sqlite3")
	db, err := storage.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := projects.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	project, err := catalog.Create(ctx, "核验测试", 2026)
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
	store, err := dataimport.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const date = "2026-12-31"
	batch, err := store.CreateConfirmationBatch(ctx, project.ID, "银行函证批次", date, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %q, got %v", want, err)
		}
	}
	_, err = store.ListConfirmationVerification(ctx, project.ID, batch, "", "", 0)
	reject(err, "锁定")
	for _, account := range []string{"0001", "0002", "0003"} {
		err := store.AddConfirmationCandidate(ctx, project.ID, batch, dataimport.ConfirmationManual{
			UnitID: unit.ID, Kind: "银行", Code: "B01", Name: "示例银行", Account: account, Currency: "CNY", Balance: "500",
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	selection, err := store.ListConfirmationCandidates(ctx, project.ID, batch, dataimport.ConfirmationFilter{}, 0)
	if err != nil || len(selection.Records) != 3 {
		t.Fatalf("unexpected candidates: %+v, %v", selection, err)
	}
	a, b, excluded := selection.Records[0].ID, selection.Records[1].ID, selection.Records[2].ID
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, []int64{a, b}, false, "选入", "", "确认余额"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetConfirmationDecision(ctx, project.ID, batch, []int64{excluded}, false, "排除", "", "本批不涉及"); err != nil {
		t.Fatal(err)
	}
	if err := store.LockConfirmationBatch(ctx, project.ID, batch); err != nil {
		t.Fatal(err)
	}
	load := func() dataimport.ConfirmationVerificationPage {
		t.Helper()
		page, err := store.ListConfirmationVerification(ctx, project.ID, batch, "", "", 0)
		if err != nil || page.Population != 2 || len(page.Records) != 2 {
			t.Fatalf("unexpected verification list: %+v, %v", page, err)
		}
		return page
	}
	initial := load()
	if initial.Records[0].Fields.AccountNumber != "0001" || initial.Records[0].Fields.ConfirmationDate != date ||
		initial.Records[0].Status != "待核验" || initial.Missing != 2 {
		t.Fatalf("opening facts not prefilled: %+v", initial)
	}
	fields := dataimport.ConfirmationVerificationInput{
		Recipient: "示例银行", Address: "注册地址", Contact: "联系人", AccountNumber: "00-01",
		ConfirmationDate: date, Matters: "期末银行账户余额", VerifiedBy: "复核人",
		IndependentSource: "核验银行公开资料", Evidence: "BANK-REF-1",
	}
	missing := fields
	missing.Address, missing.Evidence = "", ""
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, a, "", missing, false); err != nil {
		t.Fatal(err)
	}
	afterDraft := load()
	firstVersion := afterDraft.Records[0].UpdatedAt
	if firstVersion == "" || afterDraft.Records[0].Status != "缺项" || afterDraft.Records[0].VerifiedAt != "" {
		t.Fatalf("incomplete draft was not preserved correctly: %+v", afterDraft)
	}
	reject(store.SaveConfirmationVerification(ctx, project.ID, batch, a, firstVersion, missing, true), "地址")
	reject(store.SaveConfirmationVerification(ctx, project.ID, batch, a, "", fields, true), "已更新")
	reject(store.SaveConfirmationVerification(ctx, project.ID, batch, excluded, "", fields, true), "选入对象")
	reject(store.SaveConfirmationVerification(ctx, other.ID, batch, a, firstVersion, fields, true), "当前项目")
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, a, firstVersion, fields, true); err != nil {
		t.Fatal(err)
	}
	duplicate := fields
	duplicate.AccountNumber = "0001"
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, b, "", duplicate, false); err != nil {
		t.Fatal(err)
	}
	duplicates := load()
	if duplicates.Duplicates != 2 || duplicates.Verified != 0 || len(duplicates.Records[0].Duplicates) != 1 {
		t.Fatalf("shared verified bank account was not flagged: %+v", duplicates)
	}
	versionB := duplicates.Records[1].UpdatedAt
	reject(store.SaveConfirmationVerification(ctx, project.ID, batch, b, versionB, duplicate, true), "银行账号")
	separate := duplicate
	separate.AccountNumber, separate.Evidence = "0002", "BANK-REF-2"
	if err := store.SaveConfirmationVerification(ctx, project.ID, batch, b, versionB, separate, true); err != nil {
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
	final := load()
	if final.Verified != 2 || final.Missing != 0 || final.Duplicates != 0 ||
		final.Records[0].Fields.Evidence != "BANK-REF-1" || final.Records[1].Fields.Evidence != "BANK-REF-2" {
		t.Fatalf("separate verified accounts or evidence lost after reopening: %+v", final)
	}
}
