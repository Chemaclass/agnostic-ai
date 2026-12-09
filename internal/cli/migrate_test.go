package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// migrationFixture copies testdata/migrate/<id> into a fresh project
// directory and makes it the working directory.
func migrationFixture(t *testing.T, id string) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("testdata", "migrate", id))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("migration %s has no fixture at testdata/migrate/%s: %v", id, id, err)
	}
	dir := testutil.TempCwd(t)
	if err := copyTree(t.Context(), src, dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Every registered migration keeps what sync writes: sync, migrate, then
// sync --check passes. A second run finds nothing to rewrite.
func TestMigrate_EveryMigrationKeepsSyncedOutputAndIsIdempotent(t *testing.T) {
	for _, m := range specMigrations {
		t.Run(m.ID, func(t *testing.T) {
			migrationFixture(t, m.ID)
			silence(t)
			captureLogOut(t)
			// Sync refuses an unmarked MCP literal (LINT035), so that old
			// form has no output to keep; migrate is how it syncs again.
			if m.ID == secretsMCPLiteralsMigration.ID {
				if _, err := runCLI(t, "sync"); err == nil {
					t.Fatal("sync must refuse the unmarked literals before migrate")
				}
			} else {
				mustSync(t)
			}

			out, err := runCLI(t, "migrate", "--only", m.Group)
			if err != nil || !strings.Contains(out, m.ID+": ") {
				t.Fatalf("migrate: %v\n%s", err, out)
			}
			if m.ID == secretsMCPLiteralsMigration.ID {
				mustSync(t)
			}
			if out, err := runCLI(t, "sync", "--check", "--gitignore=off"); err != nil {
				t.Errorf("sync --check after migrate: %v\n%s", err, out)
			}
			for _, p := range planMigrations(migrationScope{root: "."}, []specMigration{m}) {
				if p.planErr != nil || len(p.changes) > 0 {
					t.Errorf("a second run must find nothing to rewrite, only skips: %+v", p.changes)
				}
			}
		})
	}
}

// The same invariant for the user source: sync --scope user, migrate
// --scope user, then sync --scope user --check passes, against the fixture in
// testdata/migrate-global/<id>.
func TestMigrate_EveryUserMigrationKeepsSyncedOutputAndIsIdempotent(t *testing.T) {
	for _, m := range specMigrations {
		if m.ProjectOnly {
			continue
		}
		t.Run(m.ID, func(t *testing.T) {
			src, err := filepath.Abs(filepath.Join("testdata", "migrate-global", m.ID))
			if err != nil {
				t.Fatal(err)
			}
			_, source := userAgentTestHome(t)
			if _, err := os.Stat(src); err != nil {
				t.Fatalf("migration %s has no user fixture at testdata/migrate-global/%s; mark it ProjectOnly if the user source never had its old form: %v", m.ID, m.ID, err)
			}
			if err := copyTree(t.Context(), src, source); err != nil {
				t.Fatal(err)
			}
			silence(t)
			captureLogOut(t)
			if out, err := runCLI(t, "sync", "--scope", "user"); err != nil {
				t.Fatalf("sync --scope user: %v\n%s", err, out)
			}

			out, err := runCLI(t, "migrate", "--scope", "user", "--only", m.Group)
			if err != nil || !strings.Contains(out, m.ID+": ") {
				t.Fatalf("migrate --scope user: %v\n%s", err, out)
			}
			if out, err := runCLI(t, "sync", "--scope", "user", "--check"); err != nil {
				t.Errorf("sync --scope user --check after migrate: %v\n%s", err, out)
			}
			for _, p := range planMigrations(migrationScope{root: source, userLevel: true}, []specMigration{m}) {
				if p.planErr != nil || len(p.changes) > 0 {
					t.Errorf("a second run must find nothing to rewrite, only skips: %+v", p.changes)
				}
			}
		})
	}
}

// userMigrationFixture copies testdata/migrate-global/<id> into a fresh
// user source and returns its source root.
func userMigrationFixture(t *testing.T, id string) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("testdata", "migrate-global", id))
	if err != nil {
		t.Fatal(err)
	}
	_, source := userAgentTestHome(t)
	if err := copyTree(t.Context(), src, source); err != nil {
		t.Fatal(err)
	}
	silence(t)
	return source
}

func TestMigrate_UserSecretsDryRunRedactsAndTheRunKeepsSyncedOutput(t *testing.T) {
	source := userMigrationFixture(t, "secrets-mcp-literals")
	captureLogOut(t)
	if out, err := runCLI(t, "sync", "--scope", "user"); err != nil {
		t.Fatalf("sync --scope user: %v\n%s", err, out)
	}

	out, err := runCLI(t, "migrate", "--scope", "user", "--only", "secrets", "--dry-run")
	if err != nil || !strings.Contains(out, "would rewrite "+filepath.ToSlash(filepath.Join(source, "mcps", "app.yaml"))) || !strings.Contains(out, "+  NODE_ENV: !literal <redacted>") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if strings.Contains(out, "production") || strings.Contains(out, "eu-west-1") {
		t.Errorf("the dry run must not print a value:\n%s", out)
	}
	if out, err := runCLI(t, "migrate", "--scope", "user", "--only", "secrets"); err != nil {
		t.Fatalf("migrate --scope user: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(source, "mcps", "app.yaml"))
	if err != nil || !strings.Contains(string(got), "NODE_ENV: !literal production   # keep this comment\n") {
		t.Errorf("app.yaml must mark the plain value: %v\n%s", err, got)
	}
	if local, _ := os.ReadFile(filepath.Join(source, "local", "mcps", "app.yaml")); !strings.Contains(string(local), "DEBUG: !literal \"1\"") {
		t.Errorf("the local/ layer must be rewritten on its own:\n%s", local)
	}
	if out, err := runCLI(t, "sync", "--scope", "user", "--check"); err != nil {
		t.Errorf("sync --scope user --check: %v\n%s", err, out)
	}
}

func TestMigrate_UserCapabilitiesRewritesToolsAsCan(t *testing.T) {
	source := userMigrationFixture(t, "capabilities-agent-tools")
	captureLogOut(t)
	if out, err := runCLI(t, "sync", "--scope", "user"); err != nil {
		t.Fatalf("sync --scope user: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate", "--scope", "user", "--only", "capabilities"); err != nil {
		t.Fatalf("migrate --scope user: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(source, "agents", "reviewer.md"))
	if err != nil || !strings.Contains(string(got), "\ncan: [") || strings.Contains(string(got), "\ntools:") {
		t.Errorf("reviewer.md must use can:: %v\n%s", err, got)
	}
	if out, err := runCLI(t, "sync", "--scope", "user", "--check"); err != nil {
		t.Errorf("sync --scope user --check: %v\n%s", err, out)
	}
}

func TestMigrate_UserLeavesPackSpecsAndNamesThePack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	_, source := userAgentTestHome(t)
	silence(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	files := map[string]string{
		filepath.Join("mcps", "app.yaml"):      "name: app\ncommand: npx\nenv:\n  NODE_ENV: production\n",
		filepath.Join("agents", "explorer.md"): "---\nname: explorer\ndescription: Maps the codebase.\ntools: [Read, WebFetch]\n---\n\nList files.\n",
	}
	for rel, body := range files {
		writeFile(t, filepath.Join(source, "packs", "acme", rel), body)
		if err := os.MkdirAll(filepath.Join(source, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..", "packs", "acme", rel), filepath.Join(source, rel)); err != nil {
			t.Fatal(err)
		}
	}

	out, err := runCLI(t, "migrate", "--scope", "user", "--only", "secrets,capabilities")
	if err != nil {
		t.Fatalf("migrate --scope user: %v\n%s", err, out)
	}
	for rel, body := range files {
		if !strings.Contains(out, "skipped "+filepath.ToSlash(filepath.Join(source, rel))+": is in pack acme") {
			t.Errorf("%s must be a skip that names the pack:\n%s", rel, out)
		}
		if got, _ := os.ReadFile(filepath.Join(source, "packs", "acme", rel)); string(got) != body {
			t.Errorf("the pack's %s must stay as written:\n%s", rel, got)
		}
	}
}

func TestMigrate_UserRewritesTheHomeAndLocalLayerAndKeepsModes(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("testdata", "migrate-global", "hooks-portable-events"))
	if err != nil {
		t.Fatal(err)
	}
	_, source := userAgentTestHome(t)
	if err := copyTree(t.Context(), src, source); err != nil {
		t.Fatal(err)
	}
	silence(t)
	local := filepath.Join(source, "local", "hooks", "stop-check.yaml")
	if err := os.Chmod(local, 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := runCLI(t, "migrate", "--scope", "user", "--list")
	if err != nil || strings.Contains(out, "config-file-name") || !strings.Contains(out, "2 to rewrite, 0 skipped  hooks-portable-events ") {
		t.Fatalf("--scope user --list must leave out project-only migrations: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate", "--scope", "user"); err != nil || !strings.Contains(out, "rewrote "+filepath.ToSlash(local)) {
		t.Fatalf("migrate --scope user: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(source, "hooks", "guard-shell.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := "# Keep this comment: migrations must not reformat hooks.\n" +
		"name: guard-shell\n" +
		"description: Block force pushes.\n" +
		"targets: [claude, codex]\n" +
		"on: before-tool   # before the tool runs\n" +
		"match: 'shell'\n" +
		"command: \"$HOME/.agnostic-ai/scripts/guard-shell.py\"\n"
	if string(got) != want {
		t.Errorf("guard-shell.yaml =\n%s\nwant:\n%s", got, want)
	}
	if info, err := os.Stat(local); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("a local/ rewrite must keep the file mode: %v %v", err, info.Mode())
	}

	testutil.Chdir(t, source)
	if _, err := runCLI(t, "migrate"); err == nil || !strings.Contains(err.Error(), "run `agnostic-ai migrate --scope user`") {
		t.Errorf("migrate in the user source must point at --scope user: %v", err)
	}
}

func TestMigrate_SkipsASymlinkIntoAPackAndNamesThePack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	packHook := filepath.Join(dir, ".agnostic-ai", "packs", "acme", "hooks", "pack-stop.yaml")
	writeFile(t, packHook, "name: pack-stop\nevent: Stop\ncommand: 'true'\n")
	if err := os.Symlink(filepath.Join("..", "packs", "acme", "hooks", "pack-stop.yaml"), filepath.Join(dir, ".agnostic-ai", "hooks", "pack-stop.yaml")); err != nil {
		t.Fatal(err)
	}

	if out, err := runCLI(t, "migrate", "--list"); err != nil || !strings.Contains(out, "skipped; update pack acme") {
		t.Errorf("--list must name the pack to update: %v\n%s", err, out)
	}
	out, err := runCLI(t, "migrate", "--only", "hooks")
	if err != nil || !strings.Contains(out, "skipped .agnostic-ai/hooks/pack-stop.yaml: is in pack acme, which migrate never rewrites") {
		t.Fatalf("a symlink into a pack must be a skip that names the pack: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(packHook); string(got) != "name: pack-stop\nevent: Stop\ncommand: 'true'\n" {
		t.Errorf("the pack's file must stay as written:\n%s", got)
	}
}

// A user source can be a project's .agnostic-ai, with its packs beside
// the user specs.
func TestMigrate_UserSkipsASymlinkIntoAPack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	_, source := userAgentTestHome(t)
	silence(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	packHook := filepath.Join(source, "packs", "acme", "hooks", "guard.yaml")
	body := "name: guard\ntarget: claude\nevent: Stop\ncommand: 'true'\n"
	writeFile(t, packHook, body)
	if err := os.MkdirAll(filepath.Join(source, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "packs", "acme", "hooks", "guard.yaml"), filepath.Join(source, "hooks", "guard.yaml")); err != nil {
		t.Fatal(err)
	}

	out, err := runCLI(t, "migrate", "--scope", "user")
	if err != nil || !strings.Contains(out, "is in pack acme, which migrate never rewrites") {
		t.Fatalf("a user symlink into a pack must be a skip: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(packHook); string(got) != body {
		t.Errorf("the pack's file must stay as written:\n%s", got)
	}
}

func TestWriteMigrationChange_RefusesASymlinkRetargetedSinceThePlan(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	checked, other, link := filepath.Join(dir, "checked.yaml"), filepath.Join(dir, "other.yaml"), filepath.Join(dir, "link.yaml")
	writeFile(t, checked, "event: Stop\n")
	writeFile(t, other, "event: Stop\n")
	if err := os.Symlink(checked, link); err != nil {
		t.Fatal(err)
	}
	planned, _ := migrationScope{root: dir}.keepInSpecRoots([]migrationChange{{Path: link, Before: "event: Stop\n", After: "on: stop\n"}})
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}

	if err := writeMigrationChange(planned[0]); err == nil || !strings.Contains(err.Error(), "not the file the plan checked") {
		t.Errorf("a retargeted symlink must fail: %v", err)
	}
	if got, _ := os.ReadFile(other); string(got) != "event: Stop\n" {
		t.Errorf("the new target must stay as written: %s", got)
	}
}

func TestMigrate_RewritesTheFileASymlinkPointsAtAndKeepsTheLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	link := filepath.Join(dir, ".agnostic-ai", "hooks", "stop-check.yaml")
	shared := filepath.Join(dir, "shared", "stop-check.yaml")
	body, err := os.ReadFile(link)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, shared, string(body))
	if err := os.Chmod(shared, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "shared", "stop-check.yaml"), link); err != nil {
		t.Fatal(err)
	}

	if out, err := runCLI(t, "migrate", "--only", "hooks"); err != nil || !strings.Contains(out, "rewrote .agnostic-ai/hooks/stop-check.yaml") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink must stay a symlink: %v", err)
	}
	got, err := os.ReadFile(shared)
	if err != nil || !strings.Contains(string(got), "on: stop\n") {
		t.Errorf("the file the symlink points at must hold the rewrite: %v\n%s", err, got)
	}
	if info, err := os.Stat(shared); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the rewrite must keep the file mode: %v %v", err, info.Mode())
	}
}

func TestMigrate_RegistryIDsAreGroupPrefixedAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range specMigrations {
		if seen[m.ID] || !strings.HasPrefix(m.ID, m.Group+"-") || m.Release == "" || m.Summary == "" || m.Plan == nil {
			t.Errorf("migration %+v must have a unique <group>-<what> ID, a release, a summary, and a plan", m)
		}
		seen[m.ID] = true
	}
}

func TestMigrate_ConfigFileNameRenamesAndKeepsBytesAndMode(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	legacy := filepath.Join(dir, "agnostic.config.yaml")
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := runCLI(t, "migrate", "--dry-run")
	if err != nil || !strings.Contains(out, "would rename agnostic.config.yaml -> agnostic-ai.yaml") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if !exists(legacy) || exists(filepath.Join(dir, "agnostic-ai.yaml")) {
		t.Fatal("--dry-run must write nothing")
	}

	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "renamed agnostic.config.yaml -> agnostic-ai.yaml") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	after, err := os.ReadFile(filepath.Join(dir, "agnostic-ai.yaml"))
	if err != nil || string(after) != string(before) || exists(legacy) {
		t.Fatalf("the rename must keep the bytes, comments included, and drop the old file: %v\n%s", err, after)
	}
	if info, err := os.Stat(filepath.Join(dir, "agnostic-ai.yaml")); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("the rename must keep the file mode: %v %v", err, info.Mode())
	}
}

func TestMigrate_ConfigFileNameSkipsWhenBothFilesExist(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")

	out, err := runCLI(t, "migrate")
	if err != nil || !strings.Contains(out, "skipped agnostic.config.yaml: agnostic-ai.yaml exists and wins") {
		t.Fatalf("both files: %v\n%s", err, out)
	}
	if !exists(filepath.Join(dir, "agnostic.config.yaml")) {
		t.Error("a skip must leave the file")
	}
}

func TestMigrate_ListAndOnly(t *testing.T) {
	newProject(t)
	out, err := runCLI(t, "migrate", "--list")
	if err != nil || !strings.Contains(out, "does not apply  config-file-name ") {
		t.Errorf("--list: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "no migrations apply") {
		t.Errorf("nothing to do: %v\n%s", err, out)
	}
	if _, err := runCLI(t, "migrate", "--only", "nope"); err == nil || !strings.Contains(err.Error(), `no migration group "nope"; groups: capabilities, config, hooks, mcps, secrets`) {
		t.Errorf("an unknown group must fail and list the groups: %v", err)
	}
	if _, err := runCLI(t, "migrate", "--only", ""); err == nil || !strings.Contains(err.Error(), "--only needs a value") {
		t.Errorf("an empty --only must fail, not run everything: %v", err)
	}
}

func TestMigrate_QuietPrintsOnlySkips(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	out, err := runCLI(t, "-q", "migrate")
	if err != nil || strings.TrimSpace(out) != "config-file-name: skipped agnostic.config.yaml: agnostic-ai.yaml exists and wins; remove agnostic.config.yaml by hand once it holds nothing you need" {
		t.Errorf("-q output = %q, %v", out, err)
	}
}

func TestMigrate_OutsideAProjectFailsLikeOtherCommands(t *testing.T) {
	testutil.TempCwd(t)
	if _, err := runCLI(t, "migrate"); err == nil || !strings.Contains(err.Error(), "no agnostic-ai.yaml") {
		t.Errorf("migrate outside a project = %v", err)
	}
}

func TestRedactMigrationLines_HidesSecretsAndKeepsReferences(t *testing.T) {
	got := redactMigrationLines([]string{
		"env:",
		"  GITHUB_TOKEN: ghp_abcdefghijklmnop1234",
		"  API_KEY: ${API_KEY}",
		"  NODE_ENV: production",
		"  - --token=sk-live-abcdefghij123456",
		"url: https://h/mcp?token=abc123secret",
		"password: |",
		"  hunter2-plain",
		"next: kept",
		`args: ["--api-key", "abc123secretvalue"]`,
		"args:",
		"  - --api-key",
		"  - abc123secretvalue",
		"  - https://user:pa55word@host/mcp",
		"  - --port",
		"  - 8080",
		"headers:   # sent on every request",
		"  X-Team: platform",
		"  Authorization: ${AUTH_HEADER}",
		"url: https://mcp.example.com/sse",
		"servers:",
		"  - env:",
		"      REGION: eu-west-1",
		"    args:",
		"    - ${WORKSPACE}",
		"    - --verbose",
		"  - name: kept",
		"color: \"#fff\"",
		"password: \"#hunter2\"",
		"args: &shared",
		"  - M4c5W7p9Q2z3",
		"env: !!map",
		"  REGION: eu-west-1",
		"'headers':",
		"  X-Team: platform",
		"password:",
		"  hunter2-plain",
		"after: kept",
	})
	want := []string{
		"env:",
		"  GITHUB_TOKEN: <redacted>",
		"  API_KEY: ${API_KEY}",
		"  NODE_ENV: <redacted>",
		"  - <redacted>",
		"url: <redacted>",
		"password: <redacted>",
		"  <redacted>",
		"next: kept",
		"args: <redacted>",
		"args:",
		"  - <redacted>",
		"  - <redacted>",
		"  - <redacted>",
		"  - <redacted>",
		"  - <redacted>",
		"headers:   # sent on every request",
		"  X-Team: <redacted>",
		"  Authorization: ${AUTH_HEADER}",
		"url: <redacted>",
		"servers:",
		"  - env:",
		"      REGION: <redacted>",
		"    args:",
		"    - ${WORKSPACE}",
		"    - <redacted>",
		"  - name: kept",
		"color: \"#fff\"",
		"password: <redacted>",
		"args: &shared",
		"  - <redacted>",
		"env: !!map",
		"  REGION: <redacted>",
		"'headers':",
		"  X-Team: <redacted>",
		"password:",
		"  <redacted>",
		"after: kept",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMigrate_ConfigFileNameFinishesAnInterruptedRename(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	body, err := os.ReadFile(filepath.Join(dir, "agnostic.config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), string(body))

	out, err := runCLI(t, "migrate")
	if err != nil || !strings.Contains(out, "removed agnostic.config.yaml") {
		t.Fatalf("both files with the same bytes: %v\n%s", err, out)
	}
	if exists(filepath.Join(dir, "agnostic.config.yaml")) || !exists(filepath.Join(dir, "agnostic-ai.yaml")) {
		t.Error("the run must remove only the old file")
	}
}

func TestMigrate_ConfigFileNameSkipsWhenTheNewNameIsABrokenSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := migrationFixture(t, "config-file-name")
	if err := os.Symlink("missing.yaml", filepath.Join(dir, "agnostic-ai.yaml")); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "migrate")
	if err != nil || !strings.Contains(out, "skipped agnostic.config.yaml: agnostic-ai.yaml is a broken symlink") {
		t.Fatalf("broken symlink: %v\n%s", err, out)
	}
}

func TestMigrate_ConfigFileNameSkipsWhenGitIgnoresTheNewName(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "agnostic.config.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".gitignore"), "*.yaml\n")
	git(t, dir, "add", "-f", ".gitignore", "agnostic.config.yaml")

	out, err := runCLI(t, "migrate")
	if err != nil || !strings.Contains(out, "skipped agnostic.config.yaml: git ignores agnostic-ai.yaml") {
		t.Fatalf("ignored new name: %v\n%s", err, out)
	}
	if !exists(filepath.Join(dir, "agnostic.config.yaml")) {
		t.Error("a skip must leave the tracked file")
	}
}

func TestMigrate_ListAndDryRunAreExclusive(t *testing.T) {
	newProject(t)
	_, err := runCLI(t, "migrate", "--list", "--dry-run")
	if err == nil || !strings.HasPrefix(err.Error(), "[AAI-302] --list cannot be combined with --dry-run") {
		t.Errorf("--list with --dry-run must fail with the coded conflict, not ignore --dry-run: %v", err)
	}
}

// A content rewrite is the path the first config rename never takes: the
// dry run prints a redacted diff, and the run rewrites in place.
func TestMigrate_ContentRewriteShowsARedactedDiffAndWritesInPlace(t *testing.T) {
	dir := newProject(t)
	spec := filepath.Join(dir, "spec.yaml")
	before := "token: ghp_abcdefghijklmnop1234\nmode: old\n"
	after := "token: ghp_abcdefghijklmnop1234\nmode: new\n"
	writeFile(t, spec, before)
	registry := specMigrations
	t.Cleanup(func() { specMigrations = registry })
	specMigrations = []specMigration{{
		ID: "test-rewrite", Group: "test", Release: "0.0.0", Summary: "rewrite mode",
		Plan: func(s migrationScope) ([]migrationChange, []migrationSkip, error) {
			body, err := os.ReadFile(filepath.Join(s.root, "spec.yaml"))
			if err != nil || string(body) != before {
				return nil, nil, err
			}
			return []migrationChange{{Path: filepath.Join(s.root, "spec.yaml"), Before: before, After: after}}, nil, nil
		},
	}}

	out, err := runCLI(t, "migrate", "--dry-run")
	if err != nil || !strings.Contains(out, "would rewrite spec.yaml") || !strings.Contains(out, "+mode: new") || strings.Contains(out, "ghp_") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "rewrote spec.yaml") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(spec); string(got) != after {
		t.Errorf("spec.yaml = %q, want %q", got, after)
	}
}

func TestMigrate_ConfigFileNameKeepsTheLegacyFileASymlinkPointsAt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := migrationFixture(t, "config-file-name")
	if err := os.Symlink("agnostic.config.yaml", filepath.Join(dir, "agnostic-ai.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "migrate"); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "agnostic.config.yaml")) {
		t.Error("the file a symlink points at must stay")
	}
}

func TestMigrate_ConfigFileNameKeepsATrackedDuplicateWhenGitIgnoresTheNewName(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "agnostic.config.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(dir, ".gitignore"), "agnostic-ai.yaml\n")
	git(t, dir, "add", ".gitignore", "agnostic.config.yaml")

	out, err := runCLI(t, "migrate")
	if err != nil || !strings.Contains(out, "skipped agnostic.config.yaml: git ignores agnostic-ai.yaml") || !exists(filepath.Join(dir, "agnostic.config.yaml")) {
		t.Fatalf("ignored duplicate: %v\n%s", err, out)
	}
}

func TestWriteMigrationChange_RemoveNeedsTheKeptFile(t *testing.T) {
	dir := t.TempDir()
	legacy, current := filepath.Join(dir, "agnostic.config.yaml"), filepath.Join(dir, "agnostic-ai.yaml")
	writeFile(t, legacy, "version: 1\n")
	err := writeMigrationChange(migrationChange{Path: legacy, NewPath: current, Before: "version: 1\n", Remove: true})
	if err == nil || !exists(legacy) {
		t.Fatalf("a removal whose kept file vanished must fail and keep the old file: %v", err)
	}
}

func TestDoctor_NamesPendingMigrations(t *testing.T) {
	migrationFixture(t, "config-file-name")
	out, _ := runCLI(t, "doctor")
	if !strings.Contains(out, "Spec migrations:\n  ! 1 spec migration applies (config-file-name). Preview: agnostic-ai migrate --dry-run") {
		t.Errorf("doctor must name the pending migration:\n%s", out)
	}
	if _, err := runCLI(t, "migrate"); err != nil {
		t.Fatal(err)
	}
	if out, _ := runCLI(t, "doctor"); strings.Contains(out, "Spec migrations:") {
		t.Errorf("doctor must say nothing once no migration applies:\n%s", out)
	}
}

func TestPendingMigrationHint_SaysManualWhenOnlySkips(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	if got := pendingMigrationHint(projectMigrationScope(".")); got != "1 spec migration needs a manual step (config-file-name). Preview: agnostic-ai migrate --dry-run" {
		t.Errorf("hint = %q", got)
	}
}

func TestMigrate_HooksPortableEventsRewritesInPlaceAndSkipsWhatDoesNotMap(t *testing.T) {
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "hooks", "session-status.yaml"), "timeout: 5\n")

	out, err := runCLI(t, "migrate", "--only", "hooks")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	for _, want := range []string{
		"rewrote .agnostic-ai/hooks/no-force-push.yaml",
		"rewrote .agnostic-ai/hooks/stop-check.yaml",
		`skipped .agnostic-ai/hooks/gofmt-on-edit.yaml: no portable form gives PostToolUse with matcher "Edit|Write" on claude; match: edit there also covers MultiEdit and NotebookEdit`,
		`skipped .agnostic-ai/hooks/read-guard.yaml: no portable form gives PreToolUse with matcher "Read" on codex`,
		"skipped .agnostic-ai/local/hooks/session-status.yaml: a local/ spec extends this hook; rewrite both files by hand",
		"note: portable hooks reach augment, claude, cline, codebuddy, codex, copilot, crush, cursor, factory, gemini, goose, kiro, openhands, qoder, qwen, and windsurf today; other targets skip them until their mapping lands",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
	if hint := pendingMigrationHint(projectMigrationScope(".")); !strings.HasPrefix(hint, "1 spec migration needs a manual step (hooks-portable-events)") {
		t.Errorf("a local extension needs the user, so doctor names it: %q", hint)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "hooks", "no-force-push.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := "# Keep this comment: migrations must not reformat hooks.\n" +
		"name: no-force-push\n" +
		"description: Block git push --force.\n" +
		"targets: [claude, codex]\n" +
		"\n" +
		"on: \"before-tool\"   # the tool call, before it runs\n" +
		"match: shell\n" +
		"command: 'echo \"blocked\" >&2; exit 2'\n" +
		"timeout: 10\n"
	if string(got) != want {
		t.Errorf("no-force-push.yaml =\n%s\nwant:\n%s", got, want)
	}
}

func TestMigrate_HooksPortableEventsSkipsATargetWithoutPortableEvents(t *testing.T) {
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, kiro]\n")

	out, err := runCLI(t, "migrate", "--only", "hooks", "--dry-run")
	if err != nil || !strings.Contains(out, "skipped .agnostic-ai/hooks/stop-check.yaml: no portable form gives Stop on kiro") {
		t.Errorf("a hook that reaches kiro must stay native: %v\n%s", err, out)
	}
	if !strings.Contains(out, "note: portable hooks reach augment, claude, cline, codebuddy, codex, copilot, crush, cursor, factory, gemini, goose, kiro, openhands, qoder, qwen, and windsurf today; other targets skip them until their mapping lands") {
		t.Errorf("want the note to name kiro:\n%s", out)
	}
	if !strings.Contains(out, "would rewrite .agnostic-ai/hooks/no-force-push.yaml") {
		t.Errorf("a hook scoped to claude and codex still migrates:\n%s", out)
	}
}

// LINT034 suggests the portable form for exactly the hooks
// `migrate --only hooks` rewrites, and for none once it ran.
func TestLint_SuggestsThePortableFormExactlyWhereMigrateRewrites(t *testing.T) {
	cases := []struct {
		name, config, local string
		want                []string
	}{
		{"every target maps", "", "", []string{"no-force-push", "session-status", "stop-check"}},
		{"cursor has no mapping", "version: 1\ntargets: [claude, codex, cursor]\n", "", []string{"no-force-push"}},
		{"a local spec extends one", "", "timeout: 5\n", []string{"no-force-push", "stop-check"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := migrationFixture(t, "hooks-portable-events")
			silence(t)
			if tc.config != "" {
				writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), tc.config)
			}
			if tc.local != "" {
				writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "hooks", "session-status.yaml"), tc.local)
			}

			plan, err := runCLI(t, "migrate", "--only", "hooks", "--dry-run")
			if err != nil {
				t.Fatalf("migrate --dry-run: %v\n%s", err, plan)
			}
			var rewritten []string
			for _, line := range strings.Split(plan, "\n") {
				if path, ok := strings.CutPrefix(line, "  would rewrite .agnostic-ai/hooks/"); ok {
					rewritten = append(rewritten, strings.TrimSuffix(path, ".yaml"))
				}
			}
			slices.Sort(rewritten)
			suggested := lintCodeHooks(t, "LINT034")
			if strings.Join(rewritten, ",") != strings.Join(tc.want, ",") || strings.Join(suggested, ",") != strings.Join(tc.want, ",") {
				t.Errorf("migrate rewrites %v and lint suggests %v, want both %v", rewritten, suggested, tc.want)
			}

			if _, err := runCLI(t, "migrate", "--only", "hooks"); err != nil {
				t.Fatal(err)
			}
			if left := lintCodeHooks(t, "LINT034"); len(left) > 0 {
				t.Errorf("after migrate, lint still suggests %v", left)
			}
		})
	}
}

func TestLint_PortableFormSuggestionWarnsAndNamesTheValues(t *testing.T) {
	migrationFixture(t, "hooks-portable-events")
	silence(t)

	out, err := runCLI(t, "lint")
	if err != nil {
		t.Errorf("LINT034 is a warning, so lint passes: %v\n%s", err, out)
	}
	want := "LINT034 [warn] .agnostic-ai/hooks/no-force-push.yaml: Hook \"no-force-push\": `on: before-tool` with `match: shell` gives every target it reaches the same native hook as `event: PreToolUse` with `matcher: Bash`. Run `agnostic-ai migrate --only hooks` to rewrite it"
	if !strings.Contains(filepath.ToSlash(out), want) {
		t.Errorf("lint misses %q:\n%s", want, out)
	}
	if !strings.Contains(out, "`on: stop` gives every target it reaches the same native hook as `event: Stop`.") {
		t.Errorf("a hook without matcher names on: alone:\n%s", out)
	}
	if _, err := runCLI(t, "lint", "--strict"); err == nil {
		t.Error("lint --strict must fail on LINT034")
	}
}

// lintCodeHooks runs `lint --json` and returns the sorted names of the
// hook files with a finding of code.
func lintCodeHooks(t *testing.T, code string) []string {
	t.Helper()
	out, _ := runCLI(t, "lint", "--json")
	var report struct {
		Findings []struct{ Code, Path string }
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("lint --json: %v\n%s", err, out)
	}
	var names []string
	for _, f := range report.Findings {
		if f.Code == code {
			names = append(names, strings.TrimSuffix(path.Base(f.Path), ".yaml"))
		}
	}
	slices.Sort(names)
	return names
}

func TestPendingMigrationHint_CountsOnlyRewritesAndActionableSkips(t *testing.T) {
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	if got := pendingMigrationHint(projectMigrationScope(".")); !strings.HasPrefix(got, "1 spec migration applies (hooks-portable-events)") {
		t.Errorf("before the run: %q", got)
	}
	if _, err := runCLI(t, "migrate"); err != nil {
		t.Fatal(err)
	}
	if got := pendingMigrationHint(projectMigrationScope(".")); got != "" {
		t.Errorf("only skips that need nothing remain, so doctor must stay quiet: %q", got)
	}
	if out, _ := runCLI(t, "migrate", "--list"); !strings.Contains(out, "0 to rewrite, 2 skipped  hooks-portable-events ") {
		t.Errorf("--list still counts every skip:\n%s", out)
	}
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "both.yaml"), "on: stop\nevent: Stop\ncommand: 'true'\n")
	if got := pendingMigrationHint(projectMigrationScope(".")); !strings.HasPrefix(got, "1 spec migration needs a manual step (hooks-portable-events)") {
		t.Errorf("a spec with both forms needs the user: %q", got)
	}
}

func TestPendingMigrationHint_PlansTheProjectTheCheckScopeLoaded(t *testing.T) {
	dir := migrationFixture(t, "hooks-portable-events")
	silence(t)
	if _, err := runCLI(t, "migrate"); err != nil {
		t.Fatal(err)
	}
	scope, err := loadCheckScope(false)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "both.yaml"), "on: stop\nevent: Stop\ncommand: 'true'\n")
	if got := pendingMigrationHint(scope.migrationScope()); got != "" {
		t.Errorf("doctor must plan the specs it loaded instead of loading them again: %q", got)
	}
	if got := pendingMigrationHint(projectMigrationScope(".")); !strings.HasPrefix(got, "1 spec migration needs a manual step (hooks-portable-events)") {
		t.Errorf("a new scope loads the project from disk: %q", got)
	}
}

func TestMigrate_APlanThatFailsDoesNotStopTheOthers(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	silence(t)
	broken := specMigration{ID: "hooks-broken", Group: "hooks", Release: "0.79.0", Summary: "fails to plan",
		Plan: func(migrationScope) ([]migrationChange, []migrationSkip, error) {
			return nil, nil, errors.New("parse hooks/x.yaml:\n  token: ghp_abcdefghijklmnop1234")
		}}
	registry := specMigrations
	specMigrations = append([]specMigration{broken}, registry...)
	t.Cleanup(func() { specMigrations = registry })

	if out, _ := runCLI(t, "migrate", "--list"); !strings.Contains(out, "0.79.0  fails to plan (parse hooks/x.yaml: token: <redacted>)") || !strings.HasPrefix(out, "cannot plan ") {
		t.Errorf("--list must show the failed plan:\n%s", out)
	}
	if got := pendingMigrationHint(projectMigrationScope(".")); !strings.HasPrefix(got, "1 spec migration applies (config-file-name)") {
		t.Errorf("the hint ignores a failed plan: %q", got)
	}
	out, err := runCLI(t, "migrate")
	if err == nil || !strings.Contains(err.Error(), "1 migration could not plan: hooks-broken") {
		t.Errorf("migrate must exit non-zero after the rest ran: %v", err)
	}
	if !strings.Contains(out, "hooks-broken: cannot plan: parse hooks/x.yaml: token: <redacted>") || strings.Contains(out, "ghp_") {
		t.Errorf("the failure must print without its secret:\n%s", out)
	}
	if !exists(filepath.Join(dir, "agnostic-ai.yaml")) || exists(filepath.Join(dir, "agnostic.config.yaml")) {
		t.Errorf("the other migrations must still run:\n%s", out)
	}
}

func TestPrintMigrationPlan_PutsEachSkipOnOneLine(t *testing.T) {
	var out bytes.Buffer
	pending := []pendingMigration{{specMigration: specMigration{ID: "hooks-x", Summary: "s"}, skips: []migrationSkip{
		{Path: "hooks/a.yaml", Reason: "cannot rewrite in place: yaml: line 3:\n  mapping key \"on\" already defined at line 2"},
	}}}
	printMigrationPlan(&out, pending, true, false)
	if !strings.Contains(out.String(), "  skipped hooks/a.yaml: cannot rewrite in place: yaml: line 3: mapping key \"on\" already defined at line 2\n") {
		t.Errorf("a skip reason must print on one line:\n%s", out.String())
	}
}

// A group typed as an argument used to be ignored, so every pending
// migration ran.
func TestMigrate_RejectsAPositionalArgumentAndWritesNothing(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	_, err := runCLI(t, "migrate", "config")
	if err == nil || !strings.Contains(err.Error(), `unknown command "config" for "agnostic-ai migrate"; did you mean --only config?`) {
		t.Errorf("migrate config = %v", err)
	}
	if _, err := runCLI(t, "migrate", "config-file-name"); err == nil || !strings.Contains(err.Error(), "did you mean --only config?") {
		t.Errorf("migrate config-file-name = %v", err)
	}
	if _, err := runCLI(t, "migrate", "extra"); err == nil || !strings.Contains(err.Error(), `unknown command "extra" for "agnostic-ai migrate"`) || strings.Contains(err.Error(), "--only") {
		t.Errorf("migrate extra = %v", err)
	}
	if !exists(filepath.Join(dir, "agnostic.config.yaml")) || exists(filepath.Join(dir, "agnostic-ai.yaml")) {
		t.Error("a rejected argument must write nothing")
	}
}

// A run that changes files ends with what changed and the next command.
func TestMigrate_EndsWithASummaryAndTheNextCommand(t *testing.T) {
	migrationFixture(t, "config-file-name")
	lastLine := func(out string) string {
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return lines[len(lines)-1]
	}

	out, err := runCLI(t, "migrate", "--dry-run", "--only", "config")
	if err != nil || lastLine(out) != "1 file in 1 migration would change; run agnostic-ai migrate --only config to apply" {
		t.Errorf("dry run: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "-q", "migrate", "--dry-run"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("-q must drop the summary: %v\n%s", err, out)
	}
	out, err = runCLI(t, "migrate")
	if err != nil || lastLine(out) != "migrated 1 file in 1 migration; run agnostic-ai sync" {
		t.Errorf("migrate: %v\n%s", err, out)
	}
}

func TestMigrationClosingLine_CountsEachFileOnceAndTheSkipsThatNeedTheUser(t *testing.T) {
	pending := []pendingMigration{
		{specMigration: specMigration{ID: "a-one"}, changes: []migrationChange{{Path: "x.yaml"}, {Path: "y.yaml"}},
			skips: []migrationSkip{{Path: "z.yaml", Actionable: true}, {Path: "w.yaml"}}},
		{specMigration: specMigration{ID: "a-two"}, changes: []migrationChange{{Path: "x.yaml"}}},
		{specMigration: specMigration{ID: "a-three"}, planErr: errors.New("boom")},
	}
	if got, want := migrationClosingLine(pending, true, " --scope user"), "2 files in 2 migrations would change, 1 skipped needs a change by hand; run agnostic-ai migrate --scope user to apply"; got != want {
		t.Errorf("dry run line = %q, want %q", got, want)
	}
	if got, want := migrationClosingLine(pending, false, " --scope user"), "migrated 2 files in 2 migrations, 1 skipped needs a change by hand; run agnostic-ai sync --scope user"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if got := migrationClosingLine(pending[2:], false, ""); got != "" {
		t.Errorf("a run that changes no file has no summary, got %q", got)
	}
}

// Each --list line starts with the state and shows the group --only
// takes, in aligned columns.
func TestMigrate_ListPutsTheStateFirstAndShowsTheGroup(t *testing.T) {
	migrationFixture(t, "config-file-name")
	out, err := runCLI(t, "migrate", "--list")
	if err != nil {
		t.Fatalf("--list: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != len(specMigrations) {
		t.Fatalf("--list prints %d lines for %d migrations:\n%s", len(lines), len(specMigrations), out)
	}
	for i, m := range specMigrations {
		state := "does not apply"
		if m.ID == "config-file-name" {
			state = "1 to rename, 0 skipped"
		}
		fields := strings.Fields(strings.TrimPrefix(lines[i], state))
		if !strings.HasPrefix(lines[i], state+"  ") || len(fields) < 3 || fields[0] != m.ID || fields[1] != m.Group || fields[2] != m.Release || !strings.HasSuffix(lines[i], "  "+m.Summary) {
			t.Errorf("line %d = %q, want state %q, then %s, %s, %s and the summary", i, lines[i], state, m.ID, m.Group, m.Release)
		}
		if strings.Index(lines[i], m.ID) != strings.Index(lines[0], specMigrations[0].ID) {
			t.Errorf("line %d does not align its ID column: %q", i, lines[i])
		}
	}
}

// A plan that fails part way may return the rewrites it built before the
// failure. A failed plan writes none of them; the other migrations run.
func TestMigrate_APlanThatFailsWithChangesWritesNoneOfThem(t *testing.T) {
	dir := migrationFixture(t, "config-file-name")
	spec := filepath.Join(dir, ".agnostic-ai", "mcps", "alpha.yaml")
	body := "name: alpha\ncommand: alpha-mcp\nenv:\n  ALPHA_TOKEN: ghp_AAAAbbbbCCCC1111\n"
	writeFile(t, spec, body)
	broken := specMigration{ID: "secrets-broken", Group: "secrets", Release: "0.79.0", Summary: "fails to plan",
		Plan: func(migrationScope) ([]migrationChange, []migrationSkip, error) {
			return []migrationChange{{Path: spec, Before: body, After: strings.Replace(body, "ghp_AAAAbbbbCCCC1111", "${ALPHA_TOKEN}", 1), removedLiterals: []string{"env ALPHA_TOKEN"}}},
				nil, errors.New("beta.yaml: no such file")
		}}
	registry := specMigrations
	specMigrations = []specMigration{broken, configFileNameMigration}
	t.Cleanup(func() { specMigrations = registry })

	out, err := runCLI(t, "migrate")
	if err == nil || !strings.Contains(err.Error(), "1 migration could not plan: secrets-broken") {
		t.Errorf("migrate must fail on the plan error: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(spec); string(got) != body {
		t.Errorf("a failed plan must write nothing:\n%s", got)
	}
	if !exists(filepath.Join(dir, "agnostic-ai.yaml")) || exists(filepath.Join(dir, "agnostic.config.yaml")) {
		t.Errorf("the other migration must still run:\n%s", out)
	}
}

func projectMigrationScope(root string, outputs ...runOutput) migrationScope {
	return projectMigrationScopeWithRequirements(root, requirementOptions{}, outputs...)
}
