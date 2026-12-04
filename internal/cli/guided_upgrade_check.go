package cli

import (
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

func stableRelease(version string) bool {
	return companionapp.StableRelease(version)
}

func stableReleaseVersion(version string) (string, bool) {
	return companionapp.StableReleaseVersion(version)
}

func newerStableRelease(latest, current string) bool {
	return companionapp.NewerStableRelease(latest, current)
}

var reportedVersionRE = regexp.MustCompile(`^v?((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*))(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func aheadOfLatestStable(installed, latest string) bool {
	match := reportedVersionRE.FindStringSubmatch(strings.TrimSpace(installed))
	// Any prerelease of the latest stable release's version sorts below it.
	return match != nil && newerStableRelease(match[1], strings.TrimSpace(latest))
}
