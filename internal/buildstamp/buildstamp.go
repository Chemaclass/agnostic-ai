// Package buildstamp reads what Go recorded about the running build: the
// version of a tagged commit, or the commit of any other build. Such a
// build still prints the last release as its version.
package buildstamp

import (
	"regexp"
	"runtime/debug"
	"strings"
)

const (
	devName      = "dev"
	commitLength = 7
)

// taggedBuildRE matches a tag with build metadata and no pre-release
// part. The release hook's go mod tidy can leave the tagged tree dirty,
// which stamps vX.Y.Z+dirty; that binary is still release X.Y.Z. A
// pseudo-version carries a pre-release part, so it does not match.
var taggedBuildRE = regexp.MustCompile(`^(v\d+\.\d+\.\d+)\+[0-9A-Za-z.-]+$`)

// pseudoVersionRE matches the version Go gives an untagged commit, and
// holds that commit.
var pseudoVersionRE = regexp.MustCompile(`[-.]\d{14}-([0-9a-f]{12})(\+[0-9A-Za-z.-]+)?$`)

// Version is the version Go stamped on the running build: vX.Y.Z for a
// tagged commit, a pseudo-version for another one, (devel) for go run.
func Version() string {
	return versionOf(debug.ReadBuildInfo())
}

func versionOf(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return ""
	}
	if m := taggedBuildRE.FindStringSubmatch(info.Main.Version); m != nil {
		return m[1]
	}
	return info.Main.Version
}

// Revision is the commit the running build was made from; empty when the
// build does not record one.
func Revision() string {
	return revisionOf(debug.ReadBuildInfo())
}

func revisionOf(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return setting.Value
		}
	}
	return ""
}

// DevBuild names the running build, such as dev-4804ee2, when it is not a
// published release, and is empty for a release.
func DevBuild() string {
	return devBuildOf(debug.ReadBuildInfo())
}

func devBuildOf(info *debug.BuildInfo, ok bool) string {
	version, revision := versionOf(info, ok), revisionOf(info, ok)
	pseudo := pseudoVersionRE.FindStringSubmatch(version)
	if pseudo == nil && strings.HasPrefix(version, "v") {
		return ""
	}
	// go install of a commit records it only in the pseudo-version.
	if pseudo != nil && revision == "" {
		revision = pseudo[1]
	}
	return DevBuildAt(revision)
}

// DevBuildAt names a development build of revision, which can be empty.
func DevBuildAt(revision string) string {
	if revision == "" {
		return devName
	}
	return devName + "-" + revision[:min(len(revision), commitLength)]
}
