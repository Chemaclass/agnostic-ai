package companionapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/buildstamp"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/preview"
)

// The companion sets this for an upgrade whose output is kept in its update log.
const envCompanionUpdate = "AGNOSTIC_AI_COMPANION_UPDATE"

const sourceCommitTimeout = 5 * time.Second

// companionBuild is one build of the companion for this machine.
type companionBuild struct {
	goos string
	// version is this agnostic-ai's release, which the companion is built for.
	version string
	// devBuild names a build that is no release; empty for a release.
	devBuild string
	// source is a checkout's companion folder to build from; empty builds
	// the commit this agnostic-ai came from, fetched by Go.
	source string
	// revision is that commit.
	revision string
	// module is the version Go stamped on this agnostic-ai.
	module string
	// into is the folder the built program is written to.
	into string
}

// newCompanionBuild is the build for this machine from the checkout folder
// source, or with none, from the commit this agnostic-ai came from.
func newCompanionBuild(version, source string) companionBuild {
	build := companionBuild{
		goos:     runtime.GOOS,
		version:  version,
		devBuild: buildstamp.DevBuild(),
		source:   source,
		revision: buildstamp.Revision(),
		module:   buildstamp.Version(),
	}
	if source != "" {
		head, _ := gitquery.RunWithin(source, sourceCommitTimeout, nil, true, "rev-parse", "HEAD")
		build.devBuild = buildstamp.DevBuildAt(strings.TrimSpace(head))
	}
	return build
}

// goArgs are the arguments of the Go command that builds b, and the
// folder to run it in.
func (b companionBuild) goArgs() (args []string, dir string) {
	linker := "-s -w -X main.version=" + b.version
	if b.devBuild != "" {
		linker += " -X main.devBuild=" + b.devBuild
	}
	if b.goos == "windows" {
		// A windowed program: Windows opens no console for it.
		linker += " -H windowsgui"
	}
	flags := []string{"-v", "-tags", companionTags, "-trimpath", "-ldflags", linker}
	if b.source != "" {
		return append(append([]string{"build"}, flags...), "-o", filepath.Join(b.into, companionProgramName(b.goos)), "."), b.source
	}
	return append(append([]string{"install"}, flags...), companionModule+"@"+b.revision), ""
}

// goEnv is the environment of that command: this one's, with C turned
// on where the companion needs it and the result sent to b.into.
func (b companionBuild) goEnv(base []string) []string {
	env := append([]string(nil), base...)
	if b.goos != "windows" {
		env = append(env, "CGO_ENABLED=1")
	}
	if b.source == "" {
		env = append(env, "GOBIN="+b.into)
	}
	return env
}

// buildProgress turns the Go command's output into one line that says
// how far the build is, and keeps the last lines for a failure.
type buildProgress struct {
	out io.Writer
	// live rewrites one line in place; otherwise only steps are printed.
	live bool

	fetched, compiled int
	last              []string
}

// maxBuildTail is how many of the Go command's last lines a failed build shows.
const maxBuildTail = 30

func (p *buildProgress) line(text string) {
	p.last = append(p.last, text)
	if len(p.last) > maxBuildTail {
		p.last = p.last[1:]
	}
	switch {
	case strings.HasPrefix(text, "go: downloading "):
		p.fetched++
	case text != "" && !strings.ContainsAny(text, " \t:"):
		// With -v, Go prints the path of each package it compiles.
		p.compiled++
	default:
		return
	}
	if p.live {
		_, _ = fmt.Fprintf(p.out, "\r  %d modules fetched, %d packages compiled", p.fetched, p.compiled)
	}
}

func (p *buildProgress) done() {
	if p.live {
		_, _ = fmt.Fprintln(p.out)
		return
	}
	_, _ = fmt.Fprintf(p.out, "  %d modules fetched, %d packages compiled\n", p.fetched, p.compiled)
}

// downloads reports whether b can be the released companion rather than
// a build: on macOS, for an agnostic-ai built from that release's tag.
// A build of any other commit still reports the last release's version,
// so only the version Go stamped from the tag tells them apart.
func (b companionBuild) downloads() bool {
	return b.goos == "darwin" && b.source == "" && releaseVersionRE.MatchString(b.version) && b.module == "v"+b.version
}

// installCompanion puts the companion in place: on macOS the one the
// release ships, otherwise one built here. On macOS, loginEntries are
// where a bare program an earlier install left kept its start at login.
func installCompanion(ctx context.Context, out io.Writer, live bool, tools companionTools, dir string, build companionBuild, loginEntries []string) (err error) {
	ctx = trackTerminalCompanionInstall(ctx)
	defer func() {
		if err != nil {
			trackedCompanionUpdate(ctx).finish(err)
		}
	}()
	if _, known := companionNeeds[build.goos]; !known {
		return fmt.Errorf("the companion does not build on %s", build.goos)
	}
	if build.goos == "darwin" && tools.macOS != nil {
		if version := tools.macOS(); macOSTooOld(version) {
			return fmt.Errorf("the companion needs macOS %d or later, and this Mac runs macOS %s", companionMinMacOS, version)
		}
	}
	if err := os.MkdirAll(companionFolder(dir), 0o700); err != nil {
		return fmt.Errorf("install the companion: %w", err)
	}
	// Held until the staging folder, which can hold the earlier app, is gone.
	unlock, err := lockCompanionFolder(companionFolder(dir))
	if err != nil {
		return err
	}
	defer unlock()
	staging, err := stageCompanion(dir)
	if err != nil {
		return err
	}
	keepStaging := false
	defer func() {
		if !keepStaging {
			_ = os.RemoveAll(staging)
		}
	}()
	build.into = filepath.Join(staging, "companion")
	if err := os.MkdirAll(build.into, 0o700); err != nil {
		return fmt.Errorf("install the companion: %w", err)
	}

	built, err := obtainCompanion(ctx, out, live, tools, build)
	if err != nil {
		return err
	}
	target := companionFile(dir, build.goos)
	artifact := built
	place := func() error { return tools.rename(built, target) }
	var restore func() error
	// earlier is where the swap moves an earlier app, the one restore puts back.
	earlier := ""
	if build.goos == "darwin" {
		app := filepath.Join(staging, companionAppName+".app")
		if err := assembleCompanionApp(ctx, tools, dir, built, app, build.version); err != nil {
			return err
		}
		target = companionBundle(dir)
		artifact = app
		place = func() error { return replaceCompanionApp(tools.rename, app, target, staging) }
		restore = func() error { return restoreCompanionApp(tools.rename, app, target, staging) }
		earlier = filepath.Join(staging, companionAsideName)
	}
	// An interrupt stops here, before anything installed changes. Past
	// this point the install finishes, so a stopped companion starts again.
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the install was interrupted and changed nothing: %w", err)
	}
	ctx = context.WithoutCancel(ctx)
	installed, found, err := Installed(dir, build.goos)
	if err != nil {
		return err
	}
	legacy, err := installedLegacyCompanions(dir, build.goos)
	if err != nil {
		return err
	}
	login, err := readRenamedCompanionLogin(tools, dir, build.goos, loginEntries)
	if err != nil {
		return err
	}
	if login.runValue.unknownApproval {
		_, _ = fmt.Fprintln(out, "! Windows reports a startup approval this install does not recognize for the earlier companion, so start at login stays off. Turn it on again in the companion if you want it.")
	}
	if len(legacy) > 0 || len(login.entries) > 0 || login.runValue.remove != nil {
		if !found {
			installed = ""
		}
		keepStaging, err = migrateRenamedCompanion(ctx, out, tools, dir, build, installed, artifact, target, staging, legacy, login)
		return err
	}
	if !found {
		if err := place(); err != nil {
			return fmt.Errorf("install the companion: %w", err)
		}
		if err := recordCompanionInstall(dir, build.revision); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "✓ Installed %s\n", target)
		addToAppMenu(out, tools.menuEntry, target)
		_, _ = fmt.Fprintln(out, "Start it with: agnostic-ai companion")
		return nil
	}
	keepStaging, err = replaceInstalledCompanion(ctx, out, tools, dir, build, installed, target, earlier, place, restore, loginEntries)
	return err
}

// stageCompanion clears old build folders and makes the staging folder
// a new program is written to. The program is moved into place at the
// end, so a failure leaves the installed one alone.
func stageCompanion(dir string) (staging string, err error) {
	if err := removeBuildFolders(dir, time.Now().Add(-companionBuildAge)); err != nil {
		return "", fmt.Errorf("install the companion: %w", err)
	}
	if err := os.MkdirAll(companionFolder(dir), 0o700); err != nil {
		return "", fmt.Errorf("install the companion: %w", err)
	}
	staging, err = os.MkdirTemp(dir, companionBuildPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("install the companion: %w", err)
	}
	return staging, nil
}

// obtainCompanion downloads the released companion when build can be
// one, and builds it otherwise.
func obtainCompanion(ctx context.Context, out io.Writer, live bool, tools companionTools, build companionBuild) (built string, err error) {
	if tools.download != nil && build.downloads() {
		_, _ = fmt.Fprintf(out, "Downloading the companion for agnostic-ai %s.\n", build.version)
		built, err = tools.download(ctx, out, build.version, build.into)
		switch {
		case errors.Is(err, errNoPrebuiltCompanion):
			_, _ = fmt.Fprintln(out, "! This release ships no built companion for this Mac, so it is built here.")
		case errors.Is(err, errProvenanceFailed) && os.Getenv(VerifyAttestationEnv) != "1":
			return "", fmt.Errorf("download the companion: %w. If gh failed rather than the archive, %s=0 installs it on the checksum alone", err, VerifyAttestationEnv)
		case err != nil:
			// A download that does not verify is never replaced by a build.
			return "", fmt.Errorf("download the companion: %w", err)
		default:
			_, _ = fmt.Fprintln(out, "✓ Downloaded and verified the companion")
		}
	}
	if built == "" {
		return buildCompanion(ctx, out, live, tools, build)
	}
	return built, nil
}

// replaceInstalledCompanion puts the new companion over the installed
// one: it stops a running one, places the new one, and starts it again.
// keepStaging reports that the staging folder holds the only copy of the
// app place could not put back. restore, when set, puts the earlier app
// back after the new one fails to start.
func replaceInstalledCompanion(ctx context.Context, out io.Writer, tools companionTools, dir string, build companionBuild, installed, target, earlier string, place, restore func() error, loginEntries []string) (keepStaging bool, err error) {
	update := trackedCompanionUpdate(ctx)
	update.write("restarting", "running")
	// Windows does not replace the file of a program that runs.
	ran, err := endCompanion(ctx, tools, installed)
	alone := err == nil
	switch {
	case err != nil && ran:
		// It still runs, as far as anyone can tell. A start now would only open its list.
		return false, err
	case err != nil:
		_, _ = fmt.Fprintf(out, "! Could not tell whether a companion runs (%v). If one does, end it and start it again.\n", err)
	case ran:
		_, _ = fmt.Fprintln(out, "✓ Stopped the running companion")
	}
	err = whileHeld(tools, place)
	if _, ok := errors.AsType[companionKeptAside](err); ok {
		keepStaging = true
	}
	// A failure to record the install after the swap still lets a new
	// companion that does not start be swapped back.
	swapped := err == nil
	if err != nil {
		err = fmt.Errorf("install the companion: %w", err)
	} else {
		_, _ = fmt.Fprintf(out, "✓ Installed %s\n", target)
		installed = companionFile(dir, build.goos)
		if build.goos == "darwin" {
			err = leaveBareCompanion(ctx, out, tools, bareCompanionFile(dir), installed, loginEntries, alone)
		}
		if err == nil {
			err = recordCompanionInstall(dir, build.revision)
		}
		addToAppMenu(out, tools.menuEntry, installed)
	}
	if !ran {
		if err == nil {
			_, _ = fmt.Fprintln(out, "Start it with: agnostic-ai companion")
		}
		return keepStaging, err
	}
	// A companion that ran is started again whatever happened since: the
	// one that is installed now, old or new. Write a failure before starting
	// it, so a companion that opens immediately can read the result.
	if err != nil {
		outcome := "install-failed"
		if keepStaging {
			outcome = "restore-failed"
		}
		update.write("restarting", outcome)
	}
	if err != nil && os.Getenv(envCompanionUpdate) != "" {
		_, _ = fmt.Fprintf(out, "Could not install the updated companion: %v\n", err)
	}
	start := func() error { return startInstalledCompanion(tools, installed) }
	// Without an earlier app to put back, a slow new one is better left running.
	if _, statErr := os.Stat(earlier); !swapped || restore == nil || statErr != nil {
		if startErr := start(); startErr != nil {
			if !keepStaging {
				update.write("restarting", "updated-app-start-failed")
			}
			return keepStaging, errors.Join(err, startErr)
		}
	} else if startErr := launchUpdatedCompanion(ctx, out, tools, installed, start); startErr != nil {
		kept, restartErr := restartEarlierInstalledCompanion(out, tools, dir, installed, restore, startErr, update)
		return kept, errors.Join(err, restartErr)
	}
	if err == nil {
		_, _ = fmt.Fprintln(out, "✓ Started it again")
	}
	return keepStaging, err
}

// The updated companion counts as started once the process list shows it
// companionSettleTries times in a row, within companionStartTries looks.
// open reports only that macOS accepted the launch, so an app that quits
// while it opens its windows would otherwise pass.
const (
	companionStartPause  = 500 * time.Millisecond
	companionStartTries  = 30
	companionSettleTries = 6
)

// launchUpdatedCompanion starts the updated companion with start and waits
// until it stays up. It first waits up to companionStartTries looks for a
// companion still listed to leave the list, so that one is not taken for
// the new one. One that does not stay up is asked to quit, in case it is
// only slow, so the earlier one can take its place.
func launchUpdatedCompanion(ctx context.Context, out io.Writer, tools companionTools, program string, start func() error) error {
	for range companionStartTries {
		if listed, err := tools.running(ctx, program); err != nil || !listed {
			break
		}
		tools.pause(companionStartPause)
	}
	if err := start(); err != nil {
		return err
	}
	err := companionStaysUp(ctx, out, tools, program)
	if err != nil {
		_, _ = endCompanion(ctx, tools, program)
	}
	return err
}

// companionStaysUp waits until the process list shows program for a few
// looks in a row. When the list cannot be read it warns and keeps the
// new companion, as before this check existed.
func companionStaysUp(ctx context.Context, out io.Writer, tools companionTools, program string) error {
	seen := 0
	for try := 1; ; try++ {
		tools.pause(companionStartPause)
		running, err := tools.running(ctx, program)
		switch {
		case err != nil:
			_, _ = fmt.Fprintf(out, "! Could not check that the updated companion stays open (%v).\n", err)
			return nil
		case running:
			seen++
			if seen == companionSettleTries {
				return nil
			}
		case seen > 0:
			return errors.New("the updated companion quit right after it started")
		case try >= companionStartTries:
			return fmt.Errorf("the updated companion did not start within %s", companionStartPause*companionStartTries)
		}
	}
}

// restartEarlierInstalledCompanion puts the earlier app back after the new
// one failed to start, and starts it. The CLI upgrade that came first stays.
// The companion reads these lines from its update log.
func restartEarlierInstalledCompanion(out io.Writer, tools companionTools, dir, installed string, restore func() error, startErr error, update *UpdateResult) (keepStaging bool, err error) {
	_, _ = fmt.Fprintln(out, "Could not start the updated companion.")
	if restoreErr := restore(); errors.Is(restoreErr, errNoEarlierCompanion) {
		update.write("restarting", "updated-app-start-failed")
		return false, startErr
	} else if restoreErr != nil {
		_, kept := errors.AsType[companionKeptAside](restoreErr)
		_, _ = fmt.Fprintf(out, "Could not restore the earlier companion. %v\n", restoreErr)
		update.write("restarting", "restore-failed")
		return kept, errors.Join(startErr, restoreErr)
	}
	_, _ = fmt.Fprintln(out, "Restored the earlier companion.")
	// The recorded commit names the new build, not the earlier app.
	_ = recordCompanionInstall(dir, "")
	if os.Getenv(envCompanionUpdate) != "" {
		_, _ = fmt.Fprintf(out, "Could not install the updated companion: %v\n", startErr)
	}
	update.write("restarting", "updated-app-restored")
	if again := startInstalledCompanion(tools, installed); again != nil {
		_, _ = fmt.Fprintln(out, "Could not start the earlier companion.")
		update.write("restarting", "earlier-app-start-failed")
		return false, errors.Join(startErr, fmt.Errorf("the earlier companion: %w", again))
	}
	_, _ = fmt.Fprintln(out, "Started the earlier companion.")
	return false, startErr
}

// buildCompanion builds the companion into build.into and returns the program.
func buildCompanion(ctx context.Context, out io.Writer, live bool, tools companionTools, build companionBuild) (string, error) {
	_, _ = fmt.Fprintf(out, "Building the companion for agnostic-ai %s on this machine.\n", build.version)
	var missing []companionNeed
	for _, need := range companionNeeds[build.goos] {
		// Without its check program a need cannot be told apart from met.
		if checkerMissing(missing, need.check[0]) {
			continue
		}
		if !tools.succeeds(ctx, need.check[0], need.check[1:]...) {
			missing = append(missing, need)
			continue
		}
		_, _ = fmt.Fprintf(out, "✓ %s found\n", need.what)
	}
	if len(missing) > 0 {
		return "", missingNeedsError(ctx, tools, missing)
	}
	if build.source == "" && build.revision == "" {
		return "", errors.New("this agnostic-ai does not record the commit it was built from, so it cannot fetch the companion's source; pass --source with the companion folder of an agnostic-ai checkout")
	}
	if build.source != "" {
		if err := checkCompanionSource(build.source); err != nil {
			return "", err
		}
	}
	_, _ = fmt.Fprintln(out, "→ Fetching and compiling. The first build takes a few minutes.")
	progress := &buildProgress{out: out, live: live}
	args, runIn := build.goArgs()
	buildErr := tools.build(ctx, runIn, build.goEnv(os.Environ()), progress.line, args...)
	progress.done()
	if buildErr != nil {
		return "", fmt.Errorf("the build failed (%w):\n%s", buildErr, strings.Join(progress.last, "\n"))
	}
	return builtCompanion(build)
}

// checkerMissing reports whether one of missing is program itself.
func checkerMissing(missing []companionNeed, program string) bool {
	for _, need := range missing {
		if need.what == program {
			return true
		}
	}
	return false
}

// missingNeedsError names every need the machine lacks and how to meet
// them, with one install command for this machine's package manager.
func missingNeedsError(ctx context.Context, tools companionTools, missing []companionNeed) error {
	var whats, fixes []string
	var packaged []companionNeed
	for _, need := range missing {
		whats = append(whats, need.what)
		if need.packages == nil {
			fixes = append(fixes, need.fix)
		} else {
			packaged = append(packaged, need)
		}
	}
	if len(packaged) > 0 {
		fixes = append(fixes, packagesFix(ctx, tools, packaged))
	}
	return fmt.Errorf("the companion needs %s to build. %s, then run this again", preview.AndList(whats), strings.Join(fixes, ". "))
}

func packagesFix(ctx context.Context, tools companionTools, needs []companionNeed) string {
	for _, manager := range linuxPackageManagers {
		if tools.succeeds(ctx, manager.name, "--version") {
			return "Run: " + manager.installCommand(needs)
		}
	}
	if len(needs) == 1 {
		return needs[0].fix
	}
	return "Install them (" + installLines(needs) + ")"
}

// whileHeld runs change again for a while when it fails. A program that
// just ended can keep its file a moment longer on Windows.
func whileHeld(tools companionTools, change func() error) error {
	for try := 0; ; try++ {
		err := change()
		if err == nil || try == companionStopTries {
			return err
		}
		tools.pause(companionStopPause)
	}
}

func startInstalledCompanion(tools companionTools, installed string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the agnostic-ai binary: %w", err)
	}
	if err := tools.start(installed, append(os.Environ(), "AGNOSTIC_AI_BIN="+self)); err != nil {
		return fmt.Errorf("start the companion: %w", err)
	}
	return nil
}

// builtCompanion finds the program the build wrote. `go install` names
// it after the module's folder; `go build -o` uses the name it was given.
func builtCompanion(build companionBuild) (string, error) {
	candidates := []string{filepath.Join(build.into, companionProgramName(build.goos)), filepath.Join(build.into, "companion"), filepath.Join(build.into, "companion.exe")}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", errors.New("the build finished without writing the companion")
}

// recordCompanionInstall records where this agnostic-ai is and the commit
// it was built from, empty when the build does not record one.
func recordCompanionInstall(dir, revision string) error {
	if err := recordCompanionCommand(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, companionRevisionFile)
	if revision == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("record the agnostic-ai commit: %w", err)
		}
		return nil
	}
	if err := os.WriteFile(path, []byte(revision+"\n"), 0o600); err != nil {
		return fmt.Errorf("record the agnostic-ai commit: %w", err)
	}
	return nil
}

// recordCompanionCommand writes down where this agnostic-ai is, for the companion to find it.
func recordCompanionCommand(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the agnostic-ai binary: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("record the agnostic-ai binary: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, companionCommandFile), []byte(self+"\n"), 0o600); err != nil {
		return fmt.Errorf("record the agnostic-ai binary: %w", err)
	}
	return nil
}

// checkCompanionSource refuses a --source folder that is not the
// companion module: the build installs whatever module it finds, so
// another Go module there would replace the companion. A folder with no
// go.mod, or one naming another module, is a flag mistake; one that
// cannot be read keeps its cause.
func checkCompanionSource(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return errs.Coded(errs.CodeFlagConflict, "--source %s is not the companion folder of an agnostic-ai checkout: %w", dir, err)
	case err != nil:
		return fmt.Errorf("--source %s: %w", dir, err)
	}
	if module := goModulePath(data); module != companionModule {
		return errs.Coded(errs.CodeFlagConflict, "--source %s holds module %q, not the companion module %q; pass the companion folder of an agnostic-ai checkout", dir, module, companionModule)
	}
	return nil
}

// goModulePath returns the path the module directive of a go.mod names,
// or "" when it has none.
func goModulePath(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "module" {
			continue
		}
		if path, err := strconv.Unquote(fields[1]); err == nil {
			return path
		}
		return fields[1]
	}
	return ""
}
