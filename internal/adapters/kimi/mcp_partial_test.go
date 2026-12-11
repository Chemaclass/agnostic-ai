package kimi

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestMCP_PartialOverrideKeepsOnlyAdjustments(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		want map[string]any
	}{
		"disabled": {
			meta: map[string]any{"disabled": true},
			want: map[string]any{"enabled": false},
		},
		"native enabled": {
			meta: map[string]any{"x-kimi": map[string]any{"enabled": true}},
			want: map[string]any{"enabled": true},
		},
		"tool filters and deferral": {
			meta: map[string]any{"disabled": false, "x-kimi": map[string]any{"deferred": true, "enabledTools": []any{"search"}, "disabledTools": []any{"drop"}}},
			want: map[string]any{"enabled": true, "deferred": true, "enabledTools": []any{"search"}, "disabledTools": []any{"drop"}},
		},
		"empty tool list": {
			meta: map[string]any{"x-kimi": map[string]any{"enabledTools": []any{}}},
			want: map[string]any{"enabledTools": []any{}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := (Adapter{}).CheckedUserMCPServers([]spec.Entry{{Name: "docs", Meta: tc.meta}}, emit.DiscardNotes)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got["docs"], tc.want) {
				t.Errorf("docs = %#v, want %#v", got["docs"], tc.want)
			}
		})
	}
}

func TestMCP_PartialOverrideRefusesWhatKimiRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		want string
	}{
		"env":            {map[string]any{"disabled": true, "env": map[string]any{"TOKEN": "x"}}, "env"},
		"headers":        {map[string]any{"disabled": true, "x-kimi": map[string]any{"headers": map[string]any{"X-Key": "x"}}}, "headers"},
		"args":           {map[string]any{"disabled": true, "args": []any{"-y"}}, "args"},
		"timeout":        {map[string]any{"disabled": true, "x-kimi": map[string]any{"startupTimeoutMs": 10}}, "startupTimeoutMs"},
		"executor":       {map[string]any{"disabled": true, "x-kimi": map[string]any{"executor": "local"}}, "executor"},
		"bad bool":       {map[string]any{"x-kimi": map[string]any{"deferred": "yes"}}, "deferred"},
		"bad tool list":  {map[string]any{"x-kimi": map[string]any{"enabledTools": "search"}}, "enabledTools"},
		"no adjustments": {map[string]any{"description": "docs"}, "requires command"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := (Adapter{}).CheckedUserMCPServers([]spec.Entry{{Name: "docs", Meta: tc.meta}}, emit.DiscardNotes)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "docs") {
				t.Errorf("error = %v, want one naming docs and %q", err, tc.want)
			}
		})
	}
}

func TestMCP_ConnectionFieldsKeepFullValidation(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"transport only": {"disabled": true, "type": "http"},
		"stdio":          {"disabled": true, "type": "stdio"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := (Adapter{}).CheckedUserMCPServers([]spec.Entry{{Name: "docs", Meta: meta}}, emit.DiscardNotes); err == nil {
				t.Error("connection fields without command or url were accepted")
			}
		})
	}
}
