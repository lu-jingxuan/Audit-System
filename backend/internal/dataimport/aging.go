package dataimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
)

var agingBuckets = []string{"未满1年", "1至2年", "2至3年", "满3年", "日期待核", "反向余额", "争议余额"}

type AgingLine struct {
	Kind        string `json:"kind"`
	Account     string `json:"account"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Currency    string `json:"currency"`
	Number      string `json:"number"`
	Original    string `json:"original"`
	Due         string `json:"due"`
	Amount      string `json:"amount"`
	Bucket      string `json:"bucket"`
	DueStatus   string `json:"dueStatus"`
	DateSource  string `json:"dateSource"`
	FileName    string `json:"fileName"`
	FileLine    int    `json:"fileLine"`
	CarrySource string `json:"carrySource"`
}

type AgingBucketTotal struct {
	Bucket string `json:"bucket"`
	Amount string `json:"amount"`
}

type AgingTotals struct {
	ID       int                `json:"id"`
	Kind     string             `json:"kind"`
	Account  string             `json:"account"`
	Currency string             `json:"currency"`
	Buckets  []AgingBucketTotal `json:"buckets"`
	Balance  string             `json:"balance"`
	Overdue  string             `json:"overdue"`
}

type agingInput struct {
	AgingLine
	amount   *big.Int
	disputed bool
}

type agingGroupKey struct{ kind, account, currency string }
type agingGroup struct {
	AgingTotals
	buckets          map[string]*big.Int
	balance, overdue big.Int
	lines            []AgingLine
}

var agingColumns = []string{"往来类型", "科目编码", "客商编码", "客商名称", "币种", "单据编号", "未清余额"}

func agingDate(value string) (time.Time, bool) {
	date, err := time.Parse(time.DateOnly, value)
	return date, err == nil && date.Year() > 0 && date.Format(time.DateOnly) == value
}

func parseAgingFile(ctx context.Context, extension string, data []byte, name string) ([]agingInput, error) {
	return readAccountingFile(ctx, extension, data, "未清余额", func(ctx context.Context, header []string, next func() ([]string, int, error)) ([]agingInput, error) {
		return parseAgingRows(ctx, header, next, name)
	})
}

func parseAgingRows(ctx context.Context, header []string, next func() ([]string, int, error), name string) ([]agingInput, error) {
	positions := make(map[string]int, len(header))
	for i, label := range header {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, found := positions[label]; found {
			return nil, fmt.Errorf("未清余额表头有重复列：%s。", label)
		}
		positions[label] = i
	}
	for _, label := range agingColumns {
		if _, found := positions[label]; !found {
			return nil, fmt.Errorf("未清余额文件缺少必填列：%s。", label)
		}
	}
	seen := make(map[agingIdentity]bool)
	var result []agingInput
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, number, err := next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		field := func(label string) string {
			if index, exists := positions[label]; exists && index < len(row) {
				return strings.TrimSpace(row[index])
			}
			return ""
		}
		item := agingInput{AgingLine: AgingLine{Kind: field("往来类型"), Account: field("科目编码"), Code: field("客商编码"),
			Name: field("客商名称"), Currency: strings.ToUpper(field("币种")), Number: field("单据编号"),
			Original: field("原始日期"), Due: field("到期日"), DateSource: "导入文件", FileName: name, FileLine: number}}
		if item.Kind != "应收" && item.Kind != "应付" {
			return nil, fmt.Errorf("第 %d 行往来类型须为应收或应付。", number)
		}
		if item.Account == "" || item.Code == "" || item.Name == "" || item.Number == "" || !currencyCode.MatchString(item.Currency) {
			return nil, fmt.Errorf("第 %d 行须填写科目、客商、三字母币种和单据编号。", number)
		}
		for _, date := range []string{item.Original, item.Due} {
			if _, ok := agingDate(date); date != "" && !ok {
				return nil, fmt.Errorf("第 %d 行原始日期和到期日须为 YYYY-MM-DD，缺失可留空。", number)
			}
		}
		switch field("争议") {
		case "是":
			item.disputed = true
		case "", "否":
		default:
			return nil, fmt.Errorf("第 %d 行争议须填是、否或留空。", number)
		}
		var valid bool
		item.amount, valid = parseMoney(field("未清余额"))
		if !valid || item.amount.Sign() == 0 {
			return nil, fmt.Errorf("第 %d 行未清余额须为非零金额，最多两位小数。", number)
		}
		key := item.identity()
		if seen[key] {
			return nil, fmt.Errorf("第 %d 行单据「%s」在同往来类别、科目、客商、币种及正反方向中重复。", number, item.Number)
		}
		seen[key] = true
		result = append(result, item)
	}
	if len(result) == 0 {
		return nil, errors.New("表头下没有未清余额记录。")
	}
	return result, nil
}

type agingIdentity struct {
	kind, account, code, currency, number string
	reverse                               bool
}

func (item agingInput) identity() agingIdentity {
	return agingIdentity{item.Kind, item.Account, item.Code, item.Currency, item.Number, item.amount.Sign() < 0}
}

func consolidateAging(ctx context.Context, cutoff time.Time, inputs []agingInput) ([]*agingGroup, error) {
	byKey := make(map[agingGroupKey]*agingGroup)
	var result []*agingGroup
	for _, item := range inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := agingGroupKey{item.Kind, item.Account, item.Currency}
		group := byKey[key]
		if group == nil {
			group = &agingGroup{AgingTotals: AgingTotals{Kind: item.Kind, Account: item.Account, Currency: item.Currency}, buckets: make(map[string]*big.Int)}
			byKey[key] = group
			result = append(result, group)
		}
		line := item.AgingLine
		line.Amount = formatMoney(item.amount)
		line.Bucket = ageBucket(cutoff, item)
		line.DueStatus = agingDueStatus(cutoff, item)
		if group.buckets[line.Bucket] == nil {
			group.buckets[line.Bucket] = new(big.Int)
		}
		group.buckets[line.Bucket].Add(group.buckets[line.Bucket], item.amount)
		group.balance.Add(&group.balance, item.amount)
		if line.DueStatus == "逾期" {
			group.overdue.Add(&group.overdue, item.amount)
		}
		group.lines = append(group.lines, line)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Account != b.Account {
			return a.Account < b.Account
		}
		return a.Currency < b.Currency
	})
	for i, group := range result {
		group.ID = i + 1
		group.Balance, group.Overdue = formatMoney(&group.balance), formatMoney(&group.overdue)
		for _, bucket := range agingBuckets {
			amount := group.buckets[bucket]
			if amount == nil {
				amount = new(big.Int)
			}
			group.Buckets = append(group.Buckets, AgingBucketTotal{Bucket: bucket, Amount: formatMoney(amount)})
		}
	}
	return result, nil
}

func ageBucket(cutoff time.Time, item agingInput) string {
	if item.amount.Sign() < 0 {
		return "反向余额"
	}
	if item.disputed {
		return "争议余额"
	}
	origin, valid := agingDate(item.Original)
	if !valid || origin.After(cutoff) {
		return "日期待核"
	}
	for years := 1; years <= 3; years++ {
		if cutoff.Before(anniversary(origin, years)) {
			return agingBuckets[years-1]
		}
	}
	return "满3年"
}

func anniversary(origin time.Time, years int) time.Time {
	year, month, day := origin.Date()
	year += years
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(year, month, min(day, lastDay), 0, 0, 0, 0, time.UTC)
}

func agingDueStatus(cutoff time.Time, item agingInput) string {
	if item.amount.Sign() < 0 {
		return "不适用"
	}
	due, valid := agingDate(item.Due)
	if !valid {
		return "未提供到期日"
	}
	if due.Before(cutoff) {
		return "逾期"
	}
	return "未逾期"
}

func applyAgingCarryover(items []agingInput, evidence []CarryoverLine) ([]agingInput, error) {
	grouped := make(map[agingIdentity][]CarryoverLine)
	seen := make(map[agingIdentity]int)
	for _, item := range items {
		seen[item.identity()]++
	}
	for _, line := range evidence {
		if line.OpeningNumber == "" {
			continue
		}
		key := agingIdentity{line.Kind, line.Account, line.Code, line.Currency, line.OpeningNumber, line.Reverse}
		grouped[key] = append(grouped[key], line)
	}
	result := make([]agingInput, 0, len(items))
	for _, item := range items {
		key := item.identity()
		found := grouped[key]
		if len(found) == 0 {
			result = append(result, item)
			continue
		}
		var total big.Int
		parts := make([]agingInput, 0, len(found))
		for _, row := range found {
			whole, _, _ := strings.Cut(row.Amount, ".")
			if !strings.Contains(row.Amount, ".") || whole == "" {
				return nil, errors.New("已保存的期初衔接金额格式错误。")
			}
			amount, valid := new(big.Int).SetString(strings.Replace(row.Amount, ".", "", 1), 10)
			if !valid {
				return nil, errors.New("已保存的期初衔接金额格式错误。")
			}
			total.Add(&total, amount)
			part := item
			part.amount = amount
			part.Original = row.OriginalDate
			part.DateSource = row.Method
			part.CarrySource = "本年期初行 " + strconv.Itoa(row.OpeningLine)
			if row.PreviousLine > 0 {
				part.CarrySource += " · 上年行 " + strconv.Itoa(row.PreviousLine)
			}
			parts = append(parts, part)
		}
		if seen[key] != 1 || total.Cmp(item.amount) != 0 {
			item.Original = ""
			item.DateSource = "衔接余额或单据身份不一致"
			result = append(result, item)
			continue
		}
		result = append(result, parts...)
	}
	return result, nil
}
