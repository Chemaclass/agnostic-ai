package spec

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func mappingValueNode(t *testing.T, doc, key string) *yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(doc), &node); err != nil {
		t.Fatal(err)
	}
	root := node.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return root.Content[i+1]
		}
	}
	t.Fatalf("no key %q in %q", key, doc)
	return nil
}

// decodeNodeValue must return what yaml's own Decode returns, or the
// same error, for every shape a spec can hold.
func TestDecodeNodeValue_MatchesYAMLDecode(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"string map":      "v:\n  a: b\n  c: 1\n  d: true\n  e: ~\n  f: 1.5\n",
		"nested":          "v:\n  a:\n    b:\n      - 1\n      - {c: d}\n      - [x, y]\n",
		"int keys":        "v:\n  1: a\n  2: b\n",
		"mixed keys":      "v:\n  1: a\n  b: c\n  true: d\n  null: e\n",
		"empty map":       "v: {}\n",
		"empty list":      "v: []\n",
		"null":            "v:\n",
		"scalar":          "v: hello\n",
		"quoted keys":     "v:\n  \"1\": a\n  '2': b\n",
		"null values":     "v:\n  a:\n  b: ~\n",
		"timestamp":       "v:\n  a: 2024-01-02T03:04:05Z\n  b: 2024-01-02\n",
		"binary":          "v:\n  a: !!binary aGVsbG8=\n",
		"anchor alias":    "x: &a {k: v}\nv:\n  one: *a\n  two: *a\n",
		"alias value":     "x: &a {k: v}\nv: *a\n",
		"merge key":       "x: &a {k: v, z: 1}\nv:\n  <<: *a\n  z: 2\n  y: 3\n",
		"merge sequence":  "x: &a {k: v}\ny: &b {m: n}\nv:\n  <<: [*a, *b]\n",
		"tagged map":      "v: !!map\n  a: 1\n",
		"set tag":         "v: !!set\n  a: ~\n  b: ~\n",
		"custom tag":      "v: !custom\n  a: 1\n",
		"flow in block":   "v:\n  a: {b: [1, 2, {c: d}]}\n",
		"multiline":       "v:\n  a: |\n    line one\n    line two\n  b: >\n    folded\n    text\n",
		"duplicate":       "v:\n  a: 1\n  b: 2\n  a: 3\n",
		"nested dup":      "v:\n  x:\n    a: 1\n    a: 2\n  y:\n    b: 1\n    b: 2\n    b: 3\n",
		"dup in sequence": "v:\n  - {a: 1, a: 2}\n  - {c: 1}\n",
		"dup kinds":       "v:\n  1: a\n  \"1\": b\n",
		"complex key":     "v:\n  ? [a, b]\n  : c\n",
		"bad merge":       "v:\n  <<: notamap\n",
	}
	for name, doc := range docs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			node := mappingValueNode(t, doc, "v")
			var want any
			wantErr := node.Decode(&want)

			got, gotErr := decodeNodeValue(node)

			if (wantErr == nil) != (gotErr == nil) || (wantErr != nil && wantErr.Error() != gotErr.Error()) {
				t.Fatalf("error %v, want %v", gotErr, wantErr)
			}
			if wantErr == nil && !reflect.DeepEqual(got, want) {
				t.Errorf("value %#v, want %#v", got, want)
			}
		})
	}
}

// finishesWithin runs work on its own goroutine and fails the test when
// it takes longer than limit, so a quadratic cost fails fast instead of
// holding the suite. The sizes below make the old code take a minute or
// more and the linear code well under a second, so the limit leaves
// room for a slow or busy runner.
func finishesWithin(t *testing.T, limit time.Duration, work func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("not done after %v", limit)
	}
}

// Parsing a long nested mapping must cost time linear in its size:
// yaml's own Decode takes minutes at this size.
func TestParseYAMLBytes_LongNestedMappingIsLinear(t *testing.T) {
	t.Parallel()
	const keys = 200000
	finishesWithin(t, 30*time.Second, func() {
		var doc strings.Builder
		doc.WriteString("name: srv\ncommand: run\nenv:\n")
		for i := range keys {
			fmt.Fprintf(&doc, "  K%d: v%d\n", i, i)
		}
		entry, err := ParseYAMLBytes(KindMCP, []byte(doc.String()))
		if err != nil {
			t.Error(err)
			return
		}
		env, _ := entry.Meta["env"].(map[string]any)
		order := entry.NestedKeys["env"]
		last := fmt.Sprintf("K%d", keys-1)
		if len(env) != keys || env[last] != fmt.Sprintf("v%d", keys-1) || len(order) != keys || order[0] != "K0" || order[keys-1] != last {
			t.Errorf("env holds %d keys, key order %d", len(env), len(order))
		}
	})
}

func TestMergeNestedKeys_LongObjectIsLinear(t *testing.T) {
	t.Parallel()
	const n = 200000
	finishesWithin(t, 20*time.Second, func() {
		keys := make([]string, n)
		object := make(map[string]any, n)
		for i := range keys {
			keys[i] = fmt.Sprintf("K%d", i)
			object[keys[i]] = i
		}
		meta := map[string]any{"env": object}
		orders := map[string][]string{"env": keys}
		got := mergeNestedKeys(orders, orders, meta)
		if len(got["env"]) != n || got["env"][n-1] != keys[n-1] {
			t.Errorf("merged %d keys", len(got["env"]))
		}
	})
}

func BenchmarkParseYAMLBytes_LongNestedMapping(b *testing.B) {
	var doc strings.Builder
	doc.WriteString("name: srv\ncommand: run\nenv:\n")
	for i := range 20000 {
		fmt.Fprintf(&doc, "  K%d: v%d\n", i, i)
	}
	data := []byte(doc.String())
	b.ResetTimer()
	for b.Loop() {
		if _, err := ParseYAMLBytes(KindMCP, data); err != nil {
			b.Fatal(err)
		}
	}
}
