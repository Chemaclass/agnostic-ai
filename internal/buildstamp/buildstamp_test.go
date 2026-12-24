package buildstamp

import (
	"runtime/debug"
	"testing"
)

func TestBuildStamp_TellsAReleaseFromAnyOtherBuild(t *testing.T) {
	t.Parallel()
	const (
		commit = "4804ee2ef7a81fe335dd0778a3ec1ca03412cc63"
		short  = "4804ee2ef7a8"
		pseudo = "v0.106.1-0.20261224080828-" + short
	)
	for name, tc := range map[string]struct{ stamped, vcs, version, revision, devBuild string }{
		"release":                       {"v0.106.0", commit, "v0.106.0", commit, ""},
		"release the tidy hook dirtied": {"v0.106.0+dirty", commit, "v0.106.0", commit, ""},
		"release candidate":             {"v0.107.0-rc.1", commit, "v0.107.0-rc.1", commit, ""},
		"go install of a release":       {"v0.106.0", "", "v0.106.0", "", ""},
		"commit past a tag":             {pseudo, commit, pseudo, commit, "dev-4804ee2"},
		"dirty checkout":                {pseudo + "+dirty", "", pseudo + "+dirty", "", "dev-4804ee2"},
		"go install of a commit":        {pseudo, "", pseudo, "", "dev-4804ee2"},
		"commit past a candidate":       {"v0.107.0-rc.1.0.20261224080828-" + short, "", "v0.107.0-rc.1.0.20261224080828-" + short, "", "dev-4804ee2"},
		"commit with no tag before it":  {"v0.0.0-20261224080828-" + short, "", "v0.0.0-20261224080828-" + short, "", "dev-4804ee2"},
		"go run":                        {"(devel)", "", "(devel)", "", "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			info := &debug.BuildInfo{Main: debug.Module{Version: tc.stamped}}
			if tc.vcs != "" {
				info.Settings = []debug.BuildSetting{{Key: "vcs.revision", Value: tc.vcs}}
			}
			if got := versionOf(info, true); got != tc.version {
				t.Errorf("version = %q, want %q", got, tc.version)
			}
			if got := revisionOf(info, true); got != tc.revision {
				t.Errorf("revision = %q, want %q", got, tc.revision)
			}
			if got := devBuildOf(info, true); got != tc.devBuild {
				t.Errorf("devBuild = %q, want %q", got, tc.devBuild)
			}
		})
	}
}

func TestBuildStamp_WithoutBuildInformationIsADevelopmentBuild(t *testing.T) {
	t.Parallel()
	if version, revision := versionOf(nil, false), revisionOf(nil, false); version != "" || revision != "" {
		t.Errorf("version = %q, revision = %q, want both empty", version, revision)
	}
	if got := devBuildOf(nil, false); got != "dev" {
		t.Errorf("devBuild = %q, want dev", got)
	}
}
