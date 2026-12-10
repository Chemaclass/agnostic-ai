package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// hookBlock is the part of a git hook install-hook owns. Its sentinel
// comment line marks a hook as installed.
type hookBlock struct {
	// file is the hook's filename under a hooks directory, e.g.
	// "pre-commit" or "post-checkout".
	file     string
	sentinel string
	// legacy is the line older versions wrote without a sentinel.
	legacy       string
	checks       string
	legacyChecks string
	// upgrades maps a check line an older version wrote to the line that
	// replaces it, so installing again updates an existing hook.
	upgrades map[string]string
	// blockUpgrades is upgrades for the lines of the block only, from
	// the sentinel to the block's last line. The whole-file upgrades are
	// the ones released before: a hook older than the sentinel needs
	// them. A line upgrade added since must not reach the user's lines.
	blockUpgrades map[string]string
	// reorders maps several lines an older version wrote, in order, to
	// the lines that replace them. Only the lines from the sentinel on
	// are searched.
	reorders map[string]string
	// rootLine is the line that names the project folder the hook runs
	// in, set by forProject. Empty leaves an installed hook's own line.
	rootLine string
	// prefix is the folder forProject was given.
	prefix string
	// retarget lets an install point a hook installed for another folder
	// at rootLine. Only --force sets it.
	retarget bool
}

func (b hookBlock) text() string {
	return b.sentinel + "\n" + b.checks + "\n"
}

// syncs reports a hook --post-checkout writes, which runs a sync where
// the pre-commit hooks run checks.
func (b hookBlock) syncs() bool {
	return b.file != "pre-commit"
}

func (b hookBlock) installedIn(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == b.sentinel || (b.legacy != "" && line == b.legacy) {
			return true
		}
	}
	return false
}

var projectHook = hookBlock{
	file:     "pre-commit",
	sentinel: "# agnostic-ai install-hook",
	legacy:   "agnostic-ai sync --check",
	// The staged state is what the commit holds: checking the working
	// tree passed a commit that left regenerated outputs unstaged.
	checks: projectPreCommitHookChecks,
	upgrades: map[string]string{
		"agnostic-ai sync --check || exit 1":                 projectPreCommitHookChecks,
		"agnostic-ai sync --check":                           projectPreCommitHookChecks,
		"agnostic-ai sync --check --against index || exit 1": projectPreCommitHookChecks,
		projectHookMissingV1:                                 projectHookMissing,
	},
}

// userLevelHook runs from the home's repository root, so the checks read
// the home being committed even when AGNOSTIC_AI_HOME names another.
var userLevelHook = hookBlock{
	file:     "pre-commit",
	sentinel: "# agnostic-ai install-hook --global",
	checks: `AGNOSTIC_AI_HOME="$(git rev-parse --show-toplevel)" || exit 1
export AGNOSTIC_AI_HOME
` + userHookScopeProbe + `
agnostic-ai lint "${agnostic_ai_scope:---global}" --strict || exit 1
agnostic-ai validate "${agnostic_ai_scope:---global}" || exit 1
# A linked worktree holds a branch, not the specs sync --scope user deployed,
# so only the main checkout compares them with the live files.
git_dir="$(cd "$(git rev-parse --git-dir)" && pwd -P)" || exit 1
common_dir="$(cd "$(git rev-parse --git-common-dir)" && pwd -P)" || exit 1
if [ "$git_dir" = "$common_dir" ]; then
	agnostic-ai sync "${agnostic_ai_scope:---global}" --check || exit 1
fi`,
	// Releases before --scope wrote these lines with --global, which
	// still works and warns on every commit.
	upgrades: map[string]string{
		"agnostic-ai lint --global --strict || exit 1":                              userHookScopeProbe + "\n" + `agnostic-ai lint "${agnostic_ai_scope:---global}" --strict || exit 1`,
		"agnostic-ai validate --global || exit 1":                                   `agnostic-ai validate "${agnostic_ai_scope:---global}" || exit 1`,
		"# A linked worktree holds a branch, not the specs sync --global deployed,": "# A linked worktree holds a branch, not the specs sync --scope user deployed,",
		"agnostic-ai sync --global --check || exit 1":                               `agnostic-ai sync "${agnostic_ai_scope:---global}" --check || exit 1`,
	},
}

// userHookScopeProbe picks the flag the agnostic-ai on PATH takes. A
// hook outlives the release that wrote it, and a commit must not stop
// on "unknown flag" because an older agnostic-ai comes first on PATH.
// The flag is one word, so it survives zsh and a changed IFS, and each
// check falls back to --global, which every release takes, when a hook
// edited by hand lost these lines.
const userHookScopeProbe = `# An agnostic-ai older than --scope takes --global instead.
agnostic_ai_scope="--scope=user"
agnostic-ai validate --scope=user --help >/dev/null 2>&1 || agnostic_ai_scope="--global"`

const legacyProjectSyncHookChecks = `root="$(git rev-parse --show-toplevel)" || exit 0
command -v agnostic-ai >/dev/null 2>&1 || exit 0
[ -f "$root/agnostic-ai.yaml" ] || exit 0
cd "$root" && agnostic-ai sync -q`

// projectHookRootLine names the worktree root as the project folder.
// forProject swaps it for a project kept in a folder below the root.
const projectHookRootLine = `root="$(git rev-parse --show-toplevel)" || exit 1`

const projectHookResolver = projectHookRootLine + "\n" + projectHookEnter

const projectHookCd = `cd "$root" || exit 1`

// A project below the worktree root is entered by name, and a later
// branch may replace that folder with a link to another checkout. The
// hook would then check, or sync, a project outside this worktree. So
// the hook of such a project compares physical paths after the cd: the
// sync hooks end quietly, and the pre-commit check fails. A project at
// the root needs none of this, and its hook keeps the plain cd.
const (
	projectHookGuardedCd  = `agnostic_ai_top="$(cd "$(git rev-parse --show-toplevel)" && pwd -P)" && cd "$root" || exit 1`
	projectHookCheckGuard = `case "$(pwd -P)/" in "$agnostic_ai_top"/*) ;; *) echo "agnostic-ai: $root leads outside this worktree, so nothing was checked" >&2; exit 1 ;; esac`
	projectHookSyncGuard  = `case "$(pwd -P)/" in "$agnostic_ai_top"/*) ;; *) exit 0 ;; esac`
)

// projectHookEnter changes into the project folder and picks the binary.
const projectHookEnter = projectHookCd + `
agnostic_ai_bin=agnostic-ai
if [ -x "$root/node_modules/.bin/agnostic-ai" ]; then
	agnostic_ai_bin="$root/node_modules/.bin/agnostic-ai"
fi`

const projectHookMissingV1 = `command -v "$agnostic_ai_bin" >/dev/null 2>&1 || { echo 'agnostic-ai is missing; install it, then run agnostic-ai project --bootstrap' >&2; exit 1; }`

// Without any agnostic-ai on PATH, project --bootstrap cannot run, so a
// project that declares the package names its package manager's install.
// Like bootstrap, a declared manager wins over the lockfiles present.
const projectHookMissing = `if ! command -v "$agnostic_ai_bin" >/dev/null 2>&1; then
	agnostic_ai_next='install it, then run agnostic-ai project --bootstrap'
	if grep -q '"agnostic-ai"' package.json 2>/dev/null; then
		agnostic_ai_json="$(tr -d ' \t\r\n' < package.json)"
		agnostic_ai_pm="$(printf '%s' "$agnostic_ai_json" | sed -n 's/.*"packageManager":"\([a-z]*\).*/\1/p')"
		[ -n "$agnostic_ai_pm" ] || agnostic_ai_pm="$(printf '%s' "$agnostic_ai_json" | sed -n 's/.*"devEngines":.*"packageManager":\[\{0,1\}{[^}]*"name":"\([a-z]*\)".*/\1/p')"
		if [ -n "$agnostic_ai_pm" ]; then :
		elif [ -f bun.lock ] || [ -f bun.lockb ]; then agnostic_ai_pm=bun
		elif [ -f pnpm-lock.yaml ]; then agnostic_ai_pm=pnpm
		elif [ -f package-lock.json ]; then agnostic_ai_pm=npm
		elif [ -f yarn.lock ]; then agnostic_ai_pm=yarn
		fi
		case "$agnostic_ai_pm" in
		bun | pnpm) agnostic_ai_next="run $agnostic_ai_pm install --frozen-lockfile" ;;
		npm) agnostic_ai_next='run npm ci' ;;
		?*) agnostic_ai_next="run $agnostic_ai_pm install" ;;
		esac
	fi
	echo "agnostic-ai is missing; $agnostic_ai_next" >&2
	exit 1
fi`

const projectHookProbe = `AGNOSTIC_AI_NO_UPDATE_CHECK=1 "$agnostic_ai_bin" project --help >/dev/null 2>&1 || { echo 'agnostic-ai: upgrade the selected package to a release supporting project; update its declared version and requires explicitly' >&2; exit 1; }`

const projectHookCapabilityV1 = projectHookMissingV1 + "\n" + projectHookProbe

const projectHookCapability = projectHookMissing + "\n" + projectHookProbe

const projectPreCommitHookChecks = projectHookResolver + "\n" + projectHookCapability + "\n\"$agnostic_ai_bin\" project --check --against index || exit 1"

// projectSyncHookConfigV1 skipped a project whose config has the legacy
// name, which the CLI still loads.
const projectSyncHookConfigV1 = `[ -f "$root/agnostic-ai.yaml" ] || exit 0`

const projectSyncHookConfig = `[ -f "$root/agnostic-ai.yaml" ] || [ -f "$root/agnostic.config.yaml" ] || exit 0`

// The config test comes before the cd: a checkout of a branch without
// the project folder must end quietly. Git has already switched by the
// time a sync hook runs, so a failed cd would only report a checkout
// that worked as failed. Only the pre-commit hook may stop on it.
const projectSyncHookChecks = projectHookRootLine + "\n" + projectSyncHookConfig + "\n" + projectHookEnter + "\n" + projectHookCapability + "\n\"$agnostic_ai_bin\" project"

// syncHookReorders moves the config test of an installed sync hook
// before its cd. It runs after the line upgrades, on the block only.
var syncHookReorders = map[string]string{
	projectHookEnter + "\n" + projectSyncHookConfig: projectSyncHookConfig + "\n" + projectHookEnter,
}

// syncHookUpgrades are the lines an installed sync hook replaces on the
// next install, wherever they are in the file.
var syncHookUpgrades = map[string]string{
	projectHookMissingV1: projectHookMissing,
}

// syncHookBlockUpgrades are the lines replaced inside the block only. A
// user may keep the same guard in their own part of the hook.
var syncHookBlockUpgrades = map[string]string{
	projectSyncHookConfigV1: projectSyncHookConfig,
}

var postCheckoutHook = hookBlock{
	file:          "post-checkout",
	sentinel:      "# agnostic-ai install-hook --post-checkout",
	checks:        `[ "$3" = "1" ] || exit 0` + "\n" + projectSyncHookChecks,
	legacyChecks:  `[ "$3" = "1" ] || exit 0` + "\n" + legacyProjectSyncHookChecks,
	upgrades:      syncHookUpgrades,
	blockUpgrades: syncHookBlockUpgrades,
	reorders:      syncHookReorders,
}

var postMergeHook = hookBlock{
	file:          "post-merge",
	sentinel:      "# agnostic-ai install-hook --post-checkout (post-merge)",
	checks:        projectSyncHookChecks,
	legacyChecks:  legacyProjectSyncHookChecks,
	upgrades:      syncHookUpgrades,
	blockUpgrades: syncHookBlockUpgrades,
	reorders:      syncHookReorders,
}

// postRewriteHook syncs after a rebase, pull --rebase included, which
// runs neither post-checkout on its final tree nor post-merge. An amend
// changes no branch, so it skips.
var postRewriteHook = hookBlock{
	file:     "post-rewrite",
	sentinel: "# agnostic-ai install-hook --post-checkout (post-rewrite)",
	checks:   `[ "$1" = "rebase" ] || exit 0` + "\n" + projectSyncHookChecks,
	// This hook never had whole-file upgrades, so both stay in the block.
	blockUpgrades: map[string]string{
		projectHookMissingV1:    projectHookMissing,
		projectSyncHookConfigV1: projectSyncHookConfig,
	},
	reorders: syncHookReorders,
}

// syncHookBlocks are the hooks --post-checkout writes.
var syncHookBlocks = []hookBlock{postCheckoutHook, postMergeHook, postRewriteHook}

// hookRootLine is the line that sets the project folder to prefix, a
// folder below the worktree root as `git rev-parse --show-prefix`
// prints it, or to the root itself when prefix is empty.
func hookRootLine(prefix string) string {
	prefix = strings.TrimSuffix(prefix, "/")
	if prefix == "" {
		return projectHookRootLine
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(prefix)
	return `root="$(git rev-parse --show-toplevel)/` + quoted + `" || exit 1`
}

// isHookRootLine reports a line hookRootLine wrote, for any folder.
func isHookRootLine(line string) bool {
	return strings.HasPrefix(line, `root="$(git rev-parse --show-toplevel)`) && strings.HasSuffix(line, `" || exit 1`)
}

// forProject returns b for the project in prefix. A git hook starts at
// the worktree root, so a project kept below it needs its folder named.
func (b hookBlock) forProject(prefix string, retarget bool) hookBlock {
	b.rootLine = hookRootLine(prefix)
	b.prefix = prefix
	b.retarget = retarget
	enter := func(text string) string { return text }
	if b.rootLine != projectHookRootLine {
		guard := projectHookGuardedCd + "\n" + projectHookCheckGuard
		if b.syncs() {
			guard = projectHookGuardedCd + "\n" + projectHookSyncGuard
		}
		enter = func(text string) string { return strings.Replace(text, projectHookCd, guard, 1) }
		// A block that still has the plain cd gets the guard: one
		// --force moved here from the root, or one from before the guard.
		blockUpgrades := map[string]string{projectHookCd: guard}
		maps.Copy(blockUpgrades, b.blockUpgrades)
		b.blockUpgrades = blockUpgrades
		// The reorders run after the line upgrades, so they see the guard.
		reorders := make(map[string]string, len(b.reorders))
		for old, next := range b.reorders {
			reorders[enter(old)] = enter(next)
		}
		b.reorders = reorders
	}
	b.checks = enter(strings.Replace(b.checks, projectHookRootLine, b.rootLine, 1))
	upgrades := make(map[string]string, len(b.upgrades))
	for old, next := range b.upgrades {
		upgrades[old] = enter(strings.Replace(next, projectHookRootLine, b.rootLine, 1))
	}
	b.upgrades = upgrades
	return b
}

// otherProjectRefusal refuses to point an installed hook at another
// folder: it would silently stop checking the project it was installed
// for. The hooks folder is shared by every worktree of the repository,
// so a root with no config in this worktree does not make the hook
// stale: another worktree may hold its project there. Only --force
// moves it.
func (b hookBlock) otherProjectRefusal(path, existing string) error {
	if b.rootLine == "" || b.retarget {
		return nil
	}
	lines := strings.Split(existing, "\n")
	at := b.managedRootLine(lines)
	if at < 0 {
		if stray := b.strayRootLine(lines); stray != "" {
			// The line is not where it is written, so the block was
			// edited. It is fine only when it already names this folder.
			if stray == b.rootLine {
				return nil
			}
			return b.unlocatedRefusal(path)
		}
		// A block with no such line at all is from before the line
		// existed, and runs at the worktree root.
		if b.rootLine == projectHookRootLine {
			return nil
		}
		return fmt.Errorf("%s is installed for the root of this repository, and one hook runs in one folder. Every worktree of the repository shares it, so check that none still needs it there. Then run the same command with --force to point it at this project, or replace its lines by hand with:\n\n%s", path, b.text())
	}
	current := strings.TrimSpace(lines[at])
	if current == b.rootLine {
		return nil
	}
	return fmt.Errorf("%s is installed for another project folder of this repository, and one hook runs in one folder. Every worktree of the repository shares it, so check that none still needs it there. Then run the same command with --force to point it at this project, or change its line\n\n%s\n\nto\n\n%s", path, current, b.rootLine)
}

// blockSpan returns the first and last index in lines of the block b
// owns: from its sentinel to the first later line that is the block's
// own last line, or to the end of the file when that line is missing.
// ok is false for a hook with no sentinel.
func (b hookBlock) blockSpan(lines []string) (first, last int, ok bool) {
	final := b.checks[strings.LastIndex(b.checks, "\n")+1:]
	for i, line := range lines {
		if strings.TrimSpace(line) != b.sentinel {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == final {
				return i, j, true
			}
		}
		return i, len(lines) - 1, true
	}
	return 0, 0, false
}

// reorder applies b.reorders to the part of content from b's sentinel
// on, and leaves the lines before it alone.
func (b hookBlock) reorder(content string) string {
	at := strings.Index(content, b.sentinel+"\n")
	if at < 0 {
		return content
	}
	own := content[at:]
	for old, next := range b.reorders {
		own = strings.Replace(own, old, next, 1)
	}
	return content[:at] + own
}

// managedRootLine returns the index in lines of the line that names the
// project folder inside the block b owns, or -1 when the block has
// none. It is the line that sits where b's own text has it, counted
// from the sentinel. A line with the same text anywhere else in the
// hook is the user's own and is never read or changed.
func (b hookBlock) managedRootLine(lines []string) int {
	offset := -1
	for i, line := range strings.Split(b.checks, "\n") {
		if isHookRootLine(line) {
			offset = i
			break
		}
	}
	if offset < 0 {
		return -1
	}
	for i, line := range lines {
		if strings.TrimSpace(line) != b.sentinel {
			continue
		}
		if at := i + 1 + offset; at < len(lines) && isHookRootLine(strings.TrimSpace(lines[at])) {
			return at
		}
		return -1
	}
	return -1
}

// unlocatedRefusal is the error for a hook whose block cannot be pointed
// at b's folder, because the line to change is not where it is written.
func (b hookBlock) unlocatedRefusal(path string) error {
	return fmt.Errorf("%s holds lines from an older install-hook, or lines edited by hand, and the line naming their folder is not where install-hook writes it; replace them by hand with:\n\n%s", path, b.text())
}

// strayRootLine returns the first line after b's sentinel that names a
// project folder, for a block that has none where managedRootLine looks.
// A comment or a blank line added under the sentinel moves the line, and
// the block then still changes into the folder it names. It returns ""
// when no line after the sentinel names a folder, which is the layout of
// the blocks written before the line existed, and of a hook with no
// sentinel at all.
func (b hookBlock) strayRootLine(lines []string) string {
	for i, line := range lines {
		if strings.TrimSpace(line) != b.sentinel {
			continue
		}
		for _, later := range lines[i+1:] {
			if trimmed := strings.TrimSpace(later); isHookRootLine(trimmed) {
				return trimmed
			}
		}
		return ""
	}
	return ""
}

// pointsAtProject reports whether the block b owns in content runs in
// the folder b names. A block with no folder line anywhere runs at the
// root. One whose line is not where install-hook writes it counts only
// when that line names b's folder.
func (b hookBlock) pointsAtProject(content string) bool {
	lines := strings.Split(content, "\n")
	at := b.managedRootLine(lines)
	if at >= 0 {
		return strings.TrimSpace(lines[at]) == b.rootLine
	}
	if stray := b.strayRootLine(lines); stray != "" {
		return stray == b.rootLine
	}
	return b.rootLine == projectHookRootLine
}

// hookProject is the project a run of install-hook is for.
type hookProject struct {
	// top is the worktree root, empty outside a git work tree.
	top string
	// prefix is the project's folder below top, as `git rev-parse
	// --show-prefix` prints it. It is empty for a project at top.
	prefix string
	// found says a config is in the working folder or at top.
	found bool
}

// folder is the project's folder below the worktree root, or empty.
func (p hookProject) folder() string {
	if !p.found {
		return ""
	}
	return strings.TrimSuffix(p.prefix, "/")
}

// resolveHookProject finds the project the command runs in: the working
// folder dir when it holds a config, or else the worktree root, which
// is where a hook starts and what a command run from a folder inside
// the project means.
func resolveHookProject(ctx context.Context, dir string) (hookProject, error) {
	top, err := gitRevParse(ctx, dir, "--show-toplevel")
	if err != nil {
		// The install itself reports a folder outside a git work tree.
		return hookProject{}, nil
	}
	project := hookProject{top: top}
	if _, _, err := config.ResolveConfigPath(dir); err == nil {
		if project.prefix, err = gitShowPrefix(ctx, dir); err != nil {
			return hookProject{}, err
		}
		if strings.ContainsAny(project.prefix, "\r\n") {
			return hookProject{}, fmt.Errorf("the project folder %q has a line break in its name, which a hook cannot name; rename it", project.prefix)
		}
		project.found = true
		return project, nil
	}
	_, _, rootErr := config.ResolveConfigPath(top)
	project.found = rootErr == nil
	return project, nil
}

// gitShowPrefix returns dir's folder below the worktree root, as git
// prints it. It drops only the line ending: gitRevParse trims all
// white space, which would turn a folder named " app" into its
// sibling "app".
func gitShowPrefix(ctx context.Context, dir string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", gitquery.Args("-C", dir, "rev-parse", "--show-prefix")...).Output()
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("git rev-parse --show-prefix in %s: %w", dir, err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// hookBlocksForProject points blocks at project. With no config, a
// pre-commit hook would stop every commit, so that is an error. The
// sync hooks skip a root with no config, so they install with a warning,
// pointed at the root.
func hookBlocksForProject(project hookProject, blocks []hookBlock, sync, retarget bool, warn io.Writer) ([]hookBlock, error) {
	if project.top == "" {
		return blocks, nil
	}
	if !project.found {
		if !sync {
			return nil, errs.Coded(errs.CodeConfigMissing, "no %s in this folder or at the repository root %s, so the pre-commit hook would stop every commit", config.ConfigFileName, project.top)
		}
		if _, err := fmt.Fprintf(warn, "warning: no %s at the repository root %s; the hooks do nothing until one is there\n", config.ConfigFileName, project.top); err != nil {
			return nil, err
		}
		// The hooks still get their target, the root: without one, the
		// check for a hook installed for another folder would pass.
	}
	out := make([]hookBlock, len(blocks))
	for i, block := range blocks {
		out[i] = block.forProject(project.prefix, retarget)
	}
	return out, nil
}

func newInstallHookCmd() *cobra.Command {
	var shared, userLevel, postCheckout, force bool
	cmd := &cobra.Command{
		Use:   "install-hook",
		Short: "Install a pre-commit check or checkout and merge sync hooks.",
		Long: `Install a git hook that checks the generated files before each commit.

With no flag it writes .git/hooks/pre-commit, or adds its lines at the end of
an existing hook. The hook runs agnostic-ai project --check --against index,
so a commit stops when a regenerated file is not staged.

Run it in the folder that holds agnostic-ai.yaml. The hooks run in that
folder, also when it sits below the root of the git repository.

--shared writes .githooks/pre-commit instead and sets core.hooksPath, so the
hook is committed with the project and runs for the whole team.

--scope user, run in the user source kept in git, writes a hook that runs
lint --strict, validate and sync --check at user scope.

--post-checkout writes post-checkout, post-merge and post-rewrite instead, in
.git/hooks or, with --shared, in .githooks. They run agnostic-ai project with
the local binary after a branch or worktree checkout, a merge (a pull
included) or a rebase, to restore the tool files. They keep your edits and
never install dependencies.

When the project uses lefthook, husky or pre-commit, it writes no hook and
prints the lines to add to that tool's config. --force writes the hooks
anyway.

A hook already installed for another folder of the repository is left as it
is, since every worktree shares the hooks. --force points it at this project.

To undo an install, open each hook and delete the lines that start at its
"# agnostic-ai install-hook" comment, or delete the file when it holds nothing
else. After --shared, also run git config --unset core.hooksPath.`,
		Example: `  # Install into .git/hooks/pre-commit (local only)
  agnostic-ai install-hook

  # Install into .githooks/ and set core.hooksPath (shared with team)
  agnostic-ai install-hook --shared

  # Gate commits to the user source, run inside ~/.agnostic-ai
  agnostic-ai install-hook --scope user

  # Regenerate tool files after a checkout or pull
  agnostic-ai install-hook --post-checkout

  # Same, committed alongside the project
  agnostic-ai install-hook --post-checkout --shared

  # Write the hooks even though the project uses lefthook
  agnostic-ai install-hook --post-checkout --force`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			release := cancelOnSignal(cmd.Context())
			// The section runs to the end of the command, whose result
			// already carries the cancel.
			defer func() { _ = release() }()
			if userLevel {
				// The flag groups below only see the deprecated --global.
				if shared || postCheckout || force {
					return errs.Coded(errs.CodeFlagConflict, "--scope user cannot be combined with --shared, --post-checkout or --force")
				}
				return installUserPreCommitHook(cmd.Context(), ".", outputFor(cmd).StatusWriter())
			}
			if err := refuseUserSource(".", userHomeHookRemedy); err != nil {
				return err
			}
			project, err := resolveHookProject(cmd.Context(), ".")
			if err != nil {
				return err
			}
			if !force {
				printed, err := printHookManagerSnippet(cmd.Context(), ".", postCheckout, project.folder(), cmd.OutOrStdout())
				if err != nil || printed {
					return err
				}
			}
			blocks := []hookBlock{projectHook}
			if postCheckout {
				blocks = syncHookBlocks
			}
			blocks, err = hookBlocksForProject(project, blocks, postCheckout, force, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			for _, block := range blocks {
				if err := checkHookInstall(cmd.Context(), ".", block, shared); err != nil {
					return err
				}
			}
			for _, block := range blocks {
				if err := installHook(cmd.Context(), ".", block, shared, outputFor(cmd).StatusWriter(), cmd.ErrOrStderr()); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&shared, "shared", false, "Write .githooks/<hook> and set core.hooksPath, so the team shares it.")
	addScopeFlag(cmd, &userLevel, "Write the pre-commit hook of the user source in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai), which must be the root of a git repository.")
	cmd.Flags().BoolVar(&postCheckout, "post-checkout", false, "Write hooks that run agnostic-ai project after a checkout, pull or rebase.")
	cmd.Flags().BoolVar(&force, "force", false, "Write the hooks despite a hook manager, and repoint one installed elsewhere.")
	cmd.MarkFlagsMutuallyExclusive("shared", "global")
	cmd.MarkFlagsMutuallyExclusive("global", "post-checkout")
	return cmd
}

// installUserPreCommitHook writes the user source's pre-commit hook.
// dir must be the home itself, at the root of its git repository, so
// the hook's checks read the same home the commit is for.
func installUserPreCommitHook(ctx context.Context, dir string, out io.Writer) error {
	source, err := userSourceRoot(os.Getenv)
	if err != nil {
		return err
	}
	home, err := os.Stat(source)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no user source at %s; create it and run `git init` there first, then run install-hook --scope user in it", source)
	}
	if err != nil {
		return fmt.Errorf("user source %s: %w", source, err)
	}
	if here, err := os.Stat(dir); err != nil || !os.SameFile(here, home) {
		return fmt.Errorf("install-hook --scope user runs in the user source %s; cd there first, or set %s to this directory", source, envUserRoot)
	}
	top, err := gitRevParse(ctx, source, "--show-toplevel")
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("%s is not the root of a git repository; run `git init` there first", source)
	}
	if info, err := os.Stat(top); err != nil || !os.SameFile(info, home) {
		return fmt.Errorf("%s is not the root of a git repository (it sits inside %s); keep the user source in its own repository", source, top)
	}
	hooksDir, err := gitHooksDir(ctx, source, userLevelHook)
	if err != nil {
		return err
	}
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if existing, err := os.ReadFile(hookPath); err == nil && hasProjectCheck(string(existing)) {
		return fmt.Errorf("%s runs `agnostic-ai sync --check`, which fails in the user source without blocking the commit; remove that line and run install-hook --scope user again", hookPath)
	}
	written, err := writeHookAt(hooksDir, userLevelHook)
	if err != nil {
		return err
	}
	reportHook(out, userLevelHook, hookPath, written, "")
	return nil
}

// gitHooksDir returns the hooks directory of the repository at dir, and
// refuses when core.hooksPath sends git elsewhere: a hook written there
// would never run, and a user-level hooksPath would run it in every
// repo. Resolved through git rev-parse rather than a filesystem walk
// for a `.git` directory, so it works from a linked worktree too, where
// `.git` is a file naming the common dir, not a directory (#1330
// review): hooks always run from the common dir, shared by every
// worktree, regardless of which one dir is.
func gitHooksDir(ctx context.Context, dir string, block hookBlock) (string, error) {
	commonDir, err := gitRevParse(ctx, dir, "--git-common-dir")
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		return "", fmt.Errorf("%s is not inside a git work tree; run `git init` first", dir)
	}
	hooksDir := absFrom(dir, filepath.Join(commonDir, "hooks"))
	gitPath, err := gitRevParse(ctx, dir, "--git-path", "hooks")
	if err != nil {
		return "", err
	}
	if active := absFrom(dir, gitPath); !sameHooksDir(active, hooksDir) {
		value, origin := gitHooksPathSetting(ctx, dir)
		return "", fmt.Errorf("core.hooksPath is %s (set in %s), so git runs hooks from %s, not %s; unset it, or add these lines to the %s hook there by hand:\n\n%s", value, origin, active, hooksDir, block.file, block.text())
	}
	return hooksDir, nil
}

// gitHooksPathSetting returns core.hooksPath and the config file that
// sets it, or empty strings when it is unset.
func gitHooksPathSetting(ctx context.Context, dir string) (string, string) {
	out, err := exec.CommandContext(ctx, "git", gitquery.Args("-C", dir, "config", "--show-origin", "core.hooksPath")...).Output()
	if err != nil {
		return "", ""
	}
	return parseConfigOrigin(string(out))
}

// parseConfigOrigin splits a `git config --show-origin` line. Git
// C-quotes an origin path that holds backslashes, so every Windows path.
func parseConfigOrigin(line string) (string, string) {
	origin, value, _ := strings.Cut(strings.TrimSpace(line), "\t")
	origin = strings.TrimPrefix(origin, "file:")
	if unquoted, err := strconv.Unquote(origin); err == nil {
		origin = unquoted
	}
	return value, origin
}

// hasProjectCheck reports a project sync --check line, which has no
// place in the user source's hook.
func hasProjectCheck(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), projectHook.legacy) || strings.HasPrefix(strings.TrimSpace(line), "agnostic-ai project --check") || strings.HasPrefix(strings.TrimSpace(line), `"$agnostic_ai_bin" project --check`) {
			return true
		}
	}
	return false
}

func gitRevParse(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", gitquery.Args(append([]string{"-C", dir, "rev-parse"}, args...)...)...).Output()
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("git rev-parse %s in %s: %w", strings.Join(args, " "), dir, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func absFrom(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

// sameHooksDir compares two paths through symlinks when both exist.
func sameHooksDir(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	if aerr == nil && berr == nil {
		return os.SameFile(ai, bi)
	}
	return sameDir(a, b)
}

// installHook writes block's hook file, locally or, with shared, into
// the repo's shared hooks directory. Shared by the pre-commit and
// regeneration hooks: each names its own file via block.file.
func installHook(ctx context.Context, root string, block hookBlock, shared bool, out, warn io.Writer) error {
	if shared {
		return installSharedHook(ctx, root, block, out, warn)
	}
	return installLocalHook(ctx, root, block, out)
}

// installPreCommitHook is installHook pinned to projectHook.
func installPreCommitHook(ctx context.Context, root string, shared bool, out, warn io.Writer) error {
	return installHook(ctx, root, projectHook, shared, out, warn)
}

const sharedHooksPath = ".githooks"

// mainWorktreeToplevel returns the root of the repository's main
// working tree, from dir, whether dir sits in the main worktree or a
// linked one. The common dir (`--git-common-dir`) is always the main
// worktree's own `.git`, in both cases, so its parent is the answer.
func mainWorktreeToplevel(ctx context.Context, dir string) (string, error) {
	commonDir, err := gitRevParse(ctx, dir, "--path-format=absolute", "--git-common-dir")
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		return "", fmt.Errorf("%s is not inside a git work tree; run `git init` first", dir)
	}
	return filepath.Dir(commonDir), nil
}

// sharedHooksTop returns the main worktree's root, where --shared keeps
// its hooks folder, and the current core.hooksPath. It refuses when
// that setting already names another folder.
func sharedHooksTop(ctx context.Context, dir string, block hookBlock) (top, value string, err error) {
	if top, err = mainWorktreeToplevel(ctx, dir); err != nil {
		return "", "", err
	}
	value, origin := gitHooksPathSetting(ctx, top)
	if value != "" && value != sharedHooksPath {
		return "", "", fmt.Errorf("core.hooksPath is already %s (set in %s), and --shared would replace it; add these lines to the %s hook there by hand, or unset core.hooksPath:\n\n%s", value, origin, block.file, block.text())
	}
	return top, value, nil
}

// activeHookRefusal refuses a --shared install of block when a hook git
// runs today is install-hook's own and runs in another folder. Moving
// core.hooksPath stops every hook in the folder git uses now, not only
// the one of block's name, so each of install-hook's hooks there is
// read: the project it checks or syncs would lose that without a word,
// as a retargeted hook would. A hook that is absent or not
// install-hook's is left to the warning, and --force goes ahead. When
// git already runs the shared folder nothing stops, and planHook reads
// the one hook the install changes.
func activeHookRefusal(ctx context.Context, top string, block hookBlock) error {
	if block.rootLine == "" {
		return nil
	}
	gitPath, err := gitRevParse(ctx, top, "--git-path", "hooks")
	if err != nil {
		return err
	}
	active := absFrom(top, gitPath)
	if sameHooksDir(active, filepath.Join(top, sharedHooksPath)) {
		return nil
	}
	for _, base := range append([]hookBlock{projectHook}, syncHookBlocks...) {
		managed := base.forProject(block.prefix, block.retarget)
		path := filepath.Join(active, managed.file)
		content, err := os.ReadFile(path)
		if err != nil || !managed.installedIn(string(content)) {
			continue
		}
		if err := managed.otherProjectRefusal(path, string(content)); err != nil {
			return err
		}
	}
	return nil
}

// checkHookInstall runs every check of an install of block and writes
// nothing, so a command that installs several hooks refuses before it
// has written the first.
func checkHookInstall(ctx context.Context, dir string, block hookBlock, shared bool) error {
	var hooksDir string
	if shared {
		top, _, err := sharedHooksTop(ctx, dir, block)
		if err != nil {
			return err
		}
		if err := activeHookRefusal(ctx, top, block); err != nil {
			return err
		}
		hooksDir = filepath.Join(top, sharedHooksPath)
	} else {
		var err error
		if hooksDir, err = gitHooksDir(ctx, dir, block); err != nil {
			return err
		}
	}
	_, _, err := planHook(hooksDir, block)
	return err
}

// installSharedHook writes .githooks/<block.file> at the main worktree's
// root and sets core.hooksPath so the hook lives in the repo and runs
// for every collaborator. Always the main worktree's root, never the
// invoking one's: core.hooksPath is one repository-level setting every
// worktree resolves against its own directory, so a copy written under
// a linked worktree would leave every other worktree, main included,
// pointed at a hooks directory with nothing in it (#1330 review).
func installSharedHook(ctx context.Context, dir string, block hookBlock, out, warn io.Writer) error {
	top, value, err := sharedHooksTop(ctx, dir, block)
	if err != nil {
		return err
	}
	if err := activeHookRefusal(ctx, top, block); err != nil {
		return err
	}
	var stopped []string
	if value == "" {
		if stopped, err = activeHooks(ctx, top); err != nil {
			return err
		}
	}
	written, err := writeHookAt(filepath.Join(top, sharedHooksPath), block)
	if err != nil {
		return err
	}
	// The hook is written, so the setting that makes git run it must be too.
	if err := exec.CommandContext(context.WithoutCancel(ctx), "git", gitquery.Args("-C", top, "config", "core.hooksPath", sharedHooksPath)...).Run(); err != nil {
		return fmt.Errorf("git config core.hooksPath: %w", err)
	}
	reportHook(out, block, hookDisplayPath(dir, filepath.Join(top, sharedHooksPath, block.file)), written, " (core.hooksPath → "+sharedHooksPath+")")
	if len(stopped) > 0 {
		_, _ = fmt.Fprint(warn, stoppedHooksWarning(dir, top, block, stopped))
	}
	return nil
}

// hookDisplayPath spells path from dir, the way a local install prints
// the hooks under dir's own .git: relative for the working folder ".",
// and absolute for an absolute dir.
func hookDisplayPath(dir, path string) string {
	from, err := filepath.Abs(dir)
	if err != nil {
		return path
	}
	// Git prints the real path, and the working folder may be a link to it.
	if from, err = filepath.EvalSymlinks(from); err != nil {
		return path
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(from, filepath.Join(parent, filepath.Base(path)))
	if err != nil {
		return path
	}
	return filepath.Join(dir, rel)
}

// stoppedHooksWarning lists the hooks, one per line, that git stopped
// running when core.hooksPath moved to the shared folder, and what to
// do about them. It names an install-hook command only for hooks that
// hold install-hook's own lines and that this run does not move.
func stoppedHooksWarning(dir, top string, block hookBlock, stopped []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "warning: git no longer runs these hooks from %s, since core.hooksPath is now %s:\n", hookDisplayPath(dir, filepath.Dir(stopped[0])), sharedHooksPath)
	var preCommit, sync bool
	for _, path := range stopped {
		name := filepath.Base(path)
		fmt.Fprintf(&b, "  %s\n", name)
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if name == projectHook.file && projectHook.installedIn(string(content)) {
			preCommit = true
		}
		for _, syncBlock := range syncHookBlocks {
			if name == syncBlock.file && syncBlock.installedIn(string(content)) {
				sync = true
			}
		}
	}
	fmt.Fprintf(&b, "copy the ones you still need into %s\n", hookDisplayPath(dir, filepath.Join(top, sharedHooksPath)))
	if preCommit && block.syncs() {
		b.WriteString("to move the pre-commit check there, run agnostic-ai install-hook --shared\n")
	}
	if sync && !block.syncs() {
		b.WriteString("to move the sync hooks there, run agnostic-ai install-hook --post-checkout --shared\n")
	}
	return b.String()
}

// activeHooks lists the hooks in the repository's hooks directory that
// git runs today, skipping the .sample files git init writes.
func activeHooks(ctx context.Context, top string) ([]string, error) {
	commonDir, err := gitRevParse(ctx, top, "--git-common-dir")
	if err != nil {
		return nil, err
	}
	hooksDir := absFrom(top, filepath.Join(commonDir, "hooks"))
	entries, err := os.ReadDir(hooksDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", hooksDir, err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && !strings.HasSuffix(entry.Name(), ".sample") {
			names = append(names, filepath.Join(hooksDir, entry.Name()))
		}
	}
	return names, nil
}

// installLocalHook writes to the repository's hooks directory: the
// common dir's, shared by every worktree, not root's own (#1330 review).
func installLocalHook(ctx context.Context, root string, block hookBlock, out io.Writer) error {
	hooksDir, err := gitHooksDir(ctx, root, block)
	if err != nil {
		return err
	}
	written, err := writeHookAt(hooksDir, block)
	if err != nil {
		return err
	}
	reportHook(out, block, filepath.Join(hooksDir, block.file), written, "")
	return nil
}

type hookWrite int

const (
	hookCreated hookWrite = iota
	hookAppended
	hookUnchanged
	hookUpdated
)

// reportHook prints what an install did to one hook. It is routine
// status, so --quiet drops it; warnings and refusals print elsewhere.
func reportHook(out io.Writer, block hookBlock, path string, written hookWrite, suffix string) {
	if verbosity < levelDefault {
		return
	}
	switch written {
	case hookAppended:
		_, _ = fmt.Fprintf(out, "✓ appended the checks to %s, after its existing content%s\n", path, suffix)
	case hookUnchanged:
		if block.syncs() {
			// A sync hook runs no check.
			_, _ = fmt.Fprintf(out, "✓ %s already installed%s\n", path, suffix)
			return
		}
		_, _ = fmt.Fprintf(out, "✓ %s already runs the checks%s\n", path, suffix)
	case hookUpdated:
		_, _ = fmt.Fprintf(out, "✓ updated the checks in %s%s\n", path, suffix)
	default:
		_, _ = fmt.Fprintf(out, "✓ installed %s%s\n", path, suffix)
	}
}

// writeHookAt ensures dir exists and writes block into its hook file
// (block.file): a new sh script when there is none, nothing when the
// hook already holds block, and otherwise block appended to the hook.
// Every refusal comes from planHook, before anything is written. The
// hook is replaced whole, so a failed write leaves the earlier one. It
// is executable afterwards, or the error says it is not.
func writeHookAt(dir string, block hookBlock) (hookWrite, error) {
	written, content, err := planHook(dir, block)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("mkdir %s: %w", dir, err)
	}
	path := filepath.Join(dir, block.file)
	if written != hookUnchanged {
		if err := atomicfile.Write(path, []byte(content), 0o755); err != nil {
			return 0, err
		}
	}
	return written, makeHookExecutable(path)
}

// makeHookExecutable adds the execute bit to the hook at path for
// everyone who can read it. Git skips a hook that is not executable,
// and writing to a file that exists keeps its mode. planHook has
// already refused a path that leads out of the repository.
func makeHookExecutable(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	mode := info.Mode().Perm()
	if mode&0o100 != 0 {
		return nil
	}
	if err := os.Chmod(path, mode|0o100|(mode&0o444)>>2); err != nil {
		return fmt.Errorf("%s holds the lines but is not executable, so git skips it; run `chmod +x` on it: %w", path, err)
	}
	return nil
}

// checkHookLinks refuses the hook at path, in the hooks folder dir, when
// a link along it leads out of the repository. The repository is the
// folder holding dir, which is its Git folder or, for --shared, its main
// worktree. A hook in .git/hooks may also be a link to a script kept in
// the worktree beside that .git, a common way to track a hook.
func checkHookLinks(dir, path string) error {
	holder := filepath.Dir(dir)
	err := projectfs.CheckProjectLinks(holder, path, "write", false)
	var refusal *projectfs.LinkRefusal
	if !errors.As(err, &refusal) || !projectfs.GitDirName(filepath.Base(holder)) {
		return err
	}
	if projectfs.CheckProjectLinks(filepath.Dir(holder), path, "write", false) == nil {
		return nil
	}
	return err
}

// planHook reads the hook file of block in the hooks folder dir and
// returns what an install does to it and the content to write. It
// writes nothing, so a caller can check every hook before it changes
// one. It refuses, first, a hook or a hooks folder that is a link
// leading out of the folder holding dir, which is the repository's Git
// folder or its main worktree: writing there would change a file that
// is not this repository's.
func planHook(dir string, block hookBlock) (hookWrite, string, error) {
	path := filepath.Join(dir, block.file)
	if err := checkHookLinks(dir, path); err != nil {
		return 0, "", fmt.Errorf("%w; add these lines by hand to the file git runs:\n\n%s", err, block.text())
	}
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return 0, "", fmt.Errorf("read %s: %w", path, err)
	}
	if strings.TrimSpace(string(existing)) == "" {
		return hookCreated, "#!/bin/sh\n" + block.text(), nil
	}
	if block.installedIn(string(existing)) {
		if err := block.otherProjectRefusal(path, string(existing)); err != nil {
			return 0, "", err
		}
		if block.legacyChecks != "" && strings.Contains(string(existing), block.legacyChecks) {
			content := strings.Replace(string(existing), block.legacyChecks, block.checks, 1)
			if block.rootLine != "" && !block.pointsAtProject(content) {
				return 0, "", block.unlocatedRefusal(path)
			}
			return hookUpdated, content, nil
		}
		lines := strings.Split(string(existing), "\n")
		updated := false
		rootAt := -1
		if block.rootLine != "" {
			rootAt = block.managedRootLine(lines)
		}
		first, last, spanned := block.blockSpan(lines)
		for i, line := range lines {
			next, ok := block.upgrades[strings.TrimSpace(line)]
			if !ok && spanned && i > first && i <= last {
				next, ok = block.blockUpgrades[strings.TrimSpace(line)]
			}
			if ok {
				// next may be several lines: each keeps the old line's indent.
				indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
				lines[i] = strings.Replace(line, strings.TrimSpace(line), strings.ReplaceAll(next, "\n", "\n"+indent), 1)
				updated = true
			} else if trimmed := strings.TrimSpace(line); i == rootAt && trimmed != block.rootLine {
				// otherProjectRefusal let it through: --force.
				lines[i] = strings.Replace(line, trimmed, block.rootLine, 1)
				updated = true
			}
		}
		content := strings.Join(lines, "\n")
		if reordered := block.reorder(content); reordered != content {
			content, updated = reordered, true
		}
		if block.rootLine != "" && !block.pointsAtProject(content) {
			return 0, "", block.unlocatedRefusal(path)
		}
		if !updated {
			return hookUnchanged, "", nil
		}
		return hookUpdated, content, nil
	}
	if reason := appendBlocker(string(existing)); reason != "" {
		return 0, "", fmt.Errorf("%s %s, so checks appended to it would never run; add these lines by hand where they run:\n\n%s", path, reason, block.text())
	}
	return hookAppended, strings.TrimRight(string(existing), "\n") + "\n\n" + block.text(), nil
}

// appendBlocker says why lines appended to an existing hook would never
// run, or returns "" when they would. Only sh and bash hooks reach
// their end; an exec that replaces the shell or an unindented exit ends
// them first. An indented exit usually sits in a failure branch.
func appendBlocker(content string) string {
	lines := strings.Split(content, "\n")
	if !strings.HasPrefix(lines[0], "#!") {
		return "has no #!/bin/sh line"
	}
	if shell := shebangCommand(lines[0]); shell != "sh" && shell != "bash" {
		return fmt.Sprintf("runs %s, not sh or bash", shell)
	}
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		command := strings.TrimSuffix(fields[0], ";")
		if command == "exec" && !onlyRedirects(fields[1:]) {
			return fmt.Sprintf("ends in its %q line", trimmed)
		}
		if command == "exit" && line == trimmed {
			return fmt.Sprintf("ends at its %q line", trimmed)
		}
	}
	return ""
}

// shebangCommand names the interpreter a #! line runs, looking through
// /usr/bin/env.
func shebangCommand(line string) string {
	fields := strings.Fields(strings.TrimPrefix(line, "#!"))
	if len(fields) == 0 {
		return ""
	}
	command := filepath.Base(fields[0])
	if command != "env" {
		return command
	}
	for _, field := range fields[1:] {
		if !strings.HasPrefix(field, "-") {
			return filepath.Base(field)
		}
	}
	return command
}

// onlyRedirects reports an exec that only redirects, such as exec 1>&2,
// which keeps the shell running.
func onlyRedirects(args []string) bool {
	for _, arg := range args {
		if rest := strings.TrimLeft(arg, "0123456789"); !strings.HasPrefix(rest, ">") && !strings.HasPrefix(rest, "<") {
			return false
		}
	}
	return true
}
