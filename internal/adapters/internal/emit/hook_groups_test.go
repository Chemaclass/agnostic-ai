package emit

import (
	"cmp"
	"reflect"
	"slices"
	"testing"
)

func TestOrderedHookGroups_OrdersEventsAndGroupsAndKeepsHandlerOrder(t *testing.T) {
	var groups HookGroups[string, string]
	groups.Add("UnknownZ", "", "custom one")
	groups.Add("PostToolUse", "Write", "post")
	groups.Add("UnknownA", "", "custom two")
	groups.Add("PreToolUse", "Write", "first write")
	groups.Add("PreToolUse", "Read", "read")
	groups.Add("PreToolUse", "Write", "second write")
	groups.Add("PreToolUse", "", "any tool")
	groups.Add("PreToolUse", "Write", "first write")

	type group struct {
		matcher  string
		handlers []string
	}
	order, events := OrderedHookGroups(groups, []string{"SessionStart", "PreToolUse", "PostToolUse"}, cmp.Compare[string], func(matcher string, handlers []string) group {
		return group{matcher: matcher, handlers: handlers}
	})
	if want := []string{"PreToolUse", "PostToolUse", "UnknownZ", "UnknownA"}; !slices.Equal(order, want) {
		t.Errorf("event order = %v, want %v", order, want)
	}
	want := map[string][]group{
		"PreToolUse": {
			{handlers: []string{"any tool"}},
			{matcher: "Read", handlers: []string{"read"}},
			{matcher: "Write", handlers: []string{"first write", "second write", "first write"}},
		},
		"PostToolUse": {{matcher: "Write", handlers: []string{"post"}}},
		"UnknownZ":    {{handlers: []string{"custom one"}}},
		"UnknownA":    {{handlers: []string{"custom two"}}},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("hook groups = %#v, want %#v", events, want)
	}
}
