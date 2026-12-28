package organization

import (
	"slices"
	"strconv"
	"strings"
)

// A new cycle can only appear on an edge's first effective day. Evaluate the
// graph at those dates so edges active in different periods never form a cycle.
func findEquityCycles(relationships []EquityRelationship, reportStart string) []EquityCycle {
	candidates := make(map[string]struct{})
	names := make(map[int64]string)
	for _, relation := range relationships {
		candidates[max(reportStart, relation.EffectiveFrom)] = struct{}{}
		names[relation.HolderID] = relation.HolderName
		names[relation.InvesteeID] = relation.InvesteeName
	}

	dates := make([]string, 0, len(candidates))
	for date := range candidates {
		dates = append(dates, date)
	}
	slices.Sort(dates)

	output := make([]EquityCycle, 0)
	reported := make(map[string]struct{})
	for _, date := range dates {
		edges := make(map[int64][]int64)
		for _, relation := range relationships {
			if relation.EffectiveFrom <= date && (relation.EffectiveTo == "" || date <= relation.EffectiveTo) {
				edges[relation.HolderID] = append(edges[relation.HolderID], relation.InvesteeID)
			}
		}
		for _, cycle := range equityCyclePaths(edges) {
			key := equityCycleKey(cycle)
			if _, found := reported[key]; found {
				continue
			}
			reported[key] = struct{}{}
			path := make([]string, 0, len(cycle)+1)
			for _, vertex := range cycle {
				path = append(path, names[vertex])
			}
			path = append(path, path[0])
			output = append(output, EquityCycle{EffectiveOn: date, Path: path})
		}
	}
	return output
}

func equityCyclePaths(edges map[int64][]int64) [][]int64 {
	holders := make([]int64, 0, len(edges))
	for holder, targets := range edges {
		holders = append(holders, holder)
		slices.Sort(targets)
	}
	slices.Sort(holders)

	visited := make(map[int64]bool)
	inStack := make(map[int64]int)
	var stack []int64
	var cycles [][]int64
	var visit func(int64)
	visit = func(vertex int64) {
		if index, ok := inStack[vertex]; ok {
			cycles = append(cycles, slices.Clone(stack[index:]))
			return
		}
		if visited[vertex] {
			return
		}
		visited[vertex] = true
		inStack[vertex] = len(stack)
		stack = append(stack, vertex)
		for _, target := range edges[vertex] {
			visit(target)
		}
		stack = stack[:len(stack)-1]
		delete(inStack, vertex)
	}
	for _, holder := range holders {
		visit(holder)
	}
	return cycles
}

func equityCycleKey(vertices []int64) string {
	first := slices.Index(vertices, slices.Min(vertices))
	key := make([]string, len(vertices))
	for i := range key {
		key[i] = strconv.FormatInt(vertices[(first+i)%len(vertices)], 10)
	}
	return strings.Join(key, ",")
}
