package companionapp

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDevBuildOf_NamesOnlyABuildThatIsNoRelease(t *testing.T) {
	const commit = "4804ee2ef7a81fe335dd0778a3ec1ca03412cc63"
	for name, tc := range map[string]struct{ module, revision, want string }{
		"release":                      {"v0.106.0", commit, ""},
		"release with a dirty tree":    {"v0.106.0+dirty", commit, ""},
		"release candidate":            {"v0.107.0-rc.1", commit, ""},
		"commit past a tag":            {"v0.106.1-0.20261224080828-4804ee2ef7a8", commit, "dev-4804ee2"},
		"dirty commit past a tag":      {"v0.106.1-0.20261224080828-4804ee2ef7a8+dirty", commit, "dev-4804ee2"},
		"commit past a candidate":      {"v0.107.0-rc.1.0.20261224080828-4804ee2ef7a8", "", "dev-4804ee2"},
		"go install of a commit":       {"v0.106.1-0.20261224080828-4804ee2ef7a8", "", "dev-4804ee2"},
		"commit with no tag before it": {"v0.0.0-20261224080828-4804ee2ef7a8", "", "dev-4804ee2"},
		"go run":                       {"(devel)", "", "dev"},
		"no build information":         {"", "", "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := devBuildOf(tc.module, tc.revision); got != tc.want {
				t.Errorf("devBuildOf(%q, %q) = %q, want %q", tc.module, tc.revision, got, tc.want)
			}
		})
	}
}

func TestDevBuildFrom_NamesTheCommitOfTheCheckout(t *testing.T) {
	checkout, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	if got := devBuildFrom(checkout); !regexp.MustCompile(`^dev-[0-9a-f]{7}$`).MatchString(got) {
		t.Errorf("devBuildFrom(checkout) = %q", got)
	}
	if got := devBuildFrom(t.TempDir()); got != "dev" {
		t.Errorf("devBuildFrom outside Git = %q, want dev", got)
	}
}

func TestCompanionBuild_TellsTheCompanionItIsADevelopmentBuild(t *testing.T) {
	build := companionBuild{goos: "darwin", version: "1.2.3", revision: "abc123", devBuild: "dev-abc123", into: "/staging"}
	if args, _ := build.goArgs(); !strings.Contains(strings.Join(args, " "), "-X main.version=1.2.3 -X main.devBuild=dev-abc123") {
		t.Errorf("args = %q", args)
	}
	build.devBuild = ""
	if args, _ := build.goArgs(); strings.Contains(strings.Join(args, " "), "devBuild") {
		t.Errorf("a release build is marked: %q", args)
	}
}
