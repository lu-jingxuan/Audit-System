package dataimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strings"
	"time"
)

const (
	carryoverConfirmed = "指定匹配"
	carryoverEstimate  = "FIFO估算"
	carryoverPending   = "本年待核"
	carryoverUnused    = "上年未衔接"
)

var carryoverColumns = []string{"期间", "往来类型", "科目编码", "客商编码", "客商名称", "币种", "单据编号", "原始日期", "余额"}

type CarryoverParty struct {
	Kind     string `json:"kind"`
	Account  string `json:"account"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Reverse  bool   `json:"reverse"`
}

type CarryoverTotal struct {
	CarryoverParty
	Previous   string `json:"previous"`
	Opening    string `json:"opening"`
	Difference string `json:"difference"`
	Confirmed  string `json:"confirmed"`
	Estimated  string `json:"estimated"`
	Pending    string `json:"pending"`
	Unused     string `json:"unused"`
}

type CarryoverLine struct {
	CarryoverParty
	Method         string `json:"method"`
	PreviousNumber string `json:"previousNumber"`
	PreviousLine   int    `json:"previousLine"`
	OpeningNumber  string `json:"openingNumber"`
	OpeningLine    int    `json:"openingLine"`
	OriginalDate   string `json:"originalDate"`
	Amount         string `json:"amount"`
}

type carryoverSource struct {
	CarryoverParty
	previous                  bool
	knownNumber, number, date string
	fileLine                  int
	remaining                 big.Int
}

type carryoverKey struct {
	kind, account, code, currency string
	reverse                       bool
}

type carryoverGroup struct {
	party                                                        CarryoverParty
	previous, opening                                            []*carryoverSource
	byPreviousNumber                                             map[string]*carryoverSource
	priorTotal, openTotal, confirmed, estimated, pending, unused big.Int
}

type carryoverResult struct {
	Totals []CarryoverTotal
	Lines  []CarryoverLine
}

func parseCarryoverFile(ctx context.Context, extension string, data []byte, year int) ([]carryoverSource, error) {
	return readAccountingFile(ctx, extension, data, "期初衔接", func(ctx context.Context, header []string, next func() ([]string, int, error)) ([]carryoverSource, error) {
		return parseCarryoverRows(ctx, header, next, year)
	})
}

func parseCarryoverRows(ctx context.Context, header []string, next func() ([]string, int, error), year int) ([]carryoverSource, error) {
	positions := make(map[string]int, len(header))
	for i, label := range header {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, found := positions[label]; found {
			return nil, fmt.Errorf("期初衔接表头有重复列：%s。", label)
		}
		positions[label] = i
	}
	for _, label := range carryoverColumns {
		if _, found := positions[label]; !found {
			return nil, fmt.Errorf("期初衔接文件缺少必填列：%s。", label)
		}
	}
	type recordKey struct {
		carryoverKey
		previous bool
		number   string
	}
	seen := make(map[recordKey]bool)
	var result []carryoverSource
	var previousRows, openingRows int
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, line, err := next()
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
		side, kind := field("期间"), field("往来类型")
		if side != "上年期末" && side != "本年期初" {
			return nil, fmt.Errorf("第 %d 行期间须为上年期末或本年期初。", line)
		}
		if kind != "应收" && kind != "应付" {
			return nil, fmt.Errorf("第 %d 行往来类型须为应收或应付。", line)
		}
		party := CarryoverParty{Kind: kind, Account: field("科目编码"), Code: field("客商编码"), Name: field("客商名称"), Currency: strings.ToUpper(field("币种"))}
		number, date := field("单据编号"), field("原始日期")
		if party.Account == "" || party.Code == "" || party.Name == "" || number == "" || !currencyCode.MatchString(party.Currency) {
			return nil, fmt.Errorf("第 %d 行须填写科目、客商、单据编号及三字母币种。", line)
		}
		if date != "" {
			stamp, err := time.Parse(time.DateOnly, date)
			if err != nil || stamp.Format(time.DateOnly) != date || stamp.Year() == 0 || stamp.Year() >= year {
				return nil, fmt.Errorf("第 %d 行原始日期须为 %d 年以前的 YYYY-MM-DD，缺失可留空。", line, year)
			}
		}
		amount, valid := parseMoney(field("余额"))
		if !valid || amount.Sign() == 0 {
			return nil, fmt.Errorf("第 %d 行余额须为非零金额，最多两位小数。", line)
		}
		party.Reverse = amount.Sign() < 0
		source := carryoverSource{CarryoverParty: party, previous: side == "上年期末", knownNumber: field("指定上年单据"), number: number, date: date, fileLine: line}
		if source.previous {
			if source.knownNumber != "" {
				return nil, fmt.Errorf("第 %d 行是上年期末记录，指定上年单据应留空。", line)
			}
			previousRows++
		} else {
			openingRows++
		}
		key := recordKey{source.groupKey(), source.previous, source.number}
		if seen[key] {
			return nil, fmt.Errorf("第 %d 行单据「%s」在同期间、客商、科目、币种和方向下重复。", line, number)
		}
		seen[key] = true
		source.remaining.Abs(amount)
		result = append(result, source)
	}
	if previousRows == 0 || openingRows == 0 {
		return nil, errors.New("请在同一个文件中填写上年期末和本年期初明细。")
	}
	return result, nil
}

func (s *carryoverSource) groupKey() carryoverKey {
	return carryoverKey{s.Kind, s.Account, s.Code, s.Currency, s.Reverse}
}

func carryoverAmount(amount *big.Int, reverse bool) string {
	if reverse {
		return formatMoney(new(big.Int).Neg(amount))
	}
	return formatMoney(amount)
}

func reconcileCarryover(sources []carryoverSource, fifo bool) (carryoverResult, error) {
	result := carryoverResult{Totals: []CarryoverTotal{}, Lines: []CarryoverLine{}}
	groups := make(map[carryoverKey]*carryoverGroup)
	order := make([]*carryoverGroup, 0)
	for i := range sources {
		row := &sources[i]
		key := row.groupKey()
		group := groups[key]
		if group == nil {
			group = &carryoverGroup{party: row.CarryoverParty, byPreviousNumber: make(map[string]*carryoverSource)}
			groups[key] = group
			order = append(order, group)
		}
		if row.previous {
			group.previous = append(group.previous, row)
			group.byPreviousNumber[row.number] = row
			group.priorTotal.Add(&group.priorTotal, &row.remaining)
		} else {
			group.opening = append(group.opening, row)
			group.openTotal.Add(&group.openTotal, &row.remaining)
		}
	}

	for _, group := range order {
		// Reserve known relationships for all openings before estimating any remainder.
		for _, current := range group.opening {
			if current.knownNumber == "" {
				continue
			}
			previous := group.byPreviousNumber[current.knownNumber]
			if previous == nil {
				return carryoverResult{}, fmt.Errorf("第 %d 行指定的上年单据「%s」不存在，或与当前往来方向、科目、客商及币种不一致。", current.fileLine, current.knownNumber)
			}
			if previous.date != "" && current.date != "" && previous.date != current.date {
				return carryoverResult{}, fmt.Errorf("第 %d 行与指定上年单据的原始日期不一致。", current.fileLine)
			}
			applyCarryover(&result, previous, current, carryoverConfirmed, &group.confirmed)
		}
		if fifo {
			estimateCarryover(&result, group)
		}
		for _, current := range group.opening {
			if current.remaining.Sign() > 0 {
				group.pending.Add(&group.pending, &current.remaining)
				result.Lines = append(result.Lines, CarryoverLine{CarryoverParty: current.CarryoverParty,
					Method: carryoverPending, OpeningNumber: current.number, OpeningLine: current.fileLine,
					OriginalDate: current.date, Amount: carryoverAmount(&current.remaining, current.Reverse)})
			}
		}
		for _, previous := range group.previous {
			if previous.remaining.Sign() > 0 {
				group.unused.Add(&group.unused, &previous.remaining)
				result.Lines = append(result.Lines, CarryoverLine{CarryoverParty: previous.CarryoverParty,
					Method: carryoverUnused, PreviousNumber: previous.number, PreviousLine: previous.fileLine,
					OriginalDate: previous.date, Amount: carryoverAmount(&previous.remaining, previous.Reverse)})
			}
		}
		difference := new(big.Int).Sub(&group.openTotal, &group.priorTotal)
		reverse := group.party.Reverse
		result.Totals = append(result.Totals, CarryoverTotal{CarryoverParty: group.party,
			Previous: carryoverAmount(&group.priorTotal, reverse), Opening: carryoverAmount(&group.openTotal, reverse),
			Difference: carryoverAmount(difference, reverse), Confirmed: carryoverAmount(&group.confirmed, reverse),
			Estimated: carryoverAmount(&group.estimated, reverse), Pending: carryoverAmount(&group.pending, reverse),
			Unused: carryoverAmount(&group.unused, reverse)})
	}
	return result, nil
}

func estimateCarryover(result *carryoverResult, group *carryoverGroup) {
	available := make([]*carryoverSource, 0, len(group.previous))
	for _, previous := range group.previous {
		if previous.date != "" && previous.remaining.Sign() > 0 {
			available = append(available, previous)
		}
	}
	slices.SortFunc(available, func(a, b *carryoverSource) int {
		if byDate := strings.Compare(a.date, b.date); byDate != 0 {
			return byDate
		}
		return a.fileLine - b.fileLine
	})
	next := 0
	for _, current := range group.opening {
		// An explicitly supplied date is retained for review rather than replaced by FIFO.
		if current.date != "" {
			continue
		}
		for current.remaining.Sign() > 0 && next < len(available) {
			previous := available[next]
			applyCarryover(result, previous, current, carryoverEstimate, &group.estimated)
			if previous.remaining.Sign() == 0 {
				next++
			}
		}
	}
}

func applyCarryover(result *carryoverResult, previous, current *carryoverSource, method string, total *big.Int) {
	amount := new(big.Int).Set(&current.remaining)
	if amount.Cmp(&previous.remaining) > 0 {
		amount.Set(&previous.remaining)
	}
	if amount.Sign() == 0 {
		return
	}
	date := previous.date
	if date == "" {
		date = current.date
	}
	result.Lines = append(result.Lines, CarryoverLine{CarryoverParty: current.CarryoverParty, Method: method,
		PreviousNumber: previous.number, PreviousLine: previous.fileLine, OpeningNumber: current.number, OpeningLine: current.fileLine,
		OriginalDate: date, Amount: carryoverAmount(amount, current.Reverse)})
	current.remaining.Sub(&current.remaining, amount)
	previous.remaining.Sub(&previous.remaining, amount)
	total.Add(total, amount)
}
