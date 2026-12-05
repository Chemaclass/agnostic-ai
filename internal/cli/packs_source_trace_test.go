package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// encodedTokenSource holds the marker percent-encoded, so only Git, which
// decodes the path, can print it whole.
const encodedTokenSource = gitPackSource + "/SECRET%4DARK"

// terminalTraces turn on Git tracing that reaches the terminal, directly
// or through the output packs add captures.
func terminalTraces() map[string][2]string {
	return map[string][2]string{
		"GIT_TRACE=1":                  {"GIT_TRACE", "1"},
		"GIT_TRACE=2":                  {"GIT_TRACE", "2"},
		"GIT_TRACE=true":               {"GIT_TRACE", "true"},
		"GIT_TRACE=/dev/stderr":        {"GIT_TRACE", "/dev/stderr"},
		"GIT_TRACE_SETUP=1":            {"GIT_TRACE_SETUP", "1"},
		"GIT_TRACE_PACKET=1":           {"GIT_TRACE_PACKET", "1"},
		"GIT_TRACE_PACK_ACCESS=1":      {"GIT_TRACE_PACK_ACCESS", "1"},
		"GIT_TRACE_PERFORMANCE=1":      {"GIT_TRACE_PERFORMANCE", "1"},
		"GIT_TRACE_CURL=1":             {"GIT_TRACE_CURL", "1"},
		"GIT_CURL_VERBOSE=1":           {"GIT_CURL_VERBOSE", "1"},
		"GIT_TRACE2=1":                 {"GIT_TRACE2", "1"},
		"GIT_TRACE2_PERF=1":            {"GIT_TRACE2_PERF", "1"},
		"GIT_TRACE2_EVENT=/dev/stderr": {"GIT_TRACE2_EVENT", "/dev/stderr"},
	}
}

func TestPacksAddAndUpdate_AGitTraceToTheTerminalNeverPrintsADecodedToken(t *testing.T) {
	for name, trace := range terminalTraces() {
		t.Run("add "+name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			remote.commitFolder("v1")
			root := testutil.TempCwd(t)
			t.Setenv(trace[0], trace[1])
			var out bytes.Buffer
			var err error
			stderr := captureStderr(t, func() {
				err = runPacksAdd(t.Context(), root, encodedTokenSource, "demo", &out)
			})
			assertNoSpellingLeak(t, err, out.String(), stderr)
		})
		for _, latest := range []bool{false, true} {
			label := name
			if latest {
				label += " latest"
			}
			t.Run("update "+label, func(t *testing.T) {
				remote := newGitPackRemote(t)
				remote.commitFolder("v1")
				root := testutil.TempCwd(t)
				writeLock(t, root, packEntry{Name: "demo", Source: encodedTokenSource, Sha: strings.Repeat("0", 40)})
				t.Setenv(trace[0], trace[1])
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

func TestPacksAdd_AFailedCloneSaysTracingToTheTerminalIsOff(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	root := testutil.TempCwd(t)
	t.Setenv("GIT_TRACE", "1")
	var out bytes.Buffer
	var err error
	captureStderr(t, func() {
		err = runPacksAdd(t.Context(), root, encodedTokenSource, "demo", &out)
	})
	if err == nil || !strings.Contains(err.Error(), "set the trace variable to a file path") {
		t.Errorf("err = %v, want the note that tracing to the terminal is off", err)
	}
}

func TestPacksAdd_AGitTraceToAFileStillTracesTheClone(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	trace := filepath.Join(t.TempDir(), "git-trace")
	t.Setenv("GIT_TRACE", trace)
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackSource, "demo", &out); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(trace); err != nil || !strings.Contains(string(got), "clone") {
		t.Errorf("the trace file lacks the clone: %v\n%s", err, got)
	}
}

func TestSourceGitEnv_DropsTerminalTracesAndKeepsFilesAndModifiers(t *testing.T) {
	file := filepath.Join(t.TempDir(), "trace")
	env, off := sourceGitEnv([]string{"HOME=/h", "GIT_TRACE=1", "GIT_TRACE_PACKET=" + file, "GIT_TRACE_REDACT=0", "GIT_CURL_VERBOSE=1"})
	got := strings.Join(env, "\n")
	for _, want := range []string{"HOME=/h", "GIT_TRACE_PACKET=" + file, "GIT_TRACE_REDACT=0", "GIT_TRACE2=0", "GIT_TRACE2_EVENT=0", "GIT_TRACE2_PERF=0"} {
		if !strings.Contains(got, want) {
			t.Errorf("env lacks %s:\n%s", want, got)
		}
	}
	for _, gone := range []string{"GIT_TRACE=1", "GIT_CURL_VERBOSE"} {
		if strings.Contains(got, gone) {
			t.Errorf("env keeps %s:\n%s", gone, got)
		}
	}
	if !off {
		t.Error("a dropped trace is not reported")
	}
	if _, off := sourceGitEnv([]string{"GIT_TRACE=0", "GIT_TRACE_REDACT=1", "GIT_TRACE2=" + file}); off {
		t.Error("an unset trace or a modifier is reported as dropped")
	}
}

func TestPacksAddAndUpdate_AnEncodedControlCharacterInAGitSourceIsRefusedBeforeGitRuns(t *testing.T) {
	for _, source := range []string{encodedTokenSource + "%0Ax", gitPackSource + "/x%0a" + "SECRET%4DARK", encodedTokenSource + "%7f"} {
		t.Run("add "+source, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, source, "demo", &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
		})
		t.Run("update "+source, func(t *testing.T) {
			trace := gitQueryRemote(t)
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: source, Sha: strings.Repeat("0", 40)})
			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", false, &out)
			assertNoSpellingLeak(t, err, out.String())
			assertGitNeverRan(t, trace)
		})
	}
}
