package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// sync wrote a hook validate rejects without a word, and listed a hook
// with no event as read although no file got it.
func TestSync_WarnsOnHooksValidateRejects(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\n")
	writeFile(t, ".agnostic-ai/hooks/bad.yaml", "event: Bogus\ncommand: echo hi\n")
	writeFile(t, ".agnostic-ai/hooks/noevent.yaml", "command: echo hi\n")
	log := captureLog(t)

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	lines := strings.Split(log.String(), "\n")
	for _, want := range []string{
		`! .agnostic-ai/hooks/bad.yaml: unknown hook event "Bogus" for targets claude, cursor, codex; supported events: `,
		`! .agnostic-ai/hooks/noevent.yaml: hook spec is missing required 'event:' field`,
	} {
		found := false
		for _, line := range lines {
			if strings.HasPrefix(line, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no line starts with %q:\n%s", want, log.String())
		}
	}
	for _, file := range []string{filepath.Join(".claude", "settings.json"), filepath.Join(".codex", "hooks.json")} {
		if raw, err := os.ReadFile(file); err != nil || !strings.Contains(string(raw), "Bogus") {
			t.Errorf("%s lost the hook (%v)", file, err)
		}
	}
	// No target knows Bogus, so none lists the hook as read.
	for _, line := range lines {
		if strings.HasSuffix(line, " bad") {
			t.Errorf("hook listed as read: %q\n%s", line, log.String())
		}
	}
	// Cursor has no Bogus event, so sync leaves the hook out of its file.
	if strings.Contains(log.String(), ".cursor/hooks.json") {
		t.Errorf("cursor listed as reading a hook it never gets:\n%s", log.String())
	}
}

// The warning is not routine status, so --quiet keeps it on stderr.
func TestSync_HookEventWarningSurvivesQuiet(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/hooks/noevent.yaml", "command: echo hi\n")

	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	var stderr bytes.Buffer
	root.SetErr(&stderr)
	if _, err := Execute(t.Context(), root, []string{"sync", "--quiet"}); err != nil {
		t.Fatalf("sync: %v\n%s", err, &stderr)
	}
	if !strings.Contains(stderr.String(), ".agnostic-ai/hooks/noevent.yaml: hook spec is missing required 'event:' field\n") {
		t.Errorf("stderr under --quiet lost the warning:\n%s", &stderr)
	}
}
