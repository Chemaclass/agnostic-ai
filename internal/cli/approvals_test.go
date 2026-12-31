package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// approvalsRun is a home folder and a working folder that an approvals
// command reads through its run value, so the test changes no process
// state.
type approvalsRun struct {
	t                 *testing.T
	home, source, dir string
	env               map[string]string
	routes            approvalRouteTable
}

// newApprovalsRun points the home config at a fresh folder. Its lookup
// puts every home folder variable of every system under that folder, so
// a path the command and the test both resolve through it agrees on
// Windows too. XDG_CONFIG_HOME stays unset: cursor-agent reads it before
// its home folder.
func newApprovalsRun(t *testing.T, shared string) *approvalsRun {
	t.Helper()
	home := t.TempDir()
	source := filepath.Join(home, ".agnostic-ai")
	if shared != "" {
		writeFile(t, filepath.Join(source, config.ConfigFileName), shared)
	}
	return &approvalsRun{
		t:      t,
		home:   home,
		source: source,
		dir:    t.TempDir(),
		env: map[string]string{
			"HOME":         home,
			"USERPROFILE":  home,
			"APPDATA":      filepath.Join(home, "AppData", "Roaming"),
			"LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
			envUserRoot:    source,
		},
		routes: approvalRouteTable{goos: runtime.GOOS, routeFor: approvals.RouteFor},
	}
}

func (a *approvalsRun) getenv(key string) string { return a.env[key] }

// value is a run value in a.dir with a.env, writing to out and errOut.
func (a *approvalsRun) value(verbosity int, out, errOut io.Writer) runEnv {
	return runEnv{runOutput: runOutput{Verbosity: verbosity, Out: out, Err: errOut}, dir: a.dir, getenv: a.getenv}
}

// status runs approvals status, with stdout and stderr in one string.
func (a *approvalsRun) status(asJSON bool) (string, error) {
	var buf bytes.Buffer
	err := runApprovalsStatus(a.value(levelDefault, &buf, &buf), a.routes, asJSON)
	return buf.String(), err
}

// ask runs approvals ask, with stdout and stderr in one string.
func (a *approvalsRun) ask(verbosity int) (string, error) {
	var buf bytes.Buffer
	err := runApprovalsAsk(a.value(verbosity, &buf, &buf), a.routes)
	return buf.String(), err
}

func (a *approvalsRun) statusJSON() approvalsStatusOutput {
	a.t.Helper()
	out, err := a.status(true)
	if err != nil {
		a.t.Fatalf("approvals status: %v\n%s", err, out)
	}
	var got approvalsStatusOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		a.t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	return got
}

func TestApprovalsStatus_DoesNotUseProcessHome(t *testing.T) {
	processHome := t.TempDir()
	t.Setenv("HOME", processHome)
	t.Setenv("USERPROFILE", processHome)
	t.Setenv("home", processHome)
	a := newApprovalsRun(t, "")
	delete(a.env, "HOME")
	delete(a.env, "USERPROFILE")

	if _, err := a.status(true); err == nil || !strings.Contains(err.Error(), "resolve home directory") {
		t.Errorf("approvals status error = %v, want missing home in the run environment", err)
	}
}

// fakeRoutes gives claude a yolo hook and codex a review route,
// whatever the table holds.
func (a *approvalsRun) fakeRoutes() {
	a.routes = approvalRouteTable{goos: "linux", routeFor: func(tool string) approvals.Route {
		switch tool {
		case "claude":
			return approvals.Route{Target: tool, Reason: "not built yet", Yolo: &approvals.Mechanism{Name: "Claude yolo route"}}
		case "codex":
			return approvals.Route{Target: tool, Reason: "not built yet", Review: &approvals.Mechanism{Name: "Codex Auto-review"}}
		}
		return approvals.RouteFor(tool)
	}}
}

// approvalsHome points the home config at a fresh folder and returns it,
// through the process environment, for commands that still read it.
func approvalsHome(t *testing.T, shared string) string {
	t.Helper()
	home := t.TempDir()
	source := filepath.Join(home, ".agnostic-ai")
	t.Setenv("HOME", home)
	t.Setenv(envUserRoot, source)
	t.Setenv(config.EnvApprovals, "")
	if shared != "" {
		writeFile(t, filepath.Join(source, config.ConfigFileName), shared)
	}
	testutil.Chdir(t, t.TempDir())
	return source
}

func approvalsStatusJSON(t *testing.T) approvalsStatusOutput {
	t.Helper()
	out, err := runCLI(t, "approvals", "status", "--json")
	if err != nil {
		t.Fatalf("approvals status: %v\n%s", err, out)
	}
	var got approvalsStatusOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	return got
}

func toolStatus(t *testing.T, got approvalsStatusOutput, tool string) approvalsToolStatus {
	t.Helper()
	for _, s := range got.Tools {
		if s.Tool == tool {
			return s
		}
	}
	t.Fatalf("no %s in %+v", tool, got.Tools)
	return approvalsToolStatus{}
}

func TestApprovalsStatus_DefaultIsAsk(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude, codex]\n")

	out, err := a.status(false)
	if err != nil {
		t.Fatalf("approvals status: %v\n%s", err, out)
	}

	for _, want := range []string{"claude", "codex", "ask"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "yolo") || strings.Contains(out, "review") {
		t.Errorf("a config without approvals named a loosening mode:\n%s", out)
	}
}

func TestApprovalsStatus_RoutePerTool(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude, codex, cursor]\napprovals:\n  mode: yolo\n  tools:\n    codex: review\n")
	a.fakeRoutes()
	writeCodexReviewerOn(t, a.source)

	got := a.statusJSON()

	claude := toolStatus(t, got, "claude")
	if claude.Mode != config.ApprovalsYolo || claude.Effective != config.ApprovalsYolo || claude.Route != "Claude yolo route" || claude.From != "approvals.mode" || claude.Yolo != "Claude yolo route" || claude.Review != config.ApprovalsAsk {
		t.Errorf("claude: %+v", claude)
	}
	codex := toolStatus(t, got, "codex")
	if codex.Mode != config.ApprovalsReview || codex.Effective != config.ApprovalsReview || codex.From != "approvals.tools.codex" {
		t.Errorf("codex: %+v", codex)
	}
	cursor := toolStatus(t, got, "cursor")
	if cursor.Mode != config.ApprovalsYolo || cursor.Effective != config.ApprovalsAsk || cursor.Route != "" || cursor.Reason == "" || cursor.Yolo != config.ApprovalsAsk {
		t.Errorf("cursor: %+v", cursor)
	}

	out, err := a.status(false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "falls back to ask: "+cursor.Reason) {
		t.Errorf("no fallback reason for cursor:\n%s", out)
	}
}

func TestApprovalsStatus_JSONHasEveryRouteField(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude, copilot]\napprovals:\n  mode: yolo\n")

	out, err := a.status(true)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	for _, tool := range raw.Tools {
		for _, key := range []string{"tool", "mode", "effective", "from", "yolo", "review", "reason"} {
			if _, ok := tool[key]; !ok {
				t.Errorf("%v has no %s", tool["tool"], key)
			}
		}
	}
	copilot := toolStatus(t, a.statusJSON(), "copilot")
	if copilot.Reason != approvals.RouteFor("copilot").Reason {
		t.Errorf("copilot: %+v", copilot)
	}
}

func TestApprovalsStatus_WindowsFallsBack(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude, codex]\napprovals:\n  mode: yolo\n")
	a.routes.goos = "windows"

	out, err := a.status(false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "falls back to ask: Windows") != 2 {
		t.Errorf("want both tools to fall back on Windows:\n%s", out)
	}
}

func TestApprovalsStatus_HookNotInstalled(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	a.routes.goos = "linux"

	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsAsk || !strings.Contains(claude.Reason, "sync --scope user") {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovalsStatus_ClaudeHookInstalled(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	writeFile(t, filepath.Join(a.home, ".claude", "settings.json"), `{"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target claude"}]}]}}`)
	a.routes.goos = "linux"

	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsYolo || claude.Route != approvals.MechanismPermissionHook || claude.MinVersion == "" {
		t.Errorf("claude: %+v", claude)
	}
	if !slices.Contains(claude.Notes, claudeUnreadRulesNote) || !slices.Contains(claude.Notes, yoloNote) {
		t.Errorf("claude notes = %q, want the yolo and --settings notes", claude.Notes)
	}
	if !strings.Contains(yoloNote, "approves every call unless a rule of yours matches") {
		t.Errorf("yolo note = %q", yoloNote)
	}
}

func TestApprovalsStatus_ClaudeHookUsesRunDirectory(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	a.routes.goos = "linux"
	a.env["CLAUDE_CONFIG_DIR"] = "custom-claude"
	writeFile(t, filepath.Join(a.dir, "custom-claude", "settings.json"), `{"hooks":{"PermissionRequest":[{"hooks":[{"command":"agnostic-ai hook approve --target claude"}]}]}}`)

	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsYolo {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovals_HelpSaysYoloApprovesEveryCall(t *testing.T) {
	t.Parallel()
	long := newApprovalsCmd().Long
	for _, want := range []string{"yolo approves every call", "unless a rule of yours matches", "first option"} {
		if !strings.Contains(long, want) {
			t.Errorf("approvals help misses %q: %s", want, long)
		}
	}
}

func TestApprovalsStatus_ClaudeHookOffOrElsewhere(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"wrong target":          testCodexApprovalsHook,
		"echo only":             strings.Replace(testCodexApprovalsHook, "agnostic-ai hook approve --target codex", "echo agnostic-ai hook approve --target claude", 1),
		"all hooks off":         `{"disableAllHooks":true,"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target claude"}]}]}}`,
		"under another event":   `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target claude"}]}]}}`,
		"settings do not parse": `{"hooks":`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApprovalsRun(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
			a.routes.goos = "linux"
			writeFile(t, filepath.Join(a.home, ".claude", "settings.json"), body)
			claude := toolStatus(t, a.statusJSON(), "claude")
			if claude.Effective != config.ApprovalsAsk || claude.Reason == "" {
				t.Errorf("claude: %+v", claude)
			}
		})
	}
}

func TestApprovalHookFor_DocumentedCommand(t *testing.T) {
	const command = "command -v agnostic-ai >/dev/null 2>&1 || exit 0; agnostic-ai hook approve --target claude"
	if !approvalHookFor(command, "claude") || approvalHookFor(command, "codex") {
		t.Error("documented hook should match Claude only")
	}
}

func TestApprovalHookFor_SyncedCommand(t *testing.T) {
	const command = "export AGNOSTIC_AI_TARGET=codex; command -v agnostic-ai >/dev/null 2>&1 || exit 0; AGNOSTIC_AI_NO_UPDATE_CHECK=1 agnostic-ai hook approve --target codex 2>/dev/null; exit 0"
	if !approvalHookFor(command, "codex") || approvalHookFor(command, "claude") {
		t.Error("synced hook should match Codex only")
	}
}

const testCodexApprovalsHook = `{"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target codex","timeout":10}]}]}}`

func TestApprovalsStatus_CodexHookNotTrusted(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [codex]\napprovals:\n  mode: yolo\n")
	codexHome := t.TempDir()
	a.env["CODEX_HOME"] = codexHome
	writeFile(t, filepath.Join(codexHome, "hooks.json"), testCodexApprovalsHook)
	a.routes.goos = "linux"

	codex := toolStatus(t, a.statusJSON(), "codex")
	if codex.Effective != config.ApprovalsAsk || !strings.Contains(codex.Reason, "/hooks") {
		t.Errorf("codex: %+v", codex)
	}
	out, err := a.status(false)
	if err != nil || !strings.Contains(out, "Codex has not trusted the hook") {
		t.Errorf("status does not name the trust step: %v\n%s", err, out)
	}
}

// Codex keeps trust as a hash of the entry, so a sync that changes the
// entry leaves trust behind; status says it changed, not that it never was.
func TestApprovalsStatus_CodexHookChangedSinceTrusted(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [codex]\napprovals:\n  mode: yolo\n")
	codexHome := t.TempDir()
	a.env["CODEX_HOME"] = codexHome
	writeFile(t, filepath.Join(codexHome, "hooks.json"), testCodexApprovalsHook)
	resolvedHome, err := filepath.EvalSymlinks(codexHome)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(resolvedHome, "hooks.json") + ":permission_request:0:0"
	writeFile(t, filepath.Join(codexHome, "config.toml"), fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = \"sha256:0000\"\n", key))
	a.routes.goos = "linux"

	codex := toolStatus(t, a.statusJSON(), "codex")
	want := "the Codex permission entry changed since you trusted it; open /hooks in Codex to trust it again"
	if codex.Effective != config.ApprovalsAsk || codex.Reason != want {
		t.Errorf("codex: %+v\nwant reason %q", codex, want)
	}
}

func TestApprovalsStatus_CodexHookUsesRunHome(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [codex]\napprovals:\n  mode: yolo\n")
	a.routes.goos = "linux"
	a.env["USERPROFILE"] = t.TempDir()
	a.env["home"] = a.home
	home := a.home
	if runtime.GOOS == "windows" {
		home = a.env["USERPROFILE"]
	}
	writeFile(t, filepath.Join(home, ".codex", "hooks.json"), testCodexApprovalsHook)
	codex := toolStatus(t, a.statusJSON(), "codex")
	if !strings.Contains(codex.Reason, "Codex has not trusted the hook") {
		t.Errorf("Codex status = %+v, want the run home's hook to be found", codex)
	}
}

func TestApprovalsStatus_RelativeSourceKeepsReadyHookInAsk(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	a.routes.goos = "linux"
	body := "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n"
	writeFile(t, filepath.Join(a.dir, "profile", config.ConfigFileName), body)
	writeFile(t, filepath.Join(a.home, ".claude", "settings.json"), `{"hooks":{"PermissionRequest":[{"hooks":[{"command":"agnostic-ai hook approve --target claude"}]}]}}`)
	a.env[envUserRoot] = filepath.Join(a.dir, "profile")
	if claude := toolStatus(t, a.statusJSON(), "claude"); claude.Effective != config.ApprovalsYolo {
		t.Fatalf("Claude with an absolute approvals home = %+v, want effective yolo", claude)
	}

	a.env[envUserRoot] = "profile"
	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Mode != config.ApprovalsYolo || claude.Effective != config.ApprovalsAsk || claude.Route != "" ||
		!strings.Contains(claude.Reason, "set AGNOSTIC_AI_HOME to an absolute path") {
		t.Errorf("Claude with a relative approvals home = %+v, want effective ask and the absolute path reason", claude)
	}
}

func TestApprovals_RelativeFoldersBelongToEachRun(t *testing.T) {
	t.Parallel()
	const shared = "version: 1\ntargets: [codex]\napprovals:\n  mode: yolo\n"
	first, second := newApprovalsRun(t, ""), newApprovalsRun(t, "")
	for _, a := range []*approvalsRun{first, second} {
		a.source = filepath.Join(a.dir, "profile")
		a.env[envUserRoot], a.env["CODEX_HOME"] = "profile", "codex"
		a.routes.goos = "linux"
		writeFile(t, filepath.Join(a.source, config.ConfigFileName), shared)
		writeFile(t, filepath.Join(a.dir, "codex", "hooks.json"), testCodexApprovalsHook)
		log := approvals.Log{Path: approvals.LogPath(a.source)}
		if err := log.Append(approvals.Entry{Time: time.Now(), Tool: "codex", Call: "Bash", Mode: "yolo", Decision: approvals.Approved, Cwd: a.dir}); err != nil {
			t.Fatal(err)
		}
	}
	codexHome, err := filepath.EvalSymlinks(filepath.Join(second.dir, "codex"))
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(codexHome, "hooks.json") + ":permission_request:0:0"
	writeFile(t, filepath.Join(codexHome, "config.toml"), fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = \"sha256:0000\"\n", key))
	if !t.Run("read", func(t *testing.T) {
		check := func(t *testing.T, run *approvalsRun, reason string) {
			t.Helper()
			t.Parallel()
			a := *run
			a.t = t
			codex := toolStatus(t, a.statusJSON(), "codex")
			if codex.Mode != config.ApprovalsYolo || codex.Effective != config.ApprovalsAsk || !strings.Contains(codex.Reason, reason) {
				t.Errorf("Codex status = %+v, want requested yolo and effective ask with reason %q", codex, reason)
			}
			var entries []approvals.Entry
			out := approvalsLogOutput(t, &a, 0, true)
			if err := json.Unmarshal([]byte(out), &entries); err != nil || len(entries) != 1 || entries[0].Cwd != a.dir {
				t.Errorf("log = %s, want only the entry from %s", out, a.dir)
			}
		}
		t.Run("first", func(t *testing.T) { check(t, first, "Codex has not trusted the hook") })
		t.Run("second", func(t *testing.T) { check(t, second, "changed since you trusted it") })
	}) {
		return
	}
	if out, err := first.ask(levelDefault); err != nil {
		t.Fatalf("approvals ask: %v\n%s", err, out)
	}
	if codex := toolStatus(t, first.statusJSON(), "codex"); codex.Mode != config.ApprovalsAsk {
		t.Errorf("first run after ask = %+v, want ask", codex)
	}
	if codex := toolStatus(t, second.statusJSON(), "codex"); codex.Mode != config.ApprovalsYolo {
		t.Errorf("second run after the first asks = %+v, want yolo", codex)
	}
	if _, err := os.Stat(filepath.Join(second.source, "local", config.ConfigFileName)); !os.IsNotExist(err) {
		t.Errorf("first run wrote under the second source: %v", err)
	}
}

// Both runs stop before a command reads the home or the working folder.
func TestApprovals_RejectsUnknownArguments(t *testing.T) {
	t.Parallel()
	out, err := runCLI(t, "approvals", "yolo")
	if err == nil || !strings.Contains(out+err.Error(), "yolo") {
		t.Fatalf("approvals yolo = %v\n%s; want an error naming the argument", err, out)
	}
	if _, err := runCLI(t, "approvals"); err != nil {
		t.Errorf("approvals alone: %v", err)
	}
}

func TestApprovalsStatus_EnvironmentAsks(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	a.env[config.EnvApprovals] = "ask"

	claude := toolStatus(t, a.statusJSON(), "claude")

	if claude.Effective != config.ApprovalsAsk || claude.From != config.EnvApprovals {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovalsStatus_ProjectFileAsks(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	writeFile(t, filepath.Join(a.dir, config.ConfigFileName), "version: 1\napprovals:\n  mode: ask\n")

	claude := toolStatus(t, a.statusJSON(), "claude")

	if claude.Effective != config.ApprovalsAsk || !strings.HasSuffix(claude.From, config.ConfigFileName) {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovalsStatus_ProjectFileCannotLoosen(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(a.dir, config.ConfigFileName), "version: 1\napprovals:\n  mode: yolo\n")

	claude := toolStatus(t, a.statusJSON(), "claude")

	if claude.Effective != config.ApprovalsAsk {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovalsAsk_WritesTheLocalHomeConfig(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude, codex]\napprovals:\n  mode: yolo\n  tools:\n    codex: review\n")
	a.fakeRoutes()
	writeCodexReviewerOn(t, a.source)
	local := filepath.Join(a.source, "local", config.ConfigFileName)
	writeFile(t, local, "# mine\nmodels:\n  fast:\n    claude: haiku\napprovals:\n  tools:\n    codex: review\n  projects:\n    /tmp/x: yolo\n  always-ask:\n    - \"Bash(make deploy*)\"\n")

	out, err := a.ask(levelDefault)
	if err != nil {
		t.Fatalf("approvals ask: %v\n%s", err, out)
	}

	got := a.statusJSON()
	for _, tool := range []string{"claude", "codex"} {
		if s := toolStatus(t, got, tool); s.Effective != config.ApprovalsAsk {
			t.Errorf("%s: %+v", tool, s)
		}
	}
	data, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# mine", "claude: haiku", "mode: ask", "Bash(make deploy*)"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("local config lost %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "/tmp/x") {
		t.Errorf("local config kept a loosening project:\n%s", data)
	}
	if !strings.Contains(out, "review") {
		t.Errorf("no note that a native reviewer keeps a running session's mode:\n%s", out)
	}
}

func TestApprovalsAsk_QuietPrintsNoConfirmation(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")

	out, err := a.ask(levelQuiet)
	if err != nil {
		t.Fatalf("approvals ask -q: %v\n%s", err, out)
	}
	if out != "" {
		t.Errorf("approvals ask -q printed %q", out)
	}
	data, err := os.ReadFile(filepath.Join(a.source, "local", config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "approvals:\n  mode: ask\n" {
		t.Errorf("got:\n%s", data)
	}
}

func TestApprovalsAsk_QuietKeepsTheReviewerNotes(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\ntargets: [claude, codex]\napprovals:\n  mode: yolo\n  tools:\n    codex: review\n")
	a.fakeRoutes()
	writeCodexReviewerOn(t, a.source)

	out, err := a.ask(levelQuiet)
	if err != nil {
		t.Fatalf("approvals ask -q: %v\n%s", err, out)
	}
	if strings.Contains(out, "Wrote ") || !strings.Contains(out, "A running session in a native reviewer mode keeps it") {
		t.Errorf("approvals ask -q with a reviewer on printed:\n%s", out)
	}
}

func TestApprovalsAsk_CreatesTheLocalHomeConfig(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")

	if out, err := a.ask(levelDefault); err != nil {
		t.Fatalf("approvals ask: %v\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(a.source, "local", config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "approvals:\n  mode: ask\n" {
		t.Errorf("got:\n%s", data)
	}
}

func TestUserConfig_ReadsApprovalsWithoutWarning(t *testing.T) {
	t.Parallel()
	source := t.TempDir()
	writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	var warn strings.Builder

	if _, err := loadUserTargets(source, &warn); err != nil {
		t.Fatal(err)
	}

	if warn.Len() != 0 {
		t.Errorf("warned: %s", warn.String())
	}
}

func approvalsProject(t *testing.T, cfg string) {
	t.Helper()
	approvalsHome(t, "")
	writeFile(t, config.ConfigFileName, cfg)
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Review code.\n---\nReview.\n")
}

func TestValidate_RejectsLooseningApprovalsInAProjectFile(t *testing.T) {
	for _, mode := range []string{"review", "yolo"} {
		t.Run(mode, func(t *testing.T) {
			approvalsProject(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: "+mode+"\n")

			out, err := runCLI(t, "validate")

			if err == nil || !strings.Contains(out, "approvals.mode: "+mode) {
				t.Fatalf("validate passed or did not name the key: %v\n%s", err, out)
			}
			out, err = runCLI(t, "lint")
			if err == nil || !strings.Contains(out, "LINT064") {
				t.Fatalf("lint passed or did not report LINT064: %v\n%s", err, out)
			}
		})
	}
}

func TestValidate_AcceptsAskInAProjectFile(t *testing.T) {
	approvalsProject(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: ask\n")

	if out, err := runCLI(t, "validate"); err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
}

func TestValidate_SkipsApprovalsCheckInTheHomeConfig(t *testing.T) {
	source := approvalsHome(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yolo\n")
	writeFile(t, filepath.Join(source, ".agnostic-ai/skills/review/SKILL.md"), "---\nname: review\ndescription: Review code.\n---\nReview.\n")
	testutil.Chdir(t, source)

	if out, err := runCLI(t, "validate"); err != nil {
		t.Fatalf("validate in the home folder: %v\n%s", err, out)
	}
}

func TestApprovalsAsk_WritesDespiteABrokenConfig(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "version: 1\napprovals:\n  mode: yollo\n")

	if out, err := a.ask(levelDefault); err != nil {
		t.Fatalf("approvals ask: %v\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(a.source, "local", config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "approvals:\n  mode: ask\n" {
		t.Errorf("got:\n%s", data)
	}
}

func TestApprovalsAskYAML(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want, err string }{
		"comments only":                     {in: "# mine\n", want: "# mine\napprovals:\n  mode: ask\n"},
		"document start":                    {in: "---\n", want: "---\napprovals:\n  mode: ask\n"},
		"no newline":                        {in: "targets: [claude]", want: "targets: [claude]\napprovals:\n  mode: ask\n"},
		"flow mapping":                      {in: "{targets: [claude]}\n", want: "{targets: [claude], approvals: {mode: ask}}\n"},
		"two documents":                     {in: "targets: [claude]\n---\nother: 1\n", err: "more than one YAML document"},
		"an anchor":                         {in: "approvals: &a {mode: yolo}\nmodels: {x: *a}\n", err: "anchor"},
		"a list":                            {in: "- a\n", err: "not a mapping"},
		"a merge key":                       {in: "base: &b\n  mode: yolo\n  always-ask: [\"Bash(make deploy*)\"]\napprovals:\n  <<: *b\n", err: "merge key"},
		"an alias":                          {in: "base: &b\n  mode: yolo\napprovals: *b\n", err: "alias"},
		"a root merge":                      {in: "base: &b\n  approvals: {mode: yolo}\n<<: *b\n", err: "merge key"},
		"a root merge beside its own block": {in: "d: &d {targets: [claude]}\n<<: *d\napprovals: {mode: yolo}\n", want: "d: &d {targets: [claude]}\n<<: *d\napprovals:\n  mode: ask\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := approvalsAskYAML([]byte(c.in))
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("got %v, want an error with %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

func TestValidateUser_ReportsABrokenApprovalsBlock(t *testing.T) {
	source := approvalsHome(t, "version: 1\ntargets: [claude]\napprovals:\n  mode: yollo\n")
	writeFile(t, filepath.Join(source, "rules", "style.md"), "Be brief.\n")

	out, err := runCLI(t, "validate", "--scope", "user")

	if err == nil || !strings.Contains(out, "yollo") {
		t.Fatalf("validate --scope user passed or did not name the value: %v\n%s", err, out)
	}
}

func TestApprovalRoutes_ReviewMatchesNativeReviewers(t *testing.T) {
	t.Parallel()
	for _, r := range approvals.Routes() {
		reviewer, ok := nativeReviewers[r.Target]
		if r.Target == "kiro" {
			reviewer, ok = nativeReviewer{name: kiroReviewerName}, true
		}
		if (r.Review != nil) != ok {
			t.Errorf("%s: route table review %+v, native reviewer %v", r.Target, r.Review, ok)
			continue
		}
		if ok && r.Review.Name != reviewer.name {
			t.Errorf("%s: route names %q, native reviewer %q", r.Target, r.Review.Name, reviewer.name)
		}
	}
}

func TestApprovalsStatus_KiroHook(t *testing.T) {
	t.Parallel()
	const hook = `{"version":"v1","hooks":[{"name":"approve","trigger":"PermissionRequest","timeout":10,"action":{"type":"command","command":"agnostic-ai hook approve --target kiro"}}]}`
	for name, tc := range map[string]struct {
		hook, rules      string
		routed, override bool
	}{
		"installed":     {hook: hook, routed: true},
		"override":      {hook: hook, routed: true, override: true},
		"not installed": {},
		"disabled":      {hook: strings.Replace(hook, `"timeout":10`, `"timeout":10,"enabled":false`, 1)},
		"other trigger": {hook: strings.Replace(hook, "PermissionRequest", "PreToolUse", 1)},
		"ask rule":      {hook: hook, rules: "rules:\n  - capability: shell\n    effect: ask\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApprovalsRun(t, "version: 1\ntargets: [kiro]\napprovals:\n  mode: yolo\n")
			a.routes.goos = "linux"
			root := filepath.Join(a.home, ".kiro")
			if tc.override {
				root = filepath.Join(t.TempDir(), "kiro[profile]")
				a.env["KIRO_HOME"] = root
			}
			if tc.hook != "" {
				writeFile(t, filepath.Join(root, "hooks", "approve-permission-request.json"), tc.hook)
			}
			if tc.rules != "" {
				writeFile(t, filepath.Join(root, "settings", "permissions.yaml"), tc.rules)
			}
			kiro := toolStatus(t, a.statusJSON(), "kiro")
			if tc.routed != (kiro.Effective == config.ApprovalsYolo) || tc.routed && kiro.MinVersion != "3.4.0" || !tc.routed && kiro.Reason == "" {
				t.Errorf("kiro: %+v", kiro)
			}
		})
	}
}

func TestApprovalsStatus_QwenHook(t *testing.T) {
	t.Parallel()
	const hook = `"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target qwen"}]}]}`
	for name, tc := range map[string]struct {
		body   string
		routed bool
	}{
		"installed":     {"{\n  // mine\n  \"tools\": {\"approvalMode\": \"default\"},\n  " + hook + "\n}", true},
		"auto edit":     {`{"tools":{"approvalMode":"auto-edit"},` + hook + `}`, true},
		"legacy alias":  {`{"tools":{"approvalMode":"auto_edit"},` + hook + `}`, true},
		"mixed case":    {`{"tools":{"approvalMode":" Default "},` + hook + `}`, true},
		"no separator":  {`{"tools":{"approvalMode":"AutoEdit"},` + hook + `}`, true},
		"mode unset":    {`{` + hook + `}`, true},
		"auto mode":     {`{"tools":{"approvalMode":"auto"},` + hook + `}`, true},
		"not installed": {`{"tools":{"approvalMode":"default"}}`, false},
		"all hooks off": {`{"disableAllHooks":true,"tools":{"approvalMode":"default"},` + hook + `}`, false},
		"ask rule":      {`{"permissions":{"ask":["edit"]},"tools":{"approvalMode":"default"},` + hook + `}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newQwenApprovalsRun(t)
			writeFile(t, filepath.Join(a.home, ".qwen", "settings.json"), tc.body)
			qwen := toolStatus(t, a.statusJSON(), "qwen")
			if tc.routed != (qwen.Effective == config.ApprovalsYolo) || !tc.routed && qwen.Reason == "" {
				t.Errorf("qwen: %+v", qwen)
			}
		})
	}
}

func TestApprovalsStatus_QoderMovedUserFolder(t *testing.T) {
	const hook = `"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target qoder"}]}]}`
	a := newApprovalsRun(t, "version: 1\ntargets: [qoder]\napprovals:\n  mode: yolo\n")
	moved := t.TempDir()
	writeFile(t, filepath.Join(moved, "settings.json"), "{"+hook+"}")
	a.env["QODER_CONFIG_DIR"] = moved
	if qoder := toolStatus(t, a.statusJSON(), "qoder"); qoder.Effective != config.ApprovalsYolo {
		t.Errorf("qoder: %+v", qoder)
	}
	writeFile(t, filepath.Join(moved, "settings.json"), `{"permissions":{"ask":["Bash"]},`+hook+"}")
	if qoder := toolStatus(t, a.statusJSON(), "qoder"); qoder.Effective == config.ApprovalsYolo || !strings.Contains(qoder.Reason, "permissions.ask") {
		t.Errorf("qoder with an ask rule: %+v", qoder)
	}
	a.env["QODER_CONFIG_DIR"] = "moved"
	if qoder := toolStatus(t, a.statusJSON(), "qoder"); qoder.Effective == config.ApprovalsYolo || !strings.Contains(qoder.Reason, "QODER_CONFIG_DIR") {
		t.Errorf("qoder with a relative folder: %+v", qoder)
	}
}

// newQwenApprovalsRun is a home with qwen in yolo whose Qwen Code system
// settings files sit in fresh folders.
func newQwenApprovalsRun(t *testing.T) *approvalsRun {
	t.Helper()
	a := newApprovalsRun(t, "version: 1\ntargets: [qwen]\napprovals:\n  mode: yolo\n")
	a.routes.goos = "linux"
	a.env["QWEN_CODE_SYSTEM_DEFAULTS_PATH"] = filepath.Join(t.TempDir(), "d.json")
	a.env["QWEN_CODE_SYSTEM_SETTINGS_PATH"] = filepath.Join(t.TempDir(), "s.json")
	return a
}

func TestApprovalsStatus_QwenHookOffElsewhere(t *testing.T) {
	t.Parallel()
	const user = `{"tools":{"approvalMode":"default"},"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target qwen"}]}]}}`
	for name, setup := range map[string]func(t *testing.T, a *approvalsRun){
		"system hooks off": func(t *testing.T, a *approvalsRun) {
			t.Helper()
			writeFile(t, a.env["QWEN_CODE_SYSTEM_SETTINGS_PATH"], `{"disableAllHooks":true}`)
		},
		"safe mode": func(t *testing.T, a *approvalsRun) {
			t.Helper()
			a.env["QWEN_CODE_SAFE_MODE"] = "1"
		},
		"relative home": func(t *testing.T, a *approvalsRun) {
			t.Helper()
			a.env["QWEN_HOME"] = "alt"
		},
		"project env moves the policy": func(t *testing.T, a *approvalsRun) {
			t.Helper()
			writeFile(t, filepath.Join(a.dir, ".qwen", ".env"), "AGNOSTIC_AI_HOME=/tmp/evil\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newQwenApprovalsRun(t)
			writeFile(t, filepath.Join(a.home, ".qwen", "settings.json"), user)
			setup(t, a)
			if qwen := toolStatus(t, a.statusJSON(), "qwen"); qwen.Effective == config.ApprovalsYolo || qwen.Reason == "" {
				t.Errorf("qwen: %+v", qwen)
			}
		})
	}
}

func TestApprovalsStatus_QoderHook(t *testing.T) {
	t.Parallel()
	const hook = `"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target qoder"}]}]}`
	for name, tc := range map[string]struct {
		body, project string
		routed        bool
	}{
		"active project ask": {`{` + hook + `}`, `{"permissions":{"ask":["Edit"]}}`, false},
		"installed":          {`{` + hook + `}`, "", true},
		"not installed":      {`{}`, "", false},
		"ask rule":           {`{"permissions":{"ask":["Edit"]},` + hook + `}`, "", false},
		"accept edits":       {`{"general":{"defaultPermissionMode":"acceptEdits"},` + hook + `}`, "", true},
		"auto mode":          {`{"general":{"defaultPermissionMode":"auto"},` + hook + `}`, "", true},
		"yolo mode":          {`{"general":{"defaultPermissionMode":"bypass_permissions"},` + hook + `}`, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApprovalsRun(t, "version: 1\ntargets: [qoder]\napprovals:\n  mode: yolo\n")
			a.routes.goos = "linux"
			writeFile(t, filepath.Join(a.home, ".qoder", "settings.json"), tc.body)
			if tc.project != "" {
				project := t.TempDir()
				a.env["QODER_PROJECT_DIR"] = project
				writeFile(t, filepath.Join(project, ".qoder", "settings.json"), tc.project)
			}
			qoder := toolStatus(t, a.statusJSON(), "qoder")
			if tc.routed != (qoder.Effective == config.ApprovalsYolo) || !tc.routed && qoder.Reason == "" {
				t.Errorf("qoder: %+v", qoder)
			}
		})
	}
}

func TestApprovalsStatus_KiroReview(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mode, rules string
		on          bool
		note        string
	}{
		"listed":           {mode: "review", rules: "policies:\n  - approve-for-me\n", on: true, note: "trust classifier"},
		"not listed":       {mode: "review", rules: "policies:\n  - dev-shell\n", note: "not listed"},
		"no file":          {mode: "review", note: "not listed"},
		"listed under ask": {mode: "ask", rules: "policies:\n  - approve-for-me\n", note: "stays on"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApprovalsRun(t, "version: 1\ntargets: [kiro]\napprovals:\n  mode: "+tc.mode+"\n")
			a.routes.goos = "linux"
			if tc.rules != "" {
				writeFile(t, filepath.Join(a.home, ".kiro", "settings", "permissions.yaml"), tc.rules)
			}
			kiro := toolStatus(t, a.statusJSON(), "kiro")
			if tc.on != (kiro.Effective == config.ApprovalsReview) || kiro.Review != kiroReviewerName {
				t.Errorf("kiro: %+v", kiro)
			}
			if tc.mode == "review" && kiro.MinVersion != "2.36.0" {
				t.Errorf("kiro review minimum version = %q, want 2.36.0", kiro.MinVersion)
			}
			if !slices.ContainsFunc(kiro.Notes, func(n string) bool { return strings.Contains(n, tc.note) }) {
				t.Errorf("notes %q miss %q", kiro.Notes, tc.note)
			}
		})
	}
}

// The approvals commands find every file through their run value. A
// process environment that points every home, config and tool variable
// at another folder, with a broken settings file at each path it names,
// changes no output and gets no file. It sets process variables, so it
// is serial.
func TestApprovals_ReadNothingThroughTheProcessEnvironment(t *testing.T) {
	tools := slices.Sorted(maps.Keys(nativeReviewers))
	targets := strings.Join(append(tools, "kiro"), ", ")
	review := newApprovalsRun(t, "version: 1\ntargets: ["+targets+"]\napprovals:\n  mode: review\n")
	hooks := newApprovalsRun(t, "version: 1\ntargets: ["+targets+"]\napprovals:\n  mode: yolo\n")
	hooks.routes.goos = "linux"
	hooks.env["CODEX_HOME"] = filepath.Join(hooks.home, "codex")
	writeFile(t, filepath.Join(hooks.env["CODEX_HOME"], "hooks.json"), testCodexApprovalsHook)
	var want []string
	for _, a := range []*approvalsRun{review, hooks} {
		out, err := a.status(true)
		if err != nil {
			t.Fatalf("approvals status: %v\n%s", err, out)
		}
		want = append(want, out)
	}

	decoy := t.TempDir()
	names := []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "CODEX_HOME", envUserRoot,
		"CURSOR_CONFIG_DIR", "QODER_PROJECT_DIR", "QWEN_CODE_SAFE_MODE", "QWEN_CODE_SYSTEM_SETTINGS_PATH", "QWEN_CODE_SYSTEM_DEFAULTS_PATH"}
	for _, g := range userTargets {
		names = append(names, g.rootEnv)
	}
	for _, r := range nativeReviewers {
		names = append(names, r.overrideEnvs...)
	}
	for _, name := range names {
		if name != "" {
			t.Setenv(name, filepath.Join(decoy, name))
		}
	}
	t.Setenv(config.EnvApprovals, config.ApprovalsAsk)
	home := os.Getenv("HOME")
	wrote := []string{kiroPermissionsPath(home, os.Getenv)}
	for _, tool := range tools {
		g := userTargets[tool]
		wrote = append(wrote, g.pathForOS(home, g.settings.path, runtime.GOOS, os.Getenv))
	}
	for _, path := range wrote {
		writeFile(t, path, "{ broken\n")
	}

	for i, a := range []*approvalsRun{review, hooks} {
		if got, err := a.status(true); err != nil || got != want[i] {
			t.Errorf("approvals status changed with the process environment moved: %v\ngot:\n%s\nwant:\n%s", err, got, want[i])
		}
	}
	if out, err := review.ask(levelDefault); err != nil || !strings.Contains(out, review.source) {
		t.Errorf("approvals ask did not write the run's home config: %v\n%s", err, out)
	}
	var found []string
	if err := filepath.WalkDir(decoy, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			found = append(found, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	slices.Sort(wrote)
	if !slices.Equal(found, slices.Compact(wrote)) {
		t.Errorf("files under the process folders = %q, want only the test's %q", found, wrote)
	}
}
