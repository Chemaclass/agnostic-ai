package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const spellingMarker = "SECRETMARK"

// spelledPathSources carry a token in the repository path in spellings
// that are not a query or fragment, so only hiding the path from every
// message keeps the token off the terminal. Each starts with
// gitPackSource, which newGitPackRemote maps to a local repository.
func spelledPathSources() map[string]string {
	return map[string]string{
		"semicolon":           gitPackSource + ";token=" + spellingMarker,
		"encoded semicolon":   gitPackSource + "%3btoken=" + spellingMarker,
		"double encoded ?":    gitPackSource + "%253Ftoken=" + spellingMarker,
		"double encoded #":    gitPackSource + "%2523" + spellingMarker,
		"full-width ?":        gitPackSource + "？token=" + spellingMarker,
		"full-width #":        gitPackSource + "＃" + spellingMarker,
		"space":               gitPackSource + " " + spellingMarker,
		"path segment":        gitPackSource + "/" + spellingMarker,
		"quote in the path":   gitPackSource + "'" + spellingMarker + "'x",
		"dot segment":         gitPackSource + "/." + spellingMarker,
		"path segment at ref": gitPackSource + "/" + spellingMarker + "@main",
	}
}

// spelledFolderSources carry a token in the folder after //, which the
// clone finds missing.
func spelledFolderSources() map[string]string {
	return map[string]string{
		"semicolon":        gitPackSource + "//agents/pack;" + spellingMarker,
		"double encoded ?": gitPackSource + "//agents/pack%253F" + spellingMarker,
		"plain segment":    gitPackSource + "//agents/" + spellingMarker,
	}
}

func assertNoSpellingLeak(t *testing.T, err error, outputs ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no refusal\n%s", strings.Join(outputs, "\n"))
	}
	if all := err.Error() + strings.Join(outputs, "\n"); strings.Contains(all, spellingMarker) {
		t.Errorf("the output prints the token:\n%s", all)
	}
}

func TestPacksAdd_ATokenInTheRepositoryPathNeverReachesGitsOutputOrOurs(t *testing.T) {
	for name, source := range spelledPathSources() {
		for _, override := range []string{"demo", ""} {
			t.Run(name+" name="+override, func(t *testing.T) {
				remote := newGitPackRemote(t)
				remote.commitFolder("v1")
				root := testutil.TempCwd(t)
				var out bytes.Buffer
				var err error
				stderr := captureStderr(t, func() {
					err = runPacksAdd(t.Context(), root, source, override, &out)
				})
				assertNoSpellingLeak(t, err, out.String(), stderr)
			})
		}
	}
}

func TestPacksAdd_AFailedCloneStillNamesTheHostAndGitsReason(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	var err error
	stderr := captureStderr(t, func() {
		err = runPacksAdd(t.Context(), root, gitPackSource+";token="+spellingMarker, "demo", &out)
	})
	assertNoSpellingLeak(t, err, out.String(), stderr)
	for _, want := range []string{"git clone of example.test/***", "does not appear to be a git repository"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to hold %q", err, want)
		}
	}
}

func TestPacksUpdate_ATokenInTheLockfileRepositoryPathNeverReachesGitsOutputOrOurs(t *testing.T) {
	for name, source := range spelledPathSources() {
		if strings.Contains(source, "@") {
			continue
		}
		for _, latest := range []bool{false, true} {
			label := name
			if latest {
				label += " latest"
			}
			t.Run(label, func(t *testing.T) {
				remote := newGitPackRemote(t)
				remote.commitFolder("v1")
				root := testutil.TempCwd(t)
				writeLock(t, root, packEntry{Name: "demo", Source: source, Sha: strings.Repeat("0", 40)})
				var out bytes.Buffer
				var err error
				stderr := captureStderr(t, func() {
					err = runPacksUpdate(t.Context(), root, "", latest, &out)
				})
				assertNoSpellingLeak(t, err, out.String(), stderr)
			})
		}
	}
}

func TestPacksAddAndUpdate_ATokenInTheFolderIsNeverPrinted(t *testing.T) {
	for name, source := range spelledFolderSources() {
		t.Run("add "+name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			remote.commitFolder("v1")
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			var err error
			stderr := captureStderr(t, func() {
				err = runPacksAdd(t.Context(), root, source, "demo", &out)
			})
			assertNoSpellingLeak(t, err, out.String(), stderr)
		})
		t.Run("update "+name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			remote.commitFolder("v1")
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: source})
			var out bytes.Buffer
			var err error
			stderr := captureStderr(t, func() {
				err = runPacksUpdate(t.Context(), root, "", true, &out)
			})
			assertNoSpellingLeak(t, err, out.String(), stderr)
		})
	}
}

func TestPacksAdd_AFolderRefusalNamesNoFolder(t *testing.T) {
	for _, folder := range []string{"agents/../" + spellingMarker, "agents//" + spellingMarker, "agents/-" + spellingMarker} {
		t.Run(folder, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, gitPackSource+"//"+folder, "demo", &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
		})
	}
}

func TestPacksAdd_AUserPartWithNoPathIsRefusedAsACredentialBeforeGitRuns(t *testing.T) {
	for _, source := range []string{
		spellingMarker + "@example.test",
		"user:" + spellingMarker + "@example.test",
		"example.test@" + spellingMarker,
	} {
		t.Run(source, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, source, "demo", &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
			if !strings.Contains(err.Error(), "user name") {
				t.Errorf("err = %v, want a refusal of a user name", err)
			}
		})
	}
}

func TestPacksAdd_SourcesWithAnAtThatAreNoCredentialStillInstall(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commit("v1")
	remote.serveAs("ssh://git@example.test/pack")
	remote.serveAs("git@example.test:pack")
	for _, source := range []string{gitPackSource + "@main", "ssh://git@example.test/pack@main", "git@example.test:pack", "git@example.test:pack@main"} {
		t.Run(source, func(t *testing.T) {
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			var err error
			stderr := captureStderr(t, func() {
				err = runPacksAdd(t.Context(), root, source, "demo", &out)
			})
			if err != nil {
				t.Fatalf("err = %v\n%s", err, stderr)
			}
		})
	}
}

func TestPacksUpdate_ALockfileRefWithAnAtStillUpdates(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commit("v1")
	remote.git("branch", "feat@one")
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "demo", Source: gitPackSource, Ref: "feat@one"})
	var out bytes.Buffer
	if err := runPacksUpdate(t.Context(), root, "", true, &out); err != nil {
		t.Fatalf("a ref with @ is a ref: %v", err)
	}
}

func TestPacksUpdate_ALockfileSourceWithAUserPartUpdatesAndNeverPrintsIt(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	remote.serveAs("https://" + spellingMarker + "@" + gitPackSource)
	for name, source := range map[string]string{
		"updates": spellingMarker + "@" + gitPackSource,
		"fails":   spellingMarker + "@" + gitPackSource + ";x",
	} {
		for _, latest := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				root := testutil.TempCwd(t)
				writeLock(t, root, packEntry{Name: "demo", Source: source})
				var out bytes.Buffer
				var err error
				stderr := captureStderr(t, func() {
					err = runPacksUpdate(t.Context(), root, "", latest, &out)
				})
				if all := out.String() + stderr; strings.Contains(all, spellingMarker) || (err != nil && strings.Contains(err.Error(), spellingMarker)) {
					t.Errorf("the output prints the user part: %v\n%s", err, all)
				}
				if (err == nil) != (name == "updates") {
					t.Errorf("err = %v, want the lockfile source to %s", err, name)
				}
			})
		}
	}
}

func TestPacksUpdate_ARecordedShaThatIsNoCommitHashIsRefusedWithoutPrintingIt(t *testing.T) {
	for _, sha := range []string{"deadbeef" + spellingMarker, spellingMarker + strings.Repeat("0", 30)} {
		t.Run(sha, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: gitPackSource, Sha: sha})
			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", false, &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
			if !strings.Contains(err.Error(), "packs update --latest demo") {
				t.Errorf("err = %v, want the way out", err)
			}
		})
	}
}

func TestPacksUpdateLatest_ReplacesARecordedShaThatIsNoCommitHashWithoutPrintingIt(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "demo", Source: gitPackSource, Sha: spellingMarker + "deadbeef"})
	var out bytes.Buffer
	if err := runPacksUpdate(t.Context(), root, "", true, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "SECRETMA") {
		t.Errorf("update prints the old sha:\n%s", out.String())
	}
}

func TestPacksCheck_AGitSourceIsRefusedWithoutPrintingIt(t *testing.T) {
	testutil.TempCwd(t)
	for _, source := range []string{
		"https://example.test/pack#" + spellingMarker,
		"https://example.test/" + spellingMarker,
		"git@example.test:org/" + spellingMarker,
	} {
		t.Run(source, func(t *testing.T) {
			out, err := runCLI(t, "packs", "check", source)
			assertNoSpellingLeak(t, err, out)
			if !strings.Contains(err.Error(), "clone the repository first") {
				t.Errorf("err = %v, want the advice to clone first", err)
			}
		})
	}
}

func TestMaskSourcePath_KeepsTheSchemeUserAndHostOnly(t *testing.T) {
	for source, want := range map[string]string{
		"example.test/org/repo":                  "example.test/***",
		"example.test":                           "example.test",
		"https://example.test/org/repo":          "https://example.test/***",
		"https://TOKEN@example.test/org/repo":    "https://***@example.test/***",
		"TOKEN@example.test/org/repo":            "***@example.test/***",
		"ssh://git@example.test:2222/org/repo":   "ssh://git@example.test:2222/***",
		"ssh://git:pw@example.test/org/repo":     "ssh://git:***@example.test/***",
		"git@example.test:org/repo":              "git@example.test:***",
		"example.test;SECRETMARK":                "example.test/***",
		"example.test:SECRETMARK/org":            "example.test/***",
		"SECRETMARK://example.test/org":          "***://example.test/***",
		"example.test/org/repo?token=SECRETMARK": "example.test/***",
		"./local/folder":                         "./local/folder",
		"git@example.test:SECRETMARK@x":          "git@example.test:***",
		"git@example.test:31337":                 "git@example.test:***",
		"-SECRETMARK":                            "***",
	} {
		if got := maskSourcePath(source); got != want {
			t.Errorf("maskSourcePath(%q) = %q, want %q", source, got, want)
		}
	}
}

func TestPacksAdd_ACredentialRefusalNamesTheHostOnly(t *testing.T) {
	for _, source := range []string{
		"https://TOKEN@example.test;" + spellingMarker + "/org/repo",
		"TOKEN@example.test%2523" + spellingMarker + "/org/repo",
		"https://TOKEN@example.test＃" + spellingMarker + "/org/repo",
	} {
		t.Run(source, func(t *testing.T) {
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, source, "demo", &out)
			assertNoSpellingLeak(t, err, out.String())
			if !strings.Contains(err.Error(), "for host example.test,") {
				t.Errorf("err = %v, want the host named", err)
			}
		})
	}
}

func TestPacksAddAndUpdate_AControlCharacterInAGitSourceIsRefusedBeforeGitRuns(t *testing.T) {
	for name, source := range map[string]string{
		"line break":      gitPackSource + "\n" + spellingMarker,
		"carriage return": gitPackSource + "\r" + spellingMarker,
		"escape":          gitPackSource + "\x1b]0;" + spellingMarker + "\x07",
		"in the folder":   gitPackSource + "//agents\n" + spellingMarker,
	} {
		t.Run("add "+name, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, source, "demo", &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
		})
		t.Run("update "+name, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: source})
			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", true, &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
		})
	}
}

func TestGitReason_KeepsGitsWordsAroundTheQuotedSource(t *testing.T) {
	const source = "example.test/org/repo"
	for line, want := range map[string]string{
		"fatal: unable to access '/x/remote': Failed to connect to 127.0.0.1 port 1 after 0 ms: Couldn't connect to server": "fatal: unable to access 'example.test/***': Failed to connect to 127.0.0.1 port 1 after 0 ms: Couldn't connect to server",
		"fatal: couldn't find remote ref main":                        "fatal: couldn't find remote ref main",
		"fatal: '/x/remote' does not appear to be a git repository":   "fatal: 'example.test/***' does not appear to be a git repository",
		"fatal: '/x/remote x'" + spellingMarker + "' does not appear": "fatal: 'example.test/***' does not appear",
	} {
		if got := gitReason(line, source, maskSourcePath(source)); got != want {
			t.Errorf("gitReason(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestPacksUpdate_ALockfileSourceStartingWithAHyphenIsRefusedWithoutPrintingIt(t *testing.T) {
	trace := gitQueryRemote(t)
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "demo", Source: "-" + spellingMarker})
	var out bytes.Buffer
	err := runPacksUpdate(t.Context(), root, "", true, &out)
	assertNoSpellingLeak(t, err, out.String())
	assertGitNeverRan(t, trace)
}

func TestPacksAdd_AnSCPSourceWithAnAtInItsPathNeverPrintsThePath(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commit("v1")
	remote.serveAs("git@example.test:")
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	var err error
	stderr := captureStderr(t, func() {
		err = runPacksAdd(t.Context(), root, "git@example.test:"+spellingMarker+"@x@main", "demo", &out)
	})
	assertNoSpellingLeak(t, err, out.String(), stderr)
}
