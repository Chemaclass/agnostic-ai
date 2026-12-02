package emit

import (
	"maps"
	"slices"
)

// HookGroups records first-seen events and keeps each group's handlers in input order.
type HookGroups[K comparable, H any] struct {
	seen    []string
	byEvent map[string]map[K][]H
}

func (g *HookGroups[K, H]) Add(event string, key K, handler H) {
	if g.byEvent == nil {
		g.byEvent = make(map[string]map[K][]H)
	}
	byKey := g.byEvent[event]
	if byKey == nil {
		byKey = make(map[K][]H)
		g.byEvent[event] = byKey
		g.seen = append(g.seen, event)
	}
	byKey[key] = append(byKey[key], handler)
}

// OrderedHookGroups renders each group in lifecycle and key order. compare
// must order every distinct key so output does not depend on map iteration.
func OrderedHookGroups[K comparable, H, G any](groups HookGroups[K, H], lifecycle []string, compare func(K, K) int, project func(K, []H) G) ([]string, map[string][]G) {
	order := OrderByLifecycle(groups.seen, lifecycle)
	byEvent := make(map[string][]G, len(order))
	for _, event := range order {
		byKey := groups.byEvent[event]
		rendered := make([]G, 0, len(byKey))
		for _, key := range slices.SortedFunc(maps.Keys(byKey), compare) {
			rendered = append(rendered, project(key, byKey[key]))
		}
		byEvent[event] = rendered
	}
	return order, byEvent
}
