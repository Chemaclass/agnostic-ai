package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const packCheckSkill = "---\nname: guide\ndescription: Read the guide before using the library\n---\n\nRead the reference.\n"

func makePackCheckFixture(t *testing.T) string {
	t.Helper()
	dir := testutil.TempCwd(t)
	writeFile(t, "pack/skills/guide/SKILL.md", packCheckSkill)
	writeFile(t, "pack/skills/guide/references/ref.txt", "reference\n")
	writeFile(t, "pack/mcps/demo.yaml", "name: demo\ndescription: Demo server\ncommand: demo-server\nargs: [serve]\n")
	writeFile(t, "pack/rules/style.md", "---\nname: style\ndescription: Keep the style\nglobs: \"**/*.go\"\n---\n\nUse gofmt.\n")
	return dir
}

type packCheckJSON struct {
	Pack     string `json:"pack"`
	Findings []struct {
		Code     string `json:"code"`
		Severity string `json:"severity"`
		Path     string `json:"path"`
		Message  string `json:"message"`
	} `json:"findings"`
	Targets []struct {
		Target string `json:"target"`
		Gets   []struct {
			Kind  string   `json:"kind"`
			Name  string   `json:"name"`
			Files []string `json:"files"`
		} `json:"gets"`
		Leaves []struct {
			Kind   string `json:"kind"`
			Name   string `json:"name"`
			Reason string `json:"reason"`
		} `json:"leaves"`
	} `json:"targets"`
}

func runPackCheckJSON(t *testing.T, args ...string) packCheckJSON {
	t.Helper()
	out, err := runCLI(t, append([]string{"packs", "check"}, append(args, "--json")...)...)
	if err != nil {
		t.Fatalf("packs check: %v\n%s", err, out)
	}
	var report packCheckJSON
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return report
}

func TestPacksCheck_ReportsWhatEachToolGetsAndLeavesOut(t *testing.T) {
	makePackCheckFixture(t)
	out, err := runCLI(t, "packs", "check", "./pack", "--targets", "claude,aider")
	if err != nil {
		t.Fatalf("packs check: %v\n%s", err, out)
	}
	for _, want := range []string{"claude", ".claude/skills/guide/SKILL.md", ".mcp.json", "aider", "no native mcp support"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q\n%s", want, out)
		}
	}
}

func TestPacksCheck_ShowsPathsFromThePackFolder(t *testing.T) {
	dir := makePackCheckFixture(t)
	out, err := runCLI(t, "packs", "check", "pack", "--targets", "grok")
	if err != nil {
		t.Fatalf("packs check: %v\n%s", err, out)
	}
	if strings.Contains(out, "skipped") && strings.Contains(out, dir) {
		t.Errorf("a reason names the machine path %s\n%s", dir, out)
	}
}

func TestPacksCheck_ExitsNonZeroAndNamesTheFileOnALintError(t *testing.T) {
	makePackCheckFixture(t)
	writeFile(t, "pack/mcps/broken.yaml", "name: broken\ndescription: No way to start\n")
	out, err := runCLI(t, "packs", "check", "pack")
	if err == nil {
		t.Fatalf("packs check passed a server with no command\n%s", out)
	}
	for _, want := range []string{"LINT008", "broken.yaml"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q\n%s", want, out)
		}
	}
	report := func() packCheckJSON {
		var r packCheckJSON
		out, _ := runCLI(t, "packs", "check", "pack", "--json")
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		return r
	}()
	found := false
	for _, f := range report.Findings {
		found = found || f.Code == "LINT008" && f.Severity == "error" && strings.HasSuffix(f.Path, "mcps/broken.yaml")
	}
	if !found {
		t.Errorf("JSON findings lack LINT008 on mcps/broken.yaml: %+v", report.Findings)
	}
}

func TestPacksCheck_RefusesALinkLeavingThePack(t *testing.T) {
	makePackCheckFixture(t)
	writeFile(t, "secret.md", "---\nname: secret\ndescription: Outside the pack\n---\n\nPrivate text.\n")
	if err := os.Symlink(filepath.Join("..", "secret.md"), "pack/rules/leak.md"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	out, err := runCLI(t, "packs", "check", "pack")
	if err == nil {
		t.Fatalf("packs check read through a link out of the pack\n%s", out)
	}
	if !strings.Contains(err.Error(), "leak.md") {
		t.Errorf("error does not name the link: %v", err)
	}
	if strings.Contains(out, "Private text") || strings.Contains(out, "secret") && strings.Contains(out, "gets") {
		t.Errorf("output used the linked file\n%s", out)
	}
}

func TestPacksCheck_AllowsALinkInsideThePackAndAPackThatIsALink(t *testing.T) {
	makePackCheckFixture(t)
	if err := os.Symlink("ref.txt", "pack/skills/guide/references/alias.txt"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink("pack", "pack-link"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if out, err := runCLI(t, "packs", "check", "pack-link"); err != nil {
		t.Fatalf("a pack named through a link: %v\n%s", err, out)
	}
}

func TestPacksCheck_WritesNothingAndRunsNothing(t *testing.T) {
	dir := makePackCheckFixture(t)
	writeFile(t, "pack/mcps/runner.yaml", "name: runner\ndescription: Would write a file\ncommand: touch\nargs: [ran.txt]\n")
	writeFile(t, "pack/hooks/mark.yaml", "name: mark\ndescription: Would write a file\nevent: PostToolUse\nmatcher: Edit\ncommand: touch hook-ran.txt\n")
	snapshot := func() []string {
		var files []string
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, _ error) error {
			info, err := d.Info()
			if err == nil {
				rel, _ := filepath.Rel(dir, path)
				entry := rel + "|" + info.Mode().String()
				// Windows reports a folder's write time late, after the
				// last file written in it, so there only files keep theirs.
				if !d.IsDir() || runtime.GOOS != "windows" {
					entry += "|" + info.ModTime().String()
				}
				files = append(files, entry)
			}
			return nil
		})
		return files
	}
	before := snapshot()
	runPackCheckJSON(t, "pack")
	if _, err := runCLI(t, "packs", "check", "pack"); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(); !slices.Equal(before, after) {
		t.Errorf("packs check changed files\nbefore %v\nafter  %v", before, after)
	}
	mustNotExist(t, "ran.txt", "hook-ran.txt", "pack/ran.txt", "agnostic-ai.yaml", ".agnostic-ai", "agnostic.packs.lock")
}

func TestPacksCheck_MatchesWhatSyncWritesPerTool(t *testing.T) {
	dir := makePackCheckFixture(t)
	pack := filepath.Join(dir, "pack")
	report := runPackCheckJSON(t, "pack")
	if len(report.Targets) < 20 {
		t.Fatalf("the report lists %d tools, want every tool", len(report.Targets))
	}
	for _, target := range report.Targets {
		project := filepath.Join(t.TempDir(), "project")
		writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target.Target+"]\n")
		testutil.Chdir(t, project)
		if out, err := runCLI(t, "packs", "add", pack, "--name", "fixture"); err != nil {
			t.Fatalf("%s: packs add: %v\n%s", target.Target, err, out)
		}
		if out, err := runCLI(t, "sync"); err != nil {
			t.Fatalf("%s: sync: %v\n%s", target.Target, err, out)
		}
		var want []string
		for _, got := range target.Gets {
			want = append(want, got.Files...)
		}
		for _, path := range want {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s: packs check says %s is written, sync did not: %v", target.Target, path, err)
			}
		}
		// What the pack's own specs add to the project: files sync wrote
		// for a spec of the pack, found by name in the generated text.
		for _, spec := range []struct{ kind, name, marker string }{{"skill", "guide", "guide"}, {"mcp", "demo", "demo-server"}} {
			wrote := false
			_ = filepath.WalkDir(project, func(path string, d os.DirEntry, _ error) error {
				rel, _ := filepath.Rel(project, path)
				if d.IsDir() && (rel == ".agnostic-ai" || rel == ".git") {
					return filepath.SkipDir
				}
				if d.IsDir() || rel == "agnostic-ai.yaml" || rel == "agnostic.packs.lock" {
					return nil
				}
				data, _ := os.ReadFile(path)
				if (spec.kind == "skill" && strings.Contains(filepath.ToSlash(rel), "/guide/") || spec.kind == "mcp" && strings.Contains(string(data), spec.marker)) && !strings.HasPrefix(rel, ".agnostic-ai") {
					wrote = true
				}
				return nil
			})
			says := false
			for _, got := range target.Gets {
				says = says || got.Kind == spec.kind && got.Name == spec.name
			}
			if wrote != says {
				t.Errorf("%s: %s %s: sync wrote it = %v, packs check says it gets it = %v", target.Target, spec.kind, spec.name, wrote, says)
			}
		}
	}
}

func TestPacksCheck_SanitizesControlCharacters(t *testing.T) {
	makePackCheckFixture(t)
	writeFile(t, "pack/rules/ctrl.md", "---\nname: \"bad\\e[31mred\\x07name\"\ndescription: \"line\\e]0;title\\x07 end\"\n---\n\nText.\n")
	out, _ := runCLI(t, "packs", "check", "pack")
	if strings.ContainsAny(out, "\x1b\x07\r") {
		t.Errorf("output holds a control character: %q", out)
	}
	out, _ = runCLI(t, "packs", "check", "pack", "--json")
	if strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("JSON holds a raw control character: %q", out)
	}
}

func TestPacksCheck_RefusesWhatIsNotALocalFolder(t *testing.T) {
	makePackCheckFixture(t)
	for _, arg := range []string{"github.com/acme/lib", "https://example.com/acme/lib", "missing", "pack/mcps/demo.yaml"} {
		if out, err := runCLI(t, "packs", "check", arg); err == nil {
			t.Errorf("packs check %s succeeded\n%s", arg, out)
		}
	}
}

func TestPacksCheck_RefusesAnUnknownTarget(t *testing.T) {
	makePackCheckFixture(t)
	if out, err := runCLI(t, "packs", "check", "pack", "--targets", "nope"); err == nil {
		t.Errorf("unknown target accepted\n%s", out)
	}
}

func TestPacksCheck_ErrorsHoldNoControlCharacters(t *testing.T) {
	makePackCheckFixture(t)
	_, err := runCLI(t, "packs", "check", "missing\x1b[2J")
	if err == nil || strings.ContainsAny(err.Error(), "\x1b\x07") {
		t.Errorf("folder error holds a control character or passed: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows forbids control characters in file names")
	}
	writeFile(t, "pack/mcps/b\x1b[32mG.yaml", "name: [unterminated\n")
	_, err = runCLI(t, "packs", "check", "pack")
	if err == nil {
		t.Fatal("a broken spec passed")
	}
	if strings.ContainsAny(err.Error(), "\x1b\x07") {
		t.Errorf("error holds a control character: %q", err)
	}
	if err := os.Symlink("/etc/passwd", "pack/skills/guide/a\x1b[31mRED"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := runCLI(t, "packs", "check", "pack"); err == nil || strings.ContainsAny(err.Error(), "\x1b\x07") {
		t.Errorf("link error holds a control character or passed: %v", err)
	}
}

func TestPacksCheck_ReportsEachFindingOnce(t *testing.T) {
	makePackCheckFixture(t)
	writeFile(t, "pack/hooks/h.yaml", "name: h\ndescription: Bad event\non: after-edit\ncommand: echo hi\n")
	report := runPackCheckJSONAllowFailure(t, "pack")
	seen := map[string]bool{}
	for _, f := range report.Findings {
		key := f.Path + "\x00" + f.Message
		if seen[key] {
			t.Errorf("finding reported twice: %s %s", f.Path, f.Message)
		}
		seen[key] = true
	}
	if len(report.Findings) == 0 {
		t.Error("the fixture reports no finding")
	}
}

func TestPacksCheck_JSONListsNoFindingsAsAnEmptyList(t *testing.T) {
	makePackCheckFixture(t)
	out, err := runCLI(t, "packs", "check", "pack", "--json", "--targets", "claude")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `"findings": []`) {
		t.Errorf("findings is not an empty list\n%s", out)
	}
}

func runPackCheckJSONAllowFailure(t *testing.T, args ...string) packCheckJSON {
	t.Helper()
	out, _ := runCLI(t, append([]string{"packs", "check"}, append(args, "--json")...)...)
	var report packCheckJSON
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return report
}
