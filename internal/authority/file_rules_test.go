package authority

import (
	"slices"
	"testing"
)

// The `**` shortcut holds only for a rule that is a literal folder and
// then `**`; a wildcard earlier in the rule narrows what it covers.
func TestFileCovers_APrefixShortcutNeedsALiteralPrefix(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		rule, pattern string
		want          bool
	}{
		{"**", "src/main.go", true},
		{"src/**", "src/main.go", true},
		{"src/**", "src/lib/**", true},
		{"**/secrets/**", "src/main.go", false},
		{"**/secrets/**", "README.md", false},
		{"**/secrets/**", "app/secrets/key.pem", true},
		{"src/**/gen/**", "src/main.go", false},
		{"src/**/gen/**", "src/a/gen/x.go", true},
	} {
		if got := fileCovers(tc.rule, tc.pattern); got != tc.want {
			t.Errorf("fileCovers(%q, %q) = %v, want %v", tc.rule, tc.pattern, got, tc.want)
		}
	}
}

// A pattern is counted the way a protected path matches: without regard
// to case, and inside a dependency folder the pattern itself names.
func TestBuild_FileMatchesCountNamedFoldersAndIgnoreCase(t *testing.T) {
	root := writeProject(t, map[string]string{
		"agnostic-ai.yaml":                       "version: 1\ntargets: [claude]\n",
		".agnostic-ai/settings/permissions.yaml": "permissions:\n  deny: [edit(vendor/**), edit(docs/**), edit(src/**)]\n",
		"vendor/a.go":                            "package a\n",
		"Docs/a.md":                              "x\n",
		"src/a.go":                               "package a\n",
		"src/vendor/b.go":                        "package b\n",
		"node_modules/x/src/d.js":                "x\n",
	})
	v := buildView(t, root, Options{FileMatches: true})

	if m := findResource(t, v, "files-vendor-all").Matches; m == nil || m.Count != 1 || !slices.Equal(m.Samples, []string{"vendor/a.go"}) {
		t.Errorf("vendor matches = %+v", m)
	}
	if m := findResource(t, v, "files-docs-all").Matches; m == nil || m.Count != 1 {
		t.Errorf("docs matches = %+v", m)
	}
	if m := findResource(t, v, "files-src-all").Matches; m == nil || m.Count != 1 {
		t.Errorf("src matches = %+v, want the nested vendor folder skipped", m)
	}
}
