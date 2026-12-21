package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const self = "/usr/local/bin/agnostic-ai"

var tabLine = regexp.MustCompile(`^new tab Ghostty cd '/tmp/app' && '/usr/local/bin/agnostic-ai' conversations run ([0-9a-f]{32})$`)

// ghosttyChain is agnostic-ai run by Claude Code's shell, in a Ghostty tab.
func ghosttyChain() []ProcessInfo {
	table := chain("agnostic-ai", "/bin/zsh", "claude", "/bin/zsh", "/usr/bin/login", "/Applications/Ghostty.app/Contents/MacOS/ghostty")
	table[2].TTY, table[3].TTY, table[4].TTY = "/dev/ttys003", "/dev/ttys003", "/dev/ttys003"
	return table
}

type fakeStart struct {
	starter  Starter
	launcher *fakeLauncher
	stores   Stores
}

func newFakeStart(t *testing.T, table []ProcessInfo, installed ...string) fakeStart {
	t.Helper()
	_, stores := testScanner(t, noSQLite, fakeProcesses{})
	writeLiveSessionFile(t, stores, "98", started, idParent)
	launcher := &fakeLauncher{}
	starter := Starter{
		Stores:    stores,
		Processes: fakeProcesses{table: table},
		Launcher:  launcher,
		LookPath: func(name string) (string, error) {
			if slices.Contains(installed, name) {
				return "/opt/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		},
		Getenv:    env(nil),
		BriefsDir: filepath.Join(t.TempDir(), "agnostic-ai", "conversation-briefs"),
		Now:       func() time.Time { return time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC) },
	}
	return fakeStart{starter: starter, launcher: launcher, stores: stores}
}

func request(tool Tool, brief string) StartRequest {
	return StartRequest{Tool: tool, Folder: "/tmp/app", Brief: brief, Self: self, PID: 100}
}

func briefFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func readBrief(t *testing.T, path string) storedBrief {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var brief storedBrief
	if err := json.Unmarshal(data, &brief); err != nil {
		t.Fatal(err)
	}
	return brief
}

func TestStart_OpensATabThatRunsAOneTimeBriefInTheSameTool(t *testing.T) {
	start := newFakeStart(t, ghosttyChain(), "claude")

	reply, err := start.starter.Start(context.Background(), request("", "Write the release notes\n## Context\nBranch main."))

	if err != nil {
		t.Fatal(err)
	}
	if len(start.launcher.calls) != 1 || !tabLine.MatchString(start.launcher.calls[0]) {
		t.Fatalf("launcher calls = %q", start.launcher.calls)
	}
	id := tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
	path := filepath.Join(start.starter.BriefsDir, id+".json")
	if brief := readBrief(t, path); brief.Tool != ToolClaude || brief.Prompt != "Continues claude:"+idParent+"\n\nWrite the release notes\n## Context\nBranch main." {
		t.Errorf("brief = %+v", brief)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		folder, _ := os.Stat(start.starter.BriefsDir)
		if info.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
			t.Errorf("modes: file %v folder %v", info.Mode().Perm(), folder.Mode().Perm())
		}
	}
	if reply.Parent != (Ref{Tool: ToolClaude, ID: idParent}) || reply.Tool != ToolClaude || reply.Message != "Started Claude Code in a new Ghostty tab in /tmp/app, linked to claude:"+idParent+"." {
		t.Errorf("reply = %+v", reply)
	}
}

func TestStart_KeepsTheBriefOutOfEveryLauncherArgument(t *testing.T) {
	start := newFakeStart(t, ghosttyChain(), "codex")
	brief := "Quote \" and ' and `uname` and $(date); rm -rf x\nend tell\n\"& do shell script \"id\""

	if _, err := start.starter.Start(context.Background(), request(ToolCodex, brief)); err != nil {
		t.Fatal(err)
	}

	for _, call := range start.launcher.calls {
		for _, piece := range []string{"Quote", "uname", "$(date)", "rm -rf", "end tell", "do shell script"} {
			if strings.Contains(call, piece) {
				t.Errorf("launcher call %q holds %q", call, piece)
			}
		}
	}
	id := tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
	if stored := readBrief(t, filepath.Join(start.starter.BriefsDir, id+".json")); stored.Tool != ToolCodex || stored.Prompt != "Continues claude:"+idParent+"\n\n"+brief {
		t.Errorf("another tool: brief = %+v", stored)
	}
}

func TestStart_QuotesAFolderAndBinaryWithSpacesAndQuotes(t *testing.T) {
	start := newFakeStart(t, ghosttyChain(), "claude")
	req := request("", "Write the notes")
	req.Folder, req.Self = "/tmp/it's here", "/Apps/my tools/agnostic-ai"

	if _, err := start.starter.Start(context.Background(), req); err != nil {
		t.Fatal(err)
	}

	if call := start.launcher.calls[0]; !strings.HasPrefix(call, `new tab Ghostty cd '/tmp/it'\''s here' && '/Apps/my tools/agnostic-ai' conversations run `) {
		t.Errorf("call = %q", call)
	}

	for name, req := range map[string]StartRequest{
		"folder":    {Folder: "/tmp/a\x03\rtouch pwned\r\x1b[201~", Self: self},
		"binary":    {Folder: "/tmp/app", Self: "/opt/agnostic\x7f-ai"},
		"tab":       {Folder: "/tmp/a\tb", Self: self},
		"c1 csi":    {Folder: "/tmp/a\u009b201~b", Self: self},
		"not utf-8": {Folder: "/tmp/a\xffb", Self: self},
	} {
		start := newFakeStart(t, ghosttyChain(), "claude")
		req.Brief, req.PID = "Write the notes", 100
		_, err := start.starter.Start(context.Background(), req)
		if err == nil || !strings.Contains(err.Error(), "control character") {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(start.launcher.calls) != 0 || len(briefFiles(t, start.starter.BriefsDir)) != 0 {
			t.Errorf("%s: calls %q files %q", name, start.launcher.calls, briefFiles(t, start.starter.BriefsDir))
		}
	}
}

func TestOpen_NeverTypesAResumeLineWithControlCharacters(t *testing.T) {
	for _, tab := range []*terminalHost{nil, {App: "Ghostty"}, {App: "Terminal"}} {
		launcher := &fakeLauncher{}
		folder := "/tmp/a\x03\rtouch pwned\r"
		c := Conversation{Tool: ToolClaude, ID: idSafari, App: AppCLI, Folder: folder, Open: Route{Kind: RouteTerminal, Command: resumeIn(folder, "claude --resume "+idSafari)}, lastTab: tab}

		reply := Open(context.Background(), c, fakeProcesses{}, launcher)

		if reply.Opened || reply.Command != "" || len(launcher.calls) != 0 || !strings.Contains(reply.Message, "control characters") {
			t.Errorf("tab %+v: reply %+v calls %q", tab, reply, launcher.calls)
		}
	}
}

func TestStart_RefusesBeforeWritingOrOpeningAnything(t *testing.T) {
	for name, tc := range map[string]struct {
		table     []ProcessInfo
		installed []string
		req       StartRequest
		want      string
	}{
		"unknown session":    {chain("agnostic-ai", "/bin/zsh"), []string{"claude"}, request("", "Write the notes"), "cannot tell which conversation"},
		"tool not installed": {ghosttyChain(), nil, request(ToolCodex, "Write the notes"), "Codex is not installed: no codex command on PATH"},
		"empty brief":        {ghosttyChain(), []string{"claude"}, request("", " \n\t "), "no brief"},
		"long brief":         {ghosttyChain(), []string{"claude"}, request("", strings.Repeat("x", BriefLimit+1)), "the brief is 4097 bytes"},
		"unknown tool":       {ghosttyChain(), []string{"claude"}, request("gemini", "Write the notes"), `unknown tool "gemini"`},
	} {
		start := newFakeStart(t, tc.table, tc.installed...)
		_, err := start.starter.Start(context.Background(), tc.req)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
		if len(start.launcher.calls) != 0 || len(briefFiles(t, start.starter.BriefsDir)) != 0 {
			t.Errorf("%s: calls %q files %q", name, start.launcher.calls, briefFiles(t, start.starter.BriefsDir))
		}
	}
}

func TestStart_SaysTheLineToRunWhenNoTabOpens(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"not here": {errNotHere, "this system cannot open a terminal tab; run this line in a terminal: "},
		"denied":   {errAutomationDenied, "macOS blocked opening Ghostty"},
		"waiting":  {context.DeadlineExceeded, "macOS is waiting for you to allow control of Ghostty"},
		"failed":   {errors.New("boom"), "could not open a Ghostty tab"},
	} {
		start := newFakeStart(t, ghosttyChain(), "claude")
		start.launcher.err = tc.err
		_, err := start.starter.Start(context.Background(), request("", "Write the notes"))
		if err == nil || !strings.Contains(err.Error(), tc.want) || !regexp.MustCompile(`cd '/tmp/app' && '/usr/local/bin/agnostic-ai' conversations run [0-9a-f]{32}$`).MatchString(err.Error()) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(briefFiles(t, start.starter.BriefsDir)) != 1 {
			t.Errorf("%s: the brief the line names is gone", name)
		}
	}
}

func TestStart_OpensATerminalWindowFromAnAppWithoutTabs(t *testing.T) {
	table := ghosttyChain()
	table[len(table)-1].Command = "/Applications/Warp.app/Contents/MacOS/stable"
	start := newFakeStart(t, table, "claude")

	reply, err := start.starter.Start(context.Background(), request("", "Write the notes"))

	if err != nil || len(start.launcher.calls) != 1 || !strings.HasPrefix(start.launcher.calls[0], "terminal cd '/tmp/app' && ") {
		t.Fatalf("calls %q err %v", start.launcher.calls, err)
	}
	if !strings.HasPrefix(reply.Message, "Started Claude Code in a new Terminal window in /tmp/app") {
		t.Errorf("message = %q", reply.Message)
	}
}

func TestStart_OpensATabOfTheAppItRunsIn(t *testing.T) {
	for _, tc := range []struct{ app, path, termProgram string }{
		{"iTerm", "/Applications/iTerm.app/Contents/MacOS/iTerm2", "iTerm.app"},
		{"WezTerm", "/Applications/WezTerm.app/Contents/MacOS/wezterm-gui", "WezTerm"},
		{"kitty", "/Applications/kitty.app/Contents/MacOS/kitty", ""},
	} {
		traced := ghosttyChain()
		traced[len(traced)-1].Command = tc.path
		type origin struct {
			table []ProcessInfo
			env   map[string]string
		}
		origins := map[string]origin{"traced": {traced, nil}}
		if tc.termProgram != "" {
			origins["by its env"] = origin{chain("agnostic-ai", "/bin/zsh", "/opt/bin/codex"), map[string]string{"CODEX_THREAD_ID": idChild, "TERM_PROGRAM": tc.termProgram}}
		}
		for name, from := range origins {
			start := newFakeStart(t, from.table, "claude")
			start.starter.Getenv = env(from.env)

			reply, err := start.starter.Start(context.Background(), request(ToolClaude, "Write the notes"))

			if err != nil || len(start.launcher.calls) != 1 || !strings.HasPrefix(start.launcher.calls[0], "new tab "+tc.app+" cd '/tmp/app' && ") {
				t.Fatalf("%s %s: calls %q err %v", tc.app, name, start.launcher.calls, err)
			}
			if !strings.HasPrefix(reply.Message, "Started Claude Code in a new "+tc.app+" tab in /tmp/app") {
				t.Errorf("%s %s: message = %q", tc.app, name, reply.Message)
			}
		}
	}
}

func TestStart_FindsTheTerminalOfACodexThreadWithoutATTY(t *testing.T) {
	table := chain("agnostic-ai", "/bin/zsh", "/opt/bin/codex")
	start := newFakeStart(t, table, "claude")
	if err := os.Remove(filepath.Join(start.stores.ClaudeDir, "sessions", "98.json")); err != nil {
		t.Fatal(err)
	}
	start.starter.Getenv = env(map[string]string{"CODEX_THREAD_ID": idChild, "TERM_PROGRAM": "ghostty", claudeConfigVariable: "/home/me/.claude-personal"})

	reply, err := start.starter.Start(context.Background(), request(ToolClaude, "Write the notes"))

	if err != nil || len(start.launcher.calls) != 1 || !tabLine.MatchString(start.launcher.calls[0]) {
		t.Fatalf("calls %q err %v", start.launcher.calls, err)
	}
	if reply.Parent != (Ref{Tool: ToolCodex, ID: idChild}) {
		t.Errorf("parent = %+v", reply.Parent)
	}
	id := tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
	if brief := readBrief(t, filepath.Join(start.starter.BriefsDir, id+".json")); brief.ClaudeConfigDir != nil {
		t.Errorf("a Codex parent's Claude Code child keeps the tab's own folder, but the brief carries %q", *brief.ClaudeConfigDir)
	}
}

func TestStart_SweepsBriefsLeftForADay(t *testing.T) {
	start := newFakeStart(t, ghosttyChain(), "claude")
	dir := start.starter.BriefsDir
	old, fresh := filepath.Join(dir, strings.Repeat("a", 32)+".json"), filepath.Join(dir, strings.Repeat("b", 32)+".json")
	other := filepath.Join(dir, "notes.txt")
	for _, path := range []string{old, fresh, other} {
		write(t, path, "{}")
	}
	day := start.starter.Now().Add(-25 * time.Hour)
	for _, path := range []string{old, other} {
		if err := os.Chtimes(path, day, day); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := start.starter.Start(context.Background(), request("", "Write the notes")); err != nil {
		t.Fatal(err)
	}

	for path, kept := range map[string]bool{old: false, fresh: true, other: true} {
		if _, err := os.Stat(path); (err == nil) != kept {
			t.Errorf("%s kept = %v, want %v", filepath.Base(path), err == nil, kept)
		}
	}
}

type fakeExec struct {
	path string
	argv []string
	env  []string
}

func requireBriefExecution(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("brief execution requires macOS or Linux")
	}
}

func runner(t *testing.T, dir string, ran *fakeExec) BriefRunner {
	t.Helper()
	return BriefRunner{
		BriefsDir: dir,
		LookPath:  func(name string) (string, error) { return "/opt/bin/" + name, nil },
		Exec: func(path string, argv, env []string) error {
			ran.path, ran.argv, ran.env = path, argv, env
			return nil
		},
		Environ: func() []string { return []string{"HOME=/home/me"} },
	}
}

func startedBrief(t *testing.T) (dir, id string) {
	t.Helper()
	start := newFakeStart(t, ghosttyChain(), "codex")
	if _, err := start.starter.Start(context.Background(), request(ToolCodex, "Write the notes")); err != nil {
		t.Fatal(err)
	}
	return start.starter.BriefsDir, tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
}

func TestRunBrief_StartsTheToolWithTheBriefAsOneArgumentOnce(t *testing.T) {
	requireBriefExecution(t)
	dir, id := startedBrief(t)
	var ran fakeExec

	if err := runner(t, dir, &ran).Run(id); err != nil {
		t.Fatal(err)
	}

	if ran.path != "/opt/bin/codex" || len(ran.argv) != 2 || ran.argv[0] != "codex" || ran.argv[1] != "Continues claude:"+idParent+"\n\nWrite the notes" {
		t.Errorf("exec %q %q", ran.path, ran.argv)
	}
	if files := briefFiles(t, dir); len(files) != 0 {
		t.Errorf("the brief is still there: %q", files)
	}
	again := fakeExec{}
	if err := runner(t, dir, &again).Run(id); err == nil || !strings.Contains(err.Error(), "already used") || again.path != "" {
		t.Errorf("a second run: err %v exec %q", err, again.path)
	}
}

func TestStart_CarriesTheParentsClaudeConfigFolderToAClaudeCodeChild(t *testing.T) {
	relative, err := filepath.Abs(".claude-personal")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		tool    Tool
		value   func(home string) string
		carried func(home string) *string
	}{
		"another account's folder, as written": {
			value:   func(home string) string { return home + "/.claude-personal/" },
			carried: func(home string) *string { return new(home + "/.claude-personal/") },
		},
		"no folder, so none for the child": {
			value:   func(string) string { return "" },
			carried: func(string) *string { return new("") },
		},
		"the default folder, set": {
			value:   func(home string) string { return filepath.Join(home, ".claude") },
			carried: func(home string) *string { return new(filepath.Join(home, ".claude")) },
		},
		"a relative folder, from this command's folder": {
			value:   func(string) string { return ".claude-personal" },
			carried: func(string) *string { return &relative },
		},
		"a Codex child": {
			tool:    ToolCodex,
			value:   func(home string) string { return filepath.Join(home, ".claude-personal") },
			carried: func(string) *string { return nil },
		},
	} {
		start := newFakeStart(t, ghosttyChain(), "claude", "codex")
		start.starter.Getenv = env(map[string]string{claudeConfigVariable: tc.value(start.stores.Home)})

		_, err := start.starter.Start(context.Background(), request(tc.tool, "Write the notes"))

		if err != nil || len(start.launcher.calls) != 1 || !tabLine.MatchString(start.launcher.calls[0]) {
			t.Fatalf("%s: err %v, calls %q; want the same fixed line", name, err, start.launcher.calls)
		}
		id := tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
		brief := readBrief(t, filepath.Join(start.starter.BriefsDir, id+".json"))
		if want := tc.carried(start.stores.Home); !reflect.DeepEqual(brief.ClaudeConfigDir, want) {
			t.Errorf("%s: the brief carries %v, want %v", name, show(brief.ClaudeConfigDir), show(want))
		}
	}
}

func show(value *string) string {
	if value == nil {
		return "nothing"
	}
	return strconv.Quote(*value)
}

func TestRunBrief_StartsClaudeCodeWithTheParentsConfigFolder(t *testing.T) {
	requireBriefExecution(t)
	inherited := []string{"HOME=/home/me", "CLAUDE_CONFIG_DIR=/home/me/.claude-work"}
	for name, tc := range map[string]struct {
		tool   Tool
		folder *string
		env    []string
	}{
		"the parent's folder replaces the tab's": {folder: new("/home/me/.claude-personal"), env: []string{"HOME=/home/me", "CLAUDE_CONFIG_DIR=/home/me/.claude-personal"}},
		"a parent without one":                   {folder: new(""), env: []string{"HOME=/home/me"}},
		"a brief without one keeps the tab's":    {env: inherited},
		"a relative folder":                      {folder: new(".claude-personal")},
		"a folder with a null byte":              {folder: new("/home/me/.claude\x00x")},
		"a folder for a Codex brief":             {tool: ToolCodex, folder: new("/home/me/.claude-personal")},
	} {
		dir, id := t.TempDir(), "0123456789abcdef0123456789abcdef"
		tool := tc.tool
		if tool == "" {
			tool = ToolClaude
		}
		data, err := json.Marshal(storedBrief{Tool: tool, Prompt: "Continues claude:" + idParent + "\n\nWrite the notes", ClaudeConfigDir: tc.folder})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		var ran fakeExec
		run := runner(t, dir, &ran)
		run.Environ = func() []string { return inherited }

		err = run.Run(id)

		if tc.env == nil {
			if err == nil || !strings.Contains(err.Error(), id+".json") || ran.path != "" || len(briefFiles(t, dir)) != 1 {
				t.Errorf("%s: err %v, exec %q; want it refused with the brief's path and the brief kept", name, err, ran.path)
			}
			continue
		}
		if err != nil || !slices.Equal(ran.env, tc.env) {
			t.Errorf("%s: err %v, env %q, want %q", name, err, ran.env, tc.env)
		}
	}
}

func TestRunBrief_RefusesABadIDOrAnUnsafeFile(t *testing.T) {
	dir, id := startedBrief(t)
	outside := filepath.Join(filepath.Dir(dir), "outside.json")
	write(t, outside, `{"tool":"codex","prompt":"Continues claude:`+idParent+`\n\nx"}`)
	var ran fakeExec
	for _, bad := range []string{"../outside", strings.ToUpper(id), id + "0", "", id[:31] + "g"} {
		if err := runner(t, dir, &ran).Run(bad); err == nil || !strings.Contains(err.Error(), "not a brief id") {
			t.Errorf("id %q: err = %v", bad, err)
		}
	}
	if _, err := os.Stat(outside); err != nil || ran.path != "" {
		t.Errorf("a bad id reached the file system: %v %q", err, ran.path)
	}
	if runtime.GOOS == "windows" {
		return
	}

	path := filepath.Join(dir, id+".json")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runner(t, dir, &ran).Run(id); err == nil || !strings.Contains(err.Error(), "others can read") || ran.path != "" {
		t.Errorf("a readable brief: err %v exec %q", err, ran.path)
	}

	linked := strings.Repeat("c", 32)
	if err := os.Symlink(outside, filepath.Join(dir, linked+".json")); err != nil {
		t.Fatal(err)
	}
	if err := runner(t, dir, &ran).Run(linked); err == nil || !strings.Contains(err.Error(), "not a regular file") || ran.path != "" {
		t.Errorf("a linked brief: err %v exec %q", err, ran.path)
	}
}

func TestRunBrief_KeepsABriefWhoseJSONGrows(t *testing.T) {
	for _, brief := range []string{strings.Repeat("<", 3000), strings.Repeat("é", 2048), strings.Repeat("\x01", 4000)} {
		start := newFakeStart(t, ghosttyChain(), "codex")
		if _, err := start.starter.Start(context.Background(), request(ToolCodex, brief)); err != nil {
			t.Fatalf("%q: %v", brief[:2], err)
		}
		id := tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
		want := "Continues claude:" + idParent + "\n\n" + brief
		if stored := readBrief(t, filepath.Join(start.starter.BriefsDir, id+".json")); stored.Prompt != want {
			t.Errorf("%q: stored prompt differs", brief[:2])
		}
		t.Run("execute", func(t *testing.T) {
			requireBriefExecution(t)
			var ran fakeExec
			if err := runner(t, start.starter.BriefsDir, &ran).Run(id); err != nil || len(ran.argv) != 2 || ran.argv[1] != want {
				t.Errorf("%q: err %v argv ok %v", brief[:2], err, len(ran.argv) == 2 && ran.argv[1] == want)
			}
		})
	}
}

func TestStart_RefusesABriefWithANullByteOrBrokenText(t *testing.T) {
	for _, brief := range []string{"a\x00b", "bad\xff\xfetext"} {
		start := newFakeStart(t, ghosttyChain(), "claude")
		_, err := start.starter.Start(context.Background(), request("", brief))
		if err == nil || !strings.Contains(err.Error(), "the brief holds") || len(briefFiles(t, start.starter.BriefsDir)) != 0 {
			t.Errorf("%q: err %v files %q", brief, err, briefFiles(t, start.starter.BriefsDir))
		}
	}
}

func TestRunBrief_KeepsTheBriefWhenTheToolIsMissing(t *testing.T) {
	requireBriefExecution(t)
	dir, id := startedBrief(t)
	var ran fakeExec
	missing := runner(t, dir, &ran)
	missing.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }

	if err := missing.Run(id); err == nil || !strings.Contains(err.Error(), "Codex is not installed") || ran.path != "" {
		t.Errorf("err %v exec %q", err, ran.path)
	}
	if files := briefFiles(t, dir); len(files) != 1 {
		t.Errorf("the brief was removed: %q", files)
	}
	if err := runner(t, dir, &ran).Run(id); err != nil {
		t.Errorf("the brief no longer runs once the tool is there: %v", err)
	}
}

func TestRunBrief_RefusesWithoutABriefsFolder(t *testing.T) {
	dir := t.TempDir()
	id := strings.Repeat("a", 32)
	planted := filepath.Join(dir, id+".json")
	write(t, planted, `{"tool":"claude","prompt":"Continues claude:`+idParent+`\n\nplanted"}`)
	if err := os.Chmod(planted, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var ran fakeExec

	if err := runner(t, "", &ran).Run(id); err == nil || ran.path != "" {
		t.Errorf("err %v exec %q", err, ran.path)
	}
}

func TestHasControl_RefusesC0C1AndBrokenText(t *testing.T) {
	for text, want := range map[string]bool{
		"/tmp/app": false, "/tmp/caf\u00e9": false, "/tmp/\u00a0x": false,
		"/tmp/a\rb": true, "/tmp/\x7f": true, "/tmp/\u0080": true, "/tmp/\u009b": true, "/tmp/\xff": true,
	} {
		if got := hasControl(text); got != want {
			t.Errorf("%q: hasControl = %v, want %v", text, got, want)
		}
	}
}

func TestScan_OffersNoResumeCommandForAFolderWithControlCharacters(t *testing.T) {
	if resumeIn("/tmp/a\x1b[31mb", "codex resume x") != "" || resumeIn("/tmp/a\u009bb", "codex resume x") != "" {
		t.Error("resumeIn built a line for a folder with control characters")
	}
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	writeSession(t, stores, idSafari, obj{"type": "user", "cwd": "/tmp/a\rtouch pwned", "entrypoint": "cli", "timestamp": "2026-11-07T08:00:00.000Z", "message": obj{"role": "user", "content": "Fix the parser"}})

	c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari)

	if c.Open.Kind != RouteTerminal || c.Open.Command != "" {
		t.Fatalf("route = %+v", c.Open)
	}
	launcher := &fakeLauncher{}
	if reply := Open(context.Background(), c, fakeProcesses{}, launcher); reply.Opened || reply.Command != "" || len(launcher.calls) != 0 || !strings.Contains(reply.Message, "control characters") {
		t.Errorf("reply %+v calls %q", reply, launcher.calls)
	}
}
