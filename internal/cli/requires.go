package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
)

type requirementOptions struct {
	skip   bool
	warned *sync.Map
}

var directRequiresWarnings sync.Map

func (o requirementOptions) warnings() *sync.Map {
	if o.warned != nil {
		return o.warned
	}
	return &directRequiresWarnings
}

type requirementContextKey struct{}

type commandRequirementContext struct {
	context.Context
	options requirementOptions
}

func (ctx commandRequirementContext) Value(key any) any {
	if _, ok := key.(requirementContextKey); ok {
		return ctx.options
	}
	return ctx.Context.Value(key)
}

func withCommandOutput(ctx context.Context, out runOutput) context.Context {
	if previous, ok := ctx.(commandRequirementContext); ok {
		ctx = previous.Context
	}
	return commandRequirementContext{
		Context: withRunOutput(ctx, out),
		options: requirementOptions{warned: &sync.Map{}},
	}
}

func requirementsFor(cmd *cobra.Command) requirementOptions {
	if cmd == nil {
		return requirementOptions{}
	}
	if ctx := cmd.Context(); ctx != nil {
		if options, ok := ctx.Value(requirementContextKey{}).(requirementOptions); ok {
			return options
		}
	}
	return requirementOptions{}
}

// runningVersion is what the requires check compares. main.version
// cannot serve: a source build reports the last release. Go stamps a
// tagged checkout as vX.Y.Z, and a commit past a tag as a pseudo-version
// or go run as (devel), which the check does not place. A release
// candidate built from an untagged commit sets candidateVersion instead:
// go build -ldflags "-X github.com/chemaclass/agnostic-ai/internal/cli.candidateVersion=0.74.0"
var runningVersion = candidateOr(candidateVersion, buildVersion(debug.ReadBuildInfo()))

// candidateVersion is the release a local build stands for, set only by
// -ldflags -X so that a plain source build stays unplaced.
var candidateVersion string

func candidateOr(candidate, build string) string {
	if candidate = strings.TrimSpace(candidate); candidate != "" {
		return "v" + strings.TrimPrefix(candidate, "v")
	}
	return build
}

// runningExecutable locates the binary, so an unmet requires can name
// the install command of the package manager that put it there.
var runningExecutable = os.Executable

// taggedBuildRE matches a tag with build metadata and no pre-release
// part. The release hook's go mod tidy can leave the tagged tree dirty,
// which stamps vX.Y.Z+dirty; that binary is still release X.Y.Z. A
// pseudo-version carries a pre-release part, so it does not match.
var taggedBuildRE = regexp.MustCompile(`^(v\d+\.\d+\.\d+)\+[0-9A-Za-z.-]+$`)

func buildVersion(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return ""
	}
	if m := taggedBuildRE.FindStringSubmatch(info.Main.Version); m != nil {
		return m[1]
	}
	return info.Main.Version
}

// requireUserVersionWithOptions is requireVersion for the home configs, where a
// requires in local/agnostic-ai.yaml replaces the shared one and a null
// clears it. With skipBroken set, a config that does not parse warns
// there and is skipped instead of stopping the run.
func requireUserVersionWithOptions(source string, skipBroken io.Writer, options requirementOptions, outputs ...runOutput) error {
	var requires, path string
	for _, p := range userConfigPaths(source) {
		doc, err := readUserConfig(p)
		if err != nil && skipBroken != nil {
			if _, werr := fmt.Fprintf(skipBroken, "warning: %v; skipping it\n", err); werr != nil {
				return fmt.Errorf("write user-level config warning: %w", werr)
			}
			continue
		}
		if err != nil {
			return err
		}
		node, ok := doc["requires"]
		if !ok {
			continue
		}
		requires, path = "", p
		if node.Tag == "!!null" {
			continue
		}
		if err := node.Decode(&requires); err != nil {
			return errs.Coded(errs.CodeConfigDecode, "%s: requires: %w", p, err)
		}
	}
	out := selectOutput(outputs)
	return requireVersionWarning(out.Err, path, requires, true, options, out)
}

// servedRequiresOf reads servedRequires on each call, so the page sees
// an edited requires, a switched branch, or an upgrade without a restart.
func servedRequiresOf(root string, userLevel bool) func() (string, *bool) {
	return func() (string, *bool) { return servedRequires(root, userLevel) }
}

// servedRequires is the requires the page shows beside the running
// version, and whether that version meets it. It never fails: a config
// that does not read shows no requires, and the page reports the load
// error on its own, and so does a requires that does not parse. met is
// nil for a build the check cannot place.
func servedRequires(root string, userLevel bool) (requires string, met *bool) {
	if userLevel {
		requires = userRequires(root)
	} else {
		cfg, _, err := config.LoadWithSources(root)
		if unknown, ok := errors.AsType[*config.UnknownKeysError](err); ok {
			requires = unknown.Requires
		} else if err == nil {
			requires = cfg.Requires
		}
	}
	requires = strings.TrimSpace(requires)
	if requires == "" {
		return "", nil
	}
	req, err := config.ParseRequirement(requires)
	if err != nil {
		return "", nil
	}
	if allowed, release := req.Allows(runningVersion); release {
		return requires, &allowed
	}
	return requires, nil
}

// requireVersion stops the command when the running binary is outside
// requires, which source sets. A build that is not a release has
// no place in the order, so it warns and runs: contributors build from
// source.
func requireVersion(source, requires string) error {
	return requireVersionInScope(source, requires, false)
}

// uncheckedRequirement says, for a build that is no release, that it
// cannot check requires. It is the fact behind the warning
// requireVersionInScope prints, for a caller with a layout of its own.
func uncheckedRequirement(requires string) (string, bool) {
	req, err := config.ParseRequirement(requires)
	if requires == "" || err != nil {
		return "", false
	}
	if _, release := req.Allows(runningVersion); release {
		return "", false
	}
	running := strings.TrimPrefix(runningVersion, "v")
	if running == "" {
		running = "(unknown)"
	}
	return fmt.Sprintf("requires %s not checked: %s is not a release build", req, running), true
}

func requireVersionInScope(source, requires string, userLevel bool, outputs ...runOutput) error {
	out := selectOutput(outputs)
	return requireVersionWarning(out.Err, source, requires, userLevel, requirementOptions{}, out)
}

// requireVersionWarning is requireVersionInScope with the warning for a
// build it cannot place written to warn, for a caller that reports the
// unchecked requirement itself.
func requireVersionWarning(warn io.Writer, source, requires string, userLevel bool, options requirementOptions, out runOutput) error {
	if requires == "" {
		return nil
	}
	req, err := config.ParseRequirement(requires)
	if err != nil {
		return errs.Coded(errs.CodeConfigDecode, "%s: requires: %w", source, err)
	}
	if options.skip {
		return nil
	}
	allowed, release := req.Allows(runningVersion)
	running := strings.TrimPrefix(runningVersion, "v")
	if !release {
		key := source + "\x00" + requires
		if out.Verbosity < levelDefault {
			return nil
		}
		if _, warned := options.warnings().LoadOrStore(key, struct{}{}); warned {
			return nil
		}
		if running == "" {
			running = "(unknown)"
		}
		if _, err := fmt.Fprintf(warn, "warning: %s: requires %s, but %s is not a release build; not checked\n", source, req, running); err != nil {
			return fmt.Errorf("write requires warning: %w", err)
		}
		return nil
	}
	if !allowed {
		above := req.Above(runningVersion)
		if !userLevel && above {
			return errs.Coded(errs.CodeRequiresUnmet, "%s requires agnostic-ai %s, but %s is installed.\n  The installed release is newer than this project allows.\n  fix: %s\n       This updates requires and the schema URL, then runs sync.%s", source, req, running, requiresFix(req, source), minimumHint(req, above))
		}
		var fix string
		if userLevel && above {
			fix = "update `requires` and the schema in " + source + " to adopt installed agnostic-ai " + running
		} else {
			fix = requiresFix(req, source)
		}
		return errs.Coded(errs.CodeRequiresUnmet, "%s requires agnostic-ai %s, but %s is installed; %s%s", source, req, running, fix, minimumHint(req, above))
	}
	return nil
}

func minimumHint(req config.Requirement, above bool) string {
	if !above || !req.Exact() {
		return ""
	}
	version, _ := req.InstallTarget()
	return "\n  To accept newer releases when generated files are git-ignored, set `requires: \">=" + version + "\"` in the file that pins it."
}

func requiresFix(req config.Requirement, source string) string {
	if req.Above(runningVersion) {
		return "run `agnostic-ai upgrade --requires` to adopt installed agnostic-ai " + strings.TrimPrefix(runningVersion, "v")
	}
	if exe, err := runningExecutable(); err == nil {
		if _, bundled := companionapp.BundledApp(exe); bundled {
			return companionapp.UpdateFromMenu
		}
	}
	version, latest := req.InstallTarget()
	if pm, ok := projectPackageManager(source); ok {
		switch {
		case latest:
			return "run `" + pm.add + " " + binaryName + "@latest`"
		case version != "":
			return "run `" + pm.install + "`, or `" + pm.add + " " + binaryName + "@" + version + "` if package.json pins another release"
		default:
			return "run `" + pm.add + " " + binaryName + "@X.Y.Z` with a release inside it"
		}
	}
	switch {
	case latest:
		return "run `agnostic-ai upgrade`"
	case version != "":
		return "run `agnostic-ai upgrade --version v" + version + "`"
	default:
		return "run `agnostic-ai upgrade --version vX.Y.Z` with a release inside it"
	}
}

// packageManager holds the commands that install a project's packages
// and add one as a dev dependency.
type packageManager struct{ install, add string }

// projectLockfiles map a lockfile to the manager that writes it, in the
// order they are checked; a project with none uses npm.
var projectLockfiles = []struct {
	file string
	pm   packageManager
}{
	{"pnpm-lock.yaml", packageManager{"pnpm install", "pnpm add -D"}},
	{"yarn.lock", packageManager{"yarn install", "yarn add -D"}},
	{"bun.lock", packageManager{"bun install", "bun add -D"}},
	{"bun.lockb", packageManager{"bun install", "bun add -D"}},
}

func projectPackageManager(source string) (packageManager, bool) {
	exe, err := runningExecutable()
	if err != nil || source == "" {
		return packageManager{}, false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	sep := string(filepath.Separator)
	i := strings.Index(exe, sep+"node_modules"+sep)
	if i < 0 {
		return packageManager{}, false
	}
	project := exe[:i]
	for _, s := range strings.Split(source, " + ") {
		if within(project, s) {
			return lockfileManager(project), true
		}
	}
	return packageManager{}, false
}

// within reports whether the config file path sits in dir or below it,
// comparing the paths as given and with symlinks resolved.
func within(dir, path string) bool {
	abs, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return false
	}
	inside := func(dir, abs string) bool {
		rel, err := filepath.Rel(dir, abs)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if inside(dir, abs) {
		return true
	}
	rdir, err1 := filepath.EvalSymlinks(dir)
	rabs, err2 := filepath.EvalSymlinks(abs)
	return err1 == nil && err2 == nil && inside(rdir, rabs)
}

// lockfileManager picks the manager from the nearest lockfile at or above
// project, stopping at the repository root, so a workspace package whose
// lockfile sits at the workspace root gets the workspace's manager. At a
// pnpm workspace root, adding a dependency needs -w.
func lockfileManager(project string) packageManager {
	for dir := project; ; dir = filepath.Dir(dir) {
		for _, l := range projectLockfiles {
			if _, err := os.Stat(filepath.Join(dir, l.file)); err != nil {
				continue
			}
			pm := l.pm
			if _, err := os.Stat(filepath.Join(dir, "pnpm-workspace.yaml")); err == nil && l.file == "pnpm-lock.yaml" && dir == project {
				pm.add += " -w"
			}
			return pm
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || filepath.Dir(dir) == dir {
			return packageManager{"npm install", "npm install -D"}
		}
	}
}
