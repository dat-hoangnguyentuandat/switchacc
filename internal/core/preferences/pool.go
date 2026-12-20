package preferences

import (
	"fmt"
	"sort"
	"strings"
)

// AccountPool maps selected emails to priorities. A nil pool keeps the default
// selection policy, whereas an explicitly empty pool allows no automatic target.
type AccountPool map[string]string

func NewAccountPool(members map[string]string) (AccountPool, error) {
	if members == nil {
		return nil, nil
	}
	pool := make(AccountPool, len(members))
	for email, priority := range members {
		key := strings.ToLower(strings.TrimSpace(email))
		if key == "" || pool[key] != "" {
			return nil, fmt.Errorf("invalid pool member")
		}
		switch priority {
		case "high", "normal", "low":
			pool[key] = priority
		default:
			return nil, fmt.Errorf("invalid pool priority")
		}
	}
	return pool, nil
}

// SelectPool keeps eligibility checks upstream and preserves provider order within each priority.
func SelectPool[T any](pool AccountPool, candidates []T, email func(T) string) []T {
	if pool == nil {
		return candidates
	}
	rank := map[string]int{"high": 0, "normal": 1, "low": 2}
	priority := func(item T) string { return pool[strings.ToLower(strings.TrimSpace(email(item)))] }
	selected := make([]T, 0, len(candidates))
	for _, item := range candidates {
		if _, ok := rank[priority(item)]; ok {
			selected = append(selected, item)
		}
	}
	sort.SliceStable(selected, func(i, j int) bool { return rank[priority(selected[i])] < rank[priority(selected[j])] })
	return selected
}
