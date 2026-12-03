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
	const before = "[plugins]\nenabled = ['manual']\n"
	if err := os.WriteFile("config.toml", []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	sess := NewSession()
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
