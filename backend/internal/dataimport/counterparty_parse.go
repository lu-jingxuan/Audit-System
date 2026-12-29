package dataimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

var counterpartyColumns = []string{"往来类型", "科目编码", "客商编码", "客商名称", "币种"}
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

type CounterpartyAmounts struct {
	Opening    string `json:"opening"`
	Debit      string `json:"debit"`
	Credit     string `json:"credit"`
	Closing    string `json:"closing"`
	Adjustment string `json:"adjustment"`
	Allowance  string `json:"allowance"`
	Net        string `json:"net"`
	Reported   string `json:"reported"`
	Difference string `json:"difference"`
}

type CounterpartyAccount struct {
	Kind           string `json:"kind"`
	Account        string `json:"account"`
	Currency       string `json:"currency"`
	ReverseClosing string `json:"reverseClosing"`
	CounterpartyAmounts
}

type CounterpartySummary struct {
	ID         int    `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Rows       int    `json:"rows"`
	Reverse    bool   `json:"reverse"`
	SharedName bool   `json:"sharedName"`
	CounterpartyAccount
}

type CounterpartyLine struct {
	FileLine int    `json:"fileLine"`
	Name     string `json:"name"`
	CounterpartyAmounts
}

type counterpartyGroup struct {
	summary CounterpartySummary
	lines   []CounterpartyLine
	amounts counterpartyAmounts
}

type counterpartyAmounts struct {
	opening, debit, credit, closing, adjustment, allowance, reported big.Int
	missingReported                                                  bool
}

func (a *counterpartyAmounts) add(other *counterpartyAmounts) {
	a.opening.Add(&a.opening, &other.opening)
	a.debit.Add(&a.debit, &other.debit)
	a.credit.Add(&a.credit, &other.credit)
	a.closing.Add(&a.closing, &other.closing)
	a.adjustment.Add(&a.adjustment, &other.adjustment)
	a.allowance.Add(&a.allowance, &other.allowance)
	a.reported.Add(&a.reported, &other.reported)
	a.missingReported = a.missingReported || other.missingReported
}

func (a *counterpartyAmounts) display() CounterpartyAmounts {
	var net, difference big.Int
	net.Add(&a.closing, &a.adjustment)
	net.Sub(&net, &a.allowance)
	result := CounterpartyAmounts{
		Opening: formatMoney(&a.opening), Debit: formatMoney(&a.debit), Credit: formatMoney(&a.credit),
		Closing: formatMoney(&a.closing), Adjustment: formatMoney(&a.adjustment), Allowance: formatMoney(&a.allowance), Net: formatMoney(&net),
	}
	if !a.missingReported {
		result.Reported = formatMoney(&a.reported)
		result.Difference = formatMoney(difference.Sub(&net, &a.reported))
	}
	return result
}

type counterpartyAccountKey struct{ kind, account, currency string }
type counterpartyGroupKey struct {
	counterpartyAccountKey
	code string
}

func parseCounterpartyFile(ctx context.Context, extension string, data []byte) ([]*counterpartyGroup, error) {
	return readAccountingFile(ctx, extension, data, "往来明细", validateCounterpartyRows)
}

func validateCounterpartyRows(ctx context.Context, header []string, next func() ([]string, int, error)) ([]*counterpartyGroup, error) {
	positions := make(map[string]int, len(header))
	for i, label := range header {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, exists := positions[label]; exists {
			return nil, fmt.Errorf("往来明细表头有重复列：%s。", label)
		}
		positions[label] = i
	}
	for _, label := range append(slices.Clone(counterpartyColumns), balanceColumns[2:]...) {
		if _, exists := positions[label]; !exists {
			return nil, fmt.Errorf("往来明细表缺少必填列：%s。", label)
		}
	}

	groups := make(map[counterpartyGroupKey]*counterpartyGroup)
	nameCodes := make(map[string]map[string]bool)
	var result []*counterpartyGroup
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, fileLine, err := next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		field := func(label string) string {
			if index, ok := positions[label]; ok && index < len(row) {
				return strings.TrimSpace(row[index])
			}
			return ""
		}

		kind, account, code, name := field("往来类型"), field("科目编码"), field("客商编码"), field("客商名称")
		currency := strings.ToUpper(field("币种"))
		if kind != "应收" && kind != "应付" {
			return nil, fmt.Errorf("第 %d 行的往来类型只能填应收或应付。", fileLine)
		}
		if account == "" || code == "" || name == "" || !currencyCode.MatchString(currency) {
			return nil, fmt.Errorf("第 %d 行须填写科目、客商编码及名称，币种须填写三字母代码（如 CNY）。", fileLine)
		}
		amounts, err := readCounterpartyAmounts(field, fileLine, kind == "应付")
		if err != nil {
			return nil, err
		}

		key := counterpartyGroupKey{counterpartyAccountKey{kind, account, currency}, code}
		group := groups[key]
		if group == nil {
			group = &counterpartyGroup{summary: CounterpartySummary{
				ID: len(result) + 1, Name: name, Code: code,
				CounterpartyAccount: CounterpartyAccount{Kind: kind, Account: account, Currency: currency},
			}}
			groups[key] = group
			result = append(result, group)
		}
		group.amounts.add(&amounts)
		group.lines = append(group.lines, CounterpartyLine{FileLine: fileLine, Name: name, CounterpartyAmounts: amounts.display()})
		nameKey := strings.ToLower(name)
		if nameCodes[nameKey] == nil {
			nameCodes[nameKey] = make(map[string]bool)
		}
		nameCodes[nameKey][code] = true
	}
	if len(result) == 0 {
		return nil, errors.New("表头下没有往来明细。")
	}
	for _, group := range result {
		group.summary.Rows = len(group.lines)
		group.summary.Reverse = group.amounts.closing.Sign() < 0
		group.summary.CounterpartyAmounts = group.amounts.display()
		for _, line := range group.lines {
			if len(nameCodes[strings.ToLower(line.Name)]) > 1 {
				group.summary.SharedName = true
				break
			}
		}
	}
	slices.SortFunc(result, func(a, b *counterpartyGroup) int {
		left := []string{a.summary.Kind, a.summary.Account, a.summary.Currency, a.summary.Code}
		right := []string{b.summary.Kind, b.summary.Account, b.summary.Currency, b.summary.Code}
		return slices.Compare(left, right)
	})
	for i, group := range result {
		group.summary.ID = i + 1
	}
	return result, nil
}

func readCounterpartyAmounts(field func(string) string, line int, payable bool) (counterpartyAmounts, error) {
	var result counterpartyAmounts
	var bookAmounts [6]*big.Int
	for i, label := range balanceColumns[2:] {
		amount, ok := parseMoney(field(label))
		if !ok || amount.Sign() < 0 {
			return result, fmt.Errorf("第 %d 行「%s」须填写非负金额，最多两位小数，零填 0。", line, label)
		}
		bookAmounts[i] = amount
	}
	result.opening.Sub(bookAmounts[0], bookAmounts[1])
	result.debit.Set(bookAmounts[2])
	result.credit.Set(bookAmounts[3])
	result.closing.Sub(bookAmounts[4], bookAmounts[5])
	var expected big.Int
	expected.Add(&result.opening, &result.debit)
	expected.Sub(&expected, &result.credit)
	if expected.Cmp(&result.closing) != 0 {
		return result, fmt.Errorf("第 %d 行期末余额不平：借方口径复算 %s，文件为 %s。", line, formatMoney(&expected), formatMoney(&result.closing))
	}
	if payable {
		result.opening.Neg(&result.opening)
		result.closing.Neg(&result.closing)
	}
	for _, fieldSpec := range []struct {
		label  string
		target *big.Int
	}{{"调整净额", &result.adjustment}, {"坏账准备", &result.allowance}, {"列报净额", &result.reported}} {
		text := field(fieldSpec.label)
		if text == "" {
			result.missingReported = result.missingReported || fieldSpec.label == "列报净额"
			continue
		}
		amount, ok := parseMoney(text)
		if !ok {
			return result, fmt.Errorf("第 %d 行「%s」须填写最多两位小数的金额。", line, fieldSpec.label)
		}
		fieldSpec.target.Set(amount)
	}
	if result.allowance.Sign() < 0 || (payable && result.allowance.Sign() != 0) {
		return result, fmt.Errorf("第 %d 行坏账准备应为非负金额，应付行须留空或填 0。", line)
	}
	return result, nil
}

func counterpartyAccountTotals(groups []*counterpartyGroup) []CounterpartyAccount {
	type accountAmounts struct {
		amounts counterpartyAmounts
		reverse big.Int
	}
	totals := make(map[counterpartyAccountKey]*accountAmounts)
	order := make([]counterpartyAccountKey, 0)
	for _, group := range groups {
		p := group.summary
		key := counterpartyAccountKey{p.Kind, p.Account, p.Currency}
		if totals[key] == nil {
			totals[key] = &accountAmounts{}
			order = append(order, key)
		}
		total := totals[key]
		total.amounts.add(&group.amounts)
		if p.Reverse {
			total.reverse.Add(&total.reverse, &group.amounts.closing)
		}
	}
	result := make([]CounterpartyAccount, 0, len(order))
	for _, key := range order {
		result = append(result, CounterpartyAccount{Kind: key.kind, Account: key.account, Currency: key.currency, ReverseClosing: formatMoney(&totals[key].reverse), CounterpartyAmounts: totals[key].amounts.display()})
	}
	return result
}
