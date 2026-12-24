package companionapp

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/buildstamp"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestNewCompanionBuild_NamesTheCommitOfTheSourceItBuilds(t *testing.T) {
	testutil.HideUserGitSettings(t)
	if got, want := newCompanionBuild("1.2.3", "").devBuild, buildstamp.DevBuild(); got != want {
		t.Errorf("without a source devBuild = %q, want the running build's %q", got, want)
	}
	if got := newCompanionBuild("1.2.3", t.TempDir()).devBuild; got != "dev" {
		t.Errorf("a source outside Git: devBuild = %q, want dev", got)
	}

	checkout := t.TempDir()
	testutil.RunGit(t, checkout, "init", "-q")
	testutil.RunGit(t, checkout, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
	head, err := exec.Command("git", "-C", checkout, "rev-parse", "--short=7", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	build := newCompanionBuild("1.2.3", checkout)
	if want := "dev-" + strings.TrimSpace(string(head)); build.devBuild != want || build.source != checkout {
		t.Errorf("devBuild = %q from %q, want %q from %q", build.devBuild, build.source, want, checkout)
	}
}

func TestCompanionBuild_TellsOnlyADevelopmentBuildWhatItIs(t *testing.T) {
	build := companionBuild{goos: "darwin", version: "1.2.3", revision: "abc123", devBuild: "dev-abc123", into: "/staging"}
	if args, _ := build.goArgs(); !strings.Contains(strings.Join(args, " "), "-X main.version=1.2.3 -X main.devBuild=dev-abc123") {
		t.Errorf("args = %q", args)
	}
	build.devBuild = ""
	if args, _ := build.goArgs(); strings.Contains(strings.Join(args, " "), "devBuild") {
		t.Errorf("a release build is marked: %q", args)
	}
}
