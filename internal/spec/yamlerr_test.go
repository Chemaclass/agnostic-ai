package spec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// codePrefix is the AAI-001 prefix that errs.Coded prepends to spec
// parse errors. Tests assert against the body after the prefix so the
// error code stays orthogonal to position formatting.
const codePrefix = "[AAI-001] "

func TestFormatYAMLError_LineAndCol(t *testing.T) {
	t.Parallel()
	err := errors.New("yaml: line 3: column 5: did not find expected key")
	got := formatYAMLError("rules/x.md", err, 1, nil).Error()
	want := codePrefix + "rules/x.md:4:5: did not find expected key"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormatYAMLError_LineOnly(t *testing.T) {
	t.Parallel()
	err := errors.New("yaml: line 2: mapping values are not allowed in this context")
	got := formatYAMLError("hooks/h.yaml", err, 0, nil).Error()
	want := codePrefix + "hooks/h.yaml:2:1: mapping values are not allowed in this context"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormatYAMLError_Unparseable(t *testing.T) {
	t.Parallel()
	err := errors.New("totally unrecognized format")
	got := formatYAMLError("p.md", err, 0, nil).Error()
	want := codePrefix + "p.md:1:1: totally unrecognized format"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormatYAMLError_NilReturnsNil(t *testing.T) {
	t.Parallel()
	if formatYAMLError("x", nil, 0, nil) != nil {
		t.Error("expected nil error to round-trip")
	}
}

func TestFormatYAMLError_TypeErrorUsesFirstMessage(t *testing.T) {
	t.Parallel()
	te := &yaml.TypeError{Errors: []string{
		"yaml: line 4: column 1: cannot unmarshal !!str into int",
	}}
	got := formatYAMLError("mcps/m.yaml", te, 0, nil).Error()
	want := codePrefix + "mcps/m.yaml:4:1: cannot unmarshal !!str into int"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestYAMLErrorMessages_WrappedTypeErrorKeepsEachMessage(t *testing.T) {
	t.Parallel()
	te := &yaml.TypeError{Errors: []string{
		"line 2: cannot unmarshal !!str into int",
		"line 5: cannot unmarshal !!seq into string",
	}}
	got := yamlErrorMessages(fmt.Errorf("decode: %w", te))
	if len(got) != 2 || got[0] != te.Errors[0] || got[1] != te.Errors[1] {
		t.Errorf("got %q, want %q", got, te.Errors)
	}
}

func TestParseMarkdown_FrontmatterErrorIncludesPathAndLine(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.md")
	// `:` at start of yaml line is invalid; yaml reports the offending
	// line within the frontmatter block, which the formatter then
	// shifts by +1 to account for the `---` opener.
	content := "---\n: : :\n---\nbody\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := parseMarkdown(path)
	if err == nil {
		t.Fatal("expected parse error")
	}
	msg := err.Error()
	if !strings.Contains(msg, path) {
		t.Errorf("error %q missing path", msg)
	}
	if !strings.Contains(msg, ":2:") && !strings.Contains(msg, ":3:") {
		t.Errorf("error %q missing line number", msg)
	}
}

func TestParseYAML_ErrorIncludesPathAndPosition(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "h.yaml")
	// yaml.v3 reports a position for this construct; the exact line
	// number depends on the parser, so the test asserts the
	// `path:line:col:` envelope is present rather than a specific
	// line.
	content := "name: foo\nfoo: [1, 2,\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := parseYAML(path)
	if err == nil {
		t.Fatal("expected parse error")
	}
	if !strings.HasPrefix(err.Error(), codePrefix+path+":") {
		t.Errorf("error %q does not start with %q", err.Error(), codePrefix+path+":")
	}
	body := strings.TrimPrefix(err.Error(), codePrefix)
	parts := strings.SplitN(body, ":", 4)
	if len(parts) < 4 {
		t.Errorf("error %q missing line:col envelope", err.Error())
	}
}

func TestParseMarkdown_OneLineFrontmatterNamesItsLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(path, []byte("---\nname: [x\n---\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := parseMarkdown(path)
	if err == nil || !strings.Contains(err.Error(), path+":2:") {
		t.Errorf("err = %v, want line 2", err)
	}
}

func TestParseMarkdown_FrontmatterErrorCountsLeadingBlankLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(path, []byte("\U0000FEFF\r\n\r\n---\r\nname: [x\r\n---\r\nBody\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := parseMarkdown(path)
	if err == nil || !strings.Contains(err.Error(), path+":4:") {
		t.Errorf("err = %v, want line 4", err)
	}
}
