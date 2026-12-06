package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const queryMarker = "fixture-secret"

// queriedSources are the spellings that carry a token in the query or
// fragment of a Git source, in the repository part or the folder. Each
// starts with gitPackSource, which newGitPackRemote maps to a local
// repository, so a test that misses the refusal never reaches a network.
func queriedSources() map[string]string {
	return map[string]string{
		"query":                    gitPackSource + "?token=" + queryMarker,
		"fragment":                 gitPackSource + "#" + queryMarker,
		"query after a slash":      gitPackSource + "/?access_token=" + queryMarker,
		"encoded query":            gitPackSource + "%3Ftoken=" + queryMarker,
		"encoded query lowercase":  gitPackSource + "%3ftoken=" + queryMarker,
		"encoded fragment":         gitPackSource + "%23" + queryMarker,
		"query before the folder":  gitPackSource + "?token=" + queryMarker + "//agents/pack",
		"encoded before a folder":  gitPackSource + "%3Ftoken=" + queryMarker + "//agents/pack",
		"encoded in the folder":    gitPackSource + "//agents/pack%3Ftoken=" + queryMarker,
		"encoded fragment, folder": gitPackSource + "//agents/pack%23" + queryMarker,
	}
}

// credentialedQuerySources hold a user part as well as a query, so the
// refusal of the credential must not print the host with the query.
func credentialedQuerySources() []string {
	return []string{
		"https://TOKEN@host?token=" + queryMarker + "/org/repo",
		"TOKEN@host?token=" + queryMarker + "/org/repo",
		"https://TOKEN@host#" + queryMarker,
		"ssh://git:pw@host?x=" + queryMarker + "/org/repo",
	}
}

// gitTrace returns the file that Git appends to for each command it runs
// from now on, so a test can tell that a refusal came before Git.
func gitTrace(t *testing.T) string {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "git-trace")
	t.Setenv("GIT_TRACE", trace)
	return trace
}

func gitQueryRemote(t *testing.T) string {
	t.Helper()
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	return gitTrace(t)
}

func assertGitNeverRan(t *testing.T, trace string) {
	t.Helper()
	if ran, err := os.ReadFile(trace); err == nil && len(ran) > 0 {
		t.Errorf("Git ran before the refusal:\n%s", ran)
	}
}

func assertNoQueryLeak(t *testing.T, root, trace string, err error, out string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no refusal\n%s", out)
	}
	if strings.Contains(err.Error()+out, queryMarker) {
		t.Errorf("the output prints the query: %v\n%s", err, out)
	}
	assertGitNeverRan(t, trace)
	if _, statErr := os.Stat(filepath.Join(root, packsLockfile)); statErr == nil {
		t.Errorf("the refused source was recorded in %s", packsLockfile)
	}
}

func TestPacksAdd_AQueryOrFragmentAnywhereInASourceIsRefusedBeforeGitRunsAndNeverPrinted(t *testing.T) {
	for name, source := range queriedSources() {
		for _, withName := range []bool{true, false} {
			label := name
			override := ""
			if withName {
				override = "demo"
				label += " with a name"
			}
			t.Run(label, func(t *testing.T) {
				trace := gitQueryRemote(t)
				root := testutil.TempCwd(t)
				var out bytes.Buffer
				err := runPacksAdd(t.Context(), root, source, override, &out)
				assertNoQueryLeak(t, root, trace, err, out.String())
			})
		}
	}
}

func TestPacksAdd_AQueryBeforeTheRefIsRefusedAndNeverPrinted(t *testing.T) {
	trace := gitQueryRemote(t)
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, gitPackSource+"?token="+queryMarker+"@main", "demo", &out)
	assertNoQueryLeak(t, root, trace, err, out.String())
}

func TestPacksAdd_AnEncodedQueryInTheRefIsRefusedAndNeverPrinted(t *testing.T) {
	for _, ref := range []string{"main%3Ftoken=" + queryMarker, "main%3ftoken=" + queryMarker} {
		trace := gitQueryRemote(t)
		root := testutil.TempCwd(t)
		var out bytes.Buffer
		err := runPacksAdd(t.Context(), root, gitPackSource+"@"+ref, "demo", &out)
		assertNoQueryLeak(t, root, trace, err, out.String())
	}
}

func TestPacksAdd_AHashInTheRefIsStillAllowed(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commit("v1")
	remote.git("branch", "feature#one")
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackSource+"@feature#one", "demo", &out); err != nil {
		t.Fatalf("a # in a ref is allowed by Git: %v\n%s", err, out.String())
	}
}

func TestPacksAdd_ALocalFolderMayHoldAHashOrQuestionMark(t *testing.T) {
	for _, folder := range []string{"my#pack", "my#pack?v1"} {
		t.Run(folder, func(t *testing.T) {
			if strings.Contains(folder, "?") && runtime.GOOS == "windows" {
				t.Skip("Windows forbids ? in file names")
			}
			root := testutil.TempCwd(t)
			writeFile(t, filepath.Join(root, folder, "rules", "x.md"), "v1\n")
			var out bytes.Buffer
			if err := runPacksAdd(t.Context(), root, "./"+folder, "demo", &out); err != nil {
				t.Fatalf("a local folder is not a Git source: %v\n%s", err, out.String())
			}
		})
	}
}

func TestPacksUpdate_AQueryOrFragmentAnywhereInALockfileSourceIsRefusedAndNeverPrinted(t *testing.T) {
	for name, source := range queriedSources() {
		for _, latest := range []bool{false, true} {
			label := name
			if latest {
				label += " latest"
			}
			t.Run(label, func(t *testing.T) {
				trace := gitQueryRemote(t)
				root := testutil.TempCwd(t)
				writeLock(t, root, packEntry{Name: "demo", Source: source, Sha: strings.Repeat("0", 40)})
				var out bytes.Buffer
				err := runPacksUpdate(t.Context(), root, "", latest, &out)
				if err == nil || strings.Contains(err.Error()+out.String(), queryMarker) {
					t.Fatalf("err = %v\n%s, want a refusal without the query", err, out.String())
				}
				assertGitNeverRan(t, trace)
			})
		}
	}
}

func TestPacksUpdate_ARefWithAQueryOrAHyphenIsRefusedBeforeGitRunsAndNeverPrinted(t *testing.T) {
	for name, ref := range map[string]string{
		"query":          "main?token=" + queryMarker,
		"query only":     "?" + queryMarker,
		"encoded query":  "main%3Ftoken=" + queryMarker,
		"encoded lower":  "main%3ftoken=" + queryMarker,
		"leading hyphen": "-" + queryMarker,
	} {
		t.Run(name, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: gitPackSource, Ref: ref, Sha: strings.Repeat("0", 40)})
			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", true, &out)
			if err == nil || strings.Contains(err.Error()+out.String(), queryMarker) {
				t.Fatalf("err = %v\n%s, want a refusal without the ref", err, out.String())
			}
			assertGitNeverRan(t, trace)
		})
	}
}

func TestPacksList_AQueryOrFragmentInALockfileSourceIsMasked(t *testing.T) {
	for name, source := range queriedSources() {
		t.Run(name, func(t *testing.T) {
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: source, Ref: "main", Sha: strings.Repeat("0", 40)})
			var out bytes.Buffer
			if err := runPacksList(root, &out); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), queryMarker) {
				t.Errorf("packs list prints the query:\n%s", out.String())
			}
			if !strings.Contains(out.String(), gitPackSource) {
				t.Errorf("packs list lost the repository:\n%s", out.String())
			}
		})
	}
}

func TestMaskSourcePassword_AQueryOrFragmentIsMaskedAndALocalFolderIsKept(t *testing.T) {
	for source, want := range map[string]string{
		"host/org/repo":                                  "host/org/repo",
		"host/org/repo//sub/pack":                        "host/org/repo//sub/pack",
		"host/org/repo?token=S":                          "host/org/repo?***",
		"host/org/repo#S":                                "host/org/repo#***",
		"host/org/repo%3Ftoken=S":                        "host/org/repo%3F***",
		"host/org/repo%23S":                              "host/org/repo%23***",
		"host/org/repo//sub%3ftoken=S":                   "host/org/repo//sub%3f***",
		"https://TOKEN@host/org/repo?token=S":            "https://***@host/org/repo?***",
		"ssh://git:PASS@host/org/repo#S":                 "ssh://git:***@host/org/repo#***",
		"git@host:org/repo?token=S":                      "git@host:org/repo?***",
		"./my#pack?v1":                                   "./my#pack?v1",
		"file:///tmp/my#pack":                            "file:///tmp/my#pack",
		"https://host/org/repo?a=b@c":                    "https://host/org/repo?***",
		"https://user@host/org/repo?a=1&token=S#frag":    "https://***@host/org/repo?***",
		"https://host/org/repo%3Fa=1%23frag-then-secret": "https://host/org/repo%3F***",
	} {
		if got := maskSourcePassword(source); got != want {
			t.Errorf("maskSourcePassword(%q) = %q, want %q", source, got, want)
		}
	}
}

func TestValidPackApplyRemote_RefusesAnEncodedQueryOrFragment(t *testing.T) {
	for _, source := range []string{
		"https://host/org/repo%3Ftoken=S",
		"https://host/org/repo%3ftoken=S",
		"https://host/org/repo%23S",
		"host/org/repo%3Ftoken=S",
		"git@host:org/repo?token=S",
		"git@host:org/repo#S",
		"git@host:org/repo%3FS",
	} {
		if validPackApplyRemote(source) {
			t.Errorf("validPackApplyRemote(%q) accepted an encoded query", source)
		}
	}
}

func TestPacksDiscoverAdd_ANameTakenByAGitPackHidesItsCredentialAndQuery(t *testing.T) {
	root := testutil.TempCwd(t)
	discoverProject(t, root)
	composerFixture(t, root)
	writeLock(t, root, packEntry{Name: "acme-lib", Source: "https://TOKEN" + queryMarker + "@github.com/acme/other?token=" + queryMarker})

	_, err := discover(t, root, packsDiscoverOptions{add: []string{"acme/lib"}})

	if err == nil || strings.Contains(err.Error(), queryMarker) || !strings.Contains(err.Error(), "already installed from") {
		t.Fatalf("err = %v, want the refusal with the source masked", err)
	}
}

func TestPacksAdd_ACredentialRefusalNeverPrintsAQueryWrittenAfterTheHost(t *testing.T) {
	for _, source := range credentialedQuerySources() {
		t.Run(source, func(t *testing.T) {
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, source, "demo", &out)
			if err == nil || strings.Contains(err.Error()+out.String(), queryMarker) {
				t.Fatalf("err = %v\n%s, want a refusal without the query", err, out.String())
			}
		})
	}
}

func TestPacksList_AQueryInALockfileRefIsMasked(t *testing.T) {
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "demo", Source: gitPackSource, Ref: "main?token=" + queryMarker, Sha: strings.Repeat("0", 40)})
	var out bytes.Buffer
	if err := runPacksList(root, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), queryMarker) || !strings.Contains(out.String(), gitPackSource+"@main?***") {
		t.Errorf("packs list prints the ref query:\n%s", out.String())
	}
}

func TestPacksList_AnEncodedQueryOrAHyphenInALockfileRefIsMasked(t *testing.T) {
	for _, ref := range []string{"main%3Ftoken=" + queryMarker, "main%3ftoken=" + queryMarker, "-" + queryMarker} {
		root := testutil.TempCwd(t)
		writeLock(t, root, packEntry{Name: "demo", Source: gitPackSource, Ref: ref, Sha: strings.Repeat("0", 40)})
		var out bytes.Buffer
		if err := runPacksList(root, &out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), queryMarker) {
			t.Errorf("ref %q: packs list prints it:\n%s", ref, out.String())
		}
	}
}

func TestPacksApply_ARefWithAQueryIsRefusedWithoutPrintingIt(t *testing.T) {
	root := testutil.TempCwd(t)
	for _, source := range []string{gitPackSource + "@main?token=" + queryMarker, gitPackSource + "@-" + queryMarker} {
		_, err := parsePackApplyOrigin(source, root)
		if err == nil || strings.Contains(err.Error(), queryMarker) {
			t.Errorf("parsePackApplyOrigin(%q) = %v, want a refusal without the ref", source, err)
		}
	}
}
