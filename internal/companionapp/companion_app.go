package companionapp

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// UpdateFromMenu is how a person updates a CLI bundled in the companion
// app, which refuses agnostic-ai upgrade.
const UpdateFromMenu = "use Check for updates in the companion circle's right-click menu to update the app and its bundled CLI together"

// BundledApp returns the companion app that holds the CLI at path, when it is one.
func BundledApp(path string) (string, bool) {
	return companionAppForCommand(path)
}

func companionAppForCommand(path string) (string, bool) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	resources := filepath.Dir(path)
	contents := filepath.Dir(resources)
	app := filepath.Dir(contents)
	return app, filepath.Base(path) == BinaryName && filepath.Base(resources) == "Resources" && filepath.Base(contents) == "Contents" && filepath.Ext(app) == ".app"
}

func resolvedCompanionApp(app string) (string, error) {
	if err := checkCompanionAppFlag(app); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(app)
	if errors.Is(err, fs.ErrNotExist) {
		return "", missingCompanionApp{path: app}
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", app, err)
	}
	return resolved, nil
}

// checkCompanionAppFlag refuses an --app value that is no absolute .app
// path, before anything is looked up.
func checkCompanionAppFlag(app string) error {
	if !filepath.IsAbs(app) || filepath.Ext(app) != ".app" {
		return errs.Coded(errs.CodeFlagConflict, "%s: expected an absolute app path", app)
	}
	return nil
}

// checkCompanionUpdateFlags refuses an --app or --version update-app
// cannot take, before anything is looked up.
func checkCompanionUpdateFlags(app, version string) error {
	if err := checkCompanionAppFlag(app); err != nil {
		return err
	}
	if _, ok := StableReleaseVersion(version); !ok {
		return errs.Coded(errs.CodeFlagConflict, "update %s: version %q is not a stable release; use X.Y.Z, such as 1.4.0", missingCompanionApp{path: app}.shown(), version)
	}
	return nil
}

// missingCompanionApp is an app path with nothing at it.
type missingCompanionApp struct{ path string }

func (m missingCompanionApp) Error() string { return "no companion app at " + m.shown() }

func (missingCompanionApp) Unwrap() error { return fs.ErrNotExist }

// shown is the path, quoted when it holds a control character.
func (m missingCompanionApp) shown() string {
	if strings.ContainsFunc(m.path, unicode.IsControl) {
		return strconv.Quote(m.path)
	}
	return m.path
}

type companionAppLayout struct {
	path       string
	executable string
}

func (a companionAppLayout) programAt(app string) string {
	return filepath.Join(app, "Contents", "MacOS", a.executable)
}

func knownCompanionExecutable(name string) bool {
	return name == companionName || name == legacyCompanionName
}

func downloadableCompanionApp(app string) (companionAppLayout, error) {
	app, err := resolvedCompanionApp(app)
	if err != nil {
		return companionAppLayout{}, err
	}
	return readCompanionAppLayout(app)
}

func readCompanionAppLayout(app string) (companionAppLayout, error) {
	root, err := os.OpenRoot(app)
	if err != nil {
		return companionAppLayout{}, err
	}
	defer func() { _ = root.Close() }()
	plist := filepath.Join("Contents", "Info.plist")
	info, err := root.Lstat(plist)
	if err != nil {
		return companionAppLayout{}, fmt.Errorf("%s: %w", filepath.Join(app, plist), err)
	}
	const maxPlistSize = 64 << 10
	if !info.Mode().IsRegular() || info.Size() > maxPlistSize {
		return companionAppLayout{}, fmt.Errorf("%s: expected a regular Info.plist up to %d bytes", filepath.Join(app, plist), maxPlistSize)
	}
	file, err := root.Open(plist)
	if err != nil {
		return companionAppLayout{}, fmt.Errorf("%s: %w", filepath.Join(app, plist), err)
	}
	defer func() { _ = file.Close() }()
	executable, err := readCompanionExecutable(io.LimitReader(file, maxPlistSize))
	if err != nil {
		return companionAppLayout{}, fmt.Errorf("parse %s: %w", filepath.Join(app, plist), err)
	}
	for _, part := range []string{filepath.Join("Contents", "MacOS", executable), filepath.Join("Contents", "Resources", BinaryName)} {
		info, err := root.Lstat(part)
		if err != nil {
			return companionAppLayout{}, fmt.Errorf("%s: %w", filepath.Join(app, part), err)
		}
		if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return companionAppLayout{}, fmt.Errorf("%s: expected an executable file", filepath.Join(app, part))
		}
	}
	return companionAppLayout{path: app, executable: executable}, nil
}

func readCompanionExecutable(info io.Reader) (string, error) {
	var plist struct {
		XMLName xml.Name `xml:"plist"`
		Dict    struct {
			Fields []struct {
				XMLName xml.Name
				Text    string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"dict"`
	}
	if err := xml.NewDecoder(info).Decode(&plist); err != nil {
		return "", err
	}
	values := map[string]string{}
	fields := plist.Dict.Fields
	if len(fields)%2 != 0 {
		return "", errors.New("expected a value for each bundle property")
	}
	for i := 0; i < len(fields); i += 2 {
		key, value := fields[i], fields[i+1]
		if key.XMLName.Local != "key" {
			return "", errors.New("expected a key in the bundle properties")
		}
		if key.Text != "CFBundleIdentifier" && key.Text != "CFBundleExecutable" {
			continue
		}
		if _, duplicate := values[key.Text]; duplicate || value.XMLName.Local != "string" {
			return "", fmt.Errorf("expected exactly one string for %s", key.Text)
		}
		values[key.Text] = value.Text
	}
	if values["CFBundleIdentifier"] != companionBundleID {
		return "", fmt.Errorf("expected bundle identifier %s", companionBundleID)
	}
	executable := values["CFBundleExecutable"]
	if !knownCompanionExecutable(executable) {
		return "", fmt.Errorf("unrecognized Companion executable %q", executable)
	}
	return executable, nil
}

// onReadOnlyDisk says the app runs from its mounted disk image, or from
// the read-only copy macOS opens of an app that was not moved yet. Tests
// replace it.
var onReadOnlyDisk = func(app string) bool {
	return errors.Is(atomicfile.CheckCreate(app), syscall.EROFS)
}

// linksIntoGoneCompanion says target links to the command of a companion
// app that is gone, such as one on an ejected disk image.
func linksIntoGoneCompanion(target string) bool {
	command, err := os.Readlink(target)
	if err != nil {
		return false
	}
	_, err = os.Stat(target)
	ours := filepath.Join("/", companionAppName+".app", "Contents", "Resources", BinaryName)
	return errors.Is(err, fs.ErrNotExist) && strings.HasSuffix(command, ours)
}

func installCompanionCommand(out io.Writer, app string, folders []string, lookPath func(string) (string, error)) error {
	layout, err := downloadableCompanionApp(app)
	if err != nil {
		return err
	}
	if onReadOnlyDisk(layout.path) {
		return errors.New("the app runs from its disk image, and its command would go away with it. Move the app to Applications, open it from there, then install the command line tool")
	}
	source := filepath.Join(layout.path, "Contents", "Resources", BinaryName)
	if existing, err := lookPath(BinaryName); err == nil {
		resolved, _ := filepath.EvalSymlinks(existing)
		if resolved == source {
			_, err = fmt.Fprintf(out, "The command is already installed at %s\n", existing)
			return err
		}
		return fmt.Errorf("%s already supplies agnostic-ai; keep updating it through its install method", existing)
	}
	var failures []error
	for _, folder := range folders {
		target := filepath.Join(folder, BinaryName)
		if existing, err := os.Readlink(target); err == nil && existing == source {
			_, err = fmt.Fprintf(out, "The command is already installed at %s\n", target)
			return err
		}
		if linksIntoGoneCompanion(target) {
			if err := os.Remove(target); err != nil {
				failures = append(failures, err)
				continue
			}
		}
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("%s already exists; it was left unchanged", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s: %w", target, err)
		}
		if err := os.MkdirAll(folder, 0755); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", folder, err))
			continue
		}
		if err := os.Symlink(source, target); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", target, err))
			continue
		}
		_, err := fmt.Fprintf(out, "Installed the command at %s\nAdd %s to PATH if your terminal cannot find agnostic-ai.\n", target, folder)
		return err
	}
	return fmt.Errorf("install command line tool: %w", errors.Join(failures...))
}

type companionAppDeps struct {
	prepare func(context.Context, io.Writer, string, string) (string, error)
	// sameSigner refuses a built app that does not meet the installed app's designated requirement.
	sameSigner func(ctx context.Context, installed, built string) error
	// runBuilt executes the built app's binaries, so it runs only after sameSigner accepts the app.
	runBuilt func(ctx context.Context, built companionAppLayout, version string) error
	start    func(string) error
}

// errInstalledUnpinned is an installed app whose signature names no
// certificate, such as one signed ad hoc, so no update can match it.
var errInstalledUnpinned = errors.New("the app that runs is not signed with a project certificate")

// pinnedRequirement is the explicit designated requirement `codesign -d -r-`
// printed, when it pins a certificate. An ad hoc app prints an implicit
// "# designated => cdhash H..." line instead.
func pinnedRequirement(output string) (string, bool) {
	for line := range strings.Lines(output) {
		if requirement, ok := strings.CutPrefix(strings.TrimSpace(line), "designated => "); ok && strings.Contains(requirement, "certificate leaf = H\"") {
			return requirement, true
		}
	}
	return "", false
}

// sameCompanionSigner checks built against the requirement the installed app
// was signed with: the bundle identifier and the pinned project certificate.
// It needs no gh, and stops a replaced release file unless the key leaked too.
func sameCompanionSigner(ctx context.Context, installed, built string) error {
	output, err := exec.CommandContext(ctx, "codesign", "-d", "-r-", installed).Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			err = withWhatItSaid(err, exit.Stderr)
		}
		return fmt.Errorf("codesign: read the requirement of %s: %w", installed, err)
	}
	requirement, ok := pinnedRequirement(string(output))
	if !ok {
		return fmt.Errorf("%s: %w", installed, errInstalledUnpinned)
	}
	return runCompanionAppTool(ctx, "codesign", "--verify", "--deep", "--strict", "-R="+requirement, built)
}

// applicationsFolder is the one all accounts of a Mac share, which only
// administrators can change. Tests replace it.
var applicationsFolder = "/Applications"

func updateCompanionApp(ctx context.Context, out io.Writer, app, version string, tools companionTools, deps companionAppDeps) (err error) {
	// Both flags are checked before the app is looked at, so a bad
	// version is named whether or not the app is there.
	if err := checkCompanionUpdateFlags(app, version); err != nil {
		return err
	}
	version, _ = StableReleaseVersion(version)
	update := BeginUpdate("app", version, "downloading")
	defer func() { update.finish(err) }()
	ctx = trackCompanionUpdate(ctx, update)
	resolved, err := resolvedCompanionApp(app)
	if err != nil {
		return err
	}
	app = resolved
	unlock, err := lockCompanionFolder(filepath.Dir(app))
	if err != nil {
		return err
	}
	defer unlock()
	installed, err := readCompanionAppLayout(app)
	if err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(app), ".companion-update-")
	if errors.Is(err, fs.ErrPermission) && filealias.IsBelow(applicationsFolder, app) {
		return UpdateError("app-needs-administrator", fmt.Errorf("%s: this account cannot change it (%w). An administrator has to install the new version from the release page", app, err))
	}
	if err != nil {
		return UpdateError("app-location-unwritable", fmt.Errorf("%s cannot be updated where it is (%w). Move the app to Applications, open it from there, then update", app, err))
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(staging)
		}
	}()
	// Older companions also use these lines as update steps.
	_, _ = fmt.Fprintf(out, "Downloading agnostic-ai %s.\n", version)
	built, err := deps.prepare(ctx, out, version, staging)
	if err != nil {
		return fmt.Errorf("prepare %s: %w", app, err)
	}
	update.write("verifying", "running")
	candidate, err := downloadableCompanionApp(built)
	if err != nil {
		return fmt.Errorf("prepare %s: %w", app, err)
	}
	built = candidate.path
	if rel, ok := filealias.PathBelow(staging, built); !ok || rel == "." {
		return fmt.Errorf("%s: expected the downloaded app inside %s", built, staging)
	}
	if err := deps.sameSigner(ctx, app, built); errors.Is(err, errInstalledUnpinned) {
		return UpdateError("installed-signer-unpinned", fmt.Errorf("%w. Download the new disk image by hand once", err))
	} else if err != nil {
		return UpdateError("signer-mismatch", fmt.Errorf("%s is not signed by this project: %w", built, err))
	}
	if err := deps.runBuilt(ctx, candidate, version); err != nil {
		return fmt.Errorf("prepare %s: %w", app, err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("update %s: %w", app, err)
	}
	ctx = context.WithoutCancel(ctx)
	update.write("restarting", "running")
	_, _ = fmt.Fprintln(out, "Restarting the companion.")
	if _, err := endCompanion(ctx, tools, installed.programAt(app)); err != nil {
		return err
	}
	aside := filepath.Join(staging, companionAsideName)
	if err := replaceCompanionApp(tools.rename, built, app, staging); err != nil {
		_, _ = fmt.Fprintln(out, "Could not replace the companion app.")
		if _, kept := errors.AsType[companionKeptAside](err); kept {
			keep = true
			update.write("restarting", "restore-failed")
			_, _ = fmt.Fprintf(out, "Could not restore the earlier companion. %v\n", err)
			return err
		}
		update.write("restarting", "replacement-kept")
		restartErr := restartEarlierCompanion(out, app, deps.start)
		if restartErr != nil {
			update.write("restarting", "earlier-app-start-failed")
		}
		return errors.Join(fmt.Errorf("replace %s: %w", app, err), restartErr)
	}
	_, _ = fmt.Fprintln(out, "Swapped the companion app.")
	if err := launchUpdatedCompanion(ctx, out, tools, candidate.programAt(app), func() error { return deps.start(app) }); err != nil {
		launchErr := fmt.Errorf("start %s: %w", app, err)
		_, _ = fmt.Fprintln(out, "Could not start the updated companion.")
		// Move the failed app out of the way before putting the original back.
		restoreErr := tools.rename(app, built)
		if restoreErr == nil {
			restoreErr = tools.rename(aside, app)
		}
		if restoreErr != nil {
			keep = true
			kept := companionKeptAside{err: errors.Join(launchErr, restoreErr), aside: aside, installed: app}
			update.write("restarting", "restore-failed")
			_, _ = fmt.Fprintf(out, "Could not restore the earlier companion. %v\n", kept)
			return kept
		}
		_, _ = fmt.Fprintln(out, "Restored the earlier companion.")
		update.write("restarting", "updated-app-restored")
		restartErr := restartEarlierCompanion(out, app, deps.start)
		if restartErr != nil {
			update.write("restarting", "earlier-app-start-failed")
		}
		return errors.Join(launchErr, restartErr)
	}
	// Only mark completion once the new app stays up.
	update.write("restarting", "success")
	_, _ = fmt.Fprintln(out, "Replaced the companion app.")
	_, err = fmt.Fprintf(out, "Updated %s to %s and started it again.\n", app, version)
	return err
}

func restartEarlierCompanion(out io.Writer, app string, start func(string) error) error {
	if err := start(app); err != nil {
		_, _ = fmt.Fprintln(out, "Could not start the earlier companion.")
		return fmt.Errorf("start the earlier companion at %s: %w", app, err)
	}
	_, _ = fmt.Fprintln(out, "Started the earlier companion.")
	return nil
}

func prepareCompanionApp(ctx context.Context, out io.Writer, version, staging string) (string, error) {
	arch := machineArch()
	program, data, err := downloadVerifiedCompanionAsset(ctx, out, &http.Client{Timeout: companionDownloadWait}, ReleasesBaseURL, version, arch, "dmg", ghProvenance)
	if err != nil {
		return "", err
	}
	trackedCompanionUpdate(ctx).write("verifying", "running")
	_, _ = fmt.Fprintln(out, "Checking the downloaded app.")
	image := filepath.Join(staging, companionAsset(program, arch, "dmg"))
	if err := os.WriteFile(image, data, 0600); err != nil {
		return "", fmt.Errorf("%s: %w", image, err)
	}
	mount := filepath.Join(staging, "mount")
	if err := os.Mkdir(mount, 0700); err != nil {
		return "", fmt.Errorf("%s: %w", mount, err)
	}
	if err := runCompanionAppTool(ctx, "hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mount, image); err != nil {
		return "", err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = runCompanionAppTool(cleanup, "hdiutil", "detach", mount)
	}()
	name := companionAppName
	if program == legacyCompanionName {
		name = legacyCompanionAppName
	}
	app := filepath.Join(staging, name+".app")
	if err := runCompanionAppTool(ctx, "ditto", filepath.Join(mount, name+".app"), app); err != nil {
		return "", err
	}
	if err := runCompanionAppTool(ctx, "codesign", "--verify", "--deep", "--strict", app); err != nil {
		return "", UpdateError("signature-invalid", err)
	}
	return app, nil
}

func runBuiltCompanionApp(ctx context.Context, layout companionAppLayout, version string) error {
	if err := verifyReleaseBinary(ctx, filepath.Join(layout.path, "Contents", "Resources", BinaryName), version); err != nil {
		return err
	}
	got, err := BuiltFor(ctx, layout.programAt(layout.path))
	if err != nil {
		return err
	}
	if got != version {
		return UpdateError("version-mismatch", fmt.Errorf("%s: companion version %q, expected %s", layout.path, got, version))
	}
	return nil
}

func runCompanionAppTool(ctx context.Context, name string, args ...string) error {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", name, withWhatItSaid(err, output))
	}
	return nil
}

// companionCommandFolders is where install-command links the command, in
// order: /usr/local/bin when path names it as written, then ~/.local/bin.
func companionCommandFolders(home, path string) []string {
	folders := []string{filepath.Join(home, ".local", "bin")}
	if slices.ContainsFunc(filepath.SplitList(path), namesUsrLocalBin) {
		folders = append([]string{"/usr/local/bin"}, folders...)
	}
	return folders
}

// namesUsrLocalBin says a PATH entry is /usr/local/bin, allowing "."
// parts and extra slashes. An entry with ".." never matches: the shell
// cannot follow it through a missing folder.
func namesUsrLocalBin(entry string) bool {
	if !strings.HasPrefix(entry, "/") {
		return false
	}
	parts := strings.FieldsFunc(entry, func(r rune) bool { return r == '/' })
	parts = slices.DeleteFunc(parts, func(part string) bool { return part == "." })
	return slices.Equal(parts, []string{"usr", "local", "bin"})
}

func companionAppCommands(tools companionTools) []*cobra.Command {
	var installApp, updateApp, version string
	install := &cobra.Command{Use: "install-command", Short: "Link the app's bundled command into PATH.", Long: `Link the app's bundled command into PATH.

macOS only. The disk image app runs it to install its command line tool.
It links the agnostic-ai inside the app into /usr/local/bin when PATH has
that folder, and into ~/.local/bin otherwise or when that link fails.
It changes nothing when the app runs from its disk image, when
another agnostic-ai is already on PATH, or when the folder already
holds a file of that name. A link to an app that is gone is replaced.`, Example: `  agnostic-ai companion install-command --app "/Applications/Agnostic Companion.app"`, Args: cobra.NoArgs, PreRunE: func(*cobra.Command, []string) error {
		return checkCompanionAppFlag(installApp)
	}, RunE: func(cmd *cobra.Command, _ []string) error {
		if runtime.GOOS != "darwin" {
			return fmt.Errorf("install command from %s: supported on macOS only", installApp)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("find home folder: %w", err)
		}
		return installCompanionCommand(cmd.OutOrStdout(), installApp, companionCommandFolders(home, os.Getenv("PATH")), exec.LookPath)
	}}
	install.Flags().StringVar(&installApp, "app", "", "Absolute path of the companion app.")
	_ = install.MarkFlagRequired("app")
	update := &cobra.Command{
		Use:   "update-app",
		Short: "Download and replace the companion app and its bundled command.",
		Long: `Download and replace the companion app and its bundled command.

The release is checked before anything changes. Then update-app quits the running companion,
replaces the app, and starts it again.

macOS only. The disk image app runs it to update itself.`,
		Example: `  agnostic-ai companion update-app --app "/Applications/Agnostic Companion.app" --version 1.4.0`,
		Args:    cobra.NoArgs,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(*cobra.Command, []string) error {
			return checkCompanionUpdateFlags(updateApp, version)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if runtime.GOOS != "darwin" {
				return fmt.Errorf("update %s: supported on macOS only", updateApp)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), companionDownloadWait)
			defer cancel()
			return updateCompanionApp(ctx, cmd.OutOrStdout(), updateApp, version, tools, companionAppDeps{prepare: prepareCompanionApp, sameSigner: sameCompanionSigner, runBuilt: runBuiltCompanionApp, start: func(app string) error { return runCompanionAppTool(context.Background(), "open", "-a", app) }})
		},
	}
	update.Flags().StringVar(&updateApp, "app", "", "Absolute path of the companion app.")
	update.Flags().StringVar(&version, "version", "", "Stable release to install, as X.Y.Z.")
	_ = update.MarkFlagRequired("app")
	_ = update.MarkFlagRequired("version")
	return []*cobra.Command{install, update}
}
