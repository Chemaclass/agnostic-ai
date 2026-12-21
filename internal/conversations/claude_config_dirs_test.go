package conversations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeClaudeSession writes a one-prompt Claude Code transcript in the
// config folder dir.
func writeClaudeSession(t *testing.T, dir, id, at string) {
	t.Helper()
	write(t, filepath.Join(dir, "projects", "-tmp-app", id+".jsonl"), lines(
		obj{"type": "user", "cwd": "/tmp/app", "entrypoint": "cli", "timestamp": at, "message": obj{"role": "user", "content": "Prompt of " + id}},
	))
}

// twoAccounts lists the default Claude Code config folder and a second
// one, as for a personal account started with CLAUDE_CONFIG_DIR.
func twoAccounts(t *testing.T, processes Processes) (scanner *Scanner, work, personal string) {
	t.Helper()
	scanner, stores := testScanner(t, noSQLite, processes)
	work, personal = stores.ClaudeDir, filepath.Join(stores.Home, ".claude-personal")
	scanner.Stores.ClaudeDirs = []string{work, personal}
	return scanner, work, personal
}

func claudeSources(view View) []Source {
	var sources []Source
	for _, source := range view.Tools {
		if source.Tool == ToolClaude {
			sources = append(sources, source)
		}
	}
	return sources
}

func TestScan_ListsTheSessionsOfEveryClaudeConfigFolderInOneSource(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{})
	writeClaudeSession(t, work, idSafari, "2026-11-07T08:00:00.000Z")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")

	view := scanner.Scan(context.Background(), ScanOptions{})

	if sources := claudeSources(view); len(sources) != 1 || !sources[0].Found || sources[0].Note != "" {
		t.Fatalf("Claude Code sources = %s, want one found source", asJSON(t, sources))
	}
	var order []string
	for _, c := range view.Conversations {
		order = append(order, c.ID)
	}
	if !slices.Equal(order, []string{idCache, idSafari}) {
		t.Errorf("rows = %v, want both folders' sessions, newest first", order)
	}
	if a, b := view.Conversations[0].ClaudeDir(), view.Conversations[1].ClaudeDir(); a != personal || b != work {
		t.Errorf("row folders = %q, %q; want each session's own", a, b)
	}
	ofWork, ofPersonal := byID(t, view, idSafari), byID(t, view, idCache)
	if ofWork.ConfigDir != "~"+string(filepath.Separator)+".claude" || ofPersonal.ConfigDir != "~"+string(filepath.Separator)+".claude-personal" {
		t.Errorf("config folders = %q and %q", ofWork.ConfigDir, ofPersonal.ConfigDir)
	}
	if want := "cd '/tmp/app' && claude --resume " + idSafari; ofWork.Open.Command != want {
		t.Errorf("default folder resume = %q, want %q: the variable would move ~/.claude.json", ofWork.Open.Command, want)
	}
	if want := "cd '/tmp/app' && CLAUDE_CONFIG_DIR='" + personal + "' claude --resume " + idCache; ofPersonal.Open.Command != want {
		t.Errorf("second folder resume = %q, want %q", ofPersonal.Open.Command, want)
	}
}

func TestScan_NamesNoFolderAndSetsNoVariableWithoutAList(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	// As when the server runs with CLAUDE_CONFIG_DIR set and the home config lists no folders.
	scanner.Stores.ClaudeDir = filepath.Join(stores.Home, ".claude-personal")
	writeClaudeSession(t, scanner.Stores.ClaudeDir, idCache, "2026-11-07T09:00:00.000Z")

	c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idCache)

	if c.ConfigDir != "" || c.Open.Command != "cd '/tmp/app' && claude --resume "+idCache {
		t.Errorf("row = %q, %q; want today's command and no folder", c.ConfigDir, c.Open.Command)
	}
}

func TestScan_OneListedFolderSetsTheVariableButNamesNoFolder(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	personal := filepath.Join(stores.Home, ".claude-personal")
	scanner.Stores.ClaudeDirs = []string{personal}
	writeClaudeSession(t, stores.ClaudeDir, idSafari, "2026-11-07T08:00:00.000Z")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")

	view := scanner.Scan(context.Background(), ScanOptions{})

	if listed(view, idSafari) {
		t.Error("listed a session of a folder the list leaves out")
	}
	if c := byID(t, view, idCache); c.ConfigDir != "" || c.Open.Command != "cd '/tmp/app' && CLAUDE_CONFIG_DIR='"+personal+"' claude --resume "+idCache {
		t.Errorf("row = %q, %q", c.ConfigDir, c.Open.Command)
	}
}

func TestScan_ALiveSessionOfTheSecondFolderFocusesItsTerminal(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{alive: map[int]bool{4242: true}})
	writeClaudeSession(t, work, idSafari, "2026-11-07T08:00:00.000Z")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	write(t, filepath.Join(personal, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idCache+`","procStart":"`+started+`","status":"idle"}`)

	view := scanner.Scan(context.Background(), ScanOptions{})

	c := byID(t, view, idCache)
	if !c.Live || c.Open.Kind != RouteFocus || c.process == nil || c.process.PID != 4242 {
		t.Errorf("row = live %v route %s process %+v, want the live session focused", c.Live, asJSON(t, c.Open), c.process)
	}
	if want := "cd '/tmp/app' && CLAUDE_CONFIG_DIR='" + personal + "' claude --resume " + idCache; c.Open.Command != want {
		t.Errorf("focus command = %q, want %q", c.Open.Command, want)
	}
	if byID(t, view, idSafari).Live {
		t.Error("a session of the other folder is live")
	}
}

// startedProcesses answers as the system does: a pid passes when it runs
// and, when a start is asked about, started then.
type startedProcesses struct {
	fakeProcesses
	started map[int]string
}

func (p startedProcesses) Alive(pid int, procStart string) bool {
	start, runs := p.started[pid]
	return runs && (procStart == "" || procStart == start)
}

func (p startedProcesses) AliveAmong(processes []ProcessRef) (map[int]bool, error) {
	alive := map[int]bool{}
	for _, process := range processes {
		if p.Alive(process.PID, process.ProcStart) {
			alive[process.PID] = true
		}
	}
	return alive, nil
}

func TestScan_ASessionFileACrashLeftInOneFolderStaysClosedWhenItsPidRunsInTheOther(t *testing.T) {
	scanner, work, personal := twoAccounts(t, startedProcesses{started: map[int]string{4242: started}})
	writeClaudeSession(t, work, idSafari, "2026-11-07T08:00:00.000Z")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	write(t, filepath.Join(work, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idSafari+`","procStart":"Fri Nov  6 08:00:00 2026","status":"idle"}`)
	write(t, filepath.Join(personal, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idCache+`","procStart":"`+started+`","status":"idle"}`)

	view := scanner.Scan(context.Background(), ScanOptions{})

	if byID(t, view, idSafari).Live || !byID(t, view, idCache).Live {
		t.Errorf("live = %v and %v, want only the session whose process still runs", byID(t, view, idSafari).Live, byID(t, view, idCache).Live)
	}
}

func TestScan_ABackgroundJobOfTheSecondFolderAttachesWithItsVariable(t *testing.T) {
	scanner, _, personal := twoAccounts(t, fakeProcesses{})
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	write(t, filepath.Join(personal, "jobs", "ab12cd34", "state.json"), `{"sessionId":"`+idCache+`","state":"running"}`)

	c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idCache)

	if want := "CLAUDE_CONFIG_DIR='" + personal + "' claude attach ab12cd34"; c.App != AppBackground || c.Open.Command != want {
		t.Errorf("row = %q %q, want %q", c.App, c.Open.Command, want)
	}
}

// configDirJobs records the config folder each claude agents runs with.
type configDirJobs struct {
	fakeProcesses
	asked *[]string
}

func (p configDirJobs) ClaudeJobs(_ context.Context, configDir string) ([]ClaudeJob, error) {
	*p.asked = append(*p.asked, configDir)
	return p.jobs, p.jobsErr
}

func TestOpen_ClaudeBackgroundSessionOfTheSecondFolderListsAndAttachesThere(t *testing.T) {
	personal := "/Users/me/.claude-personal"
	c := backgroundConversation()
	c.claudeEnv, c.claudeJobsDir = personal, personal
	var asked []string
	processes := configDirJobs{fakeProcesses{alive: map[int]bool{77663: true}, jobs: []ClaudeJob{bgJob}, table: claudeDaemonTable()}, &asked}
	launcher := &fakeLauncher{}

	Open(context.Background(), c, processes, launcher)

	if !slices.Equal(asked, []string{personal}) {
		t.Errorf("claude agents ran with %q, want the session's config folder", asked)
	}
	if want := "terminal cd '/tmp/app' && CLAUDE_CONFIG_DIR='" + personal + "' claude attach " + bgShortID; strings.Join(launcher.calls, "; ") != want {
		t.Errorf("calls = %v, want %q", launcher.calls, want)
	}
}

func TestClaudeEnviron_SetsTheConfigFolderOnceAndNoneForTheDefaultFolder(t *testing.T) {
	home := t.TempDir()
	environ := []string{"HOME=" + home, "CLAUDE_CONFIG_DIR=/Users/me/.claude-work", "PATH=/bin"}
	if got := claudeEnviron(environ, home, ""); !slices.Equal(got, environ) {
		t.Errorf("no folder = %q, want the environment as is", got)
	}
	got := claudeEnviron(environ, home, "/Users/me/.claude-personal")
	if want := []string{"HOME=" + home, "PATH=/bin", "CLAUDE_CONFIG_DIR=/Users/me/.claude-personal"}; !slices.Equal(got, want) {
		t.Errorf("environment = %q, want %q", got, want)
	}
	got = claudeEnviron(environ, home, filepath.Join(home, ".claude"))
	if want := []string{"HOME=" + home, "PATH=/bin"}; !slices.Equal(got, want) {
		t.Errorf("default folder environment = %q, want %q: claude reads ~/.claude without the variable", got, want)
	}
	if environ[1] != "CLAUDE_CONFIG_DIR=/Users/me/.claude-work" {
		t.Errorf("changed the environment it was given: %q", environ)
	}
}

func TestScan_ASecondFolderThatCannotBeTypedOffersNoCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows names no folder with a line break")
	}
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	odd := filepath.Join(stores.Home, "claude\nnext")
	scanner.Stores.ClaudeDirs = []string{stores.ClaudeDir, odd}
	writeClaudeSession(t, odd, idCache, "2026-11-07T09:00:00.000Z")

	c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idCache)
	if c.Open.Command != "" {
		t.Errorf("command = %q, want none for a folder with a line break", c.Open.Command)
	}
	if reply := Open(context.Background(), c, fakeProcesses{}, &fakeLauncher{}); reply.Message != unsafeConfigFolderMessage {
		t.Errorf("open = %+v, want the config folder named as the reason", reply)
	}
}

func TestScan_ListsTheOtherFolderAndNamesTheMissingOne(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	gone := filepath.Join(stores.Home, ".claude-gone")
	scanner.Stores.ClaudeDirs = []string{gone, stores.ClaudeDir}
	writeClaudeSession(t, stores.ClaudeDir, idSafari, "2026-11-07T08:00:00.000Z")

	view := scanner.Scan(context.Background(), ScanOptions{})

	listedOnly := len(view.Conversations) == 1 && view.Conversations[0].ID == idSafari
	sources := claudeSources(view)
	if !listedOnly || len(sources) != 1 || !sources[0].Found || !strings.Contains(sources[0].Note, filepath.Join(gone, "projects")) {
		t.Errorf("rows %s, sources %s; want the other folder listed and the missing one named", asJSON(t, view.Conversations), asJSON(t, sources))
	}

	scanner.Stores.ClaudeDirs = []string{gone, filepath.Join(stores.Home, ".claude-also-gone")}
	sources = claudeSources(scanner.Scan(context.Background(), ScanOptions{}))
	if len(sources) != 1 || sources[0].Found || !strings.Contains(sources[0].Note, filepath.Join(gone, "projects")) || !strings.Contains(sources[0].Note, ".claude-also-gone") {
		t.Errorf("sources = %s, want both missing folders named", asJSON(t, sources))
	}
}

func TestFindRefsRead_ProvesNoSessionGoneWhileAListedFolderIsMissingOrPartlyRead(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{})
	writeClaudeSession(t, work, idSafari, "2026-11-07T08:00:00.000Z")
	ref := Ref{Tool: ToolClaude, ID: idCache}

	read := scanner.FindRefsRead(context.Background(), ScanOptions{}, ref)

	if read.Complete[ToolClaude] || read.Listed[ref] {
		t.Errorf("with %s missing: complete %v, listed %v; want its sessions not proven gone", personal, read.Complete[ToolClaude], read.Listed[ref])
	}
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	if read := scanner.FindRefsRead(context.Background(), ScanOptions{}, ref); !read.Complete[ToolClaude] || !read.Listed[ref] {
		t.Errorf("with both folders read: complete %v, listed %v", read.Complete[ToolClaude], read.Listed[ref])
	}
}

func TestScan_ListsASessionInTwoFoldersOnceFromTheFolderThatWroteItLast(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{})
	writeClaudeSession(t, work, idCache, "2026-11-07T08:00:00.000Z")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")

	view := scanner.Scan(context.Background(), ScanOptions{})

	if len(view.Conversations) != 1 || view.Conversations[0].claudeDir != personal {
		t.Errorf("rows = %s, want one row, from %s", asJSON(t, view.Conversations), personal)
	}
}

func TestDelete_RemovesOnlyTheFilesOfTheSessionsConfigFolder(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{})
	scanner.MarksPath = filepath.Join(t.TempDir(), "state", "conversation-marks.json")
	now := archivedAt.Add(-time.Minute)
	scanner.Now = func() time.Time { return now }
	kept := sessionFiles(t, Stores{ClaudeDir: work}, idSafari)
	target := sessionFiles(t, Stores{ClaudeDir: personal}, idCache)
	for path := range target {
		if strings.Contains(path, "tasks") {
			delete(target, path)
		}
	}
	// The same side folder names in the other account stay.
	for _, side := range []string{"session-env", "file-history", "uploads"} {
		path := filepath.Join(work, side, idCache, "kept")
		write(t, path, "other account\n")
		kept[path] = "other account\n"
	}
	dateBefore(t, work, archivedAt.Add(-time.Hour))
	scanner.Scan(context.Background(), ScanOptions{})
	now = archivedAt
	if err := scanner.Mark(ToolClaude, idCache, MarkCompleted); err != nil {
		t.Fatal(err)
	}
	now = archivedAt.Add(time.Minute)

	reply, err := scanner.Delete(context.Background(), ToolClaude, idCache, ScanOptions{})

	if err != nil || !reply.Deleted {
		t.Fatalf("delete = %s, %v", asJSON(t, reply), err)
	}
	assertFiles(t, target, false)
	assertFiles(t, kept, true)
	if _, err := os.Lstat(filepath.Join(personal, "file-history", idCache)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the second folder's side folder is still there (%v)", err)
	}
}

func TestScan_ListsASessionInTwoFoldersFromTheFolderWhoseProcessRunsIt(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{alive: map[int]bool{4242: true}})
	writeClaudeSession(t, work, idCache, "2026-11-07T09:00:00.000Z")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	write(t, filepath.Join(personal, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idCache+`","procStart":"`+started+`","status":"busy"}`)

	view := scanner.Scan(context.Background(), ScanOptions{})

	if len(view.Conversations) != 1 || !view.Conversations[0].Live || view.Conversations[0].claudeDir != personal {
		t.Errorf("rows = %s, want the live row of %s", asJSON(t, view.Conversations), personal)
	}
}

func TestScan_KeepsASessionInTwoProjectFoldersOfOneConfigFolderTwice(t *testing.T) {
	for name, dirs := range map[string]int{"without a list": 0, "with two folders": 2} {
		t.Run(name, func(t *testing.T) {
			scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
			if dirs > 0 {
				scanner.Stores.ClaudeDirs = []string{stores.ClaudeDir, filepath.Join(stores.Home, ".claude-personal")}
			}
			writeClaudeSession(t, stores.ClaudeDir, idCache, "2026-11-07T08:00:00.000Z")
			write(t, filepath.Join(stores.ClaudeDir, "projects", "-tmp-other", idCache+".jsonl"), lines(
				obj{"type": "user", "cwd": "/tmp/other", "entrypoint": "cli", "timestamp": "2026-11-07T09:00:00.000Z", "message": obj{"role": "user", "content": "Other"}},
			))

			if rows := scanner.Scan(context.Background(), ScanOptions{}).Conversations; len(rows) != 2 {
				t.Errorf("rows = %s, want both, as before the list", asJSON(t, rows))
			}
		})
	}
}

func TestScan_ALinkToTheDefaultFolderSetsNoVariable(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	writeClaudeSession(t, stores.ClaudeDir, idSafari, "2026-11-07T08:00:00.000Z")
	alias := filepath.Join(stores.Home, "dotfiles-claude")
	if err := os.Symlink(stores.ClaudeDir, alias); err != nil {
		t.Skipf("no links here: %v", err)
	}
	personal := filepath.Join(stores.Home, ".claude-personal")
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	scanner.Stores.ClaudeDirs = []string{alias, personal}

	if c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari); c.Open.Command != "cd '/tmp/app' && claude --resume "+idSafari {
		t.Errorf("command = %q, want the plain one: the link is ~/.claude", c.Open.Command)
	}
}

func TestScan_ASecondFolderResumesInPowerShellOnWindows(t *testing.T) {
	defer func(saved string) { shellSystem = saved }(shellSystem)
	shellSystem = "windows"
	scanner, _, personal := twoAccounts(t, fakeProcesses{})
	writeClaudeSession(t, personal, idCache, "2026-11-07T09:00:00.000Z")
	write(t, filepath.Join(personal, "jobs", "ab12cd34", "state.json"), `{"sessionId":"`+idSafari+`","state":"running"}`)
	writeClaudeSession(t, personal, idSafari, "2026-11-07T08:00:00.000Z")

	view := scanner.Scan(context.Background(), ScanOptions{})

	set := "$previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = '" + personal + "'; "
	unset := " } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }"
	if want := "Set-Location -LiteralPath '/tmp/app' -ErrorAction Stop; " + set + "claude --resume " + idCache + unset; byID(t, view, idCache).Open.Command != want {
		t.Errorf("resume = %q\nwant     %q", byID(t, view, idCache).Open.Command, want)
	}
	if want := set + "claude attach ab12cd34" + unset; byID(t, view, idSafari).Open.Command != want {
		t.Errorf("attach = %q\nwant     %q", byID(t, view, idSafari).Open.Command, want)
	}
}

func TestFindRefsRead_AnEmptyListedFolderProvesItsSessionsGone(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{})
	writeClaudeSession(t, work, idSafari, "2026-11-07T08:00:00.000Z")
	if err := os.MkdirAll(filepath.Join(personal, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	ref := Ref{Tool: ToolClaude, ID: idCache}

	read := scanner.FindRefsRead(context.Background(), ScanOptions{}, ref)

	if !read.Complete[ToolClaude] || read.Listed[ref] {
		t.Errorf("complete %v, listed %v; want a session of the empty folder proven gone", read.Complete[ToolClaude], read.Listed[ref])
	}
}

func TestScan_KeepsOnlyTheRowsOfTheFolderThatRunsASessionHeldInSeveralPlaces(t *testing.T) {
	scanner, work, personal := twoAccounts(t, fakeProcesses{alive: map[int]bool{4242: true}})
	writeClaudeSession(t, work, idCache, "2026-11-07T09:00:00.000Z")
	write(t, filepath.Join(work, "projects", "-tmp-other", idCache+".jsonl"), lines(
		obj{"type": "user", "cwd": "/tmp/other", "entrypoint": "cli", "timestamp": "2026-11-07T10:00:00.000Z", "message": obj{"role": "user", "content": "Other"}},
	))
	writeClaudeSession(t, personal, idCache, "2026-11-07T08:00:00.000Z")
	write(t, filepath.Join(personal, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idCache+`","procStart":"`+started+`","status":"busy"}`)

	rows := scanner.Scan(context.Background(), ScanOptions{}).Conversations

	if len(rows) != 1 || !rows[0].Live || rows[0].claudeDir != personal {
		t.Errorf("rows = %s, want only the live row of %s", asJSON(t, rows), personal)
	}
}
