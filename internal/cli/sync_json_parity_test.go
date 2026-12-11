package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// writeSyncParityFixture lays out a project that reaches every part of
// the ledger both sync paths build: two targets, a skill they share, a
// merged MCP settings file with a user key, a hand-written whole MCP file
// that matches the render, and a rule with a mistyped key.
func writeSyncParityFixture(t *testing.T) {
	t.Helper()
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\nsync:\n  shared-skills: true\n")
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Reviews code\n---\nReview.\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\nglob: [\"**/*.go\"]\n---\nUse gofmt.\n")
	writeFile(t, ".agnostic-ai/mcps/docs.yaml", "name: docs\ndescription: Docs server.\ncommand: docs-server\n")
	writeFile(t, ".gemini/settings.json", "{\n  \"theme\": \"dark\"\n}\n")
	writeFile(t, ".mcp.json", "{\n  \"mcpServers\": {\n    \"docs\": {\n      \"command\": \"docs-server\"\n    }\n  }\n}\n")
}

// runSyncParityCopy runs the fixture through two syncs with args in a
// fresh directory: the first sync, then one after Claude's entry point
// moves. It returns the state file with its timestamp removed and every
// file on disk.
func runSyncParityCopy(t *testing.T, args ...string) (map[string]any, map[string]string) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	writeSyncParityFixture(t)
	if out, err := runCLI(t, args...); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\nsync:\n  shared-skills: true\noutputs:\n  claude:\n    file: .claude/CLAUDE.md\n")
	if out, err := runCLI(t, args...); err != nil {
		t.Fatalf("%v after the move: %v\n%s", args, err, out)
	}
	return syncParitySnapshot(t)
}

// syncParitySnapshot returns the state file without its timestamp and
// every other file under the working directory, a link as its target.
func syncParitySnapshot(t *testing.T) (map[string]any, map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(ledger.StateFilePath("."))
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	delete(state, "synced_at")
	files := map[string]string{}
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == ledger.StateFilePath(".") {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			files[filepath.ToSlash(path)] = "link to " + target
			return err
		}
		data, err := os.ReadFile(path)
		files[filepath.ToSlash(path)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return state, files
}

// reportSyncParity names each state field and file that differs.
func reportSyncParity(t *testing.T, textState, jsonState map[string]any, textFiles, jsonFiles map[string]string) {
	t.Helper()
	keys := map[string]struct{}{}
	for k := range textState {
		keys[k] = struct{}{}
	}
	for k := range jsonState {
		keys[k] = struct{}{}
	}
	for _, k := range sortedKeys(keys) {
		a, _ := json.Marshal(textState[k])
		b, _ := json.Marshal(jsonState[k])
		if string(a) != string(b) {
			t.Errorf("state %s differs:\n  sync:        %s\n  sync --json: %s", k, a, b)
		}
	}
	paths := map[string]struct{}{}
	for p := range textFiles {
		paths[p] = struct{}{}
	}
	for p := range jsonFiles {
		paths[p] = struct{}{}
	}
	for _, p := range sortedKeys(paths) {
		if textFiles[p] != jsonFiles[p] {
			t.Errorf("file %s differs:\n  sync:        %q\n  sync --json: %q", p, textFiles[p], jsonFiles[p])
		}
	}
}

// sync and sync --json build the ledger in two places. On the same
// project they leave the same files and the same state. The one field
// that differs on purpose is listed: --json prints no list of what each
// tool reads, so it keeps the targets unlisted for the next plain sync.
func TestSyncJSON_LeavesTheSameStateAsTextSync(t *testing.T) {
	isolateGit(t)
	silence(t)
	captureLog(t)
	textState, textFiles := runSyncParityCopy(t, "sync")
	jsonState, jsonFiles := runSyncParityCopy(t, "sync", "--json")
	if !reflect.DeepEqual(jsonState["listed"], []any{}) {
		t.Errorf("sync --json listed = %v, want none", jsonState["listed"])
	}
	delete(textState, "listed")
	delete(jsonState, "listed")
	reportSyncParity(t, textState, jsonState, textFiles, jsonFiles)

	// The fixture reaches each part of the ledger it is meant to.
	for _, want := range []string{".mcp.json.bak", ".claude/CLAUDE.md"} {
		if _, ok := textFiles[want]; !ok {
			t.Errorf("fixture wrote no %s: %v", want, slices.Sorted(maps.Keys(textFiles)))
		}
	}
	if _, ok := textFiles["CLAUDE.md"]; ok {
		t.Errorf("the moved entry point left CLAUDE.md behind")
	}
	// Where links fail, as on Windows without the symlink privilege,
	// shared skills stay copies.
	probe := t.TempDir()
	if err := os.Symlink(probe, filepath.Join(probe, "link")); err == nil {
		if !strings.HasPrefix(textFiles[".gemini/skills/review"], "link to ") {
			t.Errorf("the shared skill is not linked: %q", textFiles[".gemini/skills/review"])
		}
	} else if !strings.Contains(textFiles[".gemini/skills/review/SKILL.md"], "Review.") {
		t.Errorf("the shared skill has no copy: %q", textFiles[".gemini/skills/review/SKILL.md"])
	}
	merged, _ := textState["merged"].(map[string]any)
	if _, ok := ledgerEntry(merged, ".gemini/settings.json"); !ok {
		t.Errorf("ledger records no merged .gemini/settings.json: %v", textState["merged"])
	}
	if _, ok := textState["output_targets"]; !ok {
		t.Errorf("ledger records no writers")
	}
}

// sync --json goes on when an entry point fails to write. The entry
// points it wrote or skipped before the failure stay on disk and in the
// ledger with their readers, and the sweep keeps the prior outputs: the
// failure is no proof that any of them is stale.
func TestSyncJSON_AFailedEntryPointKeepsTheEarlierOnes(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\nUse gofmt.\n")
	runSyncOK(t)
	before := readStateFile(".")
	if err := os.Remove("GEMINI.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "GEMINI.md/blocker", "not a file\n")

	out, _ := runCLI(t, "sync", "--json")

	var result jsonOutput
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return strings.Contains(e.Message, "GEMINI.md") }) {
		t.Errorf("errors = %+v, want the GEMINI.md write failure", result.Errors)
	}
	for _, w := range result.Writes {
		if w.Action == "delete" {
			t.Errorf("a failed entry point write deleted %s", w.Path)
		}
	}
	if _, err := os.Stat("CLAUDE.md"); err != nil {
		t.Errorf("CLAUDE.md: %v", err)
	}
	if !slices.ContainsFunc(result.Skipped, func(r fileRecord) bool { return r.Path == "CLAUDE.md" }) &&
		!slices.ContainsFunc(result.Writes, func(r fileRecord) bool { return r.Path == "CLAUDE.md" }) {
		t.Errorf("the report leaves out CLAUDE.md:\n%s", out)
	}
	state := readStateFile(".")
	for _, p := range before.Outputs {
		if !slices.Contains(state.Outputs, p) {
			t.Errorf("ledger lost %s: %v", p, state.Outputs)
		}
	}
	if got, _ := ledgerEntry(state.OutputTargets, "CLAUDE.md"); !slices.Equal(got, []string{"claude"}) {
		t.Errorf("CLAUDE.md writers = %v, want [claude]", got)
	}
}

// With no configured targets, the targets named on the command line are
// the whole run. A failed entry point still leaves the run incomplete,
// so the sweep keeps codex's AGENTS.md, which the run never reached.
func TestSyncJSON_AFailedEntryPointKeepsTheOthersWithNoConfiguredTargets(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini, codex]\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\nUse gofmt.\n")
	runSyncOK(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: []\n")
	if err := os.Remove("GEMINI.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "GEMINI.md/blocker", "not a file\n")

	out, _ := runCLI(t, "sync", "--json", "--allow-empty-targets", "-t", "gemini,codex")

	var result jsonOutput
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return strings.Contains(e.Message, "GEMINI.md") }) {
		t.Fatalf("errors = %+v, want the GEMINI.md write failure", result.Errors)
	}
	for _, w := range result.Writes {
		if w.Action == "delete" {
			t.Errorf("a failed entry point write deleted %s", w.Path)
		}
	}
	if _, err := os.Stat("AGENTS.md"); err != nil {
		t.Errorf("AGENTS.md: %v", err)
	}
	if !inLedger(readStateFile(".").Outputs, "AGENTS.md") {
		t.Errorf("ledger lost AGENTS.md: %v", readStateFile(".").Outputs)
	}
}

// An entry point written before a failed one keeps its readers in the
// ledger, so a later move of Claude's file is counted on claude.
func TestSyncJSON_AFailedEntryPointRecordsTheReadersOfTheEarlierOnes(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\nUse gofmt.\n")
	runSyncOK(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\noutputs:\n  claude:\n    file: .claude/CLAUDE.md\n")
	if err := os.Remove("GEMINI.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "GEMINI.md/blocker", "not a file\n")

	out, _ := runCLI(t, "sync", "--json")

	var result jsonOutput
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return strings.Contains(e.Message, "GEMINI.md") }) {
		t.Fatalf("errors = %+v, want the GEMINI.md write failure", result.Errors)
	}
	const moved = ".claude/CLAUDE.md"
	state := readStateFile(".")
	if !inLedger(state.Outputs, moved) {
		t.Fatalf("ledger misses %s: %v", moved, state.Outputs)
	}
	if got, _ := ledgerEntry(state.OutputTargets, moved); !slices.Equal(got, []string{"claude"}) {
		t.Errorf("%s writers = %v, want [claude]", moved, got)
	}
}

// A plain sync stops on a failed target and undoes what the run wrote
// before the error, keeping the last ledger, where sync --json keeps
// those writes and ledgers them
// (TestSyncJSON_AFailedTargetReportsAndLedgersItsEarlierWrites).
func TestSync_AFailedTargetRollsBackItsEarlierWrites(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [amp]\nsync:\n  collision-policy: prefer-spec\n")
	writeFile(t, ".agnostic-ai/mcps/gh.yaml", "name: gh\ncommand: npx\n")
	runSyncOK(t)
	before, err := os.ReadFile(ledger.StateFilePath("."))
	if err != nil {
		t.Fatal(err)
	}
	skill := ".agents/skills/review/SKILL.md"
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Review code.\n---\nReview.\n")
	writeFile(t, ".amp/settings.json", "{")

	if out, err := runCLI(t, "sync"); err == nil {
		t.Fatalf("sync passed with a broken amp settings file:\n%s", out)
	}

	if _, err := os.Lstat(skill); !os.IsNotExist(err) {
		t.Errorf("%s survived the rollback: %v", skill, err)
	}
	after, err := os.ReadFile(ledger.StateFilePath("."))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("a failed sync rewrote the ledger:\n%s", after)
	}
}

// runSyncJSONResult runs sync --json with args and decodes its output.
func runSyncJSONResult(t *testing.T, args ...string) jsonOutput {
	t.Helper()
	out, runErr := runRoot(t, append([]string{"sync", "--json"}, args...)...)
	var result jsonOutput
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON: %v (run: %v)\n%s", err, runErr, out)
	}
	return result
}

// noDeletes names each file a JSON run reports as deleted.
func noDeletes(t *testing.T, result jsonOutput) {
	t.Helper()
	for _, w := range result.Writes {
		if w.Action == "delete" {
			t.Errorf("a failed write deleted %s", w.Path)
		}
	}
}

// A failed target leaves the run partial even when no target is
// configured and the command line names it, so the sweep keeps the
// Amp setup script the target never reached.
func TestSyncJSON_AFailedTargetKeepsItsOutputsWithNoConfiguredTargets(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [amp]\nsync:\n  collision-policy: prefer-spec\n")
	writeFile(t, ".agnostic-ai/environments/dev.yaml", "name: dev\ninstall: npm ci\n")
	writeFile(t, ".agnostic-ai/mcps/gh.yaml", "name: gh\ncommand: npx\n")
	runSyncOK(t)
	const setup = ".agents/setup"
	if !inLedger(readStateFile(".").Outputs, setup) {
		t.Fatalf("fixture: ledger misses %s: %v", setup, readStateFile(".").Outputs)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: []\nsync:\n  collision-policy: prefer-spec\n")
	writeFile(t, ".amp/settings.json", "{")

	result := runSyncJSONResult(t, "--allow-empty-targets", "-t", "amp")

	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return e.Target == "amp" }) {
		t.Fatalf("errors = %+v, want the amp failure", result.Errors)
	}
	noDeletes(t, result)
	if _, err := os.Stat(filepath.FromSlash(setup)); err != nil {
		t.Errorf("%s: %v", setup, err)
	}
	if !inLedger(readStateFile(".").Outputs, setup) {
		t.Errorf("ledger lost %s: %v", setup, readStateFile(".").Outputs)
	}
}

// A failed output manifest write leaves the run partial, so the sweep
// keeps the previous manifest on disk and in the ledger.
func TestSyncJSON_AFailedManifestWriteKeepsThePreviousOne(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nsync:\n  output-manifest: true\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\nUse gofmt.\n")
	runSyncOK(t)
	manifest := filepath.FromSlash(outputManifestPath)
	before, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(manifest, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(manifest, 0o644) })
	writeFile(t, ".agnostic-ai/rules/tests.md", "---\ndescription: Tests\n---\nRun go test.\n")

	result := runSyncJSONResult(t)

	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return strings.Contains(e.Message, "outputs.lock") }) {
		t.Skipf("a read-only manifest did not fail the write here: %+v", result.Errors)
	}
	noDeletes(t, result)
	after, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatalf("the failed write removed the manifest: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("manifest changed:\n%s", after)
	}
	if !inLedger(readStateFile(".").Outputs, outputManifestPath) {
		t.Errorf("ledger lost %s: %v", manifest, readStateFile(".").Outputs)
	}
}

// A dry run previews the merged files the real run strips. A target that
// does not load leaves the real run partial, so it strips none, even when
// the target is not a configured one: the preview must agree. -t resolves
// its names before the run, so the pass is built here directly.
func TestSyncDryRun_AnUnloadedTargetPreviewsNoMergedCleanup(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\n")
	writeFile(t, ".agnostic-ai/mcps/docs.yaml", "name: docs\ndescription: Docs server.\ncommand: docs-server\n")
	writeFile(t, ".gemini/settings.json", "{\n  \"theme\": \"dark\"\n}\n")
	runSyncOK(t)
	if _, ok := ledgerEntry(readStateFile(".").Merged, ".gemini/settings.json"); !ok {
		t.Fatalf("fixture: ledger records no merged .gemini/settings.json")
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	preview := func(complete bool) string {
		w := newPassWrites(nil)
		w.emitted = []string{"claude"}
		w.complete = complete
		sess := adapters.NewSession(adapters.DiscardNotes)
		sess.SetProjectRoot(".")
		return captureStdout(t, func() {
			if err := w.writeEntryPoints(sess, cfg, b, []string{"claude", "fakex"}, readStateFile("."), syncRunOptions{dryRun: true}, true); err != nil {
				t.Errorf("writeEntryPoints: %v", err)
			}
		})
	}
	const rewrite = "--- .gemini/settings.json ---"
	if got := preview(true); !strings.Contains(got, rewrite) {
		t.Fatalf("fixture: a complete pass previews no cleanup:\n%s", got)
	}
	if got := preview(false); strings.Contains(got, rewrite) {
		t.Errorf("a partial pass previews a cleanup the real run does not make:\n%s", got)
	}
}

// syncThenTrackAFolderAtGEMINI syncs claude and gemini in a Git repo,
// then puts a folder with a committed file where GEMINI.md was, so the
// next sync fails to write that entry point.
func syncThenTrackAFolderAtGEMINI(t *testing.T) {
	t.Helper()
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, gemini]\ngitignore:\n  enabled: true\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\nUse gofmt.\n")
	runSyncOK(t)
	if err := os.Remove("GEMINI.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "GEMINI.md/notes.md", "my notes\n")
	git(t, dir, "add", "-f", "GEMINI.md/notes.md")
	git(t, dir, "commit", "-q", "-m", "notes")
}

// A partial pass keeps the prior ledger's GEMINI.md, now a folder of the
// user's files. --untrack takes out of the index only what the pass
// wrote, never a file under a path it kept.
func TestSyncJSON_UntrackLeavesFilesUnderAKeptPath(t *testing.T) {
	syncThenTrackAFolderAtGEMINI(t)

	result := runSyncJSONResult(t, "--untrack")

	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return strings.Contains(e.Message, "GEMINI.md") }) {
		t.Fatalf("errors = %+v, want the GEMINI.md write failure", result.Errors)
	}
	if got := git(t, ".", "ls-files", "GEMINI.md/notes.md"); got != "GEMINI.md/notes.md" {
		t.Errorf("sync --json --untrack took GEMINI.md/notes.md out of the index: %q", got)
	}
}

// runSyncJSONWithStderr runs sync --json with args and returns the
// decoded result and what the run printed to stderr.
func runSyncJSONWithStderr(t *testing.T, args ...string) (jsonOutput, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(append([]string{"sync", "--json"}, args...))
	runErr := root.Execute()
	var result jsonOutput
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("invalid JSON: %v (run: %v)\n%s", err, runErr, stdout.String())
	}
	return result, stderr.String()
}

// A failed sweep keeps every earlier output in the ledger, here a former
// output that is now a folder of the user's files. --untrack skips the
// run and says so, and the committed file under that folder stays in the
// index.
func TestSyncJSON_UntrackSkipsAfterAFailedSweep(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: true\n")
	for _, name := range []string{"style", "tests", "keep"} {
		writeFile(t, ".agnostic-ai/rules/"+name+".md", "---\ndescription: "+name+"\n---\nA rule.\n")
	}
	runSyncOK(t)
	for _, name := range []string{"style", "tests"} {
		if err := os.Remove(".agnostic-ai/rules/" + name + ".md"); err != nil {
			t.Fatal(err)
		}
	}
	// An unreadable former output fails the sweep.
	blocked := filepath.Join(".claude", "rules", "tests.md")
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o644) })
	if _, err := os.ReadFile(blocked); err == nil {
		t.Skip("filesystem permits reading a mode-000 file")
	}
	if err := os.Remove(filepath.Join(".claude", "rules", "style.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".claude/rules/style.md/notes.md", "my notes\n")
	git(t, dir, "add", "-f", ".claude/rules/style.md/notes.md")
	git(t, dir, "commit", "-q", "-m", "notes")

	result, stderr := runSyncJSONWithStderr(t, "--untrack")

	if !slices.ContainsFunc(result.Errors, func(e errorRecord) bool { return strings.Contains(e.Message, "tests.md") }) {
		t.Fatalf("errors = %+v, want the failed sweep of %s", result.Errors, blocked)
	}
	if got := git(t, ".", "ls-files", ".claude/rules/style.md/notes.md"); got != ".claude/rules/style.md/notes.md" {
		t.Errorf("sync --json --untrack took the committed file out of the index: %q", got)
	}
	if !strings.Contains(stderr, untrackSkippedNote) {
		t.Errorf("stderr does not say --untrack was skipped:\n%s", stderr)
	}
}

// A complete pass untracks a generated file Git tracks and ignores, as
// before.
func TestSyncJSON_UntrackStillRunsOnACompletePass(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: true\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\nUse gofmt.\n")
	runSyncOK(t)
	git(t, dir, "add", "-f", ".claude/rules/style.md")
	git(t, dir, "commit", "-q", "-m", "generated")

	result, stderr := runSyncJSONWithStderr(t, "--untrack")

	if !slices.ContainsFunc(result.Writes, func(r fileRecord) bool {
		return r.Action == "untracked" && r.Path == ".claude/rules/style.md"
	}) {
		t.Errorf("writes = %+v, want .claude/rules/style.md untracked", result.Writes)
	}
	if got := git(t, ".", "ls-files", ".claude/rules/style.md"); got != "" {
		t.Errorf("the generated file is still in the index: %q", got)
	}
	if strings.Contains(stderr, untrackSkippedNote) {
		t.Errorf("a complete pass says --untrack was skipped:\n%s", stderr)
	}
}

// inLedger reports whether paths holds p, written with slashes, in either
// spelling: the ledger keeps each path as the adapter emitted it.
func inLedger(paths []string, p string) bool {
	return slices.Contains(paths, p) || slices.Contains(paths, filepath.FromSlash(p))
}

// ledgerEntry returns the value m keeps for p, written with slashes, in
// either spelling.
func ledgerEntry[V any](m map[string]V, p string) (V, bool) {
	if v, ok := m[p]; ok {
		return v, true
	}
	v, ok := m[filepath.FromSlash(p)]
	return v, ok
}
