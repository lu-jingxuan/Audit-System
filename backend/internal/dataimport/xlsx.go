package dataimport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

func CheckXLSX(ctx context.Context, contents []byte, rule Rule) (Report, error) {
	return checkXLSX(ctx, contents, rule, nil)
}

func checkXLSX(ctx context.Context, contents []byte, rule Rule, sink func(VoucherLine)) (Report, error) {
	if len(contents) == 0 || len(contents) > MaxCSVSize {
		return Report{}, errors.New("请选择非空且不超过 10 MB 的 XLSX 文件。")
	}
	book, err := excelize.OpenReader(bytes.NewReader(contents), excelize.Options{
		RawCellValue: true, UnzipSizeLimit: 128 << 20, UnzipXMLSizeLimit: 8 << 20,
	})
	if err != nil {
		return Report{}, errors.New("无法打开 XLSX 文件，请检查文件格式、加密或解压大小。")
	}
	defer book.Close()

	sheet := book.GetSheetName(0)
	if sheet == "" {
		return Report{}, errors.New("XLSX 中没有可读取的工作表。")
	}
	rows, err := book.Rows(sheet)
	if err != nil {
		return Report{}, errors.New("无法读取 XLSX 首个工作表。")
	}
	defer rows.Close()
	if !rows.Next() {
		return Report{}, errors.New("XLSX 首个工作表没有表头。")
	}
	header, err := rows.Columns()
	if err != nil {
		return Report{}, errors.New("无法读取 XLSX 表头。")
	}
	dateColumn := -1
	for i, column := range header {
		if strings.TrimSpace(column) == "凭证日期" {
			dateColumn = i
			break
		}
	}
	settings, err := book.GetWorkbookProps()
	if err != nil {
		return Report{}, errors.New("无法读取 XLSX 日期设置。")
	}
	date1904 := settings.Date1904 != nil && *settings.Date1904

	line := 1
	next := func() ([]string, int, error) {
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return nil, line, err
			}
			line++
			row, err := rows.Columns()
			if err != nil {
				return nil, line, fmt.Errorf("XLSX 第 %d 行无法读取。", line)
			}
			notEmpty := false
			for _, cell := range row {
				if strings.TrimSpace(cell) != "" {
					notEmpty = true
					break
				}
			}
			if !notEmpty {
				continue
			}
			if len(row) < len(header) {
				row = append(row, make([]string, len(header)-len(row))...)
			}
			if dateColumn >= 0 {
				if serial, err := strconv.ParseFloat(row[dateColumn], 64); err == nil && serial >= 0 && serial < 3000000 {
					if date, err := excelize.ExcelDateToTime(serial, date1904); err == nil {
						row[dateColumn] = date.Format(time.DateOnly)
					}
				}
			}
			return row, line, nil
		}
		if err := rows.Error(); err != nil {
			return nil, line, errors.New("XLSX 首个工作表读取失败。")
		}
		return nil, line, io.EOF
	}
	return checkRows(ctx, Report{Issues: make([]Issue, 0)}, header, next, rule, sink)
}
