package cli

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const oneLineMCPFile = `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server"]}}}` + "\n"

// The sync inside use writes .mcp.json again with other spacing. The
// import of the same run read every server, so nothing is lost and no
// hand edit is reported (#4188).
func TestUse_DoesNotCallItsOwnImportAHandEdit(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	writeFile(t, ".mcp.json", oneLineMCPFile)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); strings.Contains(all, "overwrote a hand edit") {
		t.Errorf("use reported its own import as a hand edit:\n%s", all)
	}
	if _, err := os.Stat(".mcp.json.bak"); err == nil {
		t.Error("use kept a .mcp.json.bak of a file whose servers it imported")
	}
	if got := readFile(t, ".agnostic-ai/mcps/fs.yaml"); !strings.Contains(got, "fs-server") {
		t.Errorf("the server was not imported:\n%s", got)
	}
	if got := readFile(t, ".mcp.json"); !strings.Contains(got, "fs-server") {
		t.Errorf(".mcp.json lost the server:\n%s", got)
	}
}

// A hand edit made to a generated file before the run is still kept as
// a backup and reported.
func TestUse_StillReportsAHandEditMadeBeforeTheRun(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	writeFile(t, ".mcp.json", oneLineMCPFile)
	if out, err := runCLI(t, "use", "claude"); err != nil {
		t.Fatalf("use claude: %v\n%s", err, out)
	}
	edited := strings.Replace(readFile(t, ".mcp.json"), "fs-server", "my-own-server", 1)
	writeFile(t, ".mcp.json", edited)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the hand edit it wrote over:\n%s", all)
	}
	if got := readFile(t, ".mcp.json.bak"); got != edited {
		t.Errorf(".mcp.json.bak = %q, want the hand edit", got)
	}
}

// A file the import read in another form loses bytes when the sync
// writes it again, so its backup and the report stay.
func TestUse_KeepsABackupWhenTheImportChangedTheServers(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	original := `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server"],"env":{"API_KEY":"sk-live-0123456789abcdef0123456789"}}}}` + "\n"
	writeFile(t, ".mcp.json", original)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	all := out + log.String()
	if strings.Contains(all, "sk-live-0123456789abcdef0123456789") {
		t.Errorf("use printed the secret:\n%s", all)
	}
	if strings.Contains(readFile(t, ".mcp.json"), "sk-live-") {
		t.Fatal("the import kept the literal key; pick an input the import changes")
	}
	if !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the file it wrote over:\n%s", all)
	}
	if got := readFile(t, ".mcp.json.bak"); got != original {
		t.Errorf(".mcp.json.bak = %q, want the original file", got)
	}
}

// longLocationProject is a Cursor project whose rules land in files with
// no folder in common, so their location is over 40 characters.
func longLocationProject(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor, codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".agnostic-ai/rules/x.md", "---\nname: x\ndescription: x rule\nalwaysApply: true\n---\n\nRule x.\n")
	writeFile(t, ".agnostic-ai/rules/y.md", "---\nname: y\ndescription: y rule\nglobs: services/billing/internal/**\n---\n\nRule y.\n")
	writeFile(t, ".agnostic-ai/agents/reviewer.md", "---\nname: reviewer\ndescription: Reviews code.\n---\n\nReview it.\n")
}

// toolReadsRows returns the spec rows of a "now reads" block: the lines
// that start with a count.
func toolReadsRows(t *testing.T, out string) []string {
	t.Helper()
	var rows []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 1 && strings.HasPrefix(line, "    ") && f[0][0] >= '0' && f[0][0] <= '9' {
			rows = append(rows, line)
		}
	}
	if len(rows) < 2 {
		t.Fatalf("want two or more spec rows:\n%s", out)
	}
	return rows
}

// The names of every row start at one column, however long a location
// is (#4188).
func TestPrintToolReads_NamesShareAColumnWithALongLocation(t *testing.T) {
	longLocationProject(t)
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	var out strings.Builder

	printToolReads(&out, cfg, b, []string{"cursor"}, new(adapters.Notes))

	names := map[string]string{"rules": "x, y", "agent": "reviewer"}
	column := -1
	long := false
	for _, row := range toolReadsRows(t, out.String()) {
		want, ok := names[strings.Fields(row)[1]]
		if !ok {
			continue
		}
		long = long || len(strings.TrimSpace(strings.TrimSuffix(row, want))) >= 40+len("2 rules")
		at := strings.LastIndex(row, want)
		if !strings.HasSuffix(row, "  "+want) && !strings.HasSuffix(row, " "+want) || at < 0 {
			t.Errorf("row does not end in its names %q: %q", want, row)
			continue
		}
		if column >= 0 && at != column {
			t.Errorf("names start at column %d, want %d:\n%s", at, column, out.String())
		}
		column = at
	}
	if !long {
		t.Errorf("no row has a 40-character location:\n%s", out.String())
	}
}

// A kind with one spec shows its folder, as a kind with several does.
func TestPrintToolReads_OneSpecShowsItsFolder(t *testing.T) {
	longLocationProject(t)
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	var out strings.Builder

	printToolReads(&out, cfg, b, []string{"cursor"}, new(adapters.Notes))

	if strings.Contains(out.String(), ".cursor/agents/reviewer.md") || !strings.Contains(out.String(), ".cursor/agents/ ") {
		t.Errorf("the agent row must show the folder .cursor/agents/:\n%s", out.String())
	}
}

// A refused import takes the tool out of targets again, so the run never
// says it added the tool, and the rollback is on a line of its own
// (#4188).
func TestUse_ARefusedImportDoesNotSayItAddedTheTool(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/rules/x.md", "---\nname: x\ndescription: mine\n---\nDifferent.\n")
	writeFile(t, ".claude/rules/x.md", "---\ndescription: theirs\n---\nRule x.\n")
	log := captureLog(t)

	out, err := runCLI(t, "use", "claude")

	if err == nil {
		t.Fatalf("use claude passed, want the import refused:\n%s%s", out, log.String())
	}
	if all := out + log.String(); strings.Contains(all, "added claude to targets") {
		t.Errorf("use said it added a tool it then left out:\n%s", all)
	}
	lines := strings.Split(err.Error(), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "left claude out of targets; ") || !strings.HasSuffix(last, "run agnostic-ai use claude") {
		t.Errorf("the rollback must be the last line of its own, got %q in:\n%v", last, err)
	}
	if got := readFile(t, "agnostic-ai.yaml"); strings.Contains(got, "claude") {
		t.Errorf("claude stayed in targets:\n%s", got)
	}
	if got := readFile(t, ".agnostic-ai/rules/x.md"); !strings.Contains(got, "Different.") {
		t.Errorf("the refused import replaced the spec:\n%s", got)
	}
}

// An import that passes still says which tool was added.
func TestUse_SaysItAddedTheToolOnceTheImportPassed(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".claude/rules/x.md", "---\ndescription: theirs\n---\nRule x.\n")
	log := captureLog(t)

	out, err := runCLI(t, "use", "claude")
	if err != nil {
		t.Fatalf("use claude: %v\n%s", err, out)
	}

	all := out + log.String()
	added := strings.Index(all, "added claude to targets in agnostic-ai.yaml")
	if added < 0 {
		t.Fatalf("use did not say it added claude:\n%s", all)
	}
	if synced := strings.Index(all, "synced"); synced >= 0 && synced < added {
		t.Errorf("the added line must come before the sync report:\n%s", all)
	}
}

// Several tools already in use are "they", one is "it" (#4188).
func TestUse_AlreadyInUseCountsTheTools(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	if out, err := runCLI(t, "use", "codex", "claude"); err != nil {
		t.Fatalf("use codex claude: %v\n%s", err, out)
	}
	log := captureLog(t)

	if out, err := runCLI(t, "use", "codex", "claude"); err != nil {
		t.Fatalf("use codex claude again: %v\n%s", err, out)
	}
	if want := "codex, claude already in use; edit .agnostic-ai/ and run agnostic-ai sync to change what they read\n"; !strings.Contains(log.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, log.String())
	}

	log.Reset()
	if out, err := runCLI(t, "use", "codex"); err != nil {
		t.Fatalf("use codex again: %v\n%s", err, out)
	}
	if want := "codex already in use; edit .agnostic-ai/ and run agnostic-ai sync to change what it reads\n"; !strings.Contains(log.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, log.String())
	}
}

// A tool added with --quiet counts as listed, so a later run about
// another tool does not show what it reads (#4188).
func TestUse_AQuietRunIsNotAnnouncedByALaterRun(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	if out, err := runCLI(t, "use", "codex"); err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "use", "gemini", "--quiet"); err != nil {
		t.Fatalf("use gemini --quiet: %v\n%s", err, out)
	}
	if listed := readStateFile(".").Listed; !slices.Contains(listed, "gemini") || !slices.Contains(listed, "codex") {
		t.Errorf("listed = %v, want codex and gemini", listed)
	}
	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex again: %v\n%s", err, out)
	}

	if strings.Contains(out, "gemini now reads") {
		t.Errorf("a later run listed the tool the quiet run added:\n%s", out)
	}
	if !strings.Contains(out, "codex already in use") {
		t.Errorf("the later run lost its own line:\n%s", out)
	}
}

// A quiet run that starts the project counts every tool it set up.
func TestUse_AQuietStartIsNotAnnouncedByALaterRun(t *testing.T) {
	claudeOnlyProject(t)
	if out, err := runCLI(t, "use", "codex", "--quiet"); err != nil {
		t.Fatalf("use codex --quiet: %v\n%s", err, out)
	}
	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex again: %v\n%s", err, out)
	}

	if strings.Contains(out, "now reads") {
		t.Errorf("a later run listed the tools the quiet run set up:\n%s", out)
	}
}

// A quiet sync on its own still leaves the list for the next sync.
func TestSync_AQuietSyncStillLeavesTheListForTheNextOne(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := runCLI(t, "sync", "--quiet"); err != nil {
		t.Fatalf("sync --quiet: %v\n%s", err, out)
	}
	out, err := runCLI(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	if !strings.Contains(out, "codex now reads") {
		t.Errorf("the sync after a quiet one must list codex:\n%s", out)
	}
}

// An unknown tool with no close match lists the tools use takes, under
// the released AAI-301 code (#4188).
func TestUse_AnUnknownToolListsTheToolsItTakes(t *testing.T) {
	testutil.Chdir(t, t.TempDir())

	_, err := runCLI(t, "use", "bogus")

	if err == nil {
		t.Fatal("use bogus passed")
	}
	if got := errs.CodeOf(err); got != errs.CodeSyncTargetUnknown {
		t.Errorf("code = %q, want %s", got, errs.CodeSyncTargetUnknown)
	}
	text := ErrorText(err)
	for _, want := range []string{`[AAI-301] unknown tool "bogus"`, "claude", "codex", "https://agnostic-ai.org/docs/targets/"} {
		if !strings.Contains(text, want) {
			t.Errorf("error lacks %q:\n%s", want, text)
		}
	}
	if _, err := os.Stat("agnostic-ai.yaml"); err == nil {
		t.Error("use wrote a config for an unknown tool")
	}
}

// A mistyped tool keeps its suggestion and its code.
func TestUse_AMistypedToolKeepsItsCode(t *testing.T) {
	testutil.Chdir(t, t.TempDir())

	_, err := runCLI(t, "use", "codx")

	if err == nil {
		t.Fatal("use codx passed")
	}
	if got, want := err.Error(), `[AAI-301] unknown tool "codx" (did you mean codex?)`; got != want {
		t.Errorf("err = %q, want %q", got, want)
	}
}

// The help says what use changes, not that it launches a tool.
func TestUse_HelpSaysWhatItWrites(t *testing.T) {
	cmd := newUseCmd()
	if strings.HasPrefix(cmd.Short, "Start using") {
		t.Errorf("Short reads as if use launches the tool: %q", cmd.Short)
	}
	for _, want := range []string{"agnostic-ai.yaml", "replac", ".gitignore", "--dry-run"} {
		if !strings.Contains(cmd.Long, want) {
			t.Errorf("Long lacks %q:\n%s", want, cmd.Long)
		}
	}
}

// A quiet use marks only the tools it added. The list an earlier quiet
// sync left for another tool is still shown (#4188).
func TestUse_AQuietRunKeepsTheListAnEarlierQuietSyncLeft(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := runCLI(t, "sync", "--quiet"); err != nil {
		t.Fatalf("sync --quiet: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "use", "gemini", "--quiet"); err != nil {
		t.Fatalf("use gemini --quiet: %v\n%s", err, out)
	}
	out, err := runCLI(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	if !strings.Contains(out, "codex now reads") {
		t.Errorf("the sync must list codex, which no run has shown:\n%s", out)
	}
	if strings.Contains(out, "gemini now reads") {
		t.Errorf("the sync listed the tool a quiet use added:\n%s", out)
	}
}

// A targets list with items at column 0 is valid YAML, so use keeps the
// config loadable and holding exactly the old and new tool (#4409).
func TestUse_KeepsAColumnZeroTargetsListLoadable(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets:\n- claude\n")

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	cfg, err := config.Load(".")
	if err != nil {
		t.Fatalf("config no longer loads: %v\n%s", err, readFile(t, "agnostic-ai.yaml"))
	}
	if !slices.Equal(cfg.Targets, []string{"claude", "codex"}) {
		t.Errorf("targets = %v", cfg.Targets)
	}
}
