package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strconv"

	"github.com/xuri/excelize/v2"
)

func (s *Store) WriteOpeningCarryover(ctx context.Context, projectID, id int64, category string, output io.Writer) (int, error) {
	if category != carryoverConfirmed && category != carryoverEstimate {
		return 0, errors.New("请选择导出指定匹配或 FIFO 估算。")
	}
	var run CarryoverRun
	err := s.db.QueryRowContext(ctx, `
		SELECT unit_name, ledger, basis, layer, audit_year, file_name, saved_at, assumption
		FROM audit_opening_carryover_runs WHERE project_id = ? AND id = ?`, projectID, id).
		Scan(&run.UnitName, &run.Ledger, &run.Basis, &run.Layer, &run.AuditYear, &run.FileName, &run.SavedAt, &run.Assumption)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("当前项目中找不到该期初衔接记录。")
	}
	if err != nil {
		return 0, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT row.payload FROM audit_opening_carryover_rows row JOIN audit_opening_carryover_runs run ON run.id = row.run_id
		WHERE run.project_id = ? AND run.id = ? AND row.row_type = ? ORDER BY row.row_number`, projectID, id, category)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	book := excelize.NewFile()
	defer book.Close()
	if err := book.SetSheetName("Sheet1", category); err != nil {
		return 0, err
	}
	const metadata = "衔接依据"
	if _, err := book.NewSheet(metadata); err != nil {
		return 0, err
	}
	metadataRows := [][]any{
		{"核对类别", category}, {"单位", run.UnitName}, {"账簿", run.Ledger}, {"会计基础", run.Basis}, {"账套层级", run.Layer},
		{"审计年度", run.AuditYear}, {"来源文件", run.FileName}, {"保存时间", run.SavedAt},
	}
	if category == carryoverEstimate {
		metadataRows = append(metadataRows, []any{"推算规则", "按上年原始日期由早到晚，日期相同按文件行号"}, []any{"确认依据", run.Assumption})
	}
	for i, row := range metadataRows {
		if err := book.SetSheetRow(metadata, "A"+strconv.Itoa(i+1), &row); err != nil {
			return 0, err
		}
	}
	if err := book.SetColWidth(metadata, "A", "A", 18); err != nil {
		return 0, err
	}
	if err := book.SetColWidth(metadata, "B", "B", 55); err != nil {
		return 0, err
	}
	headers := []any{"往来类型", "科目编码", "客商编码", "客商名称", "币种", "上年单据", "上年文件行", "本年单据", "本年文件行", "原始日期", "金额"}
	if err := book.SetSheetRow(category, "A1", &headers); err != nil {
		return 0, err
	}
	if err := book.SetColWidth(category, "A", "K", 17); err != nil {
		return 0, err
	}
	if err := book.SetColWidth(category, "D", "D", 26); err != nil {
		return 0, err
	}
	headerStyle, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"EEF2F6"}, Pattern: 1}})
	if err != nil {
		return 0, err
	}
	if err := book.SetCellStyle(category, "A1", "K1", headerStyle); err != nil {
		return 0, err
	}
	if err := book.SetPanes(category, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return 0, err
	}
	count := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return 0, err
		}
		var line CarryoverLine
		if err := json.Unmarshal([]byte(payload), &line); err != nil {
			return 0, err
		}
		count++
		row := []any{line.Kind, line.Account, line.Code, line.Name, line.Currency, line.PreviousNumber, line.PreviousLine,
			line.OpeningNumber, line.OpeningLine, line.OriginalDate, line.Amount}
		if err := book.SetSheetRow(category, "A"+strconv.Itoa(count+1), &row); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, errors.New("该类别没有可导出的衔接明细。")
	}
	return count, book.Write(output)
}
