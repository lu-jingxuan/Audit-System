package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type workpaperSample struct {
	LargeVoucherSample
	number       string
	unitCode     string
	accounts     []string
	largeSource  []string
	randomSource []string
	checks       []workpaperCheck
}

type workpaperCheck struct {
	source string
	record SampleInspection
}

func (s *Store) collectWorkpaperSamples(ctx context.Context, projectID int64, runIDs []int64) ([]*workpaperSample, error) {
	if len(runIDs) == 0 {
		return nil, errors.New("请选择至少一份已保存清单。")
	}
	runIDs = slices.Clone(runIDs)
	slices.Sort(runIDs)
	runIDs = slices.Compact(runIDs)
	selection, err := json.Marshal(runIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, json_extract(r.criteria_json, '$.reason'),
			COALESCE(json_extract(r.criteria_json, '$.direction'), ''), x.run_id IS NOT NULL,
			i.candidate_json, k.payload, u.code,
			(SELECT MIN(l.file_line) FROM audit_voucher_lines l WHERE l.batch_id = i.batch_id
				AND l.voucher_date = json_extract(i.candidate_json, '$.voucherDate')
				AND l.voucher_no = json_extract(i.candidate_json, '$.voucherNo')),
			CASE WHEN x.run_id IS NOT NULL THEN (
				SELECT json_group_array(DISTINCT l.account_code) FROM audit_voucher_lines l WHERE l.batch_id = i.batch_id
				AND l.voucher_date = json_extract(i.candidate_json, '$.voucherDate')
				AND l.voucher_no = json_extract(i.candidate_json, '$.voucherNo')
			) ELSE '[]' END
		FROM audit_large_sample_runs r JOIN audit_large_samples i ON i.run_id = r.id
		JOIN audit_voucher_batches b ON b.id = i.batch_id AND b.project_id = r.project_id
		JOIN audit_organization_units u ON u.id = b.unit_id AND u.project_id = r.project_id
		LEFT JOIN audit_random_sample_runs x ON x.run_id = r.id
		LEFT JOIN audit_sample_inspections k ON k.sample_id = i.id
		WHERE r.project_id = ? AND r.id IN (SELECT value FROM json_each(?))
		ORDER BY r.id, i.id`, projectID, string(selection))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	samples := make(map[string]*workpaperSample)
	seenRuns := make(map[int64]bool)
	for rows.Next() {
		var runID int64
		var firstLine sql.NullInt64
		var reason, direction, candidate, randomAccounts, unitCode string
		var random bool
		var record sql.NullString
		if err := rows.Scan(&runID, &reason, &direction, &random, &candidate, &record, &unitCode, &firstLine, &randomAccounts); err != nil {
			return nil, err
		}
		seenRuns[runID] = true
		var sample LargeVoucherSample
		if err := json.Unmarshal([]byte(candidate), &sample); err != nil {
			return nil, err
		}
		if !firstLine.Valid {
			return nil, errors.New("已保存样本缺少原始凭证分录，无法生成底稿。")
		}
		number := fmt.Sprintf("B%d-L%d", sample.BatchID, firstLine.Int64)
		group := samples[number]
		if group == nil {
			group = &workpaperSample{LargeVoucherSample: sample, number: number, unitCode: unitCode}
			samples[number] = group
		}
		var accounts []string
		if err := json.Unmarshal([]byte(randomAccounts), &accounts); err != nil {
			return nil, err
		}
		source := fmt.Sprintf("#%d", runID)
		if random {
			group.randomSource = append(group.randomSource, source+" "+reason)
			source = "随机 " + source
		} else {
			for _, hit := range sample.Hits {
				accounts = append(accounts, hit.AccountCode)
			}
			group.largeSource = append(group.largeSource, source+" "+reason+" · "+direction+" "+sample.CoverageAmount)
			source = "指定 " + source
		}
		group.accounts = append(group.accounts, accounts...)
		if record.Valid {
			var check SampleInspection
			if err := json.Unmarshal([]byte(record.String), &check); err != nil {
				return nil, err
			}
			group.checks = append(group.checks, workpaperCheck{source: source, record: check})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(seenRuns) != len(runIDs) {
		return nil, errors.New("所选清单已变化或不在当前项目，请刷新后重试。")
	}
	result := make([]*workpaperSample, 0, len(samples))
	for _, sample := range samples {
		slices.Sort(sample.accounts)
		sample.accounts = slices.Compact(sample.accounts)
		result = append(result, sample)
	}
	slices.SortFunc(result, func(a, b *workpaperSample) int {
		if byUnit := strings.Compare(a.UnitName, b.UnitName); byUnit != 0 {
			return byUnit
		}
		if byAccount := slices.Compare(a.accounts, b.accounts); byAccount != 0 {
			return byAccount
		}
		return strings.Compare(a.number, b.number)
	})
	return result, nil
}

func (s *workpaperSample) status() string {
	if len(s.checks) == 0 {
		return "待查"
	}
	for _, check := range s.checks {
		switch check.record.Status {
		case "待补件", "有差异", "待确认":
			return "异常或待跟进"
		}
	}
	return "已查"
}

func (s *workpaperSample) inspectionFields() []any {
	var columns [9][]string
	for _, check := range s.checks {
		record := check.record
		lines := make([]string, 0, len(record.FileLines))
		for _, line := range record.FileLines {
			lines = append(lines, strconv.Itoa(line))
		}
		evidence := make([]string, 0, len(record.Evidence))
		for _, item := range record.Evidence {
			entry := item.Kind
			if item.Reference != "" {
				entry += " · " + item.Reference
			}
			if item.Missing {
				entry += "（待补件）"
			}
			evidence = append(evidence, entry)
		}
		if len(evidence) == 0 {
			evidence = append(evidence, "待补件")
		}
		fields := []string{strings.Join(lines, "、"), record.Steps, record.Examiner, record.Date, record.Conclusion, record.Difference, record.FollowUp, strings.Join(evidence, "\n"), record.UpdatedAt}
		for i, field := range fields {
			if field != "" {
				if len(s.checks) > 1 {
					field = check.source + " · " + field
				}
				columns[i] = append(columns[i], field)
			}
		}
	}
	result := make([]any, 0, len(columns))
	for _, values := range columns {
		result = append(result, strings.Join(values, "\n"))
	}
	return result
}

func (s *Store) WriteSampleWorkpapers(ctx context.Context, projectID int64, runIDs []int64, output io.Writer) (int, error) {
	samples, err := s.collectWorkpaperSamples(ctx, projectID, runIDs)
	if err != nil {
		return 0, err
	}
	book := excelize.NewFile()
	defer book.Close()
	const listing, checks, summary = "抽凭清单", "凭证检查表", "公司科目汇总"
	if err := book.SetSheetName("Sheet1", listing); err != nil {
		return 0, err
	}
	for _, sheet := range []string{checks, summary} {
		if _, err := book.NewSheet(sheet); err != nil {
			return 0, err
		}
	}
	headerStyle, err := book.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "374151"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"EEF2F6"}, Pattern: 1},
	})
	if err != nil {
		return 0, err
	}
	cellStyle, err := book.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}})
	if err != nil {
		return 0, err
	}
	headers := []any{"样本号", "公司", "单位编码", "科目编码", "账簿", "凭证日期", "凭证号", "导入批次", "来源文件", "检查状态"}
	tables := []struct {
		name    string
		headers []any
		widths  []float64
	}{
		{listing, append(slices.Clone(headers), "指定选取原因及口径金额", "随机选取原因"), []float64{16, 25, 14, 23, 18, 14, 14, 12, 28, 19, 40, 34}},
		{checks, append(slices.Clone(headers), "关联文件行", "检查步骤", "执行人", "检查日期", "检查结论", "差异说明", "后续行动", "证据索引", "检查记录版本"), []float64{16, 25, 14, 23, 18, 14, 14, 12, 28, 19, 18, 35, 16, 16, 20, 32, 32, 42, 34}},
		{summary, []any{"公司", "单位编码", "科目编码", "已查", "待查", "异常或待跟进", "样本数"}, []float64{25, 14, 18, 12, 12, 19, 12}},
	}
	for _, table := range tables {
		if err := book.SetSheetRow(table.name, "A1", &table.headers); err != nil {
			return 0, err
		}
		for index, width := range table.widths {
			column, err := excelize.ColumnNumberToName(index + 1)
			if err != nil {
				return 0, err
			}
			if err := book.SetColWidth(table.name, column, column, width); err != nil {
				return 0, err
			}
		}
		last, err := excelize.CoordinatesToCellName(len(table.headers), 1)
		if err != nil {
			return 0, err
		}
		if err := book.SetCellStyle(table.name, "A1", last, headerStyle); err != nil {
			return 0, err
		}
		if err := book.SetPanes(table.name, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
			return 0, err
		}
	}

	type summaryKey struct{ unit, unitCode, account string }
	type counts struct{ checked, pending, followUp int }
	totals := make(map[summaryKey]counts)
	for i, sample := range samples {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		status := sample.status()
		base := []any{sample.number, sample.UnitName, sample.unitCode, strings.Join(sample.accounts, "、"),
			sample.LedgerCode, sample.VoucherDate, sample.VoucherNo, sample.BatchID, sample.FileName, status}
		row := "A" + strconv.Itoa(i+2)
		listRow := append(slices.Clone(base), strings.Join(sample.largeSource, "\n"), strings.Join(sample.randomSource, "\n"))
		checkRow := append(base, sample.inspectionFields()...)
		if err := book.SetSheetRow(listing, row, &listRow); err != nil {
			return 0, err
		}
		if err := book.SetSheetRow(checks, row, &checkRow); err != nil {
			return 0, err
		}
		for _, account := range sample.accounts {
			key := summaryKey{sample.UnitName, sample.unitCode, account}
			count := totals[key]
			switch status {
			case "已查":
				count.checked++
			case "待查":
				count.pending++
			default:
				count.followUp++
			}
			totals[key] = count
		}
	}

	keys := make([]summaryKey, 0, len(totals))
	for key := range totals {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b summaryKey) int {
		if byUnit := strings.Compare(a.unit, b.unit); byUnit != 0 {
			return byUnit
		}
		if byCode := strings.Compare(a.unitCode, b.unitCode); byCode != 0 {
			return byCode
		}
		return strings.Compare(a.account, b.account)
	})
	for i, key := range keys {
		count := totals[key]
		row := []any{key.unit, key.unitCode, key.account, count.checked, count.pending, count.followUp, count.checked + count.pending + count.followUp}
		if err := book.SetSheetRow(summary, "A"+strconv.Itoa(i+2), &row); err != nil {
			return 0, err
		}
	}
	for i, count := range []int{len(samples), len(samples), len(keys)} {
		table := tables[i]
		if count == 0 {
			continue
		}
		last, err := excelize.CoordinatesToCellName(len(table.headers), count+1)
		if err != nil {
			return 0, err
		}
		if err := book.SetCellStyle(table.name, "A2", last, cellStyle); err != nil {
			return 0, err
		}
		if err := book.AutoFilter(table.name, "A1:"+last, nil); err != nil {
			return 0, err
		}
	}
	return len(samples), book.Write(output)
}
