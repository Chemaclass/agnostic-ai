package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

const projectBootstrapEnv = "AGNOSTIC_AI_PROJECT_BOOTSTRAP"

type projectPackage struct {
	PackageManager  string            `json:"packageManager"`
	DevEngines      json.RawMessage   `json:"devEngines"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

// devEngineManagers decodes devEngines.packageManager only when bootstrap
// needs it, so a shape it does not understand never blocks a plain sync.
// The field is one engine or a list in preference order.
func (pkg projectPackage) devEngineManagers() ([]string, error) {
	if isJSONNull(pkg.DevEngines) {
		return nil, nil
	}
	var devEngines struct {
		PackageManager json.RawMessage `json:"packageManager"`
	}
	if err := json.Unmarshal(pkg.DevEngines, &devEngines); err != nil {
		return nil, errors.New("package.json devEngines must be an object")
	}
	raw := bytes.TrimSpace(devEngines.PackageManager)
	if isJSONNull(raw) {
		return nil, nil
	}
	var engines []struct {
		Name string `json:"name"`
	}
	if raw[0] != '[' {
		raw = append(append([]byte{'['}, raw...), ']')
	}
	invalid := errors.New("package.json devEngines.packageManager must be an object or a list of objects with a name, such as {\"name\": \"bun\"}")
	if err := json.Unmarshal(raw, &engines); err != nil {
		return nil, invalid
	}
	names := make([]string, 0, len(engines))
	for _, engine := range engines {
		name := strings.TrimSpace(engine.Name)
		if name == "" {
			return nil, invalid
		}
		names = append(names, name)
	}
	return names, nil
}

func isJSONNull(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) == 0 || bytes.Equal(raw, []byte("null"))
}

type projectBinary struct {
	path   string
	prefix []string
}

func newProjectCmd() *cobra.Command {
	var check, bootstrap bool
	var against string
	cmd := &cobra.Command{
		Use:   "project [--check | --bootstrap] [-- <command>...]",
		Short: "Run the installed project binary with its configured version contract.",
		Long: `Run the agnostic-ai version this project pins, then sync.

It prefers node_modules/.bin/agnostic-ai to PATH. Before it runs the binary, it
checks the version against the project's requires and any exact stable pin in
package.json.

With no flag it runs sync --keep-edits --quiet. Pass -v to see what sync wrote.
--check checks the output without installing or writing files. --bootstrap
installs a missing or mismatched npm, pnpm, or bun dependency from the lockfile,
then syncs. Package scripts run normally, and a recursive bootstrap call cannot
start another install.

A command after -- runs with the project binary in place of sync. Hooks use
this. The exit code of the binary is passed through.`,
		Example: `  # Check the installed version and the generated files, writing nothing
  agnostic-ai project --check

  # Install the pinned version from the lockfile if needed, then sync
  agnostic-ai project --bootstrap

  # Run another command with the project binary
  agnostic-ai project -- hook memory --target codex`,
		RunE: func(cmd *cobra.Command, args []string) error {
			const argsMisuse = "project: command arguments cannot be combined with --check or --bootstrap, or recursively invoke project"
			if len(args) > 0 && (check || bootstrap) {
				return errs.Coded(errs.CodeFlagConflict, argsMisuse)
			}
			if len(args) > 0 && args[0] == "project" {
				return errors.New(argsMisuse)
			}
			if against != "" && !check {
				return errs.Coded(errs.CodeFlagConflict, "project: --against requires --check")
			}
			return runProject(cmd, args, check, bootstrap, against)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Check the version and the generated output. Installs and writes nothing.")
	cmd.Flags().BoolVar(&bootstrap, "bootstrap", false, "Install a missing or mismatched binary from the lockfile, then sync.")
	cmd.Flags().StringVar(&against, "against", "", "With --check, check the staged files (index) or the last commit (HEAD).")
	cmd.MarkFlagsMutuallyExclusive("check", "bootstrap")
	return cmd
}

func runProject(cmd *cobra.Command, args []string, check, bootstrap bool, against string) error {
	root, err := projectCommandRoot(args)
	if against != "" {
		root, err = os.Getwd()
	}
	if err != nil {
		return fmt.Errorf("project root: %w", err)
	}
	root, cfg, pkg, err := readProjectContract(root, against)
	if errs.CodeOf(err) == errs.CodeConfigMissing && len(args) > 1 && args[0] == "hook" {
		cfg, err = &config.Config{}, nil
	}
	if err != nil {
		return err
	}
	if _, err := projectExactPackagePin(pkg, cfg.Requires); err != nil {
		return err
	}
	binary, resolveErr := resolveProjectBinary(root, pkg, cfg.Requires, len(args) > 1 && args[0] == "hook")
	if _, ok := errors.AsType[*projectCapabilityError](resolveErr); ok {
		return resolveErr
	}
	if resolveErr != nil && bootstrap && os.Getenv(projectBootstrapEnv) == "" {
		install, err := projectInstallCommand(root, pkg)
		if err != nil {
			if mismatch, ok := errors.AsType[*projectUndeclaredMismatch](resolveErr); ok {
				return fmt.Errorf("%s; project bootstrap: %w", mismatch.Error(), err)
			}
			return fmt.Errorf("project bootstrap: %w", err)
		}
		install = exec.CommandContext(cmd.Context(), install.Path, install.Args[1:]...)
		install.Dir, install.Stdin, install.Stdout, install.Stderr = root, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
		install.Env = append(os.Environ(), projectBootstrapEnv+"=1", envNoUpdateCheck+"=1")
		if err := install.Run(); err != nil {
			return fmt.Errorf("project bootstrap install: %w", err)
		}
		binary, resolveErr = resolveProjectBinary(root, pkg, cfg.Requires, false)
	}
	if resolveErr != nil {
		return resolveErr
	}
	// The child gets the parent's -q or -v. The flag goes before the
	// command, so a -- inside a forwarded command cannot turn it into an
	// argument. The default sync is quiet unless the user asks for more.
	verbose, _ := cmd.Flags().GetCount("verbose")
	quiet, _ := cmd.Flags().GetBool("quiet")
	var level []string
	if verbose == 1 {
		level = []string{"-v"}
	} else if verbose > 1 {
		// One short argument, whatever the count.
		level = []string{"--verbose=" + strconv.Itoa(verbose)}
	} else if quiet {
		level = []string{"-q"}
	}
	if len(args) == 0 {
		switch {
		case check:
			// The child's -q drops the list of drifted files, which a
			// user needs to judge the run, so only -v reaches the check.
			if quiet {
				level = nil
			}
			args = []string{"sync", "--check"}
			if against != "" {
				args = append(args, "--against", against)
			}
		case verbose > 0:
			args = []string{"sync", "--keep-edits"}
		default:
			args, level = []string{"sync", "--keep-edits", "--quiet"}, nil
		}
	}
	child := exec.CommandContext(cmd.Context(), binary.path, slices.Concat(binary.prefix, level, args)...)
	child.Dir, child.Stdin, child.Stdout, child.Stderr = root, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	child.Env = append(os.Environ(), envNoUpdateCheck+"=1")
	return projectChildError(binary.path, child.Run())
}

// projectChildExit is a project binary that ran and exited non-zero. It
// printed its own report, so it carries the exit code and no message.
type projectChildExit struct{ code int }

func (e *projectChildExit) Error() string {
	return fmt.Sprintf("project command exited with code %d", e.code)
}

func (e *projectChildExit) ExitCode() int { return e.code }

// projectChildError keeps the message of a binary that did not start or
// was stopped by a signal, the cases in which the child reported nothing.
// An exit code above 128 is a launcher or shell passing on a signal, so
// it keeps the message too. The wrapped error still carries the code.
func projectChildError(path string, err error) error {
	if err == nil {
		return nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() > 0 && exit.ExitCode() <= 128 {
		return &projectChildExit{code: exit.ExitCode()}
	}
	return fmt.Errorf("project binary %s: %w", path, err)
}

func readProjectContract(root, against string) (string, *config.Config, projectPackage, error) {
	contractRoot := root
	if against != "" {
		if err := validateAgainst(against, true, false, false, false); err != nil {
			return root, nil, projectPackage{}, err
		}
		origin, err := os.Getwd()
		if err != nil {
			return root, nil, projectPackage{}, err
		}
		top, err := gitOutput(root, nil, "rev-parse", "--show-toplevel")
		if err != nil {
			return root, nil, projectPackage{}, fmt.Errorf("project --against %s: %w", against, err)
		}
		top = canonicalDir(strings.TrimSpace(top))
		root = canonicalDir(root)
		relative, err := filepath.Rel(top, root)
		if err != nil {
			return root, nil, projectPackage{}, err
		}
		if !filealias.RelativePathBelow(relative) {
			return root, nil, projectPackage{}, fmt.Errorf("project contract %s is outside Git root %s", root, top)
		}
		if err := os.Chdir(top); err != nil {
			return root, nil, projectPackage{}, fmt.Errorf("project contract %s: %w", root, err)
		}
		defer func() { _ = os.Chdir(origin) }()
		tree, err := enterAgainstTree(against)
		if err != nil {
			return root, nil, projectPackage{}, err
		}
		defer tree.leave()
		contractRoot = filepath.Join(tree.root, relative)
		for {
			if _, _, err := config.ResolveConfigPath(contractRoot); err == nil || contractRoot == tree.root {
				break
			}
			contractRoot = filepath.Dir(contractRoot)
		}
		relative, err = filepath.Rel(tree.root, contractRoot)
		if err != nil {
			return root, nil, projectPackage{}, err
		}
		manifest := filepath.ToSlash(filepath.Join(relative, "package.json"))
		if err := tree.export(tree.trackedOf([]string{manifest})); err != nil {
			return root, nil, projectPackage{}, fmt.Errorf("project --against %s package.json: %w", against, err)
		}
		root = filepath.Join(top, relative)
	}
	cfg, _, configErr := config.LoadWithSources(contractRoot)
	if configErr != nil && errs.CodeOf(configErr) != errs.CodeConfigMissing {
		return root, cfg, projectPackage{}, configErr
	}
	if configErr != nil && against != "" {
		// contractRoot is a temporary export that is gone when the command
		// ends. The search went up to the Git root, which root now names.
		state := "staged"
		if against == againstHEAD {
			state = "committed"
		}
		configErr = errs.Coded(errs.CodeConfigMissing, "read config: no %s or %s in %s at %s: the config is not %s there",
			config.ConfigFileName, config.LegacyConfigFileName, root, against, state)
	}
	pkg, err := readProjectPackage(contractRoot)
	if err == nil {
		err = configErr
	}
	return root, cfg, pkg, err
}

func projectCommandRoot(args []string) (string, error) {
	if len(args) >= 2 && args[0] == "hook" && args[1] == "memory" {
		hook := newHookMemoryCmd()
		if err := hook.ParseFlags(args[2:]); err != nil {
			return "", errs.Coded(errs.CodeFlagConflict, "project memory arguments: %w", err)
		}
		target, err := hook.Flags().GetString("target")
		if err != nil {
			return "", fmt.Errorf("project memory target: %w", err)
		}
		if target == "" {
			target = os.Getenv(adapters.HookTargetEnv)
		}
		if root := memoryProjectRoot(target); root != "" {
			return root, nil
		}
	}
	return projectRoot()
}

func projectRoot() (string, error) {
	root, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("project working directory: %w", err)
	}
	if project := os.Getenv(hookProjectDirEnv[os.Getenv(adapters.HookTargetEnv)]); project != "" {
		root, err = filepath.Abs(project)
		if err != nil {
			return "", fmt.Errorf("hook project directory: %w", err)
		}
	}
	checkout := ""
	for dir := root; ; dir = filepath.Dir(dir) {
		if _, _, err := config.ResolveConfigPath(dir); err == nil {
			// A linked worktree, nested repository or submodule without a
			// config of its own must not take the config of a checkout
			// around it. A config outside Git, above clones, still counts.
			if checkout != "" && inGitCheckout(dir) {
				return checkout, nil
			}
			return dir, nil
		}
		if checkout == "" && holdsGitEntry(dir) {
			checkout = dir
		}
		if filepath.Dir(dir) == dir {
			return root, nil
		}
	}
}

// holdsGitEntry reports whether dir holds an entry named .git, as a file
// or a folder. An entry that cannot be checked counts.
func holdsGitEntry(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return !os.IsNotExist(err)
}

func inGitCheckout(dir string) bool {
	for ; ; dir = filepath.Dir(dir) {
		if holdsGitEntry(dir) {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

func readProjectPackage(root string) (projectPackage, error) {
	path := filepath.Join(root, "package.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return projectPackage{}, nil
	}
	if err != nil {
		return projectPackage{}, fmt.Errorf("%s: %w", path, err)
	}
	var pkg projectPackage
	if err := json.Unmarshal(data, &pkg); err != nil {
		return projectPackage{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return pkg, nil
}

func resolveProjectBinary(root string, pkg projectPackage, requires string, cacheHookProbes bool) (projectBinary, error) {
	pin, err := projectExactPackagePin(pkg, requires)
	if err != nil {
		return projectBinary{}, err
	}
	local := filepath.Join(root, "node_modules", ".bin", "agnostic-ai")
	binary := projectBinary{path: local}
	if runtime.GOOS == "windows" {
		local = filepath.Join(root, "node_modules", "agnostic-ai", "bin", "agnostic-ai.js")
		binary = projectBinary{path: "node", prefix: []string{local}}
	}
	if _, err := os.Stat(local); err != nil {
		if !os.IsNotExist(err) {
			return projectBinary{}, fmt.Errorf("%s: %w", local, err)
		}
		if projectDeclaresBinary(pkg) {
			if _, err := projectInstallCommand(root, pkg); err != nil {
				return projectBinary{}, fmt.Errorf("project binary %s is missing, and bootstrap cannot install it: %w", local, err)
			}
			return projectBinary{}, fmt.Errorf("project binary %s is missing; run `agnostic-ai project --bootstrap` from the project root", local)
		}
		path, err := exec.LookPath("agnostic-ai")
		if err != nil {
			return projectBinary{}, fmt.Errorf("no project or PATH binary; install agnostic-ai first: %w", err)
		}
		binary = projectBinary{path: path}
		if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(path), ".cmd") {
			shim := filepath.Join(filepath.Dir(path), "node_modules", "agnostic-ai", "bin", "agnostic-ai.js")
			if _, err := os.Stat(shim); err != nil {
				return projectBinary{}, fmt.Errorf("global launcher %s: use a native executable or install the project package: %w", shim, err)
			}
			binary = projectBinary{path: "node", prefix: []string{shim}}
		}
	}
	selected := binary.path
	if len(binary.prefix) > 0 {
		selected = binary.prefix[0]
	}
	var cache projectProbeCache
	if cacheHookProbes {
		cache = newProjectProbeCache(root, binary, selected)
	}
	version := cache.readVersion()
	cached := version != ""
	if !cached {
		version, err = binary.probeVersion(root, selected)
		if err != nil {
			return projectBinary{}, err
		}
	}
	if pin != "" && !versionsEqual(pin, version) {
		return projectBinary{}, fmt.Errorf("project binary %s is %s, but package.json pins agnostic-ai to %s; run `agnostic-ai project --bootstrap` (the lockfile must match the declared pin)", selected, version, pin)
	}
	if requires != "" {
		requirement, err := config.ParseRequirement(requires)
		if err != nil {
			return projectBinary{}, err
		}
		if allowed, _ := requirement.Allows(version); !allowed {
			if !projectDeclaresBinary(pkg) {
				return projectBinary{}, &projectUndeclaredMismatch{selected: selected, version: version, requires: requires}
			}
			return projectBinary{}, fmt.Errorf("project binary %s is %s, but requires %s; run `agnostic-ai project --bootstrap` (the lockfile must satisfy requires)", selected, version, requires)
		}
	}
	if cached {
		return binary, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), projectProbeTimeout)
	defer cancel()
	capability := exec.CommandContext(ctx, binary.path, append(binary.prefix, "project", "--help")...)
	var capabilityStderr projectProbeOutput
	capability.Dir, capability.Stdout, capability.Stderr = root, io.Discard, &capabilityStderr
	capability.Env = append(os.Environ(), envNoUpdateCheck+"=1")
	capability.WaitDelay = 250 * time.Millisecond
	if err := projectProbeError(ctx, runProjectProbe(capability), &capabilityStderr); err != nil {
		return projectBinary{}, &projectCapabilityError{selected: selected, err: err}
	}
	cache.saveVersion(binary, version)
	return binary, nil
}

// projectProbeTimeout bounds each probe of the project binary. With the
// one retry of the version probe, a binary that hangs is refused after
// about three of them.
var projectProbeTimeout = 10 * time.Second

// runProjectProbe runs a probe command; tests replace it.
var runProjectProbe = (*exec.Cmd).Run

// probeVersion asks the binary for its version. A first start of a
// freshly installed binary can outlast the deadline, so a probe that ran
// out of time is tried once more.
func (b projectBinary) probeVersion(root, selected string) (string, error) {
	version, err := b.probeVersionOnce(root, selected)
	if errors.Is(err, context.DeadlineExceeded) {
		version, err = b.probeVersionOnce(root, selected)
	}
	return version, err
}

func (b projectBinary) probeVersionOnce(root, selected string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), projectProbeTimeout)
	defer cancel()
	probe := exec.CommandContext(ctx, b.path, append(b.prefix, "--version")...)
	probe.Dir = root
	probe.Env = append(os.Environ(), envNoUpdateCheck+"=1")
	probe.WaitDelay = 250 * time.Millisecond
	var output, stderr projectProbeOutput
	probe.Stdout, probe.Stderr = &output, &stderr
	if err := projectProbeError(ctx, runProjectProbe(probe), &stderr); err != nil {
		return "", fmt.Errorf("project binary %s cannot report its version; run `agnostic-ai project --bootstrap`: %w", selected, err)
	}
	if output.overflow {
		return "", fmt.Errorf("project binary %s version output exceeds 64 KiB", selected)
	}
	fields := strings.Fields(output.buffer.String())
	if len(fields) == 0 {
		return "", fmt.Errorf("project binary %s reports no version; run `agnostic-ai project --bootstrap`", selected)
	}
	return fields[len(fields)-1], nil
}

func projectProbeError(ctx context.Context, err error, stderr *projectProbeOutput) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
	}
	message := strings.TrimSpace(stderr.buffer.String())
	if stderr.overflow {
		message += "\n(stderr truncated at 64 KiB)"
	}
	if message != "" {
		return fmt.Errorf("%w: %s", err, message)
	}
	return err
}

type projectCapabilityError struct {
	selected string
	err      error
}

func (e *projectCapabilityError) Error() string {
	if errors.Is(e.err, context.DeadlineExceeded) || errors.Is(e.err, context.Canceled) {
		return fmt.Sprintf("project binary %s could not complete the project command check: %v", e.selected, e.err)
	}
	return fmt.Sprintf("project binary %s does not support the project command; upgrade its owning package to a supporting release and update package.json and requires explicitly, then rerun (no global fallback): %v", e.selected, e.err)
}

func (e *projectCapabilityError) Unwrap() error { return e.err }

type projectProbeOutput struct {
	buffer   bytes.Buffer
	overflow bool
}

func (o *projectProbeOutput) Write(p []byte) (int, error) {
	remaining := (64 << 10) - o.buffer.Len()
	if len(p) > remaining {
		o.overflow = true
		_, _ = o.buffer.Write(p[:remaining])
	} else {
		_, _ = o.buffer.Write(p)
	}
	return len(p), nil
}

func projectExactPackagePin(pkg projectPackage, requires string) (string, error) {
	var pin string
	for _, declaration := range []string{pkg.Dependencies["agnostic-ai"], pkg.DevDependencies["agnostic-ai"]} {
		declaration = strings.TrimSpace(declaration)
		if !companionapp.StableRelease(declaration) {
			continue
		}
		if pin != "" && !versionsEqual(pin, declaration) {
			return "", fmt.Errorf("package.json declares conflicting exact agnostic-ai versions %s and %s; update the declarations explicitly", pin, declaration)
		}
		pin = declaration
	}
	if pin != "" && requires != "" {
		requirement, err := config.ParseRequirement(requires)
		if err != nil {
			return "", err
		}
		if allowed, _ := requirement.Allows(pin); !allowed {
			return "", fmt.Errorf("package.json pins agnostic-ai to %s, which conflicts with requires %s; update the declared pin, lockfile, or requires explicitly before bootstrap", pin, requires)
		}
	}
	return pin, nil
}

// projectUndeclaredMismatch is a binary outside the package's declared
// dependencies that does not satisfy requires. Bootstrap cannot replace it.
type projectUndeclaredMismatch struct{ selected, version, requires string }

func (e *projectUndeclaredMismatch) Error() string {
	return fmt.Sprintf("project binary %s is %s, but requires %s; replace it with a version that satisfies requires", e.selected, e.version, e.requires)
}

func projectDeclaresBinary(pkg projectPackage) bool {
	return pkg.Dependencies["agnostic-ai"] != "" || pkg.DevDependencies["agnostic-ai"] != ""
}

func projectInstallCommand(root string, pkg projectPackage) (*exec.Cmd, error) {
	if !projectDeclaresBinary(pkg) {
		return nil, errors.New("package.json must declare agnostic-ai before bootstrap can install it")
	}
	engines, err := pkg.devEngineManagers()
	if err != nil {
		return nil, err
	}
	locks := map[string]bool{
		"pnpm": projectfs.FileExists(filepath.Join(root, "pnpm-lock.yaml")),
		"npm":  projectfs.FileExists(filepath.Join(root, "package-lock.json")),
		"bun":  projectfs.FileExists(filepath.Join(root, "bun.lock")) || projectfs.FileExists(filepath.Join(root, "bun.lockb")),
	}
	manager, _, _ := strings.Cut(strings.TrimSpace(pkg.PackageManager), "@")
	if manager != "" && len(engines) > 0 && !slices.Contains(engines, manager) {
		return nil, fmt.Errorf("package.json declares packageManager %s but devEngines.packageManager %s; declare one package manager", manager, strings.Join(engines, ", "))
	}
	if manager == "" && len(engines) > 0 {
		manager = engines[0]
		for _, engine := range engines {
			if locks[engine] {
				manager = engine
				break
			}
		}
	}
	if manager == "" {
		for name, locked := range locks {
			if !locked {
				continue
			}
			if manager != "" {
				return nil, errors.New("declare packageManager as npm, pnpm, or bun, with its committed lockfile")
			}
			manager = name
		}
		if manager == "" {
			return nil, errors.New("declare packageManager as npm, pnpm, or bun, with its committed lockfile")
		}
	}
	var install string
	switch manager {
	case "pnpm":
		if !locks[manager] {
			return nil, errors.New("pnpm bootstrap requires pnpm-lock.yaml")
		}
		install = "pnpm install --frozen-lockfile"
	case "npm":
		if !locks[manager] {
			return nil, errors.New("npm bootstrap requires package-lock.json")
		}
		install = "npm ci"
	case "bun":
		if !locks[manager] {
			return nil, errors.New("bun bootstrap requires bun.lock")
		}
		install = "bun install --frozen-lockfile"
	default:
		return nil, fmt.Errorf("bootstrap supports npm, pnpm, and bun; run `%s install`, then `agnostic-ai project`", manager)
	}
	if runtime.GOOS == "windows" {
		return exec.Command("cmd.exe", "/d", "/s", "/c", install), nil
	}
	fields := strings.Fields(install)
	return exec.Command(fields[0], fields[1:]...), nil
}
