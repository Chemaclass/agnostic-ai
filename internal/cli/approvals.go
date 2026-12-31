package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/approvals"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
)

// approvalsGOOS is the platform the server picks routes for; its tests
// replace it.
var approvalsGOOS = runtime.GOOS

// approvalRouteTable picks each tool's route on one platform.
type approvalRouteTable struct {
	goos     string
	routeFor func(tool string) approvals.Route
}

func defaultApprovalRouteTable() approvalRouteTable {
	return approvalRouteTable{goos: approvalsGOOS, routeFor: approvals.RouteFor}
}

type approvalsStatusOutput struct {
	Dir   string                `json:"dir"`
	Tools []approvalsToolStatus `json:"tools"`
	// Companion is approvals.companion: the companion shows Approve and
	// Deny for a request left to the person.
	Companion bool `json:"companion"`
	// reviewerWritten is set when a native reviewer key sync --scope user
	// wrote is still on.
	reviewerWritten bool
}

type approvalsToolStatus struct {
	Tool string `json:"tool"`
	// Mode is what the settings ask for; Effective is what the tool does.
	Mode      string `json:"mode"`
	Effective string `json:"effective"`
	From      string `json:"from"`
	// Route is what carries out Effective, when it loosens.
	Route string `json:"route,omitempty"`
	// Edits, Yolo and Review name the tool's route for each mode, or ask.
	Edits  string `json:"edits"`
	Yolo   string `json:"yolo"`
	Review string `json:"review"`
	// Reason says why Mode falls back to ask.
	Reason     string `json:"reason,omitempty"`
	MinVersion string `json:"min_version,omitempty"`
	// Notes name what keeps the tool's native reviewer from matching Mode.
	Notes []string `json:"notes,omitempty"`
}

func newApprovalsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "approvals",
		Short: "Show or stop automatic answers to permission prompts.",
		Long: "Reads the approvals setting: ask (default) shows each tool's prompt, review lets the tool's own reviewer " +
			"decide, edits approves supported project file edits, and yolo approves every call, one at a time, unless a rule of yours matches: an always-ask pattern, an ask " +
			"rule in the tool's settings, or a protected path in the project's settings specs. In yolo a Claude Code question gets " +
			"its first option and a plan is approved. edits, review and yolo are read " +
			"only from the home config ($AGNOSTIC_AI_HOME/agnostic-ai.yaml and its local/ file).",
	}
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	cmd.AddCommand(newApprovalsStatusCmd(), newApprovalsAskCmd(), newApprovalsLogCmd())
	return cmd
}

func newApprovalsStatusCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Print the approvals mode and route per tool for the working directory.",
		Long: "Prints, for each tool sync --scope user writes, the approvals mode for the working directory, the setting " +
			"that chose it, and how the tool carries it out. A tool with no route for the mode falls back to ask.",
		Example: `  agnostic-ai approvals status
  agnostic-ai approvals status --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runApprovalsStatus(newRunEnv(cmd), defaultApprovalRouteTable(), asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the status as JSON")
	return cmd
}

func runApprovalsStatus(env runEnv, routes approvalRouteTable, asJSON bool) error {
	status, err := readApprovalsStatus(env, routes, env.Err)
	if err != nil {
		return err
	}
	if asJSON {
		return writeEscapedJSON(env.Out, status)
	}
	printApprovalsStatus(env.Out, status)
	return nil
}

func newApprovalsAskCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ask",
		Short: "Show every permission prompt again, from the next request on.",
		Long: "Writes approvals.mode: ask to $AGNOSTIC_AI_HOME/local/agnostic-ai.yaml. That block replaces the shared " +
			"one, so no tool or project keeps edits, review or yolo; its always-ask patterns stay. It needs no sync.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runApprovalsAsk(newRunEnv(cmd), defaultApprovalRouteTable())
		},
	}
}

func runApprovalsAsk(env runEnv, routes approvalRouteTable) error {
	// A broken config must not block the switch off, so a failed read
	// only drops the reviewer note.
	before, _ := readApprovalsStatus(env, routes, io.Discard)
	source, err := approvalsSourceRoot(env)
	if err != nil {
		return err
	}
	path, err := writeApprovalsAskLocked(source, true)
	if err != nil {
		return err
	}
	if env.Verbosity >= levelDefault {
		_, _ = fmt.Fprintf(env.Out, "approvals: ask for every tool and project. Wrote %s.\n", path)
	}
	// The two lines below survive --quiet: each names a reviewer that
	// still answers prompts after this command.
	if before.reviewerWritten {
		_, _ = fmt.Fprintln(env.Out, "Run sync --scope user to remove the native reviewer keys it wrote to the tools' user settings.")
	}
	if before.reviewerWritten || slices.ContainsFunc(before.Tools, func(s approvalsToolStatus) bool { return s.Effective == config.ApprovalsReview }) {
		_, _ = fmt.Fprintln(env.Out, "A running session in a native reviewer mode keeps it until you switch modes in the tool (Shift+Tab in Claude Code).")
	}
	return nil
}

func approvalsSourceRoot(env runEnv) (string, error) {
	source, err := userSourceRoot(env.getenv)
	if err != nil {
		return "", err
	}
	path, err := env.resolvePath(source)
	if err != nil {
		return "", fmt.Errorf("resolve approvals home: %w", err)
	}
	return path, nil
}

func readApprovalsStatus(env runEnv, routes approvalRouteTable, warn io.Writer) (approvalsStatusOutput, error) {
	getenv := env.getenv
	source, err := approvalsSourceRoot(env)
	if err != nil {
		return approvalsStatusOutput{}, err
	}
	home, err := config.LoadHomeApprovals(source)
	if err != nil {
		return approvalsStatusOutput{}, err
	}
	targets, err := loadUserTargets(source, io.Discard)
	if err != nil {
		return approvalsStatusOutput{}, err
	}
	if targets == nil {
		targets = userTargetNames()
	}
	dir, err := env.workDir()
	if err != nil {
		return approvalsStatusOutput{}, fmt.Errorf("resolve working directory: %w", err)
	}
	projectAsk, err := config.ProjectApprovalsAsk(dir)
	if err != nil {
		return approvalsStatusOutput{}, err
	}
	userHome, err := userHomeDir(getenv)
	if err != nil {
		return approvalsStatusOutput{}, err
	}
	for tool := range home.Tools {
		if !slices.Contains(adapters.Names(), tool) {
			if _, err := fmt.Fprintf(warn, "warning: approvals.tools.%s: no such tool; it is ignored\n", tool); err != nil {
				return approvalsStatusOutput{}, fmt.Errorf("write approvals warning: %w", err)
			}
		}
	}
	state, err := loadUserState(filepath.Join(source, "state", "global.json"))
	if err != nil {
		return approvalsStatusOutput{}, err
	}
	state = state.withCurrentClaude(userHome)
	policy := config.ApprovalsPolicy{Home: home, UserHome: userHome, Env: getenv(config.EnvApprovals), ProjectAsk: projectAsk}
	sourceIsAbsolute := filepath.IsAbs(userSourceHome(userHome, getenv))
	reviewerWritten := false
	out := approvalsStatusOutput{Dir: dir, Tools: make([]approvalsToolStatus, 0, len(targets)), Companion: home.Companion}
	for _, tool := range targets {
		decision := policy.Resolve(tool, dir)
		status := approvalsToolStatusFor(tool, decision, routes, env)
		if status.Route == approvals.MechanismPermissionHook && !sourceIsAbsolute {
			status.Effective, status.Route, status.Notes = config.ApprovalsAsk, "", nil
			status.Reason = "set AGNOSTIC_AI_HOME to an absolute path so the permission hook can read it"
		}
		rs, native, err := readReviewerState(tool, userHome, dir, state, getenv)
		if err != nil {
			status.Notes = append(status.Notes, err.Error())
		} else if native {
			homeMode, _ := homeToolMode(home, tool)
			status.Notes = append(status.Notes, rs.notes(tool, decision.Mode, homeMode, getenv)...)
			if status.Effective == config.ApprovalsReview && !rs.onForReview() {
				status.Effective, status.Route = config.ApprovalsAsk, ""
				status.Reason = rs.stopReason()
			}
			reviewerWritten = reviewerWritten || rs.written
		}
		if tool == "kiro" {
			written := kiroReviewStatus(&status, userHome, decision.Mode, state, getenv)
			reviewerWritten = reviewerWritten || written
		}
		out.Tools = append(out.Tools, status)
	}
	out.reviewerWritten = reviewerWritten
	return out, nil
}

func approvalsToolStatusFor(tool string, decision config.ApprovalDecision, routes approvalRouteTable, env runEnv) approvalsToolStatus {
	route := routes.routeFor(tool)
	status := approvalsToolStatus{
		Tool:       tool,
		Mode:       decision.Mode,
		Effective:  config.ApprovalsAsk,
		From:       decision.From,
		Edits:      approvalsMechanismName(route.Mechanism(config.ApprovalsEdits, routes.goos)),
		Yolo:       approvalsMechanismName(route.Mechanism(config.ApprovalsYolo, routes.goos)),
		Review:     approvalsMechanismName(route.Mechanism(config.ApprovalsReview, routes.goos)),
		Reason:     route.FallbackReason(decision.Mode, routes.goos),
		MinVersion: route.MinVersion,
	}
	mechanism := route.Mechanism(decision.Mode, routes.goos)
	if mechanism == nil {
		return status
	}
	if mechanism.Name == approvals.MechanismPermissionHook {
		if reason := approvalHookProblem(tool, env); reason != "" {
			status.Reason = reason
			return status
		}
	}
	status.Effective, status.Route = decision.Mode, mechanism.Name
	if decision.Mode == config.ApprovalsYolo {
		status.Notes = append(status.Notes, yoloNote)
	}
	if decision.Mode == config.ApprovalsEdits {
		status.Notes = append(status.Notes, "approves supported project file edits unless a rule asks, leaving other permission requests to you")
	}
	if tool == "claude" && mechanism.Name == approvals.MechanismPermissionHook {
		status.Notes = append(status.Notes, claudeUnreadRulesNote)
	}
	return status
}

// yoloNote says what yolo approves.
const yoloNote = "approves every call unless a rule of yours matches: approvals.always-ask, an ask rule in the tool's settings, or a protected path"

// claudeUnreadRulesNote names the Claude Code ask rules the hook cannot
// see, whose prompt a hook allow would answer.
const claudeUnreadRulesNote = "ask rules passed with --settings or --allowedTools are not read; put them in approvals.always-ask too"

func approvalsMechanismName(m *approvals.Mechanism) string {
	if m == nil {
		return config.ApprovalsAsk
	}
	return m.Name
}

// approvalHookCommand is the text every approvals hook command holds.
const approvalHookCommand = "agnostic-ai hook approve"

func approvalHookFor(command, tool string) bool {
	command = adapters.StripHookTargetExport(strings.TrimSpace(command), tool)
	if command == approvalHookCommand {
		// Older hooks pass the target through the environment.
		return true
	}
	const guard = "command -v agnostic-ai >/dev/null 2>&1 || exit 0; "
	targeted := approvalHookCommand + " --target " + tool
	if inner, ok := strings.CutPrefix(command, guard); ok {
		return inner == targeted || inner == "AGNOSTIC_AI_NO_UPDATE_CHECK=1 "+targeted+" 2>/dev/null; exit 0"
	}
	return command == targeted || command == approvalHookCommand+" --target="+tool || command == approvalHookCommand+" -t "+tool
}

const (
	codexPermissionDisabled  = "the Codex permission entry is disabled"
	codexPermissionUntrusted = "Codex has not trusted the hook"
	codexPermissionModified  = "the Codex permission entry changed since you trusted it"
)

// approvalHookProblem says why tool's approvals hook cannot answer yet in
// the run's directory and environment.
func approvalHookProblem(tool string, env runEnv) string {
	cwd, getenv := env.dir, env.getenv
	const notSynced = "the hook is not installed; add approvals to builtins in the home config and run sync --scope user"
	if tool == "kiro" {
		return kiroHookProblem(notSynced, cwd, getenv)
	}
	var path string
	switch tool {
	case "claude":
		path, _ = claudeUserSettingsPath(cwd, getenv)
	case "codex":
		path, _ = approvalsCodexHooksPath(env)
	case "qoder":
		if home, err := userHomeDir(getenv); err == nil {
			if dir, ok := qoderUserDir(home, getenv); ok {
				path = filepath.Join(dir, "settings.json")
			} else {
				return "QODER_CONFIG_DIR is not an absolute path, so the hook cannot find the Qoder settings"
			}
		}
	case "qwen":
		if home, err := userHomeDir(getenv); err == nil {
			if dir, ok := qwenUserDir(home, getenv); ok {
				path = filepath.Join(dir, "settings.json")
			} else {
				return "QWEN_HOME is not an absolute path, so the hook cannot find the Qwen Code settings"
			}
		}
	}
	if path == "" {
		return notSynced
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return notSynced
	}
	var file struct {
		DisableAllHooks bool `json:"disableAllHooks"`
		Hooks           struct {
			PermissionRequest []struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"PermissionRequest"`
		} `json:"hooks"`
	}
	stripped, _ := preview.StripJSONC(body)
	if err := json.Unmarshal(stripped, &file); err != nil {
		return fmt.Sprintf("%s does not parse: %v", path, err)
	}
	installed := false
	for _, group := range file.Hooks.PermissionRequest {
		for _, handler := range group.Hooks {
			installed = installed || approvalHookFor(handler.Command, tool)
		}
	}
	if !installed {
		return notSynced
	}
	if file.DisableAllHooks {
		return path + " sets disableAllHooks"
	}
	if tool == "qwen" {
		return qwenAskProblem(cwd, getenv)
	}
	if tool == "qoder" {
		return qoderAskProblem(cwd, getenv)
	}
	if tool != "codex" {
		return ""
	}
	findings, err := codex.UserHookTrustFindings(path, body)
	if err != nil {
		return "cannot check that Codex trusts the hook: " + err.Error()
	}
	for _, f := range findings {
		if f.Event == "PermissionRequest" && strings.Contains(f.Hook, approvalHookCommand) {
			switch f.Status {
			case "disabled":
				return codexPermissionDisabled + "; open /hooks in Codex to enable it"
			case "modified":
				return codexPermissionModified + "; open /hooks in Codex to trust it again"
			}
			return codexPermissionUntrusted + "; open /hooks in Codex to trust it"
		}
	}
	return ""
}

func approvalsCodexHooksPath(env runEnv) (string, error) {
	if configured := env.getenv("CODEX_HOME"); configured != "" {
		if env.nativeCodexHooksPath != nil {
			return env.nativeCodexHooksPath(configured, "")
		}
		path, err := env.resolvePath(configured)
		if err != nil {
			return "", fmt.Errorf("resolve CODEX_HOME: %w", err)
		}
		return codex.UserHooksPathIn(path, "")
	}
	// Codex uses the platform's home variable, even when HOME is also set.
	home, err := userHomeDir(func(name string) string {
		if name == "HOME" && (runtime.GOOS == "windows" || runtime.GOOS == "plan9") {
			return ""
		}
		return env.getenv(name)
	})
	if err != nil {
		return "", fmt.Errorf("codex user home: %w", err)
	}
	if env.nativeCodexHooksPath != nil {
		return env.nativeCodexHooksPath("", home)
	}
	home, err = env.resolvePath(home)
	if err != nil {
		return "", fmt.Errorf("codex user home: %w", err)
	}
	return codex.UserHooksPathIn("", home)
}

// kiroHookProblem says why the Kiro approvals hook cannot answer in cwd:
// no enabled PermissionRequest hook in ~/.kiro/hooks runs it, or a Kiro
// rule asks, which turns the hook off.
func kiroHookProblem(notSynced, cwd string, getenv func(string) string) string {
	home, err := userHomeDir(getenv)
	if err != nil {
		return notSynced
	}
	root, err := kiroApprovalRoot(home, getenv)
	if err != nil {
		return err.Error()
	}
	dir := filepath.Join(root, "hooks")
	files, err := os.ReadDir(dir)
	if err != nil {
		return notSynced
	}
	installed := false
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			continue
		}
		var file struct {
			Hooks []struct {
				Trigger string `json:"trigger"`
				Enabled *bool  `json:"enabled"`
				Action  struct {
					Command string `json:"command"`
				} `json:"action"`
			} `json:"hooks"`
		}
		if json.Unmarshal(body, &file) != nil {
			continue
		}
		for _, h := range file.Hooks {
			if strings.EqualFold(h.Trigger, "PermissionRequest") && (h.Enabled == nil || *h.Enabled) && strings.Contains(h.Action.Command, approvalHookCommand) {
				installed = true
			}
		}
	}
	if !installed {
		return notSynced
	}
	ask, err := kiroRulesAsk(root, cwd)
	switch {
	case err != nil:
		return "cannot read the Kiro rules: " + err.Error()
	case ask:
		return "a Kiro permissions file or agent profile has an ask or evaluate rule, or approve-for-me, whose prompt a hook allow could answer; the hook asks every time"
	}
	return ""
}

func kiroApprovalRoot(home string, getenv func(string) string) (string, error) {
	if getenv("KIRO_HOME") == "" {
		return filepath.Join(home, ".kiro"), nil
	}
	root := userTargets["kiro"].overrideRoot(home, getenv)
	if root == "" {
		return "", errors.New("cannot locate the Kiro rules under KIRO_HOME")
	}
	return root, nil
}

func kiroRulesAsk(root, cwd string) (bool, error) {
	files, err := approvals.KiroAskRuleFiles(root, cwd)
	if err != nil {
		return false, err
	}
	return approvals.KiroHasAskRule(files)
}

func readQwenApprovalSettings(dir, cwd string, getenv func(string) string) (approvals.JSONSettings, error) {
	files, err := approvals.QwenSettingsFiles(dir, cwd, runtime.GOOS, getenv)
	if err != nil {
		return approvals.JSONSettings{}, err
	}
	return approvals.ReadJSONSettings(files)
}

// qwenAskProblem says why the Qwen Code hook cannot approve in cwd: hooks
// are off, a permissions.ask rule turns it off, or an env setting could
// move the policy the hook reads.
func qwenAskProblem(cwd string, getenv func(string) string) string {
	for _, env := range []string{"QWEN_CODE_SAFE_MODE", "QWEN_CODE_SIMPLE"} {
		if getenv(env) != "" {
			return env + " is set, which turns off every Qwen Code hook"
		}
	}
	home, err := userHomeDir(getenv)
	if err != nil {
		return "cannot find the home folder: " + err.Error()
	}
	dir, _ := qwenUserDir(home, getenv)
	settings, err := readQwenApprovalSettings(dir, cwd, getenv)
	switch {
	case err != nil:
		return "cannot read the Qwen Code settings: " + err.Error()
	case settings.HooksOff:
		return "a Qwen Code settings file sets disableAllHooks"
	case settings.Ask:
		return "a Qwen Code settings file lists a permissions.ask rule, whose prompt a hook allow could answer; the hook asks every time"
	case settings.MovedEnv:
		return "a Qwen Code settings file's env block sets HOME, AGNOSTIC_AI_HOME, CLAUDE_CONFIG_DIR or USERPROFILE, which would move the policy the hook reads; the hook asks every time"
	case qwenDotEnvMoves(cwd):
		return "a .env or .qwen/.env file here or above sets HOME, AGNOSTIC_AI_HOME, CLAUDE_CONFIG_DIR or USERPROFILE, which Qwen Code passes to its hooks; the hook asks every time"
	}
	return ""
}

// qoderAskProblem says when a Qoder CLI permissions.ask rule, whose
// prompt a hook allow could answer, turns the hook off in cwd.
func qoderAskProblem(cwd string, getenv func(string) string) string {
	home, err := userHomeDir(getenv)
	if err != nil {
		return "cannot find the home folder: " + err.Error()
	}
	files, err := qoderSettingsFiles(home, cwd, getenv)
	if err != nil {
		return "cannot read the Qoder settings: " + err.Error()
	}
	settings, err := approvals.ReadJSONSettings(files)
	switch {
	case err != nil:
		return "cannot read the Qoder settings: " + err.Error()
	case settings.Ask:
		return "a Qoder settings file lists a permissions.ask rule, whose prompt a hook allow could answer; the hook asks every time"
	}
	return ""
}

func printApprovalsStatus(w io.Writer, status approvalsStatusOutput) {
	_, _ = fmt.Fprintf(w, "Approvals in %s:\n", status.Dir)
	width := 0
	for _, s := range status.Tools {
		width = max(width, len(s.Tool))
	}
	for _, s := range status.Tools {
		line := fmt.Sprintf("  %-*s  %s, from %s", width, s.Tool, s.Mode, s.From)
		switch {
		case s.Route != "":
			line += "; through the " + s.Route
		case s.Reason != "":
			line += "; falls back to ask: " + s.Reason
		}
		_, _ = fmt.Fprintln(w, line)
		for _, note := range s.Notes {
			_, _ = fmt.Fprintln(w, "    note: "+note)
		}
	}
	if status.Companion {
		_, _ = fmt.Fprintln(w, "Companion buttons: on, for Claude Code and Codex requests left to you")
	} else {
		_, _ = fmt.Fprintln(w, "Companion buttons: off (approvals.companion)")
	}
}

// writeApprovalsAsk sets approvals.mode: ask in source's local home
// file, keeping its other keys, comments, always-ask patterns and
// companion key. It builds and checks from snap; without proven it
// refuses a policy looser than before. The caller holds the lock.
func writeApprovalsAsk(source string, snap homeSnapshot, proven bool) (string, error) {
	path := userConfigPaths(source)[1]
	data := snap.of(path)
	out, err := approvalsAskYAML(data)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	before, loadErr := config.LoadHomeApprovalsFiles(source, snap.files())
	if loadErr != nil {
		// A block that does not load asks every time, so a repair that
		// would turn the buttons on keeps them off.
		if after, err := config.LoadHomeApprovalsFiles(source, snap.with(path, out)); err == nil && after.Companion {
			if out, err = approvalsSetYAML(out, "companion", false); err != nil {
				return "", fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	if !proven {
		after, err := config.LoadHomeApprovalsFiles(source, snap.with(path, out))
		if err == nil && approvalsLoosened(before, after) {
			return "", errSettingNeedsProof
		}
	}
	return path, editApprovalsFile(snap, path, out)
}

// approvalsWritePause runs between the check of an approvals change and
// its write; tests use it to change a file in between.
var approvalsWritePause = func() {}

// editApprovalsFile writes out to the home config at path while both
// home files still hold snap, the bytes the change was built and checked
// from. Writers outside agnostic-ai take no lock, so a file that changed
// since is left alone.
func editApprovalsFile(snap homeSnapshot, path string, out []byte) error {
	approvalsWritePause()
	if err := snap.unchanged(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := atomicfile.Write(path, out, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// approvalsAskYAML is data with approvals.mode: ask. The block keeps
// only its always-ask patterns and its companion key, so no tool or
// project keeps edits, review or yolo, and a local companion: false still hides
// a shared true.
func approvalsAskYAML(data []byte) ([]byte, error) {
	return editApprovalsYAML(data, "mode", config.ApprovalsAsk, func(old *yaml.Node) *yaml.Node {
		block := approvalsMapping("mode", config.ApprovalsAsk)
		if old != nil && old.Kind == yaml.MappingNode {
			for j := 0; j+1 < len(old.Content); j += 2 {
				var on bool
				if key := old.Content[j].Value; key == "always-ask" || key == "companion" && old.Content[j+1].Decode(&on) == nil {
					block.Content = append(block.Content, old.Content[j], old.Content[j+1])
				}
			}
		}
		return block
	})
}

// approvalsSetYAML is data with one scalar key of the approvals block
// set to value, a string or a bool. The other keys stay.
func approvalsSetYAML(data []byte, key string, value any) ([]byte, error) {
	return editApprovalsYAML(data, key, value, func(old *yaml.Node) *yaml.Node {
		if old == nil || old.Kind != yaml.MappingNode {
			return approvalsMapping(key, value)
		}
		for j := 0; j+1 < len(old.Content); j += 2 {
			if old.Content[j].Value == key {
				node := approvalsScalar(value)
				node.LineComment, node.HeadComment, node.FootComment = old.Content[j+1].LineComment, old.Content[j+1].HeadComment, old.Content[j+1].FootComment
				old.Content[j+1] = node
				return old
			}
		}
		set := approvalsMapping(key, value)
		old.Content = append(old.Content, set.Content...)
		return old
	})
}

func approvalsScalar(value any) *yaml.Node {
	if on, ok := value.(bool); ok {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(on)}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprint(value)}
}

func approvalsMapping(key string, value any) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		approvalsScalar(value),
	}}
}

// editApprovalsYAML is data with its approvals block replaced by what
// block makes of the old one, nil when there is none. A file without an
// approvals block gets one appended as text, so its layout stays. key
// and value name the change in a refusal.
func editApprovalsYAML(data []byte, key string, value any, block func(old *yaml.Node) *yaml.Node) ([]byte, error) {
	byHand := fmt.Sprintf("set approvals.%s: %v by hand", key, value)
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("holds more than one YAML document; " + byHand)
	}
	var root *yaml.Node
	if len(doc.Content) > 0 && doc.Content[0].Tag != "!!null" {
		root = doc.Content[0]
		if root.Kind != yaml.MappingNode {
			return nil, errors.New("is not a mapping of keys")
		}
	}
	index := -1
	if root != nil {
		merged := false
		for i := 0; i+1 < len(root.Content); i += 2 {
			key := root.Content[i]
			if key.Value == "approvals" {
				index = i + 1
			}
			merged = merged || key.Tag == "!!merge"
		}
		if index < 0 && merged {
			return nil, errors.New("merges keys with a YAML merge key; " + byHand)
		}
	}
	if index < 0 && (root == nil || root.Style&yaml.FlowStyle == 0) {
		if endsDocument(data) {
			return nil, errors.New("ends its YAML document with ...; " + byHand)
		}
		text := string(data)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		return []byte(text + fmt.Sprintf("approvals:\n  %s: %v\n", key, value)), nil
	}
	if index < 0 {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "approvals"}, block(nil))
	} else {
		old := root.Content[index]
		if old.Anchor != "" {
			return nil, fmt.Errorf("approvals carries the YAML anchor &%s; %s", old.Anchor, byHand)
		}
		if old.Kind == yaml.AliasNode {
			return nil, fmt.Errorf("approvals is the YAML alias *%s; %s", old.Value, byHand)
		}
		if old.Kind != yaml.MappingNode {
			// A broken block must not block the change: it is replaced.
			old = nil
		} else {
			for j := 0; j+1 < len(old.Content); j += 2 {
				if old.Content[j].Tag == "!!merge" {
					return nil, errors.New("approvals merges keys with a YAML merge key; " + byHand)
				}
			}
		}
		root.Content[index] = block(old)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return buf.Bytes(), nil
}

// endsDocument reports whether data holds a YAML document end marker:
// text appended after it would start a document nobody reads.
func endsDocument(data []byte) bool {
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimRight(line, " \t\r") == "..." {
			return true
		}
	}
	return false
}

// projectApprovalsIssues reports approvals keys in the project files at
// root that would loosen approvals. The home folder is skipped: there the
// same file is the home config, which may loosen.
func projectApprovalsIssues(root string, getenv func(string) string) ([]config.ApprovalsIssue, error) {
	if source, err := userSourceRoot(getenv); err == nil && sameRealDir(root, source) {
		return nil, nil
	}
	return config.ProjectApprovalsIssues(root)
}

func sameRealDir(a, b string) bool {
	ra, errA := filepath.Abs(a)
	rb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	ra, errA = filepath.EvalSymlinks(ra)
	rb, errB = filepath.EvalSymlinks(rb)
	return errA == nil && errB == nil && ra == rb
}

func approvalsValidationIssues(root string, getenv func(string) string) []validationIssue {
	issues, err := projectApprovalsIssues(root, getenv)
	if err != nil {
		return []validationIssue{{Path: config.ConfigFileName, Field: "approvals", Message: err.Error()}}
	}
	out := make([]validationIssue, 0, len(issues))
	for _, issue := range issues {
		out = append(out, validationIssue{Path: filepath.Base(issue.Path), Field: "approvals", Message: issue.Message})
	}
	return out
}

// lintProjectApprovals reports the same keys as LINT064.
func lintProjectApprovals(root string, getenv func(string) string) []lintFinding {
	var out []lintFinding
	for _, issue := range approvalsValidationIssues(root, getenv) {
		out = append(out, lintFinding{Code: "LINT064", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	return out
}

// qwenDotEnvMoves reports a .env file that would move the policy, or
// one that does not read.
func qwenDotEnvMoves(cwd string) bool {
	moved, err := approvals.QwenDotEnvMovesPolicy(cwd)
	return err != nil || moved
}
