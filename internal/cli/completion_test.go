package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func runCompletion(t *testing.T, args ...string) string {
	t.Helper()
	root := NewRootCmd("test")
	root.SetArgs(append([]string{"__complete"}, args...))
	buf := &bytes.Buffer{}
	root.SetOut(buf)
	root.SetErr(&bytes.Buffer{})
	_ = root.Execute()
	return buf.String()
}

func TestTargetCompletion_FallsBackToDefaults_OutsideProject(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	out := runCompletion(t, "sync", "--target", "")
	for _, tgt := range config.DefaultTargets() {
		if !strings.Contains(out, tgt) {
			t.Errorf("expected default target %q in completion output:\n%s", tgt, out)
		}
	}
}

func TestTargetCompletion_ReadsConfigTargets(t *testing.T) {
	dir := t.TempDir()
	yaml := "version: 1\ntargets:\n  - claude\n  - cursor\n"
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	out := runCompletion(t, "sync", "--target", "")
	if !strings.Contains(out, "claude") {
		t.Errorf("expected 'claude' in completion output:\n%s", out)
	}
	if !strings.Contains(out, "cursor") {
		t.Errorf("expected 'cursor' in completion output:\n%s", out)
	}
	if strings.Contains(out, "codex") {
		t.Errorf("'codex' should not appear when config restricts targets:\n%s", out)
	}
}

func TestTargetCompletion_DoctorAndRevert(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	for _, sub := range []string{"doctor", "revert"} {
		out := runCompletion(t, sub, "--target", "")
		if !strings.Contains(out, "claude") {
			t.Errorf("%s --target completion: expected 'claude', got:\n%s", sub, out)
		}
	}
}

func TestValueCompletion_OffersFixedValuesNotFileNames(t *testing.T) {
	dir := t.TempDir()
	// A pack can be named like a flag. Offering it would turn a completed
	// `packs update --latest` into an update of every pack.
	lock := "version: 1\npacks:\n  - name: team-pack\n    source: ../team-pack\n  - name: --latest\n    source: ../other\n"
	if err := os.WriteFile(filepath.Join(dir, packsLockfile), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	cases := []struct {
		name      string
		args      []string
		want      []string
		directive string
	}{
		// :6 is no file completion and no space, so a comma can follow.
		{"migrate --only", []string{"migrate", "--only", ""}, []string{"capabilities", "config", "hooks", "mcps", "secrets"}, ":6"},
		{"migrate --only after a comma", []string{"migrate", "--only", "hooks,co"}, []string{"hooks,capabilities", "hooks,config", "hooks,mcps", "hooks,secrets"}, ":6"},
		{"project --against", []string{"project", "--against", ""}, []string{"index", "HEAD"}, ":4"},
		{"packs remove", []string{"packs", "remove", ""}, []string{"team-pack"}, ":4"},
		{"packs update", []string{"packs", "update", ""}, []string{"team-pack"}, ":4"},
		{"packs remove after its one name", []string{"packs", "remove", "team-pack", ""}, nil, ":4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := runCompletion(t, tc.args...)
			lines := strings.Split(strings.TrimSpace(out), "\n")
			if directive := lines[len(lines)-1]; directive != tc.directive {
				t.Errorf("directive = %q, want %s:\n%s", directive, tc.directive, out)
			}
			if got := lines[:len(lines)-1]; strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("values = %q, want %q", got, tc.want)
			}
		})
	}
}
