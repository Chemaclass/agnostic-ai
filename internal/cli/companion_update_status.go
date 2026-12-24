package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

// companionUpdateStatus is what a terminal-installed companion reads to
// offer an update: the companion and this CLI share one version.
type companionUpdateStatus struct {
	Installed string `json:"installed"`
	Latest    string `json:"latest"`
	Method    string `json:"method"`
	Command   string `json:"command,omitempty"`
	// OneClick says agnostic-ai upgrade knows how to upgrade this install.
	OneClick bool `json:"oneClick"`
	// ConfirmsRelease says upgrade can refuse a release that differs from the one accepted in the companion.
	ConfirmsRelease bool `json:"confirmsRelease"`
	// Image says checksums.txt of a newer latest release lists this Mac's companion disk image.
	Image bool `json:"image"`
	// ImageError says why checksums.txt could not tell whether it lists the disk image.
	ImageError string `json:"imageError,omitempty"`
}

type companionImage = companionapp.Image

func companionUpdateStatusOf(info upgradeInfo, image companionImage) (companionUpdateStatus, error) {
	if info.Latest == "" {
		if info.LatestError != nil {
			return companionUpdateStatus{}, fmt.Errorf("check latest release: %w", info.LatestError)
		}
		return companionUpdateStatus{}, errors.New("check latest release: no published release")
	}
	latest, ok := companionapp.StableReleaseVersion(info.Latest)
	if !ok {
		return companionUpdateStatus{}, fmt.Errorf("check latest release: %q is not a stable release", info.Latest)
	}
	oneClick := info.Method != installUnknown && (info.Method != installBinary || companionapp.StandalonePlatformError(runtime.GOOS) == nil)
	command := info.Command
	switch {
	case info.Method == installNPM:
		oneClick = info.NPMPrefix != ""
		command = ""
		if oneClick {
			command = npmUpgradeStatusCommand(info.Path)
		}
	case info.Method == installBinary && runtime.GOOS == "windows":
		command = windowsInstallerCommand(info.Path)
	}
	status := companionUpdateStatus{Installed: info.Version, Latest: latest, Method: info.Method.String(), Command: command, OneClick: oneClick, ConfirmsRelease: true, Image: image.Listed}
	if image.Err != nil {
		status.ImageError = image.Err.Error()
	}
	return status, nil
}

// windowsInstallerCommand updates the command at path, then the companion.
// It names the folder: without it the installer would put a second copy in
// its default one.
func windowsInstallerCommand(path string) string {
	return "& ([scriptblock]::Create((irm " + companionapp.WindowsInstallerURL + "))) -InstallDir " + powerShellWord(filepath.Dir(path)) +
		"; & " + powerShellWord(path) + " companion install"
}

func writeCompanionUpdateStatus(out io.Writer, info upgradeInfo, image companionImage) error {
	status, err := companionUpdateStatusOf(info, image)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(status)
}

// detectCompanionUpdate is what update-status reports: the install, and
// the latest release from the shared update cache.
func detectCompanionUpdate(current string, refresh bool) (upgradeInfo, companionImage, error) {
	info, err := detectUpgradeInstallation(current)
	if err != nil {
		return upgradeInfo{}, companionImage{}, err
	}
	path, err := companionapp.UpgradeCachePath()
	if err != nil {
		return upgradeInfo{}, companionImage{}, err
	}
	var image func(string) (bool, error)
	// A terminal companion only needs the latest release. Keep image
	// checks enabled for direct update-status calls.
	if runtime.GOOS == "darwin" && os.Getenv("AGNOSTIC_AI_COMPANION_SKIP_IMAGE") != "1" {
		image = companionapp.ImageListed
	}
	keepImageOffer := os.Getenv("AGNOSTIC_AI_COMPANION_KEEP_IMAGE_OFFER") == "1"
	latest, found, err := companionapp.LatestAt(path, info.Version, time.Now(), refresh, keepImageOffer, companionapp.FetchUpgradeOffer, image)
	info.Latest = latest
	if latest == "" {
		info.LatestError = err
	}
	return info, found, nil
}

// companionKeptLine is the last line of update-status when this run could
// not ask for the latest release: what the last successful check found. It
// is "" after a check that answered.
func companionKeptLine(latest string, found companionImage) string {
	switch {
	case !found.KeptAfterFailure:
		return ""
	case found.CheckedAt.IsZero():
		return "This check failed. The last successful check found " + latest + " as the latest release."
	}
	return "This check failed. The last successful check, on " + found.CheckedAt.Local().Format(time.DateOnly) + ", found " + latest + " as the latest release."
}

func companionUpdateStatusCommand(detect func(string, bool) (upgradeInfo, companionImage, error)) *cobra.Command {
	var asJSON, refresh bool
	cmd := &cobra.Command{
		Use:   "update-status",
		Short: "Show the installed and latest stable release, and how to upgrade.",
		Long: `Show the installed and latest stable release, and how to upgrade.

The companion reads it with --json to offer an update. The answer is kept
for up to a day in the update cache agnostic-ai upgrade shares, and a failed
check keeps the last one; --refresh asks GitHub now.

Without --json, the last line reads "Up to date." when the installed release
is the latest or newer, and says how to upgrade otherwise. When the check
failed, it names the release the last successful check found instead.`,
		Example: `  agnostic-ai companion update-status --json`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, image, err := detect(cmd.Root().Version, refresh)
			if err != nil {
				return err
			}
			if asJSON {
				return writeCompanionUpdateStatus(cmd.OutOrStdout(), info, image)
			}
			status, err := companionUpdateStatusOf(info, image)
			if err != nil {
				return err
			}
			guidance := "Upgrade with: agnostic-ai upgrade"
			switch {
			case info.Method == installNPM && status.Command == "":
				guidance = npmUpgradeGuidance
			case info.Method == installNPM, info.Method == installBinary && status.Command != "":
				guidance = "Upgrade with: " + status.Command
			}
			// A dev or pre-release build keeps the guidance: nothing says it is current.
			// So does an npm install that could not be verified: that failure must show.
			unverified := info.Method == installNPM && status.Command == ""
			// A kept answer gives no verdict: neither an upgrade nor "Up to date.".
			switch kept := companionKeptLine(status.Latest, image); {
			case kept != "" && unverified:
				guidance += "\n" + kept
			case kept != "":
				guidance = kept
			case !unverified && companionapp.StableRelease(status.Installed) && !companionapp.NewerStableRelease(status.Latest, status.Installed):
				guidance = "Up to date."
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Installed: %s\nLatest: %s\nInstalled with: %s\n%s\n", status.Installed, status.Latest, status.Method, guidance)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print one JSON object: installed, latest, method, command, oneClick, confirmsRelease, image, imageError")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "Ask GitHub now instead of using an answer from the last 24 hours")
	return cmd
}
