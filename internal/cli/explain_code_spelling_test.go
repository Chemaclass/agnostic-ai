package cli

import "testing"

func TestCanonicalCode(t *testing.T) {
	for in, want := range map[string]string{
		"lint007":       "LINT007",
		"LINT7":         "LINT007",
		"Lint-7":        "LINT007",
		"aai301":        "AAI-301",
		"aai-301":       "AAI-301",
		"AAI-301":       "AAI-301",
		"lint999":       "LINT999",
		"aai999":        "AAI-999",
		"aai9999":       "AAI-9999",
		"AAI-9999":      "AAI-9999",
		"aai-1":         "AAI-001",
		"lint1234":      "lint1234",
		"linting":       "linting",
		"rules/lint.md": "rules/lint.md",
	} {
		if got := canonicalCode(in); got != want {
			t.Errorf("canonicalCode(%q) = %q, want %q", in, got, want)
		}
	}
}
