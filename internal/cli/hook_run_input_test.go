package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookRun_RejectsAPayloadThatIsNotAJSONObject(t *testing.T) {
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\ncommand: 'true'\n")
	for name, body := range map[string]string{"broken": "{not json", "null": "null", "list": "[]", "empty": ""} {
		bad := filepath.Join(dir, name+".json")
		writeFile(t, bad, body)

		out, err := runHookRun(t, "guard", "--payload", bad, "--expect", "allow")
		if err == nil || !strings.Contains(err.Error(), name+".json") {
			t.Errorf("%s: an unusable payload must fail naming the file, got %v\n%s", name, err, out)
		}
		if strings.Contains(out, "claude:") {
			t.Errorf("%s: no hook may run on an unusable payload:\n%s", name, out)
		}
	}
}

func TestHookRun_JSONKeepsItsShapeWhenATargetCannotBeSetUp(t *testing.T) {
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: 'Edit|('\ncommand: 'true'\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [aider, claude]\n")

	var stdout bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"hook", "run", "guard", "--edit", "x.txt", "--format", "json"})
	err := root.Execute()
	if err == nil {
		t.Fatal("a target that cannot be set up must fail the run")
	}
	var report struct {
		Hook    string            `json:"hook"`
		Targets []json.RawMessage `json:"targets"`
		Error   string            `json:"error"`
	}
	if jerr := json.Unmarshal(stdout.Bytes(), &report); jerr != nil {
		t.Fatalf("stdout must be one JSON object: %v\n%s", jerr, stdout.String())
	}
	if report.Hook != "guard" || len(report.Targets) != 1 || !strings.HasPrefix(report.Error, "claude:") {
		t.Errorf("the report must keep the target checked before the failure and name the failing one: %+v", report)
	}
	if len(report.Targets) == 1 && !strings.Contains(string(report.Targets[0]), `"target": "aider"`) {
		t.Errorf("the kept result must be aider's: %s", report.Targets[0])
	}
}

func TestHookRun_JSONRunsNoTargetBeforeASetupError(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\nif: 'Bash(git'\ncommand: 'touch ran; echo no >&2; exit 2'\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex, claude]\n")

	var stdout bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"hook", "run", "guard", "--bash", "git push", "--expect", "block", "--format", "json"})
	if err := root.Execute(); err == nil {
		t.Fatal("a target that cannot be set up must fail the run")
	}
	var report struct {
		Targets []struct {
			Target   string            `json:"target"`
			Decision string            `json:"decision"`
			Reason   string            `json:"reason"`
			Commands []json.RawMessage `json:"commands"`
		} `json:"targets"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("stdout must be one JSON object: %v\n%s", err, stdout.String())
	}
	if !strings.HasPrefix(report.Error, "claude:") {
		t.Errorf("error = %q, want it to name claude", report.Error)
	}
	// Every payload is checked before any handler starts, so codex is
	// listed as not run, naming the setup failure, once claude cannot be
	// set up.
	if len(report.Targets) != 1 {
		t.Fatalf("want codex alone, as not run: %+v", report.Targets)
	}
	codex := report.Targets[0]
	if codex.Target != "codex" || codex.Decision != "not run" || !strings.Contains(codex.Reason, report.Error) || codex.Commands == nil || len(codex.Commands) != 0 {
		t.Errorf("codex = %+v, want not run with the setup failure and no commands", codex)
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
		t.Errorf("a handler started before the setup error: %v", err)
	}
}
