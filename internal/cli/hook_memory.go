package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// memoryContextLimit is one budget for every hook target, so they all load
// the same facts. Codex estimates tokens as bytes divided by 4
// (APPROX_BYTES_PER_TOKEN in codex-rs/utils/string/src/truncate.rs), so
// 6,000 bytes count as 1,500 tokens against its 2,500-token default.
// Claude Code does not run this hook.
const memoryContextLimit = 6000

func newHookMemoryCmd() *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "Print the shared memory index from inside a session-start hook.",
		Long: "Prints the project's shared memory index (.agnostic-ai/memory/MEMORY.md) in the reply " +
			"format the target adds to the model's context. Names the personal repo store even before " +
			"its first index exists. Prints nothing when checkout memory has no index. " +
			"For claude, a subagent-start hook, it prints the personal index alone, and nothing when CLAUDE.md imports it.",
		Example: `  # Hook command that does nothing when the binary is missing
  command -v agnostic-ai >/dev/null 2>&1 || exit 0; agnostic-ai hook memory`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if target == "" {
				target = os.Getenv(adapters.HookTargetEnv)
			}
			root := memoryProjectRoot(target)
			if root == "" {
				return nil
			}
			if target == "claude" && claudeImportsPersonalMemory(root) {
				return nil
			}
			indexes, scopes, configErr := memoryHookIndexesForTarget(root, target)
			if target == "claude" {
				indexes, scopes = personalIndexes(indexes), personalIndexes(scopes)
			}
			text := ""
			if len(indexes) > 0 {
				text = memoryContext(indexes, scopes)
			}
			if configErr != nil {
				text += "\nPersonal memory is not loaded: its folder is unknown. Run `agnostic-ai memory path` to see why.\n"
			}
			if text == "" {
				return nil
			}
			reply, err := memoryHookReply(target, text)
			if err != nil {
				return nil
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), reply)
			return err
		},
	}
	cmd.Flags().StringVarP(&target, "target", "t", "", "Target that runs the hook (default $"+adapters.HookTargetEnv+")")
	return cmd
}

// memoryHookIndexes returns the indexes the hook prints for the project
// at root, and every scope its cut note names. A config that does not
// load is returned as the error, with only the project scope: the
// personal folder is then unknown, and the checkout one may be wrong.
func memoryHookIndexes(root string) (indexes, scopes []memoryIndex, err error) {
	return memoryHookIndexesForTarget(root, "")
}

func memoryHookIndexesForTarget(root, target string) (indexes, scopes []memoryIndex, err error) {
	personal, err := personalMemoryIndex(root)
	if err == nil && target == "claude" {
		cfg, configErr := config.Load(root)
		if configErr == nil {
			dir, nativeErr := adapters.NativePersonalMemoryDirFor(newProjectPredictingSession(), "claude", cfg, root)
			if nativeErr != nil {
				err = nativeErr
			} else if dir != "" {
				path := filepath.Join(dir, "MEMORY.md")
				relative, relErr := filepath.Rel(root, path)
				if relErr == nil && filepath.ToSlash(relative) == adapters.PersonalMemoryIndexPath {
					personal.path = adapters.PersonalMemoryIndexPath
				} else {
					personal.path = filepath.ToSlash(path)
				}
			}
		}
	}
	scopes = []memoryIndex{
		// Personal first: it is short, and a long project index must
		// not push the user's own corrections out of the limit.
		personal,
		{name: "Project memory", path: adapters.ProjectMemoryIndexPath},
	}
	if err != nil {
		scopes = scopes[1:]
	}
	for _, scope := range scopes {
		if text, ok := readMemoryIndex(root, scope.path); ok {
			scope.text = text
		} else if filepath.IsAbs(scope.path) {
			scope.text = "Save personal facts in this folder and list them in this index."
		} else {
			continue
		}
		indexes = append(indexes, scope)
	}
	return indexes, scopes, err
}

// memoryIndex is one scope's index as the hook prints it. path is
// relative to the project root, or absolute for the repo store.
type memoryIndex struct{ name, path, text string }

// personalIndexes leaves out the project index, which Claude Code
// subagents load through CLAUDE.md. Claude Code's own memory never
// reaches them, so the personal index comes from the hook.
func personalIndexes(indexes []memoryIndex) []memoryIndex {
	return slices.DeleteFunc(slices.Clone(indexes), func(index memoryIndex) bool {
		return index.path == adapters.ProjectMemoryIndexPath
	})
}

// claudeImportsPersonalMemory reports whether the Claude Code entry point
// of the project at root imports a personal index, as sync keeps it when
// auto memory does not load that index, so every subagent reads it there.
func claudeImportsPersonalMemory(root string) bool {
	cfg, _ := config.Load(root)
	path := adapters.EntryPointPath(cfg, "claude")
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	data, err := projectfs.ReadBounded(path)
	return err == nil && adapters.MemoryBlockImportsPersonal(string(data))
}

// header introduces the index in the context the hook prints.
func (m memoryIndex) header() string {
	return "\n" + m.name + ", `" + m.path + "`:\n\n"
}

// body is the index text the hook prints: no hidden characters, so the
// size cut measures what the model gets, and no trailing newlines.
func (m memoryIndex) body() string {
	return strings.TrimRight(stripHidden(m.text), "\n")
}

// personalMemoryIndex returns the personal index of the project at root,
// in the checkout unless its config sets memory.personal: repo. A config
// that does not load is returned as the error, since it may set repo mode.
func personalMemoryIndex(root string) (memoryIndex, error) {
	index := memoryIndex{name: "Personal memory", path: adapters.PersonalMemoryIndexPath}
	stores, err := memoryStoresAt(root)
	if err != nil {
		return index, err
	}
	if dir := stores[1].dir; filepath.IsAbs(dir) {
		index.path = filepath.ToSlash(filepath.Join(dir, "MEMORY.md"))
	}
	return index, nil
}

// memoryContext frames the indexes for the model and cuts them at a
// whole line to stay under memoryContextLimit. The cut note names every
// scope's index.
func memoryContext(indexes, scopes []memoryIndex) string {
	paths := make([]string, len(scopes))
	for i, index := range scopes {
		paths[i] = index.path
	}
	cut := "\n(More facts are in " + strings.Join(paths, " and ") + ".)\n"
	text := "## Shared memory\n\nOpen a fact's file, in the folder of its index, when its line is relevant.\n"
	head := 0
	for i, index := range indexes {
		text += index.header()
		if i == 0 {
			head = len(text)
		}
		text += index.body() + "\n"
	}
	if len(text) <= memoryContextLimit {
		return text
	}
	keep := text[:memoryContextLimit-len(cut)-1]
	if i := strings.LastIndex(keep, "\n"); i >= head {
		keep = keep[:i+1]
	} else {
		for len(keep) > head && !utf8.RuneStart(text[len(keep)]) {
			keep = keep[:len(keep)-1]
		}
		keep += "\n"
	}
	return keep + cut
}

// memoryHookReply wraps text in the reply each target reads as context.
func memoryHookReply(target, text string) (string, error) {
	hookSpecific := map[string]string{"hookEventName": "SessionStart", "additionalContext": text}
	var reply any
	switch target {
	case "cline":
		reply = map[string]string{"contextModification": text}
	case "gemini", "qoder", "augment", "windsurf", "trae":
		reply = map[string]any{"hookSpecificOutput": hookSpecific}
	case "claude":
		// The built-in runs it for subagents only; the session itself loads
		// personal memory through auto memory or CLAUDE.md.
		reply = map[string]map[string]string{"hookSpecificOutput": {"hookEventName": "SubagentStart", "additionalContext": text}}
	case "cursor":
		reply = map[string]string{"additional_context": text}
	case "copilot":
		// Copilot CLI reads the top-level key and VS Code the nested one.
		reply = map[string]any{"additionalContext": text, "hookSpecificOutput": hookSpecific}
	default:
		return text, nil
	}
	data, err := json.Marshal(reply)
	if err != nil {
		return "", fmt.Errorf("encode %s reply: %w", target, err)
	}
	return string(data) + "\n", nil
}

// hookProjectDirEnv names the variable a target sets to the workspace
// when its hooks run elsewhere, such as Cursor's user hooks in ~/.cursor/.
var hookProjectDirEnv = map[string]string{
	"gemini":   "GEMINI_PROJECT_DIR",
	"cursor":   "CURSOR_PROJECT_DIR",
	"qoder":    "QODER_PROJECT_DIR",
	"factory":  "FACTORY_PROJECT_DIR",
	"windsurf": "DEVIN_PROJECT_DIR",
	"trae":     "TRAE_PROJECT_DIR",
}

// memoryProjectRoot finds the project the shared-memory skill uses: the
// nearest ancestor with a project config inside its Git checkout, never
// the user source root, or else the Git checkout, since a global install
// reaches projects with no config of their own.
func memoryProjectRoot(target string) string {
	wd := os.Getenv(hookProjectDirEnv[target])
	if wd == "" {
		var err error
		if wd, err = os.Getwd(); err != nil {
			return ""
		}
	}
	isUser := userRootMatcher()
	if root := configuredMemoryProject(canonicalDir(wd), "", isUser); root != "" {
		return root
	}
	top, err := gitOutput(wd, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	top = canonicalDir(strings.TrimSpace(top))
	if isUser(top) {
		return ""
	}
	return top
}

func configuredMemoryProject(dir, boundary string, isUser func(string) bool) string {
	project, _ := nearestProjectConfig(dir, boundary, isUser)
	return project
}

// nearestProjectConfig returns the nearest folder at or above dir with a
// project config, skipping the folders isUser matches. Without a
// boundary the search stops at the top of the Git checkout that holds
// dir, so a linked worktree, nested repository or submodule never takes
// the config of the checkout around it; that top is returned as stop.
func nearestProjectConfig(dir, boundary string, isUser func(string) bool) (project, stop string) {
	for {
		if !isUser(dir) {
			if _, _, err := config.ResolveConfigPath(dir); err == nil {
				return dir, ""
			}
		}
		parent := filepath.Dir(dir)
		if dir == boundary || parent == dir {
			return "", ""
		}
		if boundary == "" && checkoutTop(dir) {
			return "", dir
		}
		dir = parent
	}
}

// checkoutTop reports whether dir holds an entry named .git, as a file or
// a folder. An entry that cannot be checked counts, so a search never
// climbs past what may be a checkout top.
func checkoutTop(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return !os.IsNotExist(err)
}

// userRootMatcher returns a test for the user source root. It compares
// files, not path strings, so symlinks and a different path case on a
// case-insensitive filesystem still match, as refuseUserSource does.
func userRootMatcher() func(dir string) bool {
	source, err := userSourceRoot(os.Getenv)
	if err != nil {
		return func(string) bool { return false }
	}
	root, err := os.Stat(source)
	if err != nil {
		return func(string) bool { return false }
	}
	return func(dir string) bool {
		info, err := os.Stat(dir)
		return err == nil && os.SameFile(info, root)
	}
}

// canonicalDir resolves symlinks in dir, or returns it absolute when it
// cannot.
func canonicalDir(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// memoryIndexMaxBytes bounds the read; the context keeps far less.
const memoryIndexMaxBytes = 1 << 20

// readMemoryIndex reads the project's memory index when it is a regular
// file at its own path under root. A hook reads it into the model's
// context unasked, so any symlink on the way, such as one a cloned
// checkout ships to .env or a credentials file, is skipped.
func readMemoryIndex(root, indexPath string) (string, bool) {
	want := filepath.Join(canonicalDir(root), indexPath)
	if filepath.IsAbs(indexPath) {
		want = filepath.Join(canonicalDir(filepath.Dir(indexPath)), filepath.Base(indexPath))
	}
	real, err := filepath.EvalSymlinks(want)
	if err != nil {
		return "", false
	}
	if real != want {
		return "", false
	}
	f, err := os.Open(real)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(f, memoryIndexMaxBytes))
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return "", false
	}
	return string(data), true
}
