package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/x/term"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

// This file holds the canonical target list and the selection helpers
// shared by the default init flow and the first-sync target picker.
// The TTY-aware multi-mode entry point is selectTargetsForSync in
// sync_picker.go.

// targetChoice is one selectable AI CLI target shown to the user and
// written to agnostic-ai.yaml.
type targetChoice struct {
	Name string // canonical name written to the config
	Desc string // short human description shown in prompts
}

// allTargets is the canonical target list, in display + emit order.
// Single source of truth for renderConfig and the interactive prompt.
var allTargets = []targetChoice{
	{Name: "codebuddy", Desc: "CodeBuddy Code (Tencent)"},
	{Name: "claude", Desc: "Claude Code (Anthropic)"},
	{Name: "codex", Desc: "Codex CLI (OpenAI)"},
	{Name: "gemini", Desc: "Gemini CLI (Google)"},
	{Name: "qwen", Desc: "Qwen Code (Alibaba)"},
	{Name: "cursor", Desc: "Cursor (cursor.com)"},
	{Name: "copilot", Desc: "GitHub Copilot"},
	{Name: "aider", Desc: "Aider (aider.chat)"},
	{Name: "cline", Desc: "Cline (VSCode extension)"},
	{Name: "windsurf", Desc: "Windsurf / Devin Desktop"},
	{Name: "continue", Desc: "Continue (continue.dev)"},
	{Name: "amp", Desc: "Amp (Sourcegraph)"},
	{Name: "zed", Desc: "Zed editor"},
	{Name: "warp", Desc: "Warp terminal"},
	{Name: "opencode", Desc: "OpenCode"},
	{Name: "antigravity", Desc: "Google Antigravity"},
	{Name: "junie", Desc: "Junie (JetBrains)"},
	{Name: "kiro", Desc: "Kiro (AWS)"},
	{Name: "crush", Desc: "Crush (Charm)"},
	{Name: "trae", Desc: "Trae (ByteDance)"},
	{Name: "vibe", Desc: "Mistral Vibe"},
	{Name: "kimi", Desc: "Kimi Code CLI"},
	{Name: "qoder", Desc: "Qoder (Alibaba)"},
	{Name: "pi", Desc: "Pi coding agent"},
	{Name: "openhands", Desc: "OpenHands (All Hands)"},
	{Name: "factory", Desc: "Factory Droid"},
	{Name: "kilo", Desc: "Kilo Code"},
	{Name: "jules", Desc: "Jules (Google, cloud)"},
	{Name: "goose", Desc: "Goose (Block)"},
	{Name: "grok", Desc: "Grok Build (explicit instructions policy)"},
	{Name: "augment", Desc: "Augment Code"},
	{Name: "ellipsis", Desc: "Ellipsis (code review, environment)"},
}

// allTargetNames returns just the canonical names of allTargets.
func allTargetNames() []string {
	out := make([]string, len(allTargets))
	for i, t := range allTargets {
		out[i] = t.Name
	}
	return out
}

// errNoTargets is returned when a selection (interactive or piped)
// resolves to zero targets. Surfaced to the user with a clear message.
var errNoTargets = errors.New("no targets selected; rerun and pick at least one")

// parsePipedSelection takes a single line of comma-separated target
// names, trims whitespace around each entry, lowercases it, deduplicates
// while preserving canonical (allTargets) order, and validates every
// name against allTargets. An empty or whitespace-only line returns
// errNoTargets. An unknown name returns an error that suggests the
// closest name, or lists the valid names sorted when none is close.
func parsePipedSelection(line string) ([]string, error) {
	raw := strings.Split(strings.TrimSpace(line), ",")
	picked := make(map[string]bool, len(raw))
	for _, r := range raw {
		typed := strings.TrimSpace(r)
		if typed == "" {
			continue
		}
		name := strings.ToLower(typed)
		if !isKnownTarget(name) {
			names := allTargetNames()
			if s := suggest.Name(name, names); s != "" {
				return nil, fmt.Errorf("unknown target %q (did you mean %s?)", typed, s)
			}
			slices.Sort(names)
			return nil, fmt.Errorf("unknown target %q (valid: %s)",
				typed, strings.Join(names, ", "))
		}
		picked[name] = true
	}
	if len(picked) == 0 {
		return nil, errNoTargets
	}
	return filterToCanonicalOrder(picked), nil
}

// isKnownTarget reports whether name matches any entry in allTargets.
func isKnownTarget(name string) bool {
	for _, t := range allTargets {
		if t.Name == name {
			return true
		}
	}
	return false
}

// filterToCanonicalOrder returns the subset of allTargets whose names
// appear in picked, preserving allTargets order.
func filterToCanonicalOrder(picked map[string]bool) []string {
	out := make([]string, 0, len(picked))
	for _, t := range allTargets {
		if picked[t.Name] {
			out = append(out, t.Name)
		}
	}
	return out
}

// pickerKeyHint names the keys the target picker reads, so Enter on a
// fresh picker is not a guess.
const pickerKeyHint = "space to toggle, enter to confirm"

// newTargetPicker builds the target multi-select with the known names in
// picked pre-ticked. Options must be set before Value: huh ticks the
// options that match the bound value only when Value runs.
func newTargetPicker(picked *[]string) *huh.MultiSelect[string] {
	opts := make([]huh.Option[string], len(allTargets))
	for i, t := range allTargets {
		label := fmt.Sprintf("%-9s %s", t.Name, t.Desc)
		opts[i] = huh.NewOption(label, t.Name)
	}
	return huh.NewMultiSelect[string]().
		Title("Select targets to enable").
		Description(pickerKeyHint).
		Options(opts...).
		Value(picked)
}

// runInteractivePrompt drives the huh multi-select. It is glue around
// the third-party widget; behavior is verified manually rather than
// in unit tests. preselected names are pre-ticked on entry.
func runInteractivePrompt(preselected []string) ([]string, error) {
	picked := make([]string, 0, len(preselected))
	known := map[string]bool{}
	for _, n := range preselected {
		if !known[n] && isKnownTarget(n) {
			known[n] = true
			picked = append(picked, n)
		}
	}
	if err := newTargetPicker(&picked).Run(); err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return nil, errNoTargets
	}
	pickedSet := make(map[string]bool, len(picked))
	for _, n := range picked {
		pickedSet[n] = true
	}
	return filterToCanonicalOrder(pickedSet), nil
}

// promptGitignoreEnable asks whether sync should git-ignore the files it
// generates, naming what each answer costs a teammate who clones the
// repository. Without a terminal it returns the default, true.
func promptGitignoreEnable(in io.Reader) (bool, error) {
	if !stdinIsTerminal(in) {
		return true, nil
	}
	picked := true
	form := huh.NewConfirm().
		Title("Ignore generated files (CLAUDE.md, AGENTS.md, ...) in .gitignore?").
		Description("Ignore: Git holds only the specs (.agnostic-ai/, agnostic-ai.yaml), and every teammate runs agnostic-ai sync after cloning.\n" +
			"Commit: a clone works without the tool; add agnostic-ai sync --check to CI to keep them current.").
		Affirmative("Ignore them").
		Negative("Commit them").
		Value(&picked)
	if err := form.Run(); err != nil {
		return false, err
	}
	return picked, nil
}

// stdinIsTerminal reports whether in is a terminal a prompt can read.
func stdinIsTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

// targetMarkers maps each canonical target to filesystem paths that
// indicate the project already uses that CLI. A target is "detected"
// when at least one of its markers exists. Markers are chosen to be
// exclusive (no shared root files like AGENTS.md) so detection does not
// over-tick. A root CLAUDE.md or GEMINI.md qualifies: each is written by
// one target only, and it is the most common trace of an existing setup.
//
// Goose shares `.agents/plugins/` with Antigravity; only its nested hook file counts.
// OpenCode leaves out `opencode.jsonc`: neither import nor sync reads it.
var targetMarkers = map[string][]string{
	"codebuddy":   {".codebuddy", "CODEBUDDY.md"},
	"claude":      {".claude", "CLAUDE.md"},
	"codex":       {".codex", ".agents/agents"},
	"gemini":      {".gemini", "GEMINI.md"},
	"qwen":        {".qwen", "QWEN.md"},
	"cursor":      {".cursor"},
	"copilot":     {".github/copilot-instructions.md", ".github/instructions", ".github/copilot/settings.json", copilotCLIMCPFile},
	"aider":       {".aider.conf.yml", ".aider.conf.yaml"},
	"cline":       {".cline", ".clinerules"},
	"windsurf":    {".devin", ".windsurf"},
	"continue":    {".continue"},
	"amp":         {".amp"},
	"zed":         {".zed"},
	"warp":        {".warp"},
	"opencode":    {".opencode", "opencode.json"},
	"antigravity": {".agent", ".agents/rules"},
	"junie":       {".junie"},
	"kiro":        {".kiro"},
	"crush":       {"crush.json", ".crush"},
	"trae":        {".trae"},
	"qoder":       {".qoder"},
	"vibe":        {".vibe"},
	"kimi":        {".kimi-code"},
	"pi":          {".pi"},
	"openhands":   {".openhands"},
	"factory":     {".factory"},
	"grok":        {".grok"},
	"kilo":        {".kilo", "kilo.jsonc", ".kilocode", ".kilocodeignore"},
	"goose":       {".goosehints", ".agents/REVIEW.md"},
	"augment":     {".augment", ".augment-guidelines", ".augmentignore"},
	"ellipsis":    {".ellipsis"},
}

func goosePluginPresent(root string, files projectfs.Access) bool {
	dir := filepath.Join(root, goosePluginsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if regularFileInsideWithAccess(root, filepath.Join(dir, entry.Name(), "hooks", "hooks.json"), files) {
			return true
		}
	}
	return false
}

// detectExistingTargets returns the canonical-ordered subset of
// allTargets whose marker paths exist under root. Used by `init` to
// pre-tick CLIs the user already has configured. Not every detected
// target has an importer, so import paths read detectImportSources.
func detectExistingTargets(root string) []string {
	return detectExistingTargetsWithAccess(root, projectfs.Access{})
}

func detectExistingTargetsWithAccess(root string, files projectfs.Access) []string {
	picked := map[string]bool{}
	for _, t := range allTargets {
		if t.Name == "goose" && goosePluginPresent(root, files) {
			picked[t.Name] = true
			continue
		}
		for _, marker := range targetMarkers[t.Name] {
			if markerPresent(root, marker, files) {
				picked[t.Name] = true
				break
			}
		}
	}
	return filterToCanonicalOrder(picked)
}

// rootFileMarkers are config files that count as markers. Unlike the
// tool directories, they are ordinary names a project may symlink, so a
// link that leaves the project does not count: detection alone never
// widens what `import all` reads. Importers apply the same rule to their
// entry-file reads under `import all` (readEntryFile).
var rootFileMarkers = map[string]bool{"CLAUDE.md": true, "GEMINI.md": true, copilotCLIMCPFile: true}

// markerPresent reports whether marker exists under root. A root entry
// file must be a regular file, or a symlink that resolves to one inside
// root.
func markerPresent(root, marker string, files projectfs.Access) bool {
	path := filepath.Join(root, marker)
	if !rootFileMarkers[marker] {
		_, err := os.Stat(path)
		return err == nil
	}
	return regularFileInsideWithAccess(root, path, files)
}

// regularFileInside reports whether path resolves, through any symlinks,
// to a regular file inside root. Both sides are made absolute first:
// callers pass root ".", and a link may be absolute.
func regularFileInside(root, path string) bool {
	return regularFileInsideWithAccess(root, path, projectfs.Access{})
}

func regularFileInsideWithAccess(root, path string, files projectfs.Access) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	// A preview copy holds a link into .git as a link to nothing, so the
	// project's file answers.
	root, abs = asInProject(root, abs, files)
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	rel, inside := resolvedInside(root, resolved)
	return inside && !importSandboxOutsideFiles[rel]
}

// asInProject returns root and abs, an absolute path below it, as the
// project names them when abs lies in a preview copy and the file it
// stands for exists: the copy holds some links as links to nothing, or
// to the folder the project's link leads to, so only the project's file
// says where a path lands. Outside a preview it returns them as given.
func asInProject(root, abs string, files projectfs.Access) (string, string) {
	original, ok := files.PreviewOriginal(abs)
	if !ok {
		return root, abs
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return root, abs
	}
	originalRoot, ok := files.PreviewPath(base)
	if !ok {
		return root, abs
	}
	return originalRoot, original
}

// resolvedInside reports whether resolved, a path with its symlinks
// already resolved, sits inside root, and returns it relative to root.
func resolvedInside(root, resolved string) (string, bool) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	base, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", false
	}
	rel, inside := filealias.PathBelow(base, resolved)
	if !inside {
		return "", false
	}
	return rel, true
}
