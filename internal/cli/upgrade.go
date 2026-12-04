package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// Repository + distribution coordinates. Kept as package-level constants
// so a fork or rename only touches this block.
const (
	repoOwner       = "Chemaclass"
	repoName        = "agnostic-ai"
	binaryName      = "agnostic-ai"
	tapPackage      = repoOwner + "/tap/" + repoName
	wingetPackage   = repoOwner + "." + repoName
	releasesHTMLURL = "https://github.com/" + repoOwner + "/" + repoName + "/releases"
	releasesBaseURL = releasesHTMLURL + "/download"
	// releasesLatestURL is the HTML endpoint, not api.github.com. The API
	// allows 60 unauthenticated requests per hour per IP, which shared
	// egress (CI runners, VPNs, an office) exhausts without anyone doing
	// anything wrong. This one 302s straight to the tag page and carries
	// no API rate limit.
	releasesLatestURL = releasesHTMLURL + "/latest"
	userAgent         = repoName + "-upgrade"
)

// installMethod identifies how the running agnostic-ai binary was
// installed. The detector inspects os.Executable() and matches against
// well-known path prefixes per platform.
type installMethod int

const (
	installUnknown installMethod = iota
	installHomebrew
	installGoInstall
	installScoop
	installWinget
	installNPM
	installBinary
)

// methodSpec carries the human-readable name and shell command for a
// given install method. Keeping name + command in one table avoids
// two parallel switches drifting out of sync.
type methodSpec struct {
	name    string
	command string
}

var methodSpecs = map[installMethod]methodSpec{
	installHomebrew:  {"homebrew", "brew update && brew upgrade --cask " + tapPackage},
	installGoInstall: {"go install", "go install github.com/chemaclass/" + repoName + "/cmd/" + binaryName + "@latest"},
	installScoop:     {"scoop", "scoop update " + repoName},
	installWinget:    {"winget", "winget upgrade " + wingetPackage},
	installNPM:       {"npm", "npm install -g " + repoName + "@latest"},
	installBinary:    {"binary", ""},
	installUnknown:   {"unknown", ""},
}

func (m installMethod) String() string {
	if s, ok := methodSpecs[m]; ok {
		return s.name
	}
	return "unknown"
}

func upgradeCommandFor(m installMethod) string {
	return methodSpecs[m].command
}

// upgradeInfo summarizes what `upgrade` knows about the current install.
//
//   - Path:     resolved executable path (symlinks evaluated).
//   - LinkPath: original `os.Executable()` path before symlink eval; lets
//     callers inspect the binstub itself (e.g. brew's `bin/agnostic-ai`
//     symlink) rather than its Caskroom target.
//   - Method:   detected install channel.
//   - Version:  build-time version of the running binary.
//   - Latest:   tag of the latest GitHub release, when reachable.
//   - Command:  shell command that would refresh the binary.
//   - Shadows:  other agnostic-ai binaries on PATH that beat or are beaten
//     by the current one; surfaces stale installs the user may want to
//     remove.
//   - Notes:    additional diagnostics for unknown installs or shadows.
type upgradeInfo struct {
	Path        string
	LinkPath    string
	Method      installMethod
	NPMPrefix   string
	Version     string
	Latest      string
	LatestError error
	Command     string
	Shadows     []string
	Notes       []string
}

func (info upgradeInfo) updatedCLIPath() string {
	if info.NPMPrefix != "" {
		return npmGlobalPlatformBinary(info.NPMPrefix)
	}
	return info.LinkPath
}

func newUpgradeCmd() *cobra.Command {
	return newUpgradeCmdWithDeps(defaultUpgradeDeps())
}

type upgradeDeps struct {
	expectedLatest string
	// quiet drops the status lines of an upgrade, as --quiet asks. Notes,
	// errors and the --check report still print.
	quiet     bool
	companion *upgradeCompanionDeps
	detect    func(string) (upgradeInfo, error)
	run       func(io.Writer, string) error
	install   func(io.Writer, string, string, string, *http.Client) error
}

func defaultUpgradeDeps() upgradeDeps {
	return upgradeDeps{detect: detectUpgrade, run: execShell, install: installReleaseBinary, companion: defaultUpgradeCompanionDeps()}
}

func newUpgradeCmdWithDeps(deps upgradeDeps) *cobra.Command {
	var (
		checkOnly        bool
		targetVersion    string
		confirmedRelease string
		reconcile        bool
		guided           bool
	)
	cmd := &cobra.Command{
		Use:     "upgrade",
		Aliases: []string{"update"},
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && releaseVersionRE.MatchString(args[0]) {
				return fmt.Errorf("unknown command %q for %q; did you mean --version %s?", args[0], cmd.CommandPath(), args[0])
			}
			return cobra.NoArgs(cmd, args)
		},
		Short: "Upgrade agnostic-ai or reconcile the project with the installed release.",
		Long: `upgrade detects how the running agnostic-ai binary was installed
(Homebrew, ` + "`go install`" + `, Scoop, winget, npm, or a raw prebuilt
binary) and upgrades it to the latest release. Package-manager installs
use their package manager. Standalone binaries on macOS and Linux are
downloaded, verified against release checksums and, when the GitHub CLI
(gh) is installed and logged in, against the release's build provenance,
then replaced in place. An installed companion is rebuilt through the updated
CLI and restarted if it was running. A companion update failure leaves the
CLI upgrade installed and gives a command to retry the companion update.

Pass --version to install one specific release instead of the latest,
which is how a project pinned to an older version gets there in one
command. Downgrades are allowed, and standalone binary installs only: a
package-manager install pins through its own package manager.

Pass --requires to raise this project's requires to the installed stable
release, keeping its form, update the schema URL, then sync. A minimum
stays a minimum and an exact release stays exact; a range becomes a
minimum. Existing local requires overrides are updated too. This mode
does not install a binary or change package dependencies.

Pass --check to show install details without changing anything. It
looks up the latest release online, waits up to 2 seconds, and prints
"Latest: unknown" with the reason when the lookup fails. --run is still
accepted for compatibility.`,
		Example: `  # Upgrade to the latest release
  agnostic-ai upgrade

  # Install the release this project pins, even an older one
  agnostic-ai upgrade --version v0.56.1

  # Adopt the installed release in this project after a package upgrade
  agnostic-ai upgrade --requires

  # Diagnose install location + PATH shadowing
  agnostic-ai upgrade --check`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if guided && !reconcile {
				return errs.Coded(errs.CodeFlagConflict, "--guided needs --requires")
			}
			if reconcile {
				for _, flag := range []string{"version", "check", "run"} {
					if cmd.Flags().Changed(flag) {
						return errs.Coded(errs.CodeFlagConflict, "--requires cannot be combined with --%s", flag)
					}
				}
				if guided {
					return runUpgradeRequiresGuided(outputFor(cmd))
				}
				return runUpgradeRequires(outputFor(cmd))
			}
			want := ""
			if cmd.Flags().Changed("version") {
				v, err := normalizeReleaseVersion(targetVersion)
				if err != nil {
					return errs.Coded(errs.CodeFlagConflict, "%w", err)
				}
				want = v
			}
			out := cmd.OutOrStdout()
			if confirmedRelease != "" && (checkOnly || want != "") {
				return errs.Coded(errs.CodeFlagConflict, "--companion-confirmed-release needs a latest-release upgrade")
			}
			run := deps
			run.expectedLatest = confirmedRelease
			run.quiet = outputFor(cmd).verbosity < levelDefault
			var update *companionUpdateResult
			if confirmedRelease != "" {
				update = beginCompanionUpdate("terminal", confirmedRelease, "upgrading")
			}
			err := runUpgradeWithDeps(out, checkOnly, want, cmd.Root().Version, run)
			update.finishTerminal(err)
			if run.expectedLatest != "" {
				if err != nil {
					_, _ = fmt.Fprintf(out, "Terminal update failed: %v\n", err)
				} else {
					_, _ = fmt.Fprintln(out, "Terminal update completed.")
				}
			}
			return err
		},
	}
	cmd.Flags().StringVar(&confirmedRelease, "companion-confirmed-release", "", "Internal: refuse to upgrade to a different release")
	_ = cmd.Flags().MarkHidden("companion-confirmed-release")
	cmd.Flags().Bool("run", false, "Run upgrade (now the default)")
	cmd.Flags().BoolVar(&checkOnly, "check", false, "Print install details and the latest release (looked up online) without changing anything")
	cmd.Flags().StringVar(&targetVersion, "version", "", "Install this release instead of the latest (e.g. v0.56.1)")
	cmd.Flags().BoolVar(&reconcile, "requires", false, "Raise project requires to the installed stable release, keeping its form, update the schema URL, then sync")
	cmd.Flags().BoolVar(&guided, "guided", false, "Internal: with --requires, raise requires only and skip sync, for the guided upgrade")
	_ = cmd.Flags().MarkHidden("guided")
	return cmd
}

// releaseVersionRE matches the release tags this repo publishes. The
// value is interpolated into a release asset URL, so anything else is
// refused here rather than downloaded as a 404 the user has to decode.
var releaseVersionRE = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// normalizeReleaseVersion validates a --version tag and returns it in the
// prefix-less form the release URL builder and version comparisons use.
func normalizeReleaseVersion(tag string) (string, error) {
	trimmed := strings.TrimSpace(tag)
	if !releaseVersionRE.MatchString(trimmed) {
		return "", fmt.Errorf("upgrade: %q is not a release version; pass one like v0.56.1 (see %s)", tag, releasesHTMLURL)
	}
	return strings.TrimPrefix(trimmed, "v"), nil
}

func runUpgrade(out io.Writer, checkOnly bool, currentVersion string) error {
	return runUpgradeWithDeps(out, checkOnly, "", currentVersion, defaultUpgradeDeps())
}

// runUpgradeWithDeps upgrades to the latest release, or to requestedVersion
// when the caller named one. A named version is already normalized and
// validated by normalizeReleaseVersion.
func runUpgradeWithDeps(out io.Writer, checkOnly bool, requestedVersion, currentVersion string, deps upgradeDeps) error {
	info, err := deps.detect(currentVersion)
	if err != nil {
		return err
	}
	if deps.expectedLatest != "" {
		latest, ok := stableReleaseVersion(info.Latest)
		if !ok {
			err := info.LatestError
			if err == nil {
				err = errNoPublishedRelease
			}
			return updateError("release-unconfirmed", fmt.Errorf("could not confirm release %s: %w", deps.expectedLatest, err))
		}
		if !stableRelease(info.Version) || latest != deps.expectedLatest || newerStableRelease(info.Version, latest) {
			return updateError("release-changed", fmt.Errorf("release changed since confirmation: approved %s, latest %s, installed %s", deps.expectedLatest, latest, info.Version))
		}
	}
	want := requestedVersion
	if want == "" {
		want = info.Latest
	}
	keepNewer := !checkOnly && requestedVersion == "" && info.Method == installBinary && aheadOfLatestStable(info.Version, info.Latest)
	willInstall := !checkOnly && !keepNewer && (want == "" || !versionsEqual(info.Version, want))
	var installed bool
	var companionErr error
	if willInstall && deps.companion != nil {
		installed, companionErr = deps.companion.installed()
	}
	if err := runDetectedUpgrade(out, checkOnly, keepNewer, requestedVersion, info, deps); err != nil {
		return err
	}
	if checkOnly || keepNewer || deps.companion == nil {
		return nil
	}
	if !willInstall {
		// A package manager may have upgraded the CLI outside this
		// command and left the companion behind.
		installed, companionErr = deps.companion.installed()
		if companionErr == nil && installed && (info.Path != "" || info.LinkPath != "") {
			companionErr = refreshCompanionForUpgrade(out, deps.quiet, info, info.Version, *deps.companion)
		}
		if companionErr != nil {
			return &companionUpgradeError{cause: companionErr, cliCurrent: true}
		}
		return nil
	}
	if companionErr == nil && installed {
		companionErr = refreshCompanionForUpgrade(out, deps.quiet, info, want, *deps.companion)
	}
	if notYet, ok := errors.AsType[cliNotYetPublished](companionErr); ok {
		return notYet
	}
	if companionErr != nil {
		return &companionUpgradeError{cause: companionErr}
	}
	return nil
}

func runDetectedUpgrade(out io.Writer, checkOnly, keepNewer bool, requestedVersion string, info upgradeInfo, deps upgradeDeps) error {
	// status takes the lines --quiet drops. The --check report is that
	// mode's whole job, so it prints either way.
	status := out
	if deps.quiet && !checkOnly {
		status = io.Discard
		printQuietUpgradeWarnings(out, info)
	} else {
		printUpgradeInfo(out, info, requestedVersion)
	}
	if checkOnly {
		if info.Method == installNPM && info.Command == "" {
			_, _ = fmt.Fprintln(out, "! "+npmUpgradeGuidance)
		}
		return nil
	}
	if requestedVersion != "" {
		return installRequestedVersion(out, status, info, requestedVersion, deps)
	}
	if info.Latest != "" && info.Version != "" && versionsEqual(info.Version, info.Latest) {
		_, _ = fmt.Fprintf(status, "\nAlready on latest (%s). No binary update needed.\n", info.Latest)
		printUpgradeRequiresHint(status, info.Version)
		return nil
	}
	if info.Method == installBinary {
		if info.Latest == "" {
			if info.LatestError != nil {
				return fmt.Errorf("upgrade: check latest release: %w", info.LatestError)
			}
			return errors.New("upgrade: latest release tag unavailable")
		}
		if err := requireLatestProvenance(info.Latest); err != nil {
			return err
		}
		if keepNewer {
			_, _ = fmt.Fprintf(status, "\nInstalled version %s is newer than the latest release (%s).\n", info.Version, info.Latest)
			return nil
		}
		if err := downloadRelease(out, status, info.Path, info.Latest, deps); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(status, "Upgraded %s to %s.\n", info.Path, info.Latest)
		return nil
	}
	if info.Command == "" {
		if info.Method == installNPM {
			return errors.New("upgrade: " + strings.TrimSuffix(npmUpgradeGuidance, "."))
		}
		return fmt.Errorf("upgrade: install method unknown; download a release from %s", releasesHTMLURL)
	}
	if info.Method == installHomebrew {
		if ok, hint := homebrewBinaryOK(info.LinkPath); !ok {
			return fmt.Errorf("upgrade: homebrew cask state is inconsistent.\n%s", hint)
		}
	}
	if info.NPMPrefix != "" {
		if err := runNPMUpgrade(out, info.NPMPrefix); err != nil {
			failure := fmt.Errorf("upgrade: install in npm prefix %s: %w", info.NPMPrefix, err)
			if missing, ok := errors.AsType[*exec.Error](err); ok && missing.Name == "npm" && errors.Is(err, exec.ErrNotFound) {
				return updateError("npm-not-started", failure)
			}
			return failure
		}
		return nil
	}
	_, _ = fmt.Fprintf(status, "\n→ %s\n", info.Command)
	if err := deps.run(out, info.Command); err != nil {
		failure := fmt.Errorf("upgrade: run %s: %w", info.Command, err)
		if exit, ok := errors.AsType[*exec.ExitError](err); errors.Is(err, exec.ErrNotFound) || ok && exit.ExitCode() == 127 {
			return updateError("package-manager-unavailable", failure)
		}
		return failure
	}
	return nil
}

// installRequestedVersion installs one named release. Unlike the latest
// path it allows a downgrade, which is the case that motivated the flag:
// a project pinned behind the installed CLI had no way back other than
// re-running the installer by hand. status takes the lines --quiet drops.
func installRequestedVersion(out, status io.Writer, info upgradeInfo, requestedVersion string, deps upgradeDeps) error {
	if info.Version != "" && versionsEqual(info.Version, requestedVersion) {
		_, _ = fmt.Fprintf(status, "\nAlready on %s. No binary install needed.\n", requestedVersion)
		printUpgradeRequiresHint(status, info.Version)
		return nil
	}
	if info.Method != installBinary {
		return fmt.Errorf("upgrade: --version needs a standalone binary install, and this one is %s; pin the version through %s itself, or install a standalone binary from %s",
			info.Method, info.Method, releasesHTMLURL)
	}
	if err := downloadRelease(out, status, info.Path, requestedVersion, deps); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(status, "Installed %s at %s.\n", requestedVersion, info.Path)
	return nil
}

// downloadRelease fetches one release archive and replaces the binary at
// path with it. The caller reports the outcome, since upgrading to latest
// and installing a named version say different things about the same work.
// The installer writes to out under --quiet too: it reports whether the
// build provenance was checked.
func downloadRelease(out, status io.Writer, path, version string, deps upgradeDeps) error {
	_, _ = fmt.Fprintf(status, "\nDownloading and installing %s...\n", version)
	if err := deps.install(out, path, version, releasesBaseURL, &http.Client{Timeout: time.Minute}); err != nil {
		return fmt.Errorf("upgrade: %w", err)
	}
	return nil
}

// homebrewBinaryOK verifies that the binstub path is a symlink owned by
// Homebrew. The cask post-install links `<brew>/bin/agnostic-ai` to a file
// inside `<brew>/Caskroom/agnostic-ai/<version>/`. If a regular file lives
// at the binstub path instead (e.g. a raw binary copied in before the cask
// existed), `brew upgrade --cask` refuses to overwrite it, reverts mid-run,
// and leaves the cask uninstalled while the orphan file remains. Catching
// that pre-flight gives the user a clear `rm + brew install --cask`
// remediation instead of a confusing brew error followed by a half-broken
// install.
func homebrewBinaryOK(linkPath string) (ok bool, hint string) {
	if linkPath == "" {
		return true, ""
	}
	info, err := os.Lstat(linkPath)
	if err != nil {
		return true, ""
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false, brewCollisionHint(linkPath, linkPath+" is a regular file, not a brew-owned symlink")
	}
	target, err := filepath.EvalSymlinks(linkPath)
	if err != nil {
		return false, brewCollisionHint(linkPath, fmt.Sprintf("%s is a dangling symlink: %v", linkPath, err))
	}
	t := filepath.ToSlash(target)
	if !strings.Contains(t, "/Caskroom/") && !strings.Contains(t, "/Cellar/") {
		return false, brewCollisionHint(linkPath, fmt.Sprintf("%s resolves to %s, outside the brew prefix", linkPath, target))
	}
	return true, ""
}

func brewCollisionHint(path, reason string) string {
	return fmt.Sprintf("%s.\n"+
		"`brew upgrade --cask` would fail and revert. Recover with:\n"+
		"  rm %s && brew install --cask %s",
		reason, path, tapPackage)
}

func detectUpgrade(currentVersion string) (upgradeInfo, error) {
	info, err := detectUpgradeInstallation(currentVersion)
	if err != nil {
		return upgradeInfo{}, err
	}
	if latest, err := fetchLatestRelease(2 * time.Second); err == nil {
		info.Latest = latest
	} else {
		info.LatestError = err
	}
	return info, nil
}

func detectUpgradeInstallation(currentVersion string) (upgradeInfo, error) {
	exe, err := os.Executable()
	if err != nil {
		return upgradeInfo{}, fmt.Errorf("locate executable: %w", err)
	}
	linkPath := exe
	resolved, err := filepath.EvalSymlinks(exe)
	if err == nil {
		exe = resolved
	}
	info := upgradeInfo{
		Path:     exe,
		LinkPath: linkPath,
		Method:   detectInstallMethod(exe),
		Version:  strings.TrimSpace(currentVersion),
	}
	info.Command = upgradeCommandFor(info.Method)
	if info.Method == installNPM {
		info.NPMPrefix = npmGlobalPrefix(exe)
		if info.NPMPrefix == "" {
			info.Command = ""
		}
	}
	info.Shadows = otherInstancesOnPATH(exe)
	if info.Method == installUnknown {
		info.Notes = append(info.Notes,
			"install location does not match Homebrew, $GOPATH/bin, or common binary dirs;",
			"download a release tarball: "+releasesHTMLURL)
	}
	if len(info.Shadows) > 0 {
		info.Notes = append(info.Notes,
			"another "+binaryName+" is on PATH. The shadowing binary may be an older",
			"install (e.g. go install + brew, or a stale /usr/local/bin copy). Remove it",
			"so `"+binaryName+" --version` resolves to the upgraded binary.")
	}
	return info, nil
}

// detectInstallMethod classifies an executable path. Homebrew layouts
// vary by platform: macOS Apple silicon under /opt/homebrew, Intel
// under /usr/local/Cellar, Linuxbrew under /home/linuxbrew/.linuxbrew.
// Casks land under Caskroom on macOS. Go installs land under $GOBIN
// (when set) or $GOPATH/bin (default $HOME/go/bin). Anything else is
// treated as a raw binary install.
func detectInstallMethod(exe string) installMethod {
	p := filepath.ToSlash(exe)
	// Backslashes are replaced explicitly, not via ToSlash, which is a no-op
	// off Windows: a Windows path reaching this code from a test or a WSL
	// mount must classify the same way. Casing is folded too, since these
	// path segments carry whatever the user typed (C:\Users\Me\Scoop\shims).
	lower := strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
	if strings.Contains(lower, "/node_modules/") {
		return installNPM
	}
	for _, marker := range homebrewMarkers {
		if strings.Contains(p, marker) {
			return installHomebrew
		}
	}
	for _, m := range pathMarkers {
		if strings.Contains(lower, m.marker) {
			return m.method
		}
	}
	if gobin := os.Getenv("GOBIN"); gobin != "" {
		if sameDir(filepath.Dir(exe), gobin) {
			return installGoInstall
		}
	}
	if gopath := os.Getenv("GOPATH"); gopath != "" {
		if sameDir(filepath.Dir(exe), filepath.Join(gopath, "bin")) {
			return installGoInstall
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if sameDir(filepath.Dir(exe), filepath.Join(home, "go", "bin")) {
			return installGoInstall
		}
	}
	if exe != "" {
		return installBinary
	}
	return installUnknown
}

// homebrewMarkers are substrings that identify a brew-managed executable
// path across macOS Intel, macOS Apple silicon, and Linuxbrew layouts.
var homebrewMarkers = []string{
	"/Cellar/",
	"/Caskroom/",
	"/opt/homebrew/",
	"/linuxbrew/",
	"/homebrew/",
}

// pathMarkers map a lowercased path fragment to the channel that owns it.
// Scoop keeps apps under <root>/apps and shims under <root>/shims; winget
// portable packages land under Microsoft/WinGet with a shim in its Links dir.
var pathMarkers = []struct {
	marker string
	method installMethod
}{
	{"/scoop/apps/", installScoop},
	{"/scoop/shims/", installScoop},
	{"/microsoft/winget/", installWinget},
}

// otherInstancesOnPATH returns absolute paths of every agnostic-ai
// binary that wins a PATH lookup ahead of the running one, so a
// non-empty result means `agnostic-ai` really does resolve to another
// copy. Paths are resolved through symlinks so a symlink and its
// target collapse to one entry.
//
// Order is the whole point. A copy sitting after the running binary
// never wins a lookup and shadows nothing, so it is not reported. This
// used to return every other copy: a Homebrew user with a stale
// ~/.local/bin file was told to delete it "so `agnostic-ai --version`
// resolves to the upgraded binary" when /opt/homebrew/bin came first
// and it already did.
//
// A running binary that is not on PATH at all stops nothing, so every
// copy found is reported: one of them is what the name resolves to.
func otherInstancesOnPATH(self string) []string {
	binFile := binaryName
	if runtime.GOOS == "windows" {
		binFile = binaryName + ".exe"
	}
	selfResolved, _ := filepath.EvalSymlinks(self)
	if selfResolved == "" {
		selfResolved = self
	}
	seen := map[string]bool{selfResolved: true}
	var out []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, binFile)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			resolved = candidate
		}
		if resolved == selfResolved {
			// Reached the running binary; anything further down PATH
			// loses the lookup to it.
			break
		}
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, candidate)
	}
	return out
}

func sameDir(a, b string) bool {
	ap, err := filepath.Abs(a)
	if err != nil {
		return false
	}
	bp, err := filepath.Abs(b)
	if err != nil {
		return false
	}
	return filepath.Clean(ap) == filepath.Clean(bp)
}

// Resolution failures the user can act on, kept as sentinels so callers
// and tests can tell "GitHub throttled us" from "there is no release".
var (
	errReleaseRateLimited = errors.New("github is rate limiting this network; wait a minute and retry, or pin a version")
	errNoPublishedRelease = errors.New("no published release found")
)

// fetchLatestRelease resolves the tag of the latest published release.
// Best-effort: a network failure returns an error and the caller proceeds
// without a "Latest" hint.
func fetchLatestRelease(timeout time.Duration) (string, error) {
	return fetchLatestReleaseFrom(releasesLatestURL, timeout)
}

// fetchLatestReleaseFrom is the testable form of fetchLatestRelease. It
// accepts an explicit URL so tests can point at an httptest.Server.
//
// The tag is the Location header of a single 302, so the redirect is
// deliberately not followed: the page behind it is a few hundred kilobytes
// of HTML, and the default client would fetch all of it to tell us
// something we already have. A User-Agent is set because GitHub answers
// unidentified clients with 403 under load.
func fetchLatestReleaseFrom(url string, timeout time.Duration) (string, error) {
	client := &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusTooManyRequests:
		return "", fmt.Errorf("%s: %w", url, errReleaseRateLimited)
	case resp.StatusCode == http.StatusNotFound:
		return "", fmt.Errorf("%s: %w", url, errNoPublishedRelease)
	case resp.StatusCode < 300 || resp.StatusCode > 399:
		return "", fmt.Errorf("%s: unexpected response %s", url, resp.Status)
	}

	tag := tagFromReleaseLocation(resp.Header.Get("Location"))
	if tag == "" {
		return "", fmt.Errorf("%s: %w", url, errNoPublishedRelease)
	}
	return tag, nil
}

// tagFromReleaseLocation pulls the tag out of a /releases/tag/<tag>
// redirect target, in the prefix-less form version comparisons use. It
// returns "" for any location that is not a tag page, which is what a
// repository with no releases redirects to.
func tagFromReleaseLocation(location string) string {
	const marker = "/releases/tag/"
	i := strings.LastIndex(location, marker)
	if i < 0 {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(location[i+len(marker):]), "v")
}

func versionsEqual(a, b string) bool {
	return strings.TrimPrefix(strings.TrimSpace(a), "v") == strings.TrimPrefix(strings.TrimSpace(b), "v")
}

func execShell(out io.Writer, command string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell.exe", "-NoProfile", "-Command", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	return runUpgradeCommand(out, cmd)
}

func runUpgradeCommand(out io.Writer, cmd *exec.Cmd) error {
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// printUpgradeInfo renders the install summary. requested is the version
// named by --version, printed next to the detected ones so the three
// read together, and empty on the plain latest path.
func printUpgradeInfo(out io.Writer, info upgradeInfo, requested string) {
	_, _ = fmt.Fprintf(out, "Install method: %s\n", info.Method)
	_, _ = fmt.Fprintf(out, "Binary:         %s\n", info.Path)
	if info.NPMPrefix != "" {
		_, _ = fmt.Fprintf(out, "npm prefix:     %s\n", info.NPMPrefix)
	}
	if info.Version != "" {
		_, _ = fmt.Fprintf(out, "Installed:      %s\n", info.Version)
	}
	switch {
	case info.Latest != "":
		_, _ = fmt.Fprintf(out, "Latest:         %s\n", info.Latest)
	case info.LatestError != nil:
		// Not silence: an unresolved tag on a throttled network reads as
		// "up to date" otherwise.
		_, _ = fmt.Fprintf(out, "Latest:         unknown (%v)\n", info.LatestError)
	}
	if requested != "" {
		_, _ = fmt.Fprintf(out, "Requested:      %s\n", requested)
	}
	if len(info.Shadows) > 0 {
		_, _ = fmt.Fprintf(out, "PATH shadows:\n")
		for _, s := range info.Shadows {
			_, _ = fmt.Fprintf(out, "  - %s\n", s)
		}
	}
	printUpgradeNotes(out, info)
}

// printQuietUpgradeWarnings prints what --quiet keeps of the report: the
// facts a user needs to judge the run. A release lookup that failed
// reads as "up to date" otherwise, and the note about a copy that wins
// on PATH is no use without the path of that copy.
func printQuietUpgradeWarnings(out io.Writer, info upgradeInfo) {
	if info.Latest == "" && info.LatestError != nil {
		_, _ = fmt.Fprintf(out, "! Latest release unknown (%v)\n", info.LatestError)
	}
	for _, s := range info.Shadows {
		_, _ = fmt.Fprintf(out, "! PATH shadow: %s\n", s)
	}
	printUpgradeNotes(out, info)
}

// printUpgradeNotes prints the warnings about this install, which --quiet
// keeps.
func printUpgradeNotes(out io.Writer, info upgradeInfo) {
	for _, n := range info.Notes {
		_, _ = fmt.Fprintf(out, "! %s\n", n)
	}
}
