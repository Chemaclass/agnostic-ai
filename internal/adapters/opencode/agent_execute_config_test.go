package opencode

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const webAgentPath = ".opencode/agents/web.md"

func webAgent(t *testing.T, meta map[string]any) spec.Entry {
	t.Helper()
	full := map[string]any{"description": "d", "can": []any{"web"}}
	maps.Copy(full, meta)
	entry, problem := spec.Entry{Kind: spec.KindAgent, Name: "web", Meta: full, Body: "Body."}.NativeTools()
	if problem != "" {
		t.Fatalf("capability problem: %s", problem)
	}
	return entry
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// configCases holds each extra OpenCode config and whether sync may still write `execute`.
var configCases = map[string]struct {
	content string
	write   bool
}{
	"V1 rule":        {`{"permission":{"execute":"deny"}}`, false},
	"V1 allow":       {`{"permission":{"execute":"allow"}}`, false},
	"V1 wildcard":    {"{\n  // JSONC\n  \"permission\": {\"exec*\": \"deny\",},\n}", false},
	"V1 pattern map": {`{"permission":{"execute":{"*":"deny"}}}`, false},
	"V2 rule":        {`{"permissions":[{"action":"execute","resource":"*","effect":"deny"}]}`, false},
	"unparsable":     {`{"permission":`, false},
	"V1 deny all":    {`{"permission":{"*":"deny"}}`, false},
	"V1 ask all":     {`{"permission":{"*":"ask","webfetch":"allow"}}`, false},
	"V1 bare ask":    {`{"permission":"ask"}`, false},
	"V2 deny all":    {`{"permissions":[{"action":"*","resource":"*","effect":"deny"}]}`, false},
	"some of all":    {`{"permission":{"*":{"*":"allow","secret*":"deny"}}}`, false},
	"ask, not allow": {`{"permissions":[{"action":"*","resource":"*","effect":"allow"},{"action":"*","resource":"*","effect":"ask"}]}`, false},
	"allow, not ask": {`{"permission":"ask","permissions":[{"action":"*","resource":"*","effect":"allow"}]}`, true},
	"tools off":      {`{"tools":{"execute":false}}`, false},
	"all tools off":  {`{"tools":{"*":false}}`, false},
	"off, then on":   {`{"tools":{"*":false},"permission":"allow"}`, true},
	"other tool off": {`{"tools":{"docs_*":false}}`, true},
	"V1 allow all":   {`{"permission":{"*":"allow"}}`, true},
	"V1 bare allow":  {`{"permission":"allow"}`, true},
	"V2 allow all":   {`{"permissions":[{"action":"*","resource":"*","effect":"allow"}]}`, true},
	"other rule":     {`{"permission":{"bash":"deny"}}`, true},
	"no rules":       {`{}`, true},
}

func assertExecute(t *testing.T, name, file, got, printed string, write bool) {
	t.Helper()
	if strings.Contains(got, "execute: allow") != write {
		t.Errorf("%s in %s: execute written = %v, want %v:\n%s", name, file, !write, write, got)
	}
	noted := strings.Contains(printed, file) && strings.Contains(printed, "x-opencode.permission.execute")
	if noted == write {
		t.Errorf("%s in %s: note = %q", name, file, printed)
	}
}

func TestEmit_Agent_ExecuteRuleInAnUnreadProjectConfig(t *testing.T) {
	for _, file := range []string{"opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"} {
		for name, tc := range configCases {
			dir := testutil.TempCwd(t)
			writeConfig(t, filepath.Join(dir, file), tc.content)
			notes, printed := adaptertest.NewNotes()
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{webAgent(t, nil)}), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			notes.FlushCoverageNotes()
			assertExecute(t, name, file, adaptertest.ReadFile(t, filepath.Join(dir, webAgentPath)), printed.String(), tc.write)
		}
	}
}

func TestEmitAgents_ExecuteRuleInTheUserConfig(t *testing.T) {
	for _, file := range []string{"opencode.json", "opencode.jsonc"} {
		for name, tc := range configCases {
			user := t.TempDir()
			writeConfig(t, filepath.Join(user, file), tc.content)
			notes, printed := adaptertest.NewNotes()
			sess := emit.NewSession(notes)
			sess.SetUserTier()
			if err := New().EmitAgents(sess, []spec.Entry{webAgent(t, nil)}, filepath.Join(user, "agents"), false); err != nil {
				t.Fatal(err)
			}
			notes.FlushCoverageNotes()
			assertExecute(t, name, file, adaptertest.ReadFile(t, filepath.Join(user, "agents/web.md")), printed.String(), tc.write)
		}
	}
}

func TestEmit_Agent_ExplicitExecuteNeedsNoConfigNote(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeConfig(t, filepath.Join(dir, "opencode.jsonc"), `{"permission":{"execute":"deny"}}`)
	notes, printed := adaptertest.NewNotes()
	agent := webAgent(t, map[string]any{"x-opencode": map[string]any{"permission": map[string]any{"execute": "allow"}}})
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{agent}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if got := adaptertest.ReadFile(t, filepath.Join(dir, webAgentPath)); !strings.Contains(got, "execute: allow") || strings.Contains(printed.String(), "execute") {
		t.Errorf("explicit value must be written with no note: %q\n%s", printed, got)
	}
}

func TestEmit_Agent_DeniedWebFetchMapDoesNotWriteExecute(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"native map": {"x-opencode": map[string]any{"permission": map[string]any{"webfetch": map[string]any{"*": "deny"}}}},
		"native V2 rule": {"x-opencode": map[string]any{"permissions": []any{
			map[string]any{"action": "webfetch", "resource": "*", "effect": "deny"},
		}}},
		"scalar": {"x-opencode": map[string]any{"permission": "deny"}},
	} {
		if got := emitAgent(t, emit.NewNotes(io.Discard), map[string]any{"description": "d", "can": []any{"web"}, "x-opencode": meta["x-opencode"]}); strings.Contains(got, "action: execute") || strings.Contains(got, "execute: ") {
			t.Errorf("%s: execute must not be written:\n%s", name, got)
		}
	}
	dir := testutil.TempCwd(t)
	writeConfig(t, filepath.Join(dir, "opencode.json"), `{"permission":{"webfetch":{"*":"deny","https://a/*":"deny"}}}`)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{webAgent(t, nil)}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if got := adaptertest.ReadFile(t, filepath.Join(dir, webAgentPath)); strings.Contains(got, "execute") {
		t.Errorf("all-deny project webfetch map:\n%s", got)
	}
}

func TestEmit_Agent_PartlyAllowedWebFetchWritesExecute(t *testing.T) {
	got := emitAgent(t, emit.NewNotes(io.Discard), map[string]any{"description": "d", "can": []any{"web"}, "x-opencode": map[string]any{"permission": map[string]any{"webfetch": map[string]any{"*": "deny", "https://a/*": "ask"}}}})
	if !strings.Contains(got, "execute: allow") {
		t.Errorf("one asked address still needs execute:\n%s", got)
	}
}
