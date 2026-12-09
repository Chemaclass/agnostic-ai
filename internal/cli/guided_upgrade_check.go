package cli

import (
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

var reportedVersionRE = regexp.MustCompile(`^v?((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*))(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func aheadOfLatestStable(installed, latest string) bool {
	match := reportedVersionRE.FindStringSubmatch(strings.TrimSpace(installed))
	// Any prerelease of the latest stable release's version sorts below it.
	return match != nil && companionapp.NewerStableRelease(match[1], strings.TrimSpace(latest))
}
