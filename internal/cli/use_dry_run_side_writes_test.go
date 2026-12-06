package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A spec that takes over a JSON value the user wrote makes the sync save
// the file as <file>.bak first, and the plan says so (#4188).
func TestUseDryRun_PlansTheBackupOfAReplacedHandValue(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [opencode, codex]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, "opencode.json", `{"permission": {"read": "ask", "edit": "ask"}}`+"\n")
	writeFile(t, ".agnostic-ai/settings/policy.yaml", "permissions:\n  allow: [Read]\n")

	out := assertDryRunMatchesRealRun(t, dir, "gemini")

	if !strings.Contains(out, "  would save the value you wrote in opencode.json as opencode.json.bak\n") {
		t.Errorf("the plan misses the backup of the replaced value:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "opencode.json.bak")); err != nil {
		t.Errorf("the real run kept no backup: %v", err)
	}
}

// A dangling symlink at <file>.bak still takes the name, so the real
// sync replaces the value without a backup; the copy the plan runs in
// keeps the link, and the plan says the same (#4188).
func TestUseDryRun_PlansNoBackupWhenADanglingLinkTakesTheName(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [opencode, codex]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, "opencode.json", `{"permission": {"read": "ask", "edit": "ask"}}`+"\n")
	writeFile(t, ".agnostic-ai/settings/policy.yaml", "permissions:\n  allow: [Read]\n")
	testutil.SymlinkOrSkip(t, "gone.json", "opencode.json.bak")

	out := assertDryRunMatchesRealRun(t, dir, "gemini")

	want := "  would replace the value you wrote in opencode.json without a backup: opencode.json.bak already exists\n"
	if !strings.Contains(out, want) {
		t.Errorf("the plan misses %q:\n%s", want, out)
	}
	if target, err := os.Readlink(filepath.Join(dir, "opencode.json.bak")); err != nil || target != "gone.json" {
		t.Errorf("opencode.json.bak = %q, %v; want the dangling link kept", target, err)
	}
}

// Claude Code's settings file is merged key by key, so a key the user
// added is kept and the spec's hook change is written, even while
// <file>.bak holds something else. The plan says the file changes, not
// that it is kept (#4188).
func TestUseDryRun_PlansAMergedSettingsChangeOverAHandEdit(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".agnostic-ai/hooks/probe.yaml", "name: probe\nevent: Stop\ncommand: echo one\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	settings := readFile(t, ".claude/settings.json")
	writeFile(t, ".claude/settings.json", strings.Replace(settings, "{", `{"theme": "dark",`, 1))
	writeFile(t, ".claude/settings.json.bak", "{\"an\": \"earlier edit\"}\n")
	writeFile(t, ".agnostic-ai/hooks/probe.yaml", "name: probe\nevent: Stop\ncommand: echo two\n")

	out := assertDryRunMatchesRealRun(t, dir, "codex")

	settingsPath := filepath.Join(".claude", "settings.json")
	if !strings.Contains(out, "  would change "+settingsPath+"\n") || strings.Contains(out, "keep "+settingsPath) {
		t.Errorf("the plan should change the merged settings:\n%s", out)
	}
	got := readFile(t, filepath.Join(dir, settingsPath))
	if !strings.Contains(got, `"theme": "dark"`) || !strings.Contains(got, "echo two") {
		t.Errorf("the real run should keep the theme and write the hook:\n%s", got)
	}
}

// sharedSkillsProject syncs Claude and Codex with one skill, with
// sync.shared-skills set to shared, and returns the project folder.
func sharedSkillsProject(t *testing.T, shared bool) string {
	t.Helper()
	dir, _ := useDryRunProject(t)
	writeSharedSkillsConfig(t, shared)
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".agnostic-ai/skills/rev/SKILL.md", "---\nname: rev\ndescription: Reviews a change.\n---\n\nReview it.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	return dir
}

func writeSharedSkillsConfig(t *testing.T, shared bool) {
	t.Helper()
	cfg := "version: 1\ntargets: [claude, codex]\ngitignore:\n  enabled: false\n"
	if shared {
		cfg += "sync:\n  shared-skills: true\n"
	}
	writeFile(t, "agnostic-ai.yaml", cfg)
}

// Turning sync.shared-skills on with every skill file current makes the
// real sync swap Claude's skill folder for a link to the shared copy;
// the plan lists the link (#4188).
func TestUseDryRun_PlansASharedSkillLink(t *testing.T) {
	dir := sharedSkillsProject(t, false)
	testutil.SymlinkOrSkip(t, dir, filepath.Join(t.TempDir(), "probe"))
	writeSharedSkillsConfig(t, true)

	out, err := useOutput(t, "use", "--dry-run", "claude")
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s", err, out)
	}
	link := filepath.Join(".claude", "skills", "rev")
	if info, err := os.Lstat(filepath.Join(dir, link)); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("the dry run changed %s: %v", link, err)
	}
	if _, err := useOutput(t, "use", "claude"); err != nil {
		t.Fatalf("use: %v", err)
	}
	target, err := os.Readlink(filepath.Join(dir, link))
	if err != nil {
		t.Fatalf("the real run made no link at %s: %v", link, err)
	}
	want := "  would link " + link + " to " + target + "\n"
	if !strings.Contains(out, want) {
		t.Errorf("the plan misses %q:\n%s", want, out)
	}
}

// Where no link can be made, such as on Windows without symlink rights,
// the real sync keeps each target's copy; the plan lists no link and
// matches the real run (#4188).
func TestUseDryRun_PlansCopiesWhereNoLinkCanBeMade(t *testing.T) {
	dir := sharedSkillsProject(t, false)
	writeSharedSkillsConfig(t, true)
	prev := linkSkillFolder
	linkSkillFolder = func(string, string) error { return os.ErrPermission }
	t.Cleanup(func() { linkSkillFolder = prev })

	out := assertDryRunMatchesRealRun(t, dir, "claude")

	if strings.Contains(out, "would link ") {
		t.Errorf("the plan lists a link no run can make:\n%s", out)
	}
	link := filepath.Join(dir, ".claude", "skills", "rev")
	if info, err := os.Lstat(link); err != nil || !info.IsDir() {
		t.Errorf("the real run left %s as %v, %v; want a folder", link, info, err)
	}
}

// Turning sync.shared-skills off makes the real sync replace the link
// with Claude's own copy; the plan lists that (#4188).
func TestUseDryRun_PlansASharedSkillLinkRemoval(t *testing.T) {
	dir := sharedSkillsProject(t, true)
	testutil.SymlinkOrSkip(t, dir, filepath.Join(t.TempDir(), "probe"))
	link := filepath.Join(".claude", "skills", "rev")
	if info, err := os.Lstat(filepath.Join(dir, link)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the shared sync made no link at %s: %v", link, err)
	}
	writeSharedSkillsConfig(t, false)

	out, err := useOutput(t, "use", "--dry-run", "claude")
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s", err, out)
	}
	if info, err := os.Lstat(filepath.Join(dir, link)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the dry run changed %s: %v", link, err)
	}
	want := "  would replace the link " + link + " with its own files\n"
	if !strings.Contains(out, want) {
		t.Errorf("the plan misses %q:\n%s", want, out)
	}
	if _, err := useOutput(t, "use", "claude"); err != nil {
		t.Fatalf("use: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(dir, link)); err != nil || !info.IsDir() {
		t.Errorf("the real run left %s as %v, %v; want a folder", link, info, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, link, "SKILL.md")); err != nil {
		t.Errorf("the real run wrote no SKILL.md in %s: %v", link, err)
	}
}

// Claude Code's personal settings hold the absolute path of this
// checkout's memory folder. The plan runs in a copy of the project, but
// names the project's folder, so a use that changes nothing plans
// nothing (#4188).
func TestUseDryRun_PlansNothingForTheCheckoutMemoryPath(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nbuiltins: [memory]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if !strings.Contains(readFile(t, filepath.Join(".claude", "settings.local.json")), "autoMemoryDirectory") {
		t.Fatal("the sync wrote no autoMemoryDirectory")
	}

	out := assertDryRunMatchesRealRun(t, dir, "claude")

	if strings.Contains(out, "settings.local.json") {
		t.Errorf("the plan changes Claude Code's personal settings:\n%s", out)
	}
}

// Claude Code's personal settings name this checkout's memory folder, so
// the sync keeps them out of Git through info/exclude, outside the
// project's files; the plan says so, and the real run writes it (#4188).
func TestUseDryRun_PlansTheInfoExcludeLine(t *testing.T) {
	isolateGit(t)
	dir, _ := useDryRunProject(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: [memory]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	exclude := filepath.Join(dir, ".git", "info", "exclude")
	before, _ := os.ReadFile(exclude)

	out, err := useOutput(t, "use", "--dry-run", "claude")
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s", err, out)
	}
	line := "  would add **/.claude/settings.local.json to .git/info/exclude\n"
	if !strings.Contains(out, line) {
		t.Errorf("the plan misses %q:\n%s", line, out)
	}
	if after, _ := os.ReadFile(exclude); string(after) != string(before) {
		t.Errorf("the dry run changed info/exclude:\n%s", after)
	}
	if out, err := useOutput(t, "use", "claude"); err != nil {
		t.Fatalf("use: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(exclude); !strings.Contains(string(after), "**/.claude/settings.local.json\n") {
		t.Errorf("the real run left info/exclude without the line:\n%s", after)
	}
}

// In repo mode the sync seeds the empty personal store in the agnostic-ai
// home from this checkout's folder; the plan names it, and the real run
// copies the fact (#4188).
func TestUseDryRun_PlansThePersonalMemorySeed(t *testing.T) {
	isolateGit(t)
	repoMemoryProject(t, true)
	t.Setenv("HOME", t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: [memory]\ngitignore:\n  enabled: true\n")
	writeStore(t, filepath.Join(".agnostic-ai", "local", "memory"), map[string]string{"tabs.md": tabsFact})
	store := memoryPaths(t)["personal"]

	out, err := useOutput(t, "use", "--dry-run", "gemini")
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s", err, out)
	}
	line := "  would seed personal memory in " + filepath.ToSlash(store) + " with 1 fact\n"
	if !strings.Contains(out, line) {
		t.Errorf("the plan misses %q:\n%s", line, out)
	}
	if _, err := os.Stat(filepath.Join(store, "tabs.md")); err == nil {
		t.Error("the dry run seeded the store")
	}
	if out, err := useOutput(t, "use", "gemini"); err != nil {
		t.Fatalf("use: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(store, "tabs.md")); got != tabsFact {
		t.Errorf("the real run seeded %q", got)
	}
}

// A new tool's skill folder that the sync makes a link to the shared copy
// gets the link and no file of its own; the plan lists the link only, and
// matches the real run (#4734).
func TestUseDryRun_PlansNoFileInsideASkillFolderTheSyncLinks(t *testing.T) {
	dir := sharedSkillsProject(t, true)
	testutil.SymlinkOrSkip(t, dir, filepath.Join(t.TempDir(), "probe"))

	out := assertDryRunMatchesRealRun(t, dir, "cursor")

	link := filepath.Join(".cursor", "skills", "rev")
	if !strings.Contains(out, "would link "+link+" to ") {
		t.Errorf("the plan misses the link %s:\n%s", link, out)
	}
	if strings.Contains(out, filepath.Join(link, "SKILL.md")) {
		t.Errorf("the plan lists a file inside the link %s:\n%s", link, out)
	}
	if info, err := os.Lstat(filepath.Join(dir, link)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the real run left %s as %v, %v; want a link", link, info, err)
	}
}

// A skill folder holding a hand edit stays a folder: the sync saves the
// edit beside it and writes the folder's other files. The plan lists
// those files and no link, as the real run does (#4734).
func TestUseDryRun_PlansTheFilesOfASkillFolderAHandEditKeeps(t *testing.T) {
	dir, _ := useDryRunProject(t)
	testutil.SymlinkOrSkip(t, dir, filepath.Join(t.TempDir(), "probe"))
	writeSharedSkillsConfig(t, false)
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n")
	writeFile(t, ".agnostic-ai/skills/rev/SKILL.md", "---\nname: rev\ndescription: Reviews a change.\n---\n\nReview it.\n")
	writeFile(t, ".agnostic-ai/skills/rev/ref.md", "Reference.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeSharedSkillsConfig(t, true)
	writeFile(t, ".agnostic-ai/skills/rev/SKILL.md", "---\nname: rev\ndescription: Reviews a change.\n---\n\nReview it twice.\n")
	edited := filepath.Join(dir, ".claude", "skills", "rev", "ref.md")
	data, err := os.ReadFile(edited)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, edited, string(data)+"A hand edit.\n")

	out := assertDryRunMatchesRealRun(t, dir, "cursor")

	if strings.Contains(out, "would link "+filepath.Join(".claude", "skills", "rev")+" ") {
		t.Errorf("the plan links a folder the real run keeps:\n%s", out)
	}
}
