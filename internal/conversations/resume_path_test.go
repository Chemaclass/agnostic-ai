package conversations

import (
	"context"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

const ambiguousTestFolder = `/tmp/O\'Neil`

func TestResumeLine_RejectsAmbiguousPathsAndKeepsSupportedQuoting(t *testing.T) {
	const command = "claude --resume example"
	for _, tc := range []struct{ name, goos, folder, want string }{
		{"space", "linux", "/tmp/a b", `cd '/tmp/a b' && ` + command},
		{"apostrophe", "linux", "/tmp/O'Neil", `cd '/tmp/O'\''Neil' && ` + command},
		{"backslash", "linux", `/tmp/team\docs`, `cd '/tmp/team\docs' && ` + command},
		{"backslash and apostrophe", "linux", ambiguousTestFolder, ""},
		{"repeated backslashes and apostrophe", "darwin", `/tmp/O\\'Neil`, ""},
		{"Windows", "windows", `C:\'archive`, `Set-Location -LiteralPath 'C:\''archive' -ErrorAction Stop; ` + command},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resumeLine(tc.goos, tc.folder, command); got != tc.want {
				if tc.want == "" {
					t.Error("built a line for an ambiguous path")
				} else {
					t.Errorf("resume line = %q, want %q", got, tc.want)
				}
			}
		})
	}
}

func TestScan_OffersNoResumeCommandForAnAmbiguousFolder(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	writeSession(t, stores, idSafari, obj{"type": "user", "cwd": ambiguousTestFolder, "entrypoint": "cli", "timestamp": "2026-11-07T08:00:00.000Z", "message": obj{"role": "user", "content": "Review the notes"}})
	c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari)
	if c.Open.Kind != RouteTerminal || c.Open.Command != "" {
		t.Error("the row should keep the terminal route without a command")
	}
	launcher := &fakeLauncher{}
	reply := Open(context.Background(), c, fakeProcesses{}, launcher)
	if reply.Opened || reply.Command != "" || len(launcher.calls) != 0 || !strings.Contains(reply.Message, "backslash followed by a single quote") {
		t.Error("open should refuse the folder without offering or running a command")
	}
}

func TestOpen_WithholdsAStaleResumeCommandForAnAmbiguousFolder(t *testing.T) {
	launcher := &fakeLauncher{}
	c := Conversation{Tool: ToolClaude, ID: idSafari, App: AppCLI, Folder: ambiguousTestFolder, Open: Route{Kind: RouteTerminal, Command: "claude --resume " + idSafari}, liveUnknown: true}
	for _, kind := range []RouteKind{RouteTerminal, RouteFocus} {
		c.Open.Kind = kind
		if kind == RouteFocus {
			c.process = &liveProcess{PID: 7}
		}
		reply := Open(context.Background(), c, fakeProcesses{readFails: true}, terminal.NoRun(launcher, "Cannot open a tab."))
		if reply.Opened || reply.Command != "" || len(launcher.calls) != 0 || !strings.Contains(reply.Message, "backslash followed by a single quote") {
			t.Errorf("the %s route should withhold an old resume command", kind)
		}
	}
}

func TestStart_RefusesAmbiguousPathsBeforeWritingBrief(t *testing.T) {
	for _, tc := range []struct{ name, folder, binary string }{
		{"folder", ambiguousTestFolder, self},
		{"repeated backslashes in folder", `/tmp/O\\'Neil`, self},
		{"binary", "/tmp/app", ambiguousTestFolder + "/agnostic-ai"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := newFakeStart(t, ghosttyChain(), "claude")
			req := request("", "Review the notes")
			req.Folder, req.Self = tc.folder, tc.binary
			if _, err := start.starter.Start(context.Background(), req); err == nil || !strings.Contains(err.Error(), "backslash followed by a single quote") {
				t.Error("start should refuse the path")
			}
			if len(start.launcher.calls) != 0 || len(briefFiles(t, start.starter.BriefsDir)) != 0 {
				t.Error("start should neither launch a tab nor save a brief")
			}
		})
	}
}

func TestOpen_ClaudeBackgroundWithAmbiguousFolderOnlyFocusesExistingTab(t *testing.T) {
	c := backgroundConversation()
	c.Folder = ambiguousTestFolder
	listed := c
	claudeRoute(&listed, "cli", bgShortID, *c.process, true, editorApp{})
	if listed.Open.Command != "" {
		t.Error("the background row should not offer an attach command")
	}
	if attachCommand(c.Folder, bgShortID) != "" {
		t.Error("built an attach line for an ambiguous path")
	}
	launcher := &fakeLauncher{}
	processes := fakeProcesses{alive: map[int]bool{77663: true}, jobs: []ClaudeJob{bgJob}, table: claudeDaemonTable()}
	if reply := Open(context.Background(), c, processes, launcher); reply.Opened || reply.Command != "" || len(launcher.calls) != 0 || !strings.Contains(reply.Message, "backslash followed by a single quote") {
		t.Error("open should refuse a new background attach without offering a command")
	}
	processes.table = claudeDaemonTable(terminalAttach("/dev/ttys012", 99268, "Mon Nov 16 16:43:20 2026")...)
	processes.args = map[int]string{99268: "claude attach " + bgShortID}
	if reply := Open(context.Background(), c, processes, launcher); reply.Opened || reply.Command != "" {
		t.Error("an unsuccessful focus should not offer an attach command")
	}
	launcher.calls = nil
	launcher.focusOK = true
	if reply := Open(context.Background(), c, processes, launcher); !reply.Opened || reply.Command != "" || strings.Join(launcher.calls, "; ") != "focus Terminal /dev/ttys012" {
		t.Errorf("an existing attach tab should still come forward, got %+v and %q", reply, launcher.calls)
	}
}
