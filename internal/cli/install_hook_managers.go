package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// hookManager is a tool that owns a repository's git hooks: it writes
// them on its own install, replacing a hook install-hook wrote, or runs
// only the hooks its config lists.
type hookManager struct {
	name string
	// files are the paths, relative to the worktree root, that mark the
	// manager in use. The first that exists names it.
	files []string
	// preCommit and sync are the config lines that run the same command
	// as the pre-commit and the --post-checkout hooks.
	preCommit, sync string
	// preCommitIn and syncIn are the same lines for a project kept in a
	// folder below the worktree root, where the manager starts. Each
	// hookFolderMark stands for that folder. The check uses the manager's
	// working-directory setting where it has one. The sync lines test for
	// a config in the folder first and end quietly without one, as the
	// git hooks do: with the folder kept and its config gone, project
	// would sync a project above it, or fail after git has switched.
	// After the cd they compare physical paths, as the git hooks do, so a
	// folder that a branch replaced with a link out of the worktree is
	// not synced or checked. lefthook's check has no such test: its root
	// setting changes folder before the command starts.
	preCommitIn, syncIn string
	// install applies the config.
	install string
}

var hookManagers = []hookManager{
	{
		name:  "lefthook",
		files: []string{"lefthook.yml", "lefthook.yaml", ".lefthook.yml", ".lefthook.yaml"},
		preCommit: `pre-commit:
  commands:
    agnostic-ai-check:
      run: agnostic-ai project --check --against index`,
		sync: `post-checkout:
  commands:
    agnostic-ai-sync:
      run: '[ "{3}" = 1 ] || exit 0; agnostic-ai project'
post-merge:
  commands:
    agnostic-ai-sync:
      run: agnostic-ai project
post-rewrite:
  commands:
    agnostic-ai-sync:
      run: '[ "{1}" = rebase ] || exit 0; agnostic-ai project'`,
		preCommitIn: `pre-commit:
  commands:
    agnostic-ai-check:
      root: <root>
      run: agnostic-ai project --check --against index`,
		syncIn: `post-checkout:
  commands:
    agnostic-ai-sync:
      run: '[ "{3}" = 1 ] || exit 0; [ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0; agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac'
post-merge:
  commands:
    agnostic-ai-sync:
      run: '[ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0; agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac'
post-rewrite:
  commands:
    agnostic-ai-sync:
      run: '[ "{1}" = rebase ] || exit 0; [ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0; agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac'`,
		install: "lefthook install",
	},
	{
		name:  "husky",
		files: []string{".husky"},
		preCommit: `# .husky/pre-commit
agnostic-ai project --check --against index`,
		sync: `# .husky/post-checkout
[ "$3" = 1 ] || exit 0
agnostic-ai project

# .husky/post-merge
agnostic-ai project

# .husky/post-rewrite
[ "$1" = rebase ] || exit 0
agnostic-ai project`,
		preCommitIn: `# .husky/pre-commit
agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 1; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project --check --against index ;; *) echo "agnostic-ai check skipped, <dir> leads outside this worktree" >&2; exit 1 ;; esac`,
		syncIn: `# .husky/post-checkout
[ "$3" = 1 ] || exit 0
[ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0
agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac

# .husky/post-merge
[ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0
agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac

# .husky/post-rewrite
[ "$1" = rebase ] || exit 0
[ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0
agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac`,
		install: "npm install (husky's prepare script)",
	},
	{
		name:  "pre-commit",
		files: []string{".pre-commit-config.yaml"},
		preCommit: `repos:
  - repo: local
    hooks:
      - id: agnostic-ai-check
        name: agnostic-ai project --check
        entry: agnostic-ai project --check --against index
        language: system
        pass_filenames: false`,
		sync: `default_install_hook_types: [pre-commit, post-checkout, post-merge, post-rewrite]
repos:
  - repo: local
    hooks:
      - id: agnostic-ai-sync
        name: agnostic-ai project
        entry: sh -c '[ "${PRE_COMMIT_CHECKOUT_TYPE:-1}" = 1 ] && [ "${PRE_COMMIT_REWRITE_COMMAND:-rebase}" = rebase ] || exit 0; agnostic-ai project'
        language: system
        pass_filenames: false
        always_run: true
        stages: [post-checkout, post-merge, post-rewrite]`,
		preCommitIn: `repos:
  - repo: local
    hooks:
      - id: agnostic-ai-check
        name: agnostic-ai project --check
        entry: sh -c 'agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 1; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project --check --against index ;; *) echo "agnostic-ai check skipped, <dir> leads outside this worktree" >&2; exit 1 ;; esac'
        language: system
        pass_filenames: false`,
		syncIn: `default_install_hook_types: [pre-commit, post-checkout, post-merge, post-rewrite]
repos:
  - repo: local
    hooks:
      - id: agnostic-ai-sync
        name: agnostic-ai project
        entry: sh -c '[ "${PRE_COMMIT_CHECKOUT_TYPE:-1}" = 1 ] && [ "${PRE_COMMIT_REWRITE_COMMAND:-rebase}" = rebase ] || exit 0; [ -f <dir>/agnostic-ai.yaml ] || [ -f <dir>/agnostic.config.yaml ] || exit 0; agnostic_ai_top="$(pwd -P)"; cd <dir> || exit 0; case "$(pwd -P)/" in "$agnostic_ai_top"/*) agnostic-ai project ;; esac'
        language: system
        pass_filenames: false
        always_run: true
        stages: [post-checkout, post-merge, post-rewrite]`,
		install: "pre-commit install --hook-type post-checkout --hook-type post-merge --hook-type post-rewrite",
	},
}

// hookFolderMark stands for the project folder in a manager's lines.
const hookFolderMark = "<dir>"

// hookRootMark stands for the folder as the value of a YAML key.
const hookRootMark = "<root>"

// plainHookFolder reports a folder name that reads the same in sh, in
// YAML and in a manager's own templates without any quoting.
func plainHookFolder(folder string) bool {
	if folder == "" || strings.HasPrefix(folder, "-") {
		return false
	}
	for _, r := range folder {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("._/@+-", r):
		default:
			return false
		}
	}
	return true
}

// snippet returns the lines to add to the manager's config for the
// project in folder, a path below the worktree root, or at the root
// when folder is empty. note is a sentence for a folder whose name the
// lines cannot hold as it is: they then run at the root, and the user
// has to change them.
func (m hookManager) snippet(sync bool, folder string) (lines, note string) {
	root, in := m.preCommit, m.preCommitIn
	if sync {
		root, in = m.sync, m.syncIn
	}
	if folder == "" {
		return root, ""
	}
	if !plainHookFolder(folder) {
		return root, fmt.Sprintf("This project is in the folder %q, below the worktree root where these commands start: change each one to run in that folder.\n", folder)
	}
	in = strings.ReplaceAll(in, hookRootMark, yamlFolderValue(folder+"/"))
	return strings.ReplaceAll(in, hookFolderMark, folder), ""
}

// yamlFolderValue writes a folder a plainHookFolder accepted as a YAML
// value. Letters, digits and "._/-" read as a string as they are. A
// name with "@" or "+" may not start a plain YAML value, so it is
// quoted; none of the accepted characters needs an escape.
func yamlFolderValue(folder string) string {
	for _, r := range folder {
		if strings.ContainsRune("@+", r) {
			return `"` + folder + `"`
		}
	}
	return folder
}

// detectHookManager returns the hook manager the worktree at root uses
// and the file that shows it, or false when it uses none.
func detectHookManager(root string) (hookManager, string, bool) {
	for _, manager := range hookManagers {
		for _, file := range manager.files {
			if _, err := os.Stat(filepath.Join(root, file)); err == nil {
				return manager, file, true
			}
		}
	}
	return hookManager{}, "", false
}

// printHookManagerSnippet prints the lines to add to the hook manager the
// repository at dir uses, and reports whether it found one. A manager
// replaces the hooks in .git/hooks on its next install, or runs only its
// own, so install-hook leaves the hooks to it. folder is the project's
// folder below the worktree root, empty for a project at the root.
func printHookManagerSnippet(dir string, postCheckout bool, folder string, out io.Writer) (bool, error) {
	top, err := gitRevParse(dir, "--show-toplevel")
	if err != nil {
		return false, nil
	}
	manager, file, ok := detectHookManager(top)
	if !ok {
		return false, nil
	}
	use := "check staged outputs before each commit"
	if postCheckout {
		use = "sync after each branch checkout, merge and rebase"
	}
	snippet, note := manager.snippet(postCheckout, folder)
	_, err = fmt.Fprintf(out, "%s manages this repository's git hooks (%s), so install-hook wrote nothing: %s would replace or skip a hook in .git/hooks.\nTo %s, add this to its config, then run %s:\n\n%s\n\n%sRun install-hook --force to write the plain git hooks anyway.\n",
		manager.name, file, manager.name, use, manager.install, snippet, note)
	return true, err
}
