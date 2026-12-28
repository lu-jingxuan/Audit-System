package dataimport_test

import (
	"testing"
	"time"

	"audit-system/backend/internal/dataimport"
	"github.com/xuri/excelize/v2"
)

func TestVoucherXLSXUsesTheSameChecks(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	date := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	rows := [][]any{
		{"凭证日期", "凭证编号", "分录序号", "源核算组织", "科目编码", "借方金额", "贷方金额"},
		{date, "V1", 1, "A", "1001", 100.25, 0},
		{date, "V1", 2, "A", "6001", 0, 100.24},
	}
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := book.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	buffer, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	report, err := dataimport.CheckXLSX(t.Context(), buffer.Bytes(), dataimport.Rule{
		SourceOrganization: "A", EffectiveFrom: "2026-01-01", EffectiveTo: "2026-12-31",
	})
	if err != nil || report.Rows != 2 || report.FailedRows != 2 || report.DebitTotal != "100.25" ||
		report.CreditTotal != "100.24" || len(report.Issues) != 1 || report.Issues[0].Line != 2 {
		t.Fatalf("unexpected workbook report: %+v, %v", report, err)
	}
}
