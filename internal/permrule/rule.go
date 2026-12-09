package permrule

import (
	"iter"
	"slices"
	"strings"
)

type Rule struct {
	text         string
	patternStart int
}

// Parse splits a tool from its optional pattern. A missing closing parenthesis leaves the parts available for callers that inspect incomplete rules.
func Parse(text string) (Rule, bool) {
	rule := Rule{text: text, patternStart: strings.IndexByte(text, '(') + 1}
	return rule, !rule.Scoped() || strings.HasSuffix(rule.RawPattern(), ")")
}

func (r Rule) Scoped() bool { return r.patternStart != 0 }

func (r Rule) Tool() string {
	if r.Scoped() {
		return r.text[:r.patternStart-1]
	}
	return r.text
}

func (r Rule) Pattern() string { return strings.TrimSuffix(r.RawPattern(), ")") }

// RawPattern keeps the closing parenthesis for callers that rewrite the rule text.
func (r Rule) RawPattern() string {
	if r.Scoped() {
		return r.text[r.patternStart:]
	}
	return ""
}

func (r Rule) IsBash() bool { return strings.TrimSpace(r.Tool()) == "Bash" }

func (r Rule) IsFile() bool { return slices.Contains(fileTools, strings.TrimSpace(r.Tool())) }

func (r Rule) AsEdit() string {
	trimmed, _ := Parse(strings.TrimSpace(r.text))
	tool := trimmed.Tool()
	if !trimmed.Scoped() || tool == "Edit" || EditField(tool) == "" {
		return r.text
	}
	return "Edit(" + trimmed.RawPattern()
}

var fileTools = []string{"Read", "Edit", "Write", "MultiEdit", "NotebookEdit"}

func FileTools() iter.Seq[string] { return slices.Values(fileTools) }

func EditField(tool string) string {
	if tool == "Read" || !slices.Contains(fileTools, tool) {
		return ""
	}
	if tool == "NotebookEdit" {
		return "notebook_path"
	}
	return "file_path"
}
