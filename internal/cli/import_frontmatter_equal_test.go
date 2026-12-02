package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Import reported AAI-203 for a skill whose frontmatter parses the same
// as the native copy but is written another way (#2182).
func TestImport_EqualFrontmatterIsNeitherAConflictNorARewrite(t *testing.T) {
	const native = "---\nname: review\ndescription: Review a pull request before merge.\n---\nBody\n"
	for _, tc := range []struct {
		name   string
		source string
	}{
		{"folded scalar", "---\nname: review\ndescription: >-\n  Review a pull request before merge.\n---\nBody\n"},
		{"literal scalar", "---\nname: review\ndescription: |-\n  Review a pull request before merge.\n---\nBody\n"},
		{"double quoted", "---\nname: review\ndescription: \"Review a pull request before merge.\"\n---\nBody\n"},
		{"single quoted", "---\nname: review\ndescription: 'Review a pull request before merge.'\n---\nBody\n"},
		{"key order", "---\ndescription: Review a pull request before merge.\nname: review\n---\nBody\n"},
		{"comment", "---\n# kept by hand\nname: review\ndescription: Review a pull request before merge.\n---\nBody\n"},
		{"byte order mark", "\U0000FEFF" + native},
		{"leading blank line", "\n" + native},
		{"CRLF", strings.ReplaceAll(native, "\n", "\r\n")},
	} {
		for _, tool := range []struct{ target, native string }{
			{"cursor", ".cursor/skills/review/SKILL.md"},
			{"claude", ".claude/skills/review/SKILL.md"},
		} {
			t.Run(tool.target+"/"+tc.name, func(t *testing.T) {
				testutil.Chdir(t, t.TempDir())
				silence(t)
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+tool.target+"]\n")
				writeFile(t, ".agnostic-ai/skills/review/SKILL.md", tc.source)
				writeFile(t, tool.native, native)
				stamp := time.Unix(1_000_000_000, 0)
				if err := os.Chtimes(".agnostic-ai/skills/review/SKILL.md", stamp, stamp); err != nil {
					t.Fatal(err)
				}

				if out, err := runCLI(t, "import", tool.target); err != nil {
					t.Fatalf("import stopped on equal content: %v\n%s", err, out)
				}

				if got := readFile(t, ".agnostic-ai/skills/review/SKILL.md"); got != tc.source {
					t.Errorf("source = %q, want it byte-identical to %q", got, tc.source)
				}
				info, err := os.Stat(".agnostic-ai/skills/review/SKILL.md")
				if err != nil {
					t.Fatal(err)
				}
				if !info.ModTime().Equal(stamp) {
					t.Error("import rewrote the source file")
				}
			})
		}
	}
}

func TestSameSpecMarkdown_KeepsMarkdownBetweenDividersInTheBody(t *testing.T) {
	existing := []byte("\U0000FEFF---\n# Heading\n---\nBody\n")
	imported := []byte("---\n---\nBody\n")
	if sameSpecMarkdown(existing, imported) {
		t.Error("a Markdown heading changed the body")
	}
}

func TestFrontmatterNode_PreservesNativeOpeningDelimiter(t *testing.T) {
	data := []byte("\U0000FEFF---\nname: review\n---\nBody\n")
	if _, _, ok := frontmatterNode(data); ok {
		t.Error("the native reader accepted a header its metadata checks do not read")
	}
	mapping, _, ok := specFrontmatterNode(data)
	if !ok || mappingValue(mapping, "name") == nil {
		t.Error("the spec reader did not find the header")
	}
}

func TestRewriteSpecFrontmatter_PreservesOpener(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"spaced opener", "---  \r\nname: build\r\n---\r\nBody\r\n", "---  \r\nname: test\r\n---\r\nBody\r\n"},
		{"empty header", "---\n---\nBody\n", "---\nname: test\n---\nBody\n"},
		{"inline opener", "---name: build\n---\nBody\n", "---name: test\n---\nBody\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rewriteSpecFrontmatter([]byte(tc.input), func(string) string { return "name: test" })
			if string(got) != tc.want {
				t.Errorf("edited file = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestImport_DifferentFrontmatterOrBodyStillConflicts(t *testing.T) {
	const folded = "---\nname: review\ndescription: >-\n  Review a pull request before merge.\n---\nBody\n"
	const plain = "---\nname: review\ndescription: Review a pull request before merge.\n---\nBody\n"
	for name, tc := range map[string]struct{ source, native string }{
		"description": {folded, "---\nname: review\ndescription: Review a pull request after merge.\n---\nBody\n"},
		"body":        {folded, "---\nname: review\ndescription: Review a pull request before merge.\n---\nOther\n"},
		"extra key":   {folded, "---\nname: review\ndescription: Review a pull request before merge.\nlicense: MIT\n---\nBody\n"},
		// `>` keeps the trailing newline, so the value differs from the plain scalar.
		"folded keep, not last key": {"---\ndescription: >\n  Review a pull request before merge.\nname: review\n---\nBody\n", plain},
	} {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
			writeFile(t, ".agnostic-ai/skills/review/SKILL.md", tc.source)
			writeFile(t, ".cursor/skills/review/SKILL.md", tc.native)

			_, err := runCLI(t, "import", "cursor")

			if errs.CodeOf(err) != errs.CodeImportWouldReplace {
				t.Fatalf("import did not stop on different content: %v", err)
			}
			if got := readFile(t, ".agnostic-ai/skills/review/SKILL.md"); got != tc.source {
				t.Errorf("source = %q, want it untouched", got)
			}
		})
	}
}

// Rules and commands are written whole instead of merged, and equal
// frontmatter has to hold there too (#2182).
func TestImport_EqualFrontmatterHoldsForRulesAndCommands(t *testing.T) {
	const folded = "---\nname: style\ndescription: >-\n  Keep the style guide.\n---\nBody\n"
	const plain = "---\nname: style\ndescription: Keep the style guide.\n---\nBody\n"
	for _, tc := range []struct{ name, target, native, nativeBody, source string }{
		{"cursor rule", "cursor", ".cursor/rules/style.mdc", "---\ndescription: Keep the style guide.\nglobs: \"**/*\"\n---\nBody\n", ".agnostic-ai/rules/style.md"},
		{"claude rule", "claude", ".claude/rules/style.md", plain, ".agnostic-ai/rules/style.md"},
		{"claude command", "claude", ".claude/commands/style.md", plain, ".agnostic-ai/commands/style.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+tc.target+"]\n")
			writeFile(t, tc.source, folded)
			writeFile(t, tc.native, tc.nativeBody)
			stamp := time.Unix(1_000_000_000, 0)
			if err := os.Chtimes(tc.source, stamp, stamp); err != nil {
				t.Fatal(err)
			}

			if out, err := runCLI(t, "import", tc.target); err != nil {
				t.Fatalf("import stopped on equal content: %v\n%s", err, out)
			}

			if got := readFile(t, tc.source); got != folded {
				t.Errorf("source = %q, want it byte-identical to %q", got, folded)
			}
			info, err := os.Stat(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(stamp) {
				t.Error("import rewrote the source file")
			}
		})
	}
}
