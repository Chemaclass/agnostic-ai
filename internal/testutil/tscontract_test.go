package testutil

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func TestUIContract_ReadsEmbeddedGoAndNestedTypeScriptFields(t *testing.T) {
	type summary struct {
		Promoted string `json:"promoted"`
		Skipped  string `json:"-"`
	}
	type reply struct {
		summary `json:",inline"`
		Child   summary `json:"child"`
		Default string
	}
	source := `
		export type Common = { promoted: string }
		export interface Reply extends Common {
		  readonly child?: { promoted: Record<string, { ignored: string }>; marker?: '}' }
		  /* Property-looking text inside a comment: ignored */
		  Default: string
		}
	`
	types := readTypeScriptContract(source)
	got, err := types.fieldsAt("Reply")
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(maps.Keys(jsonContractNames(reflect.TypeFor[reply]())))
	if names := slices.Sorted(maps.Keys(got)); !slices.Equal(names, want) {
		t.Errorf("Reply fields = %v, want %v", names, want)
	}
	nested, err := types.fieldsAt("Reply.child")
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(nested)); !slices.Equal(got, []string{"marker", "promoted"}) {
		t.Errorf("Reply.child fields = %v, want marker and promoted", got)
	}
}
