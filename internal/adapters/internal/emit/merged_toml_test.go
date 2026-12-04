package emit

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestMergeTOMLFile_CapturesMergedValuesAndKeepsNativeFile(t *testing.T) {
	testutil.TempCwd(t)
	const before = "# a native comment\n[plugins]\nenabled = ['manual']\n"
	if err := os.WriteFile("config.toml", []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	var warnings strings.Builder
	sess := NewSession(NewNotes(&warnings))
	sess.StartCapture()
	if err := sess.MergeTOMLFile("config.toml", []TOMLValue{{Path: []string{"model"}, Value: "fast"}}, false); err != nil {
		t.Fatal(err)
	}
	files := sess.StopCapture()
	if len(files) != 1 || !files[0].Merged || len(files[0].Keys) != 1 || !strings.Contains(files[0].Content, "manual") || !strings.Contains(files[0].Content, "fast") {
		t.Errorf("native TOML was not merged into capture: %+v", files)
	}
	if data, err := os.ReadFile("config.toml"); err != nil || string(data) != before {
		t.Errorf("capture changed the native file: %v", err)
	}
	if warnings.Len() > 0 {
		t.Errorf("capture warned about dropping comments: %s", &warnings)
	}
}

func TestMergeTOMLFile_ReportsOnlyRealCommentLoss(t *testing.T) {
	for _, tc := range []struct {
		name, before string
		warn         bool
	}{
		{name: "full line", before: "# my notes\nmodel = 'manual'\n", warn: true},
		{name: "trailing", before: "model = 'manual' # my notes\n", warn: true},
		{name: "after multiline closing quotes", before: "model = '''manual'''' # my notes\n", warn: true},
		{name: "quoted hashes", before: "\"#key\" = \"a \\\"#hash\\\"\"\nmodel = '''line\n#literal\n'''\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			const path = "config.toml"
			if err := os.WriteFile(path, []byte(tc.before), 0o600); err != nil {
				t.Fatal(err)
			}
			var warnings strings.Builder
			sess := NewSession(NewNotes(&warnings))
			values := []TOMLValue{{Path: []string{"plugins", "enabled"}, Value: true}}
			if err := sess.MergeTOMLFile(path, values, true); err != nil {
				t.Fatal(err)
			}
			if warnings.Len() > 0 {
				t.Errorf("dry run warned about dropping comments: %s", &warnings)
			}
			for range 2 {
				if err := sess.MergeTOMLFile(path, values, false); err != nil {
					t.Fatal(err)
				}
			}
			const note = "config.toml: comments are not preserved across a sync"
			count := strings.Count(warnings.String(), note)
			wantWarnings := 0
			if tc.warn {
				wantWarnings = 1
			}
			if count != wantWarnings || strings.Count(warnings.String(), "\n") != wantWarnings {
				t.Errorf("want %d comment warnings, got %q", wantWarnings, warnings.String())
			}
			got := mustRead(t, path)
			if strings.Contains(string(got), ProvenanceMarker) || !strings.Contains(string(got), "enabled = true") {
				t.Errorf("unexpected merged TOML:\n%s", got)
			}
			beforeDoc, err := parseTOMLMap(path, []byte(tc.before))
			if err != nil {
				t.Fatal(err)
			}
			afterDoc, err := parseTOMLMap(path, got)
			if err != nil {
				t.Fatal(err)
			}
			if afterDoc["model"] != beforeDoc["model"] {
				t.Errorf("model changed from %q to %q", beforeDoc["model"], afterDoc["model"])
			}
		})
	}
}

func TestMergeTOMLFile_RemovesOldStampFromRecordedNativeFile(t *testing.T) {
	testutil.TempCwd(t)
	const path = "config.toml"
	if err := os.WriteFile(path, []byte(WithHeader("model = 'manual'\n", FormatTOML)), 0o600); err != nil {
		t.Fatal(err)
	}
	previousRecorded, previousCreated := PriorMergedRecorded, PriorMergedCreated
	PriorMergedRecorded = func(string) bool { return true }
	PriorMergedCreated = func(string) bool { return false }
	t.Cleanup(func() { PriorMergedRecorded, PriorMergedCreated = previousRecorded, previousCreated })
	var warnings strings.Builder
	sess := NewSession(NewNotes(&warnings))
	if err := sess.MergeTOMLFile(path, []TOMLValue{{Path: []string{"plugins", "enabled"}, Value: true}}, false); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, path)); strings.Contains(got, ProvenanceMarker) || !strings.Contains(got, `model = "manual"`) {
		t.Errorf("old stamp or lost native key: %s", got)
	}
	if warnings.Len() > 0 {
		t.Errorf("removing only the generated stamp warned about comment loss: %s", &warnings)
	}
}

func TestReleaseMergedTOML_KeepsNativeKeysInAnOldStampedFile(t *testing.T) {
	testutil.TempCwd(t)
	const path = "config.toml"
	before := WithHeader("model = 'manual'\n[mcp_servers.docs]\ncommand = 'tool'\n", FormatTOML)
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	keys := []MergedKey{{Path: []string{"mcp_servers", "docs"}, Sum: canonicalValueSum(map[string]any{"command": "tool"}, "")}}
	result, edited, err := NewSession().ReleaseMergedTOML(path, keys, false, false, false)
	if err != nil || result != MergedStripped || len(edited) != 0 {
		t.Fatalf("release = %v, %v, %v", result, edited, err)
	}
	if got := string(mustRead(t, path)); got != "model = \"manual\"\n" {
		t.Errorf("release did not leave only the native key: %q", got)
	}
}

func TestMergeTOMLFile_RejectsMalformedNativeInput(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.WriteFile("config.toml", []byte("broken = ["), 0600); err != nil {
		t.Fatal(err)
	}
	sess := NewSession()
	sess.StartCapture()
	if err := sess.MergeTOMLFile("config.toml", []TOMLValue{{Path: []string{"model"}, Value: "fast"}}, false); err == nil || !strings.Contains(err.Error(), "parse config.toml") {
		t.Errorf("malformed TOML was not refused with its path: %v", err)
	}
	if files := sess.StopCapture(); len(files) != 0 {
		t.Errorf("malformed input captured output: %+v", files)
	}
}

func TestMergeTOMLFile_ReturnsNativePermissionErrors(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.WriteFile("config.toml", []byte("model = 'manual'\n"), 0000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod("config.toml", 0600) }()
	if _, err := os.ReadFile("config.toml"); !errors.Is(err, os.ErrPermission) {
		t.Skip("filesystem does not enforce the unreadable file mode")
	}
	sess := NewSession()
	sess.StartCapture()
	err := sess.MergeTOMLFile("config.toml", []TOMLValue{{Path: []string{"model"}, Value: "fast"}}, false)
	if !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "config.toml") {
		t.Errorf("native permission error was not retained: %v", err)
	}
	if files := sess.StopCapture(); len(files) != 0 {
		t.Errorf("unreadable input captured output: %+v", files)
	}
}

func mergeTOMLList(t *testing.T, items []string, prior []MergedKey) []MergedKey {
	t.Helper()
	PriorMergedKeys = func(string) []MergedKey { return prior }
	t.Cleanup(func() { PriorMergedKeys = nil })
	sess := NewSession()
	sess.StartDetailedRecording()
	var values []TOMLValue
	if len(items) > 0 {
		values = append(values, TOMLValue{Path: []string{"permission", "allow"}, Value: items, MergeList: true})
	}
	values = append(values, TOMLValue{Path: []string{"model"}, Value: "fast"})
	if err := sess.MergeTOMLFile("config.toml", values, false); err != nil {
		t.Fatal(err)
	}
	for _, file := range sess.StopDetailedRecording() {
		if file.Path == "config.toml" {
			return file.Keys
		}
	}
	return prior
}

func allowList(t *testing.T) []string {
	t.Helper()
	doc, err := parseTOMLMap("config.toml", mustRead(t, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	value, _ := tomlMapValue(doc, []string{"permission", "allow"})
	return tomlStrings(value)
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMergeTOMLFile_ClaimsOnlyListItemsItAdds(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.WriteFile("config.toml", []byte("[permission]\nallow = [\"Bash(ls)\", \"Bash(git status)\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	keys := mergeTOMLList(t, []string{"Bash(ls)", "Bash(pwd)"}, nil)
	if got := allowList(t); !slices.Equal(got, []string{"Bash(ls)", "Bash(git status)", "Bash(pwd)"}) {
		t.Fatalf("first sync: %v", got)
	}
	keys = mergeTOMLList(t, []string{"Bash(ls)", "Bash(pwd)"}, keys)
	if got := allowList(t); !slices.Equal(got, []string{"Bash(ls)", "Bash(git status)", "Bash(pwd)"}) {
		t.Fatalf("second sync: %v", got)
	}
	mergeTOMLList(t, []string{"Bash(pwd)"}, keys)
	if got := allowList(t); !slices.Equal(got, []string{"Bash(ls)", "Bash(git status)", "Bash(pwd)"}) {
		t.Errorf("dropping the user's own rule from the spec removed it: %v", got)
	}
	mergeTOMLList(t, nil, keys)
	if got := allowList(t); !slices.Equal(got, []string{"Bash(ls)", "Bash(git status)"}) {
		t.Errorf("dropping every rule kept sync's or lost the user's: %v", got)
	}
}

func TestMergeTOMLFile_KeepsClaimOnRuleTheUserRepeatsLater(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.WriteFile("config.toml", []byte("[permission]\nallow = [\"Bash(git status)\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	keys := mergeTOMLList(t, []string{"Bash(pwd)"}, nil)
	if err := os.WriteFile("config.toml", []byte("[permission]\nallow = [\"Bash(git status)\", \"Bash(pwd)\", \"Bash(pwd)\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	keys = mergeTOMLList(t, []string{"Bash(pwd)"}, keys)
	if got := allowList(t); !slices.Equal(got, []string{"Bash(git status)", "Bash(pwd)"}) {
		t.Fatalf("repeated rule was not folded into sync's: %v", got)
	}
	mergeTOMLList(t, nil, keys)
	if got := allowList(t); !slices.Equal(got, []string{"Bash(git status)"}) {
		t.Errorf("a rule sync claimed first stayed after the spec dropped it: %v", got)
	}
}

func TestReleaseMergedTOML_KeepsRuleTheUserWroteFirst(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.WriteFile("config.toml", []byte("[permission]\nallow = [\"Bash(ls)\", \"Bash(git status)\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	keys := mergeTOMLList(t, []string{"Bash(ls)", "Bash(pwd)"}, nil)
	if _, _, err := NewSession().ReleaseMergedTOML("config.toml", keys, false, false, false); err != nil {
		t.Fatal(err)
	}
	if got := allowList(t); !slices.Equal(got, []string{"Bash(ls)", "Bash(git status)"}) {
		t.Errorf("release took the user's rule or kept sync's: %v", got)
	}
}

func TestMergeTOMLFile_RecordsARepeatedSpecRuleOnce(t *testing.T) {
	testutil.TempCwd(t)
	keys := mergeTOMLList(t, []string{"Bash(pwd)", "Bash(pwd)"}, nil)
	keys = mergeTOMLList(t, []string{"Bash(pwd)", "Bash(pwd)"}, keys)
	for _, key := range keys {
		if len(key.Items) > 1 {
			t.Errorf("a repeated spec rule was recorded more than once: %+v", key)
		}
	}
}
