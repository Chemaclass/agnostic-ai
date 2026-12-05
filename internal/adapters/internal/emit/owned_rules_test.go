package emit

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestOwnedRulesOf_KeepsOrderAndFirstDuplicate(t *testing.T) {
	generated := []map[string]any{{"allow": []any{"Bash(a)", "Bash(b)", "Bash(c)", "Bash(d)"}}}
	final := map[string]any{"allow": []any{"Bash(c)", "Bash(a)", "Bash(c)", "Bash(mine)", "Bash(b)", "Bash(a)", "Bash(d)"}}
	keep := map[string]any{"allow": []any{"Bash(d)", "Bash(mine)"}}

	got := OwnedRulesOf(final, keep, generated)

	want := map[string][]string{"allow": {"Bash(c)", "Bash(a)", "Bash(b)"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OwnedRulesOf = %v, want %v", got, want)
	}
}

func TestOwnedRulesStrip_DropsOwnedRulesInOrder(t *testing.T) {
	o := OwnedRules{owned: map[string][]string{"allow": {"Bash(a)", "Bash(c)"}}}
	base := map[string]any{"allow": []any{"Bash(c)", "Bash(mine)", "Bash(a)", "Bash(other)"}}

	got := o.Strip(base)

	want := map[string]any{"allow": []any{"Bash(mine)", "Bash(other)"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Strip = %v, want %v", got, want)
	}
}

// A long rule list must cost time linear in its length: a scan of the
// rules seen so far per entry takes seconds at this size.
func TestOwnedRules_LongRuleListIsLinear(t *testing.T) {
	const n = 200000
	rules := make([]any, n)
	for i := range rules {
		rules[i] = fmt.Sprintf("Bash(k%d)", i)
	}
	generated := []map[string]any{{"allow": rules}}
	final := map[string]any{"allow": rules}
	o := OwnedRules{owned: map[string][]string{}}

	type counts struct{ owned, stripped int }
	done := make(chan counts, 1)
	go func() {
		owned := OwnedRulesOf(final, nil, generated)
		o.owned = owned
		done <- counts{len(owned["allow"]), len(o.Strip(final))}
	}()
	select {
	case got := <-done:
		if got.owned != n || got.stripped != 0 {
			t.Errorf("owned %d rules, stripped keys %d", got.owned, got.stripped)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%d rules still not handled after 20s", n)
	}
}

// Releasing a long claimed list must cost time linear in its length.
func TestWithoutItems_LongListIsLinear(t *testing.T) {
	const n = 100000
	entries := make([]string, n)
	items := make([]string, n)
	for i := range entries {
		entries[i] = fmt.Sprintf("Bash(k%d)", i)
		items[i] = ContentSum(canonicalJSON(json.RawMessage(fmt.Sprintf("%q", entries[i]))))
	}
	raw, err := json.Marshal(append(slices.Clone(entries), "Bash(mine)"))
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan []byte, 1)
	go func() {
		value, _, _ := withoutItems(raw, items)
		out, _ := json.Marshal(value)
		done <- out
	}()
	select {
	case out := <-done:
		if string(out) != `["Bash(mine)"]` {
			t.Errorf("kept %s, want only the user rule", out)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%d claimed items still not released after 20s", n)
	}
}

func BenchmarkOwnedRulesOf(b *testing.B) {
	rules := make([]any, 20000)
	for i := range rules {
		rules[i] = fmt.Sprintf("Bash(k%d)", i)
	}
	generated := []map[string]any{{"allow": rules}}
	final := map[string]any{"allow": rules}
	b.ResetTimer()
	for b.Loop() {
		OwnedRulesOf(final, nil, generated)
	}
}
