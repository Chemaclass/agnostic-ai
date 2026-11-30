package cli

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An external adapter declares no capabilities and is handed the rules,
// so "no enabled target reads this rule" is not known. lint and validate
// said it anyway, from the table of built-in targets.
func TestLintAndValidate_DoNotCallAnExternalAdaptersRuleUnread(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [fakex]\n")
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "r.md"), "---\nname: r\ndescription: A rule.\n---\nBe kind.\n")
	writingAdapterOnPath(t, "fakex", "FAKEX.md")

	lintOut, _, lintErr := runSplit(t, "lint")
	if lintErr != nil {
		t.Errorf("lint: %v", lintErr)
	}
	if line, found := lineWithPrefix(lintOut, "LINT004 "); found {
		t.Errorf("lint called a rule the external adapter receives unread: %s", line)
	}
	out, notes, err := runSplit(t, "validate")
	if err != nil || out != "loaded 1 spec. ok.\n" {
		t.Errorf("validate err = %v, stdout = %q", err, out)
	}
	if line, found := lineWithPrefix(notes, "note: LINT004 "); found {
		t.Errorf("validate called a rule the external adapter receives unread: %s", line)
	}
	if _, syncErr := runCLI(t, "sync"); syncErr != nil {
		t.Errorf("sync should pass: %v", syncErr)
	}
}

// The external adapter may read the MCP spec, but under on-unsupported:
// error sync still fails on it for cline. validate must say so, without
// the definite LINT004 sentence.
func TestValidate_FailsOnASpecABuiltinTargetRejectsBesideAnExternalAdapter(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cline, fakex]\non-unsupported: error\n")
	writeFile(t, filepath.Join(".agnostic-ai", "mcps", "files.yaml"), "command: npx\n")
	writingAdapterOnPath(t, "fakex", "FAKEX.md")

	out, notes, err := runSplit(t, "validate")
	if err == nil {
		t.Errorf("validate passed a spec sync rejects")
	}
	want := "loaded 1 spec.\n1 issue found:\n    " + filepath.Join(".agnostic-ai", "mcps", "files.yaml") +
		": cline does not support mcps; sync fails on it under on-unsupported: error\n"
	if out != want || notes != "" {
		t.Errorf("validate stdout = %q, stderr = %q, want stdout %q", out, notes, want)
	}
	if _, syncErr := runCLI(t, "sync"); errs.CodeOf(syncErr) != errs.CodeUnsupportedKind {
		t.Errorf("sync should reject the same spec, got %v", syncErr)
	}
}

// The protocol hands an external adapter no commands, so a command with
// only that target is still known to reach no tool.
func TestLintDeadSpecs_KeepsACommandAnExternalAdapterNeverReceives(t *testing.T) {
	entries := []spec.Entry{
		{Kind: spec.KindCommand, Name: "c", Path: "commands/c.md"},
		{Kind: spec.KindRule, Name: "r", Path: "rules/r.md"},
		{Kind: spec.KindRule, Name: "mine", Path: "rules/mine.md", Meta: map[string]any{"targets": []any{"claude"}}},
	}
	writingAdapterOnPath(t, "fakex", "FAKEX.md")
	var paths []string
	for _, f := range lintDeadSpecs(entries, []string{"fakex"}, targetsSupportingKind) {
		paths = append(paths, f.Path)
	}
	if got, want := strings.Join(paths, " "), "commands/c.md rules/mine.md"; got != want {
		t.Errorf("dead specs = %q, want %q", got, want)
	}
}

// sync leaves a portable on: hook out of an external adapter's bundle, as
// it maps no native event for that target, so no tool runs it: lint,
// validate and the hook form say so. A native event hook reaches the
// adapter, which may run it, so it is not called unread.
func TestLintValidateAndHookForm_CallAPortableHookAnExternalAdapterNeverGetsUnread(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [fakex]\n")
	portable := filepath.Join(".agnostic-ai", "hooks", "portable.yaml")
	writeFile(t, portable, "name: portable\non: stop\ncommand: make lint\n")
	native := filepath.Join(".agnostic-ai", "hooks", "native.yaml")
	writeFile(t, native, "name: native\nevent: Stop\ncommand: make lint\n")
	writingAdapterOnPath(t, "fakex", "FAKEX.md")

	sentence := "hook spec not consumed by any enabled target; targets that support hooks: "
	lintOut, _, _ := runSplit(t, "lint")
	if _, found := lineWithPrefix(lintOut, "LINT004 [warn] "+portable+": "+sentence); !found {
		t.Errorf("lint did not call the portable hook unread:\n%s", lintOut)
	}
	if line, found := lineWithPrefix(lintOut, "LINT004 [warn] "+native+": "); found {
		t.Errorf("lint called the native hook unread: %s", line)
	}
	_, notes, _ := runSplit(t, "validate")
	if _, found := lineWithPrefix(notes, "note: LINT004 "+portable+": "+sentence); !found {
		t.Errorf("validate did not note the portable hook:\n%s", notes)
	}
	if line, found := lineWithPrefix(notes, "note: LINT004 "+native+": "); found {
		t.Errorf("validate noted the native hook: %s", line)
	}
	rec := hookEditRequest(t, newEditHandler(dir, false), hookEditBody("lint-on-stop", "stop", "make lint"))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "lint-on-stop.yaml: "+sentence) {
		t.Errorf("hook form saved a hook no tool runs: %d %s", rec.Code, rec.Body)
	}
}

// sync skips an external target whose adapter is not on PATH, so a rule
// scoped to that target alone reaches no tool. With the adapter on PATH
// it may, so lint and validate stay quiet.
func TestLintAndValidate_CallARuleUnreadOnlyWhenItsExternalAdapterIsMissing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		present bool
	}{{"adapter on PATH", true}, {"adapter missing", false}} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, fakex]\nbuiltins: []\n")
			rule := filepath.Join(".agnostic-ai", "rules", "r.md")
			writeFile(t, rule, "---\nname: r\ndescription: A rule.\ntargets: [fakex]\n---\nBe kind.\n")
			if tc.present {
				writingAdapterOnPath(t, "fakex", "FAKEX.md")
			}
			sentence := rule + ": rule spec not consumed by any enabled target; targets that support rules: "
			lintOut, _, _ := runSplit(t, "lint")
			_, lintFound := lineWithPrefix(lintOut, "LINT004 [warn] "+sentence)
			_, notes, _ := runSplit(t, "validate")
			_, noteFound := lineWithPrefix(notes, "note: LINT004 "+sentence)
			if lintFound == tc.present || noteFound == tc.present {
				t.Errorf("LINT004 from lint = %v, from validate = %v, want %v\nlint:\n%s\nvalidate:\n%s", lintFound, noteFound, !tc.present, lintOut, notes)
			}
		})
	}
}
