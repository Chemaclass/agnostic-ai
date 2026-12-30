package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/approvals"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// claudeManagedDir is where Claude Code's managed settings live here.
var claudeManagedDir = approvals.ClaudeManagedDir(runtime.GOOS)

// hookProjectAsk and hookToolSettings are the reads the hook skips when
// they cannot change its answer; tests count them.
var (
	hookProjectAsk   = config.ProjectApprovalsAsk
	hookToolSettings = approveToolSettings
)

// maxApprovePayload bounds the hook input; a larger one asks.
const maxApprovePayload = 8 << 20

func newHookApproveCmd() *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "approve",
		Short: "Answer a permission prompt from inside a PermissionRequest hook.",
		Long: "Reads a PermissionRequest hook payload on stdin. When the approvals mode for the tool and the session's " +
			"folder is yolo or the request is a supported project edit in edits mode, and no always-ask rule, tool ask rule or protected path matches, it prints the tool's reply that " +
			"allows this one call and logs the decision. For claude in yolo it answers an AskUserQuestion call with each question's " +
			"first option and approves ExitPlanMode. In every other case it prints nothing, so the tool shows its own prompt. With approvals.companion " +
			"on and a companion open, a request left to the person waits for Approve or Deny in the companion, up to 300 " +
			"seconds for claude and 60 for codex, then prints the allow or deny reply; it denies only on that click. It always exits 0 and " +
			"writes nothing to stderr. For claude it also asks on a match with an ask rule in the " +
			"Claude Code user, project, local or managed settings files. For kiro it asks whenever a Kiro permissions " +
			"file or agent profile holds an ask or evaluate rule or the approve-for-me preset, and for qwen whenever a " +
			"Qwen Code settings file lists a permissions.ask rule, and for qoder whenever a Qoder settings file does.",
		Example: `  # Hook command sync --scope user writes for Claude Code
  command -v agnostic-ai >/dev/null 2>&1 || exit 0; agnostic-ai hook approve --target claude`,
		Args:               cobra.ArbitraryArgs,
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		SilenceErrors:      true,
		SilenceUsage:       true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxApprovePayload+1))
			if err != nil || len(raw) > maxApprovePayload {
				return nil
			}
			if target == "" {
				target = os.Getenv(adapters.HookTargetEnv)
			}
			if reply := hookApproveReply(target, raw, time.Now()); reply != nil {
				_, _ = cmd.OutOrStdout().Write(reply)
			}
			return nil
		},
	}
	// A flag that does not parse must not reach stderr: leave the prompt.
	cmd.SetFlagErrorFunc(func(*cobra.Command, error) error { return nil })
	cmd.Flags().StringVarP(&target, "target", "t", "", "Tool that runs the hook: claude, codex, kiro, qwen or qoder (default $"+adapters.HookTargetEnv+")")
	return cmd
}

// approvePayload is the part of a PermissionRequest payload the hook reads.
type approvePayload struct {
	Event   string         `json:"hook_event_name"`
	Session string         `json:"session_id"`
	Cwd     string         `json:"cwd"`
	Call    string         `json:"tool_name"`
	Input   map[string]any `json:"tool_input"`
}

// approveRawInput is the payload's tool_input as the tool sent it, for
// the digest that ties a companion click to this request.
type approveRawInput struct {
	Input json.RawMessage `json:"tool_input"`
}

// hookApproveReply returns the allow reply for one call, or nil to leave
// the tool's prompt. Every failure, a panic included, returns nil.
func hookApproveReply(target string, raw []byte, now time.Time) (reply []byte) {
	defer func() {
		if recover() != nil {
			reply = nil
		}
	}()
	allow, ok := hookrun.PermissionAllowReply(target)
	if !ok || approvals.RouteFor(target).Mechanism(config.ApprovalsYolo, runtime.GOOS) == nil {
		return nil
	}
	var p approvePayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Input == nil || p.Call == "" {
		return nil
	}
	var rawInput approveRawInput
	if err := json.Unmarshal(raw, &rawInput); err != nil {
		return nil
	}
	if p.Event != "" && p.Event != "PermissionRequest" {
		return nil
	}
	if !filepath.IsAbs(p.Cwd) {
		return nil
	}
	source, err := userSourceRoot(os.Getenv)
	if err != nil || !filepath.IsAbs(source) {
		return nil
	}
	home, err := config.LoadHomeApprovals(source)
	if err != nil {
		return nil
	}
	userHome, err := userHomeDir(os.Getenv)
	if err != nil || !filepath.IsAbs(userHome) {
		return nil
	}
	request := approvals.Request{Call: p.Call, Input: p.Input, Cwd: p.Cwd}
	log := approvals.Log{Path: approvals.LogPath(source)}
	hold := companionHold{target: target, source: source, payload: p, rawInput: rawInput.Input, request: request, log: log}
	if homeMode, _ := homeToolMode(home, target); homeMode == config.ApprovalsReview {
		hold.reviewer = true
	}
	// A project config can only turn the mode into ask, so it and the
	// tool's settings are read only when the mode may approve or an open
	// companion may answer.
	policy := config.ApprovalsPolicy{Home: home, UserHome: userHome, Env: os.Getenv(config.EnvApprovals)}
	resolved := policy.Resolve(target, p.Cwd)
	var settings approvals.ClaudeSettings
	settingsOK := false
	if resolved.Mode == config.ApprovalsYolo || resolved.Mode == config.ApprovalsEdits || home.Companion && hold.possible(now) {
		projectAsk, err := hookProjectAsk(p.Cwd)
		if err != nil {
			return nil
		}
		policy.ProjectAsk = projectAsk
		resolved = policy.Resolve(target, p.Cwd)
		settings, settingsOK = hookToolSettings(target, p.Cwd, userHome)
	}
	mode := resolved.Mode
	hold.mode, hold.on = mode, home.Companion && settingsOK
	if mode == config.ApprovalsEdits && (!unambiguousEditRequest(raw) || approvalHookProblem(target, processRunEnv()) != "") {
		return nil
	}
	if mode != config.ApprovalsYolo && mode != config.ApprovalsEdits {
		if resolved.From == config.EnvApprovals && home.Loosens() {
			// The companion cannot see a session's environment, so it
			// would hold this prompt waiting for an answer that never comes.
			_ = log.Append(approvals.NewEntry(target, p.Session, mode, request, approvals.Decision{Outcome: approvals.Asked, Rule: approvals.RuleMode}, now))
		}
		return hold.wait(now)
	}
	native := approvals.NativeRequest(target, request)
	decision := approvals.Decision{Outcome: approvals.Asked, Rule: approvals.RuleToolSettings}
	if settingsOK {
		projectRoot := approveProjectRoot(p.Cwd)
		protected, err := approveProtected(p.Cwd, projectRoot)
		if err != nil {
			decision.Rule = approvals.RuleProtectedPath
		} else {
			projectDir := os.Getenv("CLAUDE_PROJECT_DIR")
			answers := hookrun.PermissionReplyCarriesInput(target)
			decision = approvals.Decide(native, approvals.Policy{
				Mode:             mode,
				Target:           target,
				ProjectRoot:      projectRoot,
				Protected:        protected,
				Home:             userHome,
				AlwaysAsk:        home.AlwaysAsk,
				ToolAsk:          settings.Ask,
				RuleRoots:        append([]string{p.Cwd, projectDir}, settings.RuleRoots...),
				Resolve:          approvals.ResolveLinks,
				AnswersQuestions: answers,
			})
		}
	}
	logged := native
	if logged.Call == "" {
		logged = request
	}
	entry := approvals.NewEntry(target, p.Session, mode, logged, decision, now)
	entry.Call = request.Call
	if decision.Answer != nil {
		entry.Detail = conversations.AnswerDetail(decision.Answer.Question, decision.Answer.Option)
	}
	if err := log.Append(entry); err != nil {
		// An approval must leave a line in the log; without one, ask.
		return nil
	}
	if decision.Outcome != approvals.Approved && decision.Outcome != approvals.Answered {
		return hold.wait(now)
	}
	if decision.Input != nil {
		if reply, ok := hookrun.PermissionAllowInputReply(target, decision.Input); ok {
			return reply
		}
		return nil
	}
	return allow
}

// The hook must agree with the tool on which fields describe the edit.
// encoding/json accepts repeated keys and case-insensitive struct fields.
func unambiguousEditRequest(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	value, err := readUniqueJSONValue(json.NewDecoder(bytes.NewReader(raw)))
	fields, ok := value.(map[string]any)
	if err != nil || !ok || fields["hook_event_name"] != "PermissionRequest" {
		return false
	}
	for key := range fields {
		for _, name := range []string{"hook_event_name", "session_id", "cwd", "tool_name", "tool_input"} {
			if key != name && strings.EqualFold(key, name) {
				return false
			}
		}
	}
	return true
}

// approveToolSettings reads the tool's own ask rules, which a hook allow
// would answer. For Claude Code it returns the rules of its settings
// files (decision 022) for the gate to match; ok is false when a
// settings file does not read, or a project file's env block moves the
// folders the hook reads its policy from. For Kiro, Qwen Code and Qoder,
// whose rules the hook cannot match, ok is false when nativeRulesQuiet
// says a rule of theirs could ask.
func approveToolSettings(target, cwd, userHome string) (approvals.ClaudeSettings, bool) {
	if target != "claude" {
		return approvals.ClaudeSettings{}, nativeRulesQuiet(target, cwd, userHome)
	}
	user, _ := claudeUserSettingsPath("", os.Getenv)
	files := approvals.ClaudeSettingsFiles(cwd, os.Getenv("CLAUDE_PROJECT_DIR"), user, claudeManagedDir)
	settings, err := approvals.ReadClaudeSettings(files)
	if err != nil || len(settings.MovedEnv) > 0 {
		return approvals.ClaudeSettings{}, false
	}
	return settings, true
}

// nativeRulesQuiet reports that no Kiro, Qwen Code or Qoder rule could
// ask, and that their files read. Any other tool has no such rules.
func nativeRulesQuiet(target, cwd, userHome string) bool {
	switch target {
	case "kiro":
		root, err := kiroApprovalRoot(userHome, os.Getenv)
		if err != nil {
			return false
		}
		ask, err := kiroRulesAsk(root, cwd)
		return err == nil && !ask
	case "qoder":
		files, err := qoderSettingsFiles(userHome, cwd, os.Getenv)
		if err != nil {
			return false
		}
		settings, err := approvals.ReadJSONSettings(files)
		return err == nil && !settings.Ask && !settings.MovedEnv
	case "qwen":
		dir, ok := qwenUserDir(userHome, os.Getenv)
		if !ok {
			return false
		}
		settings, err := readQwenApprovalSettings(dir, cwd, os.Getenv)
		if err != nil || settings.Ask || settings.MovedEnv {
			return false
		}
		moved, err := approvals.QwenDotEnvMovesPolicy(cwd)
		return err == nil && !moved
	}
	return true
}

// qoderSettingsFiles lists the Qoder settings files for a session in
// cwd and in $QODER_PROJECT_DIR, which Qoder sets for its hooks. The
// user settings are those in ~/.qoder, in $QODER_CONFIG_DIR, and in
// every folder sync installed the hook in, as the variable may not
// reach the hook.
func qoderSettingsFiles(userHome, cwd string, getenv func(string) string) ([]string, error) {
	project := getenv("QODER_PROJECT_DIR")
	if project != "" && !filepath.IsAbs(project) {
		return nil, errors.New("QODER_PROJECT_DIR is not an absolute path")
	}
	files := approvals.QoderSettingsFiles(userHome, cwd, project)
	dir, ok := qoderUserDir(userHome, getenv)
	if !ok {
		return nil, errors.New("QODER_CONFIG_DIR is not an absolute path")
	}
	synced, err := qoderSyncedSettings(getenv)
	if err != nil {
		return nil, err
	}
	for _, file := range append(synced, filepath.Join(dir, "settings.json")) {
		if !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	return files, nil
}

// qoderSyncedSettings lists the files the user sync record names that
// run the Qoder approvals hook.
func qoderSyncedSettings(getenv func(string) string) ([]string, error) {
	source, err := userSourceRoot(getenv)
	if err != nil {
		return nil, err
	}
	state, err := loadUserState(filepath.Join(source, "state", "global.json"))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, file := range state.Files {
		if filepath.Base(file) != "settings.json" {
			continue
		}
		body, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		if runsQoderApproval(body) {
			files = append(files, file)
		}
	}
	return files, nil
}

var approvalHookTarget = regexp.MustCompile(regexp.QuoteMeta(approvalHookCommand) + `(?: (?:--target[= ]|-t[= ]?)(\w+))?`)

// runsQoderApproval reports a Qoder approvals hook in a settings file, in
// any form a user may have edited it to. Without a plain target, a file
// that names qoder counts, as reading one file too many only asks more.
func runsQoderApproval(settings []byte) bool {
	for _, match := range approvalHookTarget.FindAllSubmatch(settings, -1) {
		if string(match[1]) == "qoder" || len(match[1]) == 0 && bytes.Contains(settings, []byte("qoder")) {
			return true
		}
	}
	return false
}

// qoderUserDir is Qoder's user folder: $QODER_CONFIG_DIR, or ~/.qoder.
// ok is false for a QODER_CONFIG_DIR that is not absolute.
func qoderUserDir(userHome string, getenv func(string) string) (string, bool) {
	dir := getenv("QODER_CONFIG_DIR")
	if dir == "" {
		return filepath.Join(userHome, ".qoder"), true
	}
	return dir, filepath.IsAbs(dir)
}

// qwenUserDir is Qwen Code's user folder: $QWEN_HOME, or ~/.qwen. ok is
// false for a QWEN_HOME that is not absolute, which Qwen Code resolves
// in ways the hook does not follow.
func qwenUserDir(userHome string, getenv func(string) string) (string, bool) {
	dir := getenv("QWEN_HOME")
	if dir == "" {
		return filepath.Join(userHome, ".qwen"), true
	}
	return dir, filepath.IsAbs(dir)
}

// approveProtected reads the protected paths of every project config
// from cwd up to root, each anchored at root, since a project can sit in
// a folder of its Git checkout.
func approveProtected(cwd, root string) ([]spec.ProtectGroup, error) {
	var groups []spec.ProtectGroup
	for dir := filepath.Clean(cwd); ; dir = filepath.Dir(dir) {
		rel, below := filealias.PathBelow(root, dir)
		if !below {
			return groups, nil
		}
		lock, err := readPacksLock(dir)
		if err != nil {
			return nil, err
		}
		var packs []string
		for _, pack := range lock.Packs {
			packs = append(packs, filepath.Join(dir, packsDir, pack.Name))
		}
		found, err := approvals.ProjectProtected(dir, packs)
		if err != nil {
			return nil, err
		}
		for _, group := range found {
			if rel != "." {
				group.Paths = slices.Clone(group.Paths)
				for i, path := range group.Paths {
					group.Paths[i] = filepath.ToSlash(rel) + "/" + path
				}
			}
			groups = append(groups, group)
		}
		if dir == root || filepath.Dir(dir) == dir {
			return groups, nil
		}
	}
}

// approveProjectRoot is the root of the Git checkout that holds cwd, or
// cwd outside one.
func approveProjectRoot(cwd string) string {
	for dir := filepath.Clean(cwd); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			return filepath.Clean(cwd)
		}
	}
}
