package dataimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxCSVSize = 10 * 1024 * 1024
const maxIssues = 200

var requiredColumns = []string{"凭证日期", "凭证编号", "分录序号", "源核算组织", "科目编码", "借方金额", "贷方金额"}
var moneyPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]{1,2})?$`)

type Rule struct {
	SourceOrganization string
	EffectiveFrom      string
	EffectiveTo        string
}

type Issue struct {
	Line    int    `json:"line"`
	Voucher string `json:"voucher"`
	Reason  string `json:"reason"`
}

type Report struct {
	MappingID       int64   `json:"mappingId"`
	Rows            int     `json:"rows"`
	PassedRows      int     `json:"passedRows"`
	FailedRows      int     `json:"failedRows"`
	UnassignedRows  int     `json:"unassignedRows"`
	DebitTotal      string  `json:"debitTotal"`
	CreditTotal     string  `json:"creditTotal"`
	DuplicateFile   bool    `json:"duplicateFile"`
	Issues          []Issue `json:"issues"`
	OmittedIssues   int     `json:"omittedIssues"`
	ReviewKey       string  `json:"reviewKey"`
	ExistingBatchID int64   `json:"existingBatchId"`
}

type voucherKey struct {
	date string
	code string
}

type voucher struct {
	code        string
	firstLine   int
	lineNumbers map[string]bool
	debit       big.Int
	credit      big.Int
	cleanRows   int
	broken      bool
}

func CheckCSV(ctx context.Context, contents []byte, rule Rule) (Report, error) {
	return checkCSV(ctx, contents, rule, nil)
}

func checkCSV(ctx context.Context, contents []byte, rule Rule, sink func(VoucherLine)) (Report, error) {
	report := Report{Issues: make([]Issue, 0)}
	if len(contents) == 0 || len(contents) > MaxCSVSize {
		return report, errors.New("请选择非空且不超过 10 MB 的 CSV 文件。")
	}

	csvBytes := bytes.TrimPrefix(contents, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(csvBytes) {
		return report, errors.New("文件编码无效。请另存为 CSV UTF-8 后重试。")
	}
	reader := csv.NewReader(bytes.NewReader(csvBytes))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return report, fmt.Errorf("无法读取 CSV 表头：%w", err)
	}
	next := func() ([]string, int, error) {
		row, err := reader.Read()
		if err != nil {
			var parseError *csv.ParseError
			if errors.As(err, &parseError) {
				return nil, 0, fmt.Errorf("CSV 第 %d 行格式有误，请检查引号和分隔符。", parseError.Line)
			}
			return nil, 0, err
		}
		line, _ := reader.FieldPos(0)
		return row, line, nil
	}
	return checkRows(ctx, report, header, next, rule, sink)
}

func checkRows(ctx context.Context, report Report, header []string, next func() ([]string, int, error), rule Rule, sink func(VoucherLine)) (Report, error) {
	columns := make(map[string]int, len(header))
	for index, raw := range header {
		label := strings.TrimSpace(raw)
		if _, exists := columns[label]; exists {
			return report, fmt.Errorf("表头有重复列：%s。", label)
		}
		columns[label] = index
	}
	for _, label := range requiredColumns {
		if _, exists := columns[label]; !exists {
			return report, fmt.Errorf("文件缺少必填列：%s。", label)
		}
	}

	var totalDebit, totalCredit big.Int
	vouchers := make(map[voucherKey]*voucher)
	var order []*voucher
	for {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		row, line, err := next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return report, err
		}
		report.Rows++
		if len(row) != len(header) {
			report.FailedRows++
			report.addIssue(line, "", "字段数与表头不一致。")
			continue
		}
		field := func(label string) string { return strings.TrimSpace(row[columns[label]]) }
		date, code, ordinal := field("凭证日期"), field("凭证编号"), field("分录序号")
		var reasons []string
		parsed, dateErr := time.Parse(time.DateOnly, date)
		if dateErr != nil || parsed.Format(time.DateOnly) != date {
			reasons = append(reasons, "凭证日期须为 YYYY-MM-DD")
		} else if date < rule.EffectiveFrom || date > rule.EffectiveTo {
			reasons = append(reasons, "凭证日期不在映射期间")
		}
		if code == "" || ordinal == "" || field("科目编码") == "" {
			reasons = append(reasons, "凭证编号、分录序号和科目编码均不能为空")
		}
		if !strings.EqualFold(field("源核算组织"), rule.SourceOrganization) {
			report.UnassignedRows++
			reasons = append(reasons, "源核算组织与当前映射不一致，待分配")
		}

		debit, validDebit := parseMoney(field("借方金额"))
		credit, validCredit := parseMoney(field("贷方金额"))
		if validDebit && validCredit {
			totalDebit.Add(&totalDebit, debit)
			totalCredit.Add(&totalCredit, credit)
		} else {
			reasons = append(reasons, "借贷金额须填写数字，最多两位小数，零请填写 0")
		}

		var group *voucher
		if date != "" && code != "" {
			key := voucherKey{date: date, code: code}
			group = vouchers[key]
			if group == nil {
				group = &voucher{code: code, firstLine: line, lineNumbers: make(map[string]bool)}
				vouchers[key] = group
				order = append(order, group)
			}
			if ordinal != "" {
				if group.lineNumbers[ordinal] {
					reasons = append(reasons, "凭证内分录序号重复")
				}
				group.lineNumbers[ordinal] = true
			}
			if validDebit && validCredit {
				group.debit.Add(&group.debit, debit)
				group.credit.Add(&group.credit, credit)
			}
		}

		if len(reasons) > 0 {
			report.FailedRows++
			report.addIssue(line, code, strings.Join(reasons, "；")+"。")
			if group != nil {
				group.broken = true
			}
		} else {
			group.cleanRows++
			if sink != nil {
				var summary string
				if index, ok := columns["摘要"]; ok {
					summary = strings.TrimSpace(row[index])
				}
				sink(VoucherLine{FileLine: line, VoucherDate: date, VoucherNo: code, Ordinal: ordinal,
					AccountCode: field("科目编码"), Summary: summary, Debit: formatMoney(debit), Credit: formatMoney(credit)})
			}
		}
	}

	for _, group := range order {
		switch {
		case group.broken && group.cleanRows > 0:
			report.FailedRows += group.cleanRows
			report.addIssue(group.firstLine, group.code, "该凭证包含异常分录，整张凭证需核对。")
		case !group.broken && group.debit.Cmp(&group.credit) != 0:
			report.FailedRows += group.cleanRows
			report.addIssue(group.firstLine, group.code, fmt.Sprintf("凭证借贷不平：借方 %s，贷方 %s。",
				formatMoney(&group.debit), formatMoney(&group.credit)))
		}
	}
	if report.Rows == 0 {
		return report, errors.New("表头下没有凭证分录。")
	}

	report.PassedRows = report.Rows - report.FailedRows
	report.DebitTotal = formatMoney(&totalDebit)
	report.CreditTotal = formatMoney(&totalCredit)
	return report, nil
}

func (r *Report) addIssue(line int, voucher, reason string) {
	if len(r.Issues) >= maxIssues {
		r.OmittedIssues++
		return
	}
	r.Issues = append(r.Issues, Issue{Line: line, Voucher: voucher, Reason: reason})
}

func parseMoney(value string) (*big.Int, bool) {
	if len(value) > 24 || !moneyPattern.MatchString(value) {
		return nil, false
	}
	whole, fraction, _ := strings.Cut(value, ".")
	return new(big.Int).SetString(whole+fraction+strings.Repeat("0", 2-len(fraction)), 10)
}

func formatMoney(cents *big.Int) string {
	text := new(big.Int).Abs(cents).String()
	if len(text) < 3 {
		text = strings.Repeat("0", 3-len(text)) + text
	}
	text = text[:len(text)-2] + "." + text[len(text)-2:]
	if cents.Sign() < 0 {
		text = "-" + text
	}
	return text
}
