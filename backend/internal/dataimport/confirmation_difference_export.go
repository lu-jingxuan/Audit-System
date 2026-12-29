package dataimport

import (
	"context"
	"io"
	"strconv"

	"github.com/xuri/excelize/v2"
)

func (s *Store) WriteConfirmationDifference(ctx context.Context, projectID, matchID int64, output io.Writer) (int, error) {
	detail, err := s.GetConfirmationDifference(ctx, projectID, matchID)
	if err != nil {
		return 0, err
	}
	f := detail.Summary
	book := excelize.NewFile()
	defer book.Close()
	const summary, entries = "回函差异调节", "逐笔调节及证据"
	if err := book.SetSheetName("Sheet1", summary); err != nil {
		return 0, err
	}
	if _, err := book.NewSheet(entries); err != nil {
		return 0, err
	}
	version := "当前核对"
	if f.Historical {
		version = "历史核对"
	}
	metadata := [][]any{
		{"函号", f.Number}, {"被审计单位", f.UnitName}, {"函证对象", f.Recipient}, {"币种", f.Currency},
		{"收件日期", f.ReceivedOn}, {"回函证据", f.ReceiptEvidence}, {"金额核对日期", f.MatchDate}, {"核对版本", version},
		{"发函金额", f.OriginalAmount}, {"回函金额", f.ReplyAmount}, {"原始差额（发函减回函）", f.Difference},
		{"已解释金额", f.Explained}, {"未解释差额", f.Remaining},
	}
	for i, row := range metadata {
		if err := book.SetSheetRow(summary, "A"+strconv.Itoa(i+1), &row); err != nil {
			return 0, err
		}
	}
	headers := []any{"类型", "有符号调节金额", "差异说明", "证据编号或位置", "经办人", "登记时间", "状态", "撤销人", "撤销原因", "撤销时间"}
	if err := book.SetSheetRow(entries, "A1", &headers); err != nil {
		return 0, err
	}
	for i, item := range detail.Adjustments {
		state := "有效"
		if item.VoidedAt != "" {
			state = "已撤销"
		}
		row := []any{item.Category, item.Amount, item.Explanation, item.Evidence, item.Actor, item.CreatedAt, state, item.VoidedBy, item.VoidReason, item.VoidedAt}
		if err := book.SetSheetRow(entries, "A"+strconv.Itoa(i+2), &row); err != nil {
			return 0, err
		}
	}
	headerStyle, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"EEF2F6"}, Pattern: 1}})
	if err != nil {
		return 0, err
	}
	if err := book.SetCellStyle(entries, "A1", "J1", headerStyle); err != nil {
		return 0, err
	}
	if err := book.SetCellStyle(summary, "A13", "B13", headerStyle); err != nil {
		return 0, err
	}
	if err := book.SetPanes(entries, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return 0, err
	}
	for _, width := range []struct {
		sheet, start, end string
		width             float64
	}{{summary, "A", "A", 28}, {summary, "B", "B", 52}, {entries, "A", "J", 18}, {entries, "C", "D", 40}, {entries, "F", "F", 35},
		{entries, "I", "I", 32}, {entries, "J", "J", 35}} {
		if err := book.SetColWidth(width.sheet, width.start, width.end, width.width); err != nil {
			return 0, err
		}
	}
	return 1, book.Write(output)
}
