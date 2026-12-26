package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
)

// nativeReviewer is the user settings key that hands a tool's permission
// prompts to its own reviewer model.
type nativeReviewer struct {
	name, key string
	value     any
	// defaultOn says where the tool runs the reviewer with the key unset;
	// askValue is the value that shows its prompts instead.
	defaultOn string
	askValue  any
	// versionedDefault says only newer releases run the reviewer with the
	// key unset, so status still names the sync that writes it.
	versionedDefault bool
	// reviewNeedsKey says the default covers only some sessions, so
	// review counts as off until the key is written.
	reviewNeedsKey bool
	// askUnderYolo writes askValue under yolo too, so the calls the yolo
	// hook leaves open reach the user, not the reviewer.
	askUnderYolo bool
	// legacyKey is an older key the tool copies into key when key is
	// unset, so a value there is the user's mode too.
	legacyKey string
	// legacyMoves says the tool reads legacyKey as key per file, so a
	// legacyKey that holds the reviewer's value already turns it on.
	legacyMoves bool
	// off is a value in the same file that keeps the reviewer from running.
	off *reviewerOff
	// overrideEnvs name variables that make the tool ignore the key in
	// the file sync --scope user writes.
	overrideEnvs []string
	// reviewNote is a fixed limit status names whenever the mode is review.
	reviewNote string
	// toolDefault is the value the tool writes itself when nobody chose
	// one, so review may replace it as if the key were unset.
	toolDefault any
}

type reviewerOff struct {
	key   string
	value any
	why   string
}

// nativeReviewers carry out review, each through a key in the user
// settings file sync --scope user owns. Claude Code honors auto mode only from
// user, policy, or flag settings.
var nativeReviewers = map[string]nativeReviewer{
	"claude": {name: "Claude Code auto mode", key: "permissions.defaultMode", value: "auto",
		defaultOn: "with Claude Code 2.1.283 or later", askValue: "default", versionedDefault: true,
		off: &reviewerOff{key: "permissions.disableAutoMode", value: "disable", why: "Claude Code starts in Manual instead"}},
	"codebuddy": {name: "CodeBuddy auto mode", key: "permissions.defaultMode", value: "auto", overrideEnvs: []string{"CODEBUDDY_CONFIG_DIR"},
		off: &reviewerOff{key: "permissions.disableAutoMode", value: "disable", why: "CodeBuddy starts in default instead"}},
	"codex": {name: "Codex Auto-review", key: "approvals_reviewer", value: "auto_review",
		defaultOn: "by default in trusted projects with Codex 0.180.0 or later", askValue: "user",
		reviewNeedsKey: true, askUnderYolo: true,
		off: &reviewerOff{key: "approval_policy", value: "never", why: "it reviews only prompts, so use on-request or a granular policy"}},
	"windsurf": {name: "Devin smart mode", key: "permission_mode", value: "smart", overrideEnvs: []string{"DEVIN_PERMISSION_MODE"},
		off: &reviewerOff{key: "permission_mode", value: "dangerous", why: "Devin approves every call instead"}},
	"vibe": {name: "Vibe smart-approve", key: "default_approval_policy", value: "smart-approve",
		legacyKey: "default_agent", legacyMoves: true,
		overrideEnvs: []string{"VIBE_DEFAULT_APPROVAL_POLICY", "VIBE_DEFAULT_AGENT"},
		reviewNote:   "a --approval-policy flag, VIBE_DEFAULT_APPROVAL_POLICY or VIBE_DEFAULT_AGENT replaces default_approval_policy for a session",
		off:          &reviewerOff{key: "bypass_tool_permissions", value: true, why: "Vibe approves every call instead"}},
	"cursor": {name: "cursor-agent Auto-review", key: "approvalMode", value: "auto-review",
		toolDefault: "allowlist",
		reviewNote:  "the Cursor desktop app keeps its own approval setting; turn on Auto-review there too"},
	"qoder": {name: "Qoder auto mode", key: "general.defaultPermissionMode", value: "auto", legacyKey: "tools.approvalMode"},
	"qwen":  {name: "Qwen Code auto mode", key: "tools.approvalMode", value: "auto", defaultOn: "in a trusted folder", askValue: "default"},
}

// homeToolMode is the mode the home config gives tool everywhere, which
// is all a user settings key can follow: projects and the environment
// change it per folder or session.
func homeToolMode(home config.ApprovalsConfig, tool string) (mode, from string) {
	if mode := home.Tools[tool]; mode != "" {
		return mode, "approvals.tools." + tool
	}
	return home.Mode, "approvals.mode"
}

// loadPlanApprovals reads the home approvals block when a target with a
// native reviewer is selected. A block that does not load writes no
// reviewer key, with a warning: approvals then fall back to ask, and the
// other surfaces still sync.
func (p *userPlan) loadPlanApprovals() error {
	if !slices.ContainsFunc(p.targets, func(target string) bool { _, ok := nativeReviewers[target]; return ok || target == "kiro" }) {
		return nil
	}
	approvals, err := config.LoadHomeApprovals(p.source)
	if err == nil {
		p.approvals = approvals
		return nil
	}
	if _, werr := fmt.Fprintf(p.warn, "warning: %v; sync --scope user writes no native reviewer key\n", err); werr != nil {
		return fmt.Errorf("write approvals warning: %w", werr)
	}
	return nil
}

// asksUser reports that mode writes askValue, on a tool that has one.
func (r nativeReviewer) asksUser(mode string) bool {
	return mode == config.ApprovalsAsk || mode == config.ApprovalsEdits || mode == config.ApprovalsYolo && r.askUnderYolo
}

// approvalsReviewSetting adds the native reviewer key to want when the
// home config sets review for target, or sets a mode that asks for a tool
// whose own default runs the reviewer: the key then holds the value that
// shows prompts. A settings spec that sets the key wins, and a value set
// outside agnostic-ai stays unowned: under review a different one with a
// warning, under ask silently, the same one so removing the mode keeps it.
func (p *userPlan) approvalsReviewSetting(target, path, format string, want []userSetting, previous map[string]any) ([]userSetting, map[string]any, error) {
	reviewer, ok := nativeReviewers[target]
	mode, from := homeToolMode(p.approvals, target)
	if !ok {
		return want, previous, nil
	}
	asking := reviewer.asksUser(mode)
	set := reviewer.value
	switch {
	case mode == config.ApprovalsReview:
	case asking && reviewer.askValue != nil:
		set = reviewer.askValue
	default:
		return want, previous, nil
	}
	for _, s := range want {
		if settingsKeysOverlap(s.key, reviewer.key, format) || (reviewer.legacyKey != "" && settingsKeysOverlap(s.key, reviewer.legacyKey, format)) {
			return want, previous, nil
		}
	}
	data := p.baseFor(path)
	if data == nil {
		read, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("read %s: %w", path, err)
		}
		data = read
	}
	current, err := settingsValues(path, format, data)
	if err != nil {
		return nil, nil, err
	}
	have, present := settingsLookup(current, reviewer.key, format)
	recorded, owned := previous[reviewer.key]
	if present && !owned && (have == nil || reviewer.toolDefault != nil && jsonvalue.SameSetting(have, reviewer.toolDefault)) {
		// Record the tool's own default as ours, so the merge replaces it
		// and removing review hands the key back to the tool.
		previous = maps.Clone(previous)
		if previous == nil {
			previous = map[string]any{}
		}
		previous[reviewer.key] = have
		recorded, owned = have, true
	}
	if legacy, ok := settingsLookup(current, reviewer.legacyKey, format); reviewer.legacyKey != "" && ok && !present {
		if reviewer.legacyMoves {
			if _, ours := previous[reviewer.legacyKey]; ours {
				// An earlier sync wrote the older key; the merge drops it
				// and the current key takes over.
				return append(want, userSetting{target: target, key: reviewer.key, value: reviewer.value, field: from, source: filepath.Join(p.source, config.ConfigFileName)}), previous, nil
			}
			if jsonvalue.SameSetting(legacy, reviewer.value) {
				return want, previous, nil
			}
		}
		_, err := fmt.Fprintf(p.warn, "warning: %s: %s: review leaves %s = %s in %s, set outside agnostic-ai; %s stays off until you remove it\n",
			target, from, reviewer.legacyKey, settingsValueText(reviewer.legacyKey, legacy), path, reviewer.name)
		if err != nil {
			return nil, nil, fmt.Errorf("write approvals warning: %w", err)
		}
		return want, previous, nil
	}
	if present && (!owned || !jsonvalue.SameSetting(have, recorded)) {
		if jsonvalue.SameSetting(have, set) || asking {
			return want, previous, nil
		}
		_, err := fmt.Fprintf(p.warn, "warning: %s: %s: review leaves %s = %s in %s, set outside agnostic-ai; %s stays off until you remove it\n",
			target, from, reviewer.key, settingsValueText(reviewer.key, have), path, reviewer.name)
		if err != nil {
			return nil, nil, fmt.Errorf("write approvals warning: %w", err)
		}
		return want, previous, nil
	}
	return append(want, userSetting{target: target, key: reviewer.key, value: set, field: from, source: filepath.Join(p.source, config.ConfigFileName)}), previous, nil
}

// reviewerState is a native reviewer key as the user settings file holds
// it, and whether sync --scope user wrote it there.
type reviewerState struct {
	reviewer             nativeReviewer
	path                 string
	values               map[string]any
	have                 any
	present, on, written bool
	// valueOn is the key set to the reviewer's value; stopped is the value
	// that keeps the reviewer from running, which on already weighs.
	valueOn, stopped bool
	// noFolder is set when the settings file and the folder that holds it
	// are both missing.
	noFolder bool
}

func readReviewerState(tool, userHome, cwd string, state userState, getenv func(string) string) (reviewerState, bool, error) {
	reviewer, ok := nativeReviewers[tool]
	if !ok {
		return reviewerState{}, false, nil
	}
	g := userTargets[tool]
	rs := reviewerState{reviewer: reviewer, path: g.pathForOS(userHome, g.settings.path, runtime.GOOS, getenv)}
	path := pathFromRunDir(cwd, rs.path)
	if path != rs.path {
		// Relative reads used the process directory after following its symlinks.
		if realDir, err := filepath.EvalSymlinks(cwd); err == nil {
			path = filepath.Join(realDir, rs.path)
		}
	}
	data, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
		rs.values = map[string]any{}
		_, statErr := os.Stat(filepath.Dir(path))
		rs.noFolder = errors.Is(statErr, fs.ErrNotExist)
	case err != nil:
		if pathErr, ok := errors.AsType[*os.PathError](err); ok {
			pathErr.Path = rs.path
		}
		return rs, true, fmt.Errorf("read %s: %w", rs.path, err)
	default:
		if rs.values, err = settingsValues(rs.path, g.settings.format, data); err != nil {
			return rs, true, err
		}
	}
	rs.have, rs.present = settingsLookup(rs.values, reviewer.key, g.settings.format)
	rs.present = rs.present && rs.have != nil
	if legacy, ok := settingsLookup(rs.values, reviewer.legacyKey, g.settings.format); reviewer.legacyMoves && !rs.present && ok && jsonvalue.SameSetting(legacy, reviewer.value) {
		rs.have, rs.present = legacy, true
	}
	rs.valueOn = jsonvalue.SameSetting(rs.have, reviewer.value)
	rs.stopped = rs.offSet(g.settings.format)
	rs.on = (rs.valueOn || !rs.present && reviewer.defaultOn != "") && !rs.stopped
	recorded, owned := state.Settings[tool][reviewer.key]
	rs.written = rs.valueOn && owned && jsonvalue.SameSetting(recorded, rs.have)
	return rs, true, nil
}

// onForReview reports that the reviewer answers in every session review
// covers.
func (rs reviewerState) onForReview() bool {
	return rs.on && (rs.present || !rs.reviewer.reviewNeedsKey)
}

// offSet reports that the file holds the value that keeps the reviewer
// from running.
func (rs reviewerState) offSet(format string) bool {
	off := rs.reviewer.off
	if off == nil {
		return false
	}
	have, ok := settingsLookup(rs.values, off.key, format)
	return ok && jsonvalue.SameSetting(have, off.value)
}

// stopReason is why review falls back to ask: the value that keeps the
// reviewer from running, which no sync changes, or the reviewer off.
func (rs reviewerState) stopReason() string {
	if off := rs.reviewer.off; rs.stopped {
		return fmt.Sprintf("%s = %s in %s keeps %s from running", off.key, settingsValueText(off.key, off.value), rs.path, rs.reviewer.name)
	}
	return "the reviewer is not on in the tool's user settings"
}

// askSettingKey is where a home settings spec sets the reviewer key to
// show prompts: permissions.default-mode where the tool maps it, else
// the key under x-<tool>.
func askSettingKey(tool, key string) string {
	if userTargets[tool].settings.permissionMode == key {
		return "permissions.default-mode"
	}
	return "x-" + tool + "." + key
}

// notes say what keeps the reviewer from matching mode: the key missing
// or changed under review, the key still on where the mode is not review,
// a value that switches the reviewer off, or a variable getenv reads that
// overrides the key.
func (rs reviewerState) notes(tool, mode, homeMode string, getenv func(string) string) []string {
	r := rs.reviewer
	want := settingsValueText(r.key, r.value)
	var notes []string
	switch {
	case mode == config.ApprovalsReview && !rs.present && r.reviewNeedsKey && !rs.stopped:
		notes = append(notes, fmt.Sprintf("%s is on only in trusted projects with Codex 0.180.0 or later while %s is unset in %s; run sync --scope user to write %s", r.name, r.key, rs.path, want))
	case mode == config.ApprovalsReview && !rs.present && (r.defaultOn == "" || r.reviewNeedsKey):
		notes = append(notes, fmt.Sprintf("%s is off: %s is not set in %s; run sync --scope user to write %s", r.name, r.key, rs.path, want))
	case mode == config.ApprovalsReview && rs.stopped:
		// The note on the value that turns the reviewer off says why.
	case mode == config.ApprovalsReview && !rs.present && r.versionedDefault:
		notes = append(notes, fmt.Sprintf("%s is on %s while %s is unset in %s; run sync --scope user to write %s for older releases", r.name, r.defaultOn, r.key, rs.path, want))
	case mode == config.ApprovalsReview && !rs.on:
		notes = append(notes, fmt.Sprintf("%s is off: %s is %s in %s, not %s", r.name, r.key, settingsValueText(r.key, rs.have), rs.path, want))
	case mode != config.ApprovalsReview && rs.written && homeMode == config.ApprovalsReview:
		notes = append(notes, fmt.Sprintf("%s stays on here: sync --scope user wrote %s = %s to %s, which every folder reads", r.name, r.key, want, rs.path))
	case mode != config.ApprovalsReview && rs.written:
		notes = append(notes, fmt.Sprintf("%s stays on from %s until sync --scope user removes %s", r.name, rs.path, r.key))
	case mode != config.ApprovalsReview && rs.on && !rs.present && rs.noFolder:
		// The tool has left no trace on this machine, so its default
		// mode is not worth a note.
	case mode != config.ApprovalsReview && rs.on && !rs.present && r.asksUser(homeMode) && r.askValue != nil:
		notes = append(notes, fmt.Sprintf("%s is on %s while %s is unset in %s; run sync --scope user to write %s",
			r.name, r.defaultOn, r.key, rs.path, settingsValueText(r.key, r.askValue)))
	case mode != config.ApprovalsReview && rs.on && !rs.present:
		notes = append(notes, fmt.Sprintf("%s is on %s while %s is unset in %s; to see prompts, set %s to %s in a home settings spec",
			r.name, r.defaultOn, r.key, rs.path, askSettingKey(tool, r.key), settingsValueText(r.key, r.askValue)))
	case mode != config.ApprovalsReview && rs.on && tool != "claude":
		// Auto mode is Claude Code's own starting mode, so a value set by
		// hand there is not worth a note.
		notes = append(notes, fmt.Sprintf("%s is on: %s = %s in %s was set outside agnostic-ai", r.name, r.key, want, rs.path))
	}
	if mode == config.ApprovalsReview && r.reviewNote != "" {
		notes = append(notes, r.reviewNote)
	}
	if mode != config.ApprovalsReview && !rs.on && (!rs.stopped || !rs.valueOn) {
		return notes
	}
	format := userTargets[tool].settings.format
	if off := r.off; off != nil {
		if have, ok := settingsLookup(rs.values, off.key, format); ok && jsonvalue.SameSetting(have, off.value) {
			notes = append(notes, fmt.Sprintf("%s = %s in %s keeps %s from running; %s", off.key, settingsValueText(off.key, off.value), rs.path, r.name, off.why))
		}
	}
	for _, env := range r.overrideEnvs {
		if strings.TrimSpace(getenv(env)) != "" {
			notes = append(notes, fmt.Sprintf("%s is set, so %s does not take %s from %s", env, tool, r.key, rs.path))
		}
	}
	return notes
}
