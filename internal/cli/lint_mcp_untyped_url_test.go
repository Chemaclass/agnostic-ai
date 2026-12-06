package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintMCPMissingRequiredField_NamesTheMissingTypeForAURL(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindMCP, Name: "typeless", Meta: map[string]any{"url": "https://example.test/mcp"}}
	findings := lintMCPMissingRequiredField([]spec.Entry{entry}, "claude")
	if len(findings) != 1 || findings[0].Code != "LINT008" || findings[0].Severity != lintError {
		t.Fatalf("findings = %v, want one LINT008 error", findings)
	}
	for _, want := range []string{`"typeless"`, "`url:`", "`type: http`", "sse", "ws"} {
		if !strings.Contains(findings[0].Message, want) {
			t.Errorf("message misses %s: %s", want, findings[0].Message)
		}
	}
	if strings.Contains(findings[0].Message, "add `command:`") {
		t.Errorf("message points to command although the spec has a url: %s", findings[0].Message)
	}
}

func TestLintMCPMissingRequiredField_KeepsTheCommandMessageWithoutAURL(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindMCP, Name: "bare", Meta: map[string]any{}}
	findings := lintMCPMissingRequiredField([]spec.Entry{entry}, "claude")
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "add `command:`") {
		t.Errorf("findings = %v, want the command message", findings)
	}
}
