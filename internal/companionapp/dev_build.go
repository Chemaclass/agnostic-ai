package companionapp

import (
	"regexp"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

const (
	devBuildName        = "dev"
	devCommitLength     = 7
	sourceCommitTimeout = 5 * time.Second
)

// pseudoCommitRE matches the commit Go puts at the end of the version of
// a module fetched at an untagged commit.
var pseudoCommitRE = regexp.MustCompile(`[-.]\d{14}-([0-9a-f]{12})$`)

// DevBuild names the running agnostic-ai, such as dev-4804ee2, when it is
// not a published release, and is empty for a release. Any other build
// still reports the last release's version.
func DevBuild() string {
	return devBuildOf(buildModuleVersion(), buildRevision())
}

func devBuildOf(module, revision string) string {
	// The release hook can leave the tagged tree dirty, which stamps
	// vX.Y.Z+dirty on a published release.
	module, _, _ = strings.Cut(module, "+")
	if ValidReleaseVersion(module) {
		return ""
	}
	if revision == "" {
		if m := pseudoCommitRE.FindStringSubmatch(module); m != nil {
			revision = m[1]
		}
	}
	return devBuildAt(revision)
}

func devBuildAt(revision string) string {
	if revision == "" {
		return devBuildName
	}
	return devBuildName + "-" + revision[:min(len(revision), devCommitLength)]
}

// devBuildFrom names a build from the checkout folder source, whose
// commit can differ from the one of the running agnostic-ai.
func devBuildFrom(source string) string {
	revision, _ := gitquery.RunWithin(source, sourceCommitTimeout, nil, true, "rev-parse", "HEAD")
	return devBuildAt(strings.TrimSpace(revision))
}
