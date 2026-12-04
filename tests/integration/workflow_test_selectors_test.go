package integration

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestWorkflowTestSelectors_MatchDeclaredTests(t *testing.T) {
	root := repoRoot(t)
	const workflowDir = ".github/workflows"
	dir := filepath.Join(root, workflowDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	testNames := map[string][]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		switch filepath.Ext(entry.Name()) {
		case ".yml", ".yaml":
		default:
			continue
		}
		rel := workflowDir + "/" + entry.Name()
		for i, line := range strings.Split(readRepoFile(t, rel), "\n") {
			pkg, pattern, err := workflowTestSelector(line)
			if err != nil {
				t.Errorf("%s:%d: %v", rel, i+1, err)
				continue
			}
			if pkg == "" {
				continue
			}
			names, ok := testNames[pkg]
			if !ok {
				names, err = declaredWorkflowTests(filepath.Join(root, pkg))
				if err != nil {
					t.Errorf("%s:%d: %v", rel, i+1, err)
					continue
				}
				testNames[pkg] = names
			}
			branches, err := workflowTestBranches(pattern)
			if err != nil {
				t.Errorf("%s:%d: %v", rel, i+1, err)
				continue
			}
			for _, branch := range branches {
				matches, err := regexp.Compile(branch.expression)
				if err != nil {
					t.Errorf("%s:%d: invalid -run alternative %q: %v", rel, i+1, branch.source, err)
					continue
				}
				if !slices.ContainsFunc(names, matches.MatchString) {
					t.Errorf("%s:%d: -run alternative %q matches no test in %s", rel, i+1, branch.source, filepath.ToSlash(pkg))
				}
			}
		}
	}
}

var workflowGoTestLine = regexp.MustCompile(`^[ \t]*(?:(?:-[ \t]+)?run:[ \t]+)?go[ \t]+test[ \t]+`)
var workflowLiteralRun = regexp.MustCompile(`(?:^|[ \t])-run[ \t]+'`)

func workflowTestSelector(line string) (pkg, pattern string, err error) {
	command := workflowGoTestLine.FindString(line)
	if command == "" {
		return "", "", nil
	}
	args := strings.TrimPrefix(line, command)
	run := workflowLiteralRun.FindStringIndex(args)
	if run == nil {
		return "", "", nil
	}
	pattern, rest, closed := strings.Cut(args[run[1]:], "'")
	if strings.Contains(pattern, "${{") {
		return "", "", nil
	}
	if !closed || (rest != "" && !strings.ContainsRune(" \t\r", rune(rest[0]))) {
		return "", "", errors.New("expected a single-quoted literal -run value")
	}
	for _, arg := range strings.Fields(args[:run[0]] + " " + rest) {
		if !strings.HasPrefix(arg, "./") {
			continue
		}
		path := filepath.Clean(filepath.FromSlash(arg))
		if pkg != "" || !filepath.IsLocal(path) || strings.Contains(arg, "...") {
			return "", "", errors.New("literal -run requires one repository-relative package")
		}
		pkg = path
	}
	if pkg == "" {
		return "", "", errors.New("literal -run requires one repository-relative package")
	}
	return pkg, pattern, nil
}

func declaredWorkflowTests(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name == "TestMain" {
				continue
			}
			suffix, ok := strings.CutPrefix(fn.Name.Name, "Test")
			if first, _ := utf8.DecodeRuneInString(suffix); ok && !unicode.IsLower(first) {
				names = append(names, fn.Name.Name)
			}
		}
	}
	return names, nil
}

type workflowTestBranch struct {
	source     string
	expression string
}

func workflowTestBranches(pattern string) ([]workflowTestBranch, error) {
	if strings.Contains(pattern, "/") {
		return nil, fmt.Errorf("subtest separator / is unsupported in literal -run %q", pattern)
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return nil, fmt.Errorf("invalid literal -run %q: %w", pattern, err)
	}

	branches, _, err := splitWorkflowBranches(pattern)
	if err != nil {
		return nil, err
	}
	var prefix, suffix string
	if len(branches) == 1 {
		expr, anchoredStart := strings.CutPrefix(pattern, "^")
		expr, anchoredEnd := strings.CutSuffix(expr, "$")
		open := "("
		if strings.HasPrefix(expr, "(?:") {
			open = "(?:"
		}
		inside, opens := strings.CutPrefix(expr, open)
		inside, closes := strings.CutSuffix(inside, ")")
		if opens && closes {
			// A group that owns the whole expression shares its surrounding anchors.
			grouped, balanced, err := splitWorkflowBranches(inside)
			if err != nil {
				return nil, err
			}
			if balanced {
				branches = grouped
				prefix, suffix = open, ")"
				if anchoredStart {
					prefix = "^" + prefix
				}
				if anchoredEnd {
					suffix += "$"
				}
			}
		}
	}
	out := make([]workflowTestBranch, 0, len(branches))
	for _, branch := range branches {
		out = append(out, workflowTestBranch{source: branch, expression: prefix + branch + suffix})
	}
	return out, nil
}

func splitWorkflowBranches(pattern string) ([]string, bool, error) {
	var out []string
	start, depth := 0, 0
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			if strings.HasPrefix(pattern[i:], `\Q`) {
				end := strings.Index(pattern[i+2:], `\E`)
				if end < 0 {
					return append(out, pattern[start:]), depth == 0, nil
				}
				i += end + 3
			} else {
				i++
			}
		case '[':
			i += workflowClassEnd(pattern[i:])
		case '(':
			if strings.HasPrefix(pattern[i:], "(?") && !strings.HasPrefix(pattern[i:], "(?:") {
				return nil, false, fmt.Errorf("only plain and non-capturing groups are supported in literal -run %q", pattern)
			}
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil, false, nil
			}
		case '|':
			if depth == 0 {
				out = append(out, pattern[start:i])
				start = i + 1
			}
		}
	}
	return append(out, pattern[start:]), depth == 0, nil
}

func workflowClassEnd(pattern string) int {
	for i := 1; i < len(pattern); i++ {
		if pattern[i] == ']' {
			if _, err := regexp.Compile(pattern[:i+1]); err == nil {
				return i
			}
		}
	}
	return 0
}

func TestWorkflowTestSelector_ReadsLiteralCommands(t *testing.T) {
	tests := []struct{ name, line, pkg, pattern string }{
		{"shell block", "  go test -count=1 ./internal/adapters/cline -run 'VSCode|UserHooks_'", "internal/adapters/cline", "VSCode|UserHooks_"},
		{"inline run key", "run: go test ./internal/cli/ -run '^(TestServe|TestVerify)'", "internal/cli", "^(TestServe|TestVerify)"},
		{"matrix expression", "run: go test ./internal/cli -run 'TestServe|${{ matrix.run }}'", "", ""},
		{"shell variable", `go test -run "$RUN" $packages`, "", ""},
		{"other command", "echo go test ./internal/cli -run 'TestServe'", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkg, pattern, err := workflowTestSelector(tt.line)
			if err != nil || filepath.ToSlash(pkg) != tt.pkg || pattern != tt.pattern {
				t.Errorf("selector = (%q, %q, %v), want (%q, %q, nil)", pkg, pattern, err, tt.pkg, tt.pattern)
			}
		})
	}
}

func TestWorkflowTestBranches_PreservesGroupingAndAnchors(t *testing.T) {
	tests := []struct {
		pattern string
		want    []workflowTestBranch
	}{
		{
			"^(TestCodebuddy_(Import|Scoped)|TestSecond)$",
			[]workflowTestBranch{
				{"TestCodebuddy_(Import|Scoped)", "^(TestCodebuddy_(Import|Scoped))$"},
				{"TestSecond", "^(TestSecond)$"},
			},
		},
		{"^(?:TestFirst|TestSecond$)", []workflowTestBranch{{"TestFirst", "^(?:TestFirst)"}, {"TestSecond$", "^(?:TestSecond$)"}}},
		{"First|Second$", []workflowTestBranch{{"First", "First"}, {"Second$", "Second$"}}},
		{"^(TestFirst)(Suffix)$", []workflowTestBranch{{"^(TestFirst)(Suffix)$", "^(TestFirst)(Suffix)$"}}},
		{`[[:alnum:]|]+|TestLiteral\|Bar`, []workflowTestBranch{{"[[:alnum:]|]+", "[[:alnum:]|]+"}, {`TestLiteral\|Bar`, `TestLiteral\|Bar`}}},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			got, err := workflowTestBranches(tt.pattern)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("branches = (%v, %v), want (%v, nil)", got, err, tt.want)
			}
		})
	}
}

func TestWorkflowTestBranches_RejectsSubtestSelectors(t *testing.T) {
	if _, err := workflowTestBranches("TestFirst/Subtest"); err == nil || !strings.Contains(err.Error(), "subtest separator /") {
		t.Errorf("subtest selector error = %v", err)
	}
}
