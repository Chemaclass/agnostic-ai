package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMigrate_SecretsMarksPlainValuesInPlace(t *testing.T) {
	dir := migrationFixture(t, "secrets-mcp-literals")
	silence(t)
	captureLogOut(t)

	out, err := runCLI(t, "migrate", "--only", "secrets")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	wants := map[string]string{
		filepath.Join(".agnostic-ai", "mcps", "app.yaml"): `# Plain settings in every quoting style, next to values that stay.
name: app
description: App server.
command: npx
args: ["-y", "@example/app-mcp"]
env:
  NODE_ENV: !literal production   # keep this comment
  LOG_LEVEL: !literal "debug"
  REGION: !literal 'eu-west-1'
  DATABASE_URL: !literal postgres://localhost:${PGPORT}/app
  GITHUB_TOKEN: ${GITHUB_TOKEN}
  TEMPLATE: $${USER}
  RETRIES: 3
  EMPTY: ""
  ALREADY: !literal yes
`,
		filepath.Join(".agnostic-ai", "mcps", "docs.yaml"):         "name: docs\ntype: http\nurl: https://docs.example.com/mcp\nheaders: {X-Mode: !literal fast, Authorization: \"Bearer ${DOCS_TOKEN}\"}\n",
		filepath.Join(".agnostic-ai", "local", "mcps", "app.yaml"): "name: app\nenv:\n  DEBUG: !literal \"1\"\n",
	}
	for path, want := range wants {
		got, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %v\n%s\nwant\n%s", path, err, got, want)
		}
	}
	if strings.Contains(out, "note:") {
		t.Errorf("no value became a reference, so there is no variable to set:\n%s", out)
	}
	if out, _ := runCLI(t, "lint"); strings.Contains(out, "LINT035") {
		t.Errorf("lint after migrate still warns:\n%s", out)
	}
}

func TestMigrate_SecretsTurnsCredentialsIntoReferencesAndNamesTheVariables(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	gh := filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml")
	docs := filepath.Join(dir, ".agnostic-ai", "mcps", "docs.yaml")
	writeFile(t, gh, "name: gh\ncommand: gh-mcp\nenv:\n  GITHUB_TOKEN: ghp_AAAAbbbbCCCC1111\n  NODE_ENV: production\n")
	writeFile(t, docs, "name: docs\ntype: http\nurl: https://docs.example.com/mcp\nheaders:\n  Authorization: Bearer abc123def456\n")
	secrets := []string{"ghp_AAAAbbbbCCCC1111", "abc123def456"}

	dry, err := runCLI(t, "migrate", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, dry)
	}
	for _, want := range []string{
		"would rewrite .agnostic-ai/mcps/gh.yaml",
		"-  GITHUB_TOKEN: <redacted>", "+  GITHUB_TOKEN: ${GITHUB_TOKEN}",
		"-  NODE_ENV: <redacted>", "+  NODE_ENV: !literal <redacted>",
		"+  Authorization: Bearer ${DOCS_AUTHORIZATION}",
		"note: the rewritten credentials read a variable now; set DOCS_AUTHORIZATION and GITHUB_TOKEN",
	} {
		if !strings.Contains(dry, want) {
			t.Errorf("dry run lacks %q:\n%s", want, dry)
		}
	}

	out, err := runCLI(t, "migrate")
	if err != nil || !strings.Contains(out, "set DOCS_AUTHORIZATION and GITHUB_TOKEN in the shell that starts your tools") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	for _, text := range []string{dry, out} {
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("output quotes a secret:\n%s", text)
			}
		}
	}
	if got, _ := os.ReadFile(gh); string(got) != "name: gh\ncommand: gh-mcp\nenv:\n  GITHUB_TOKEN: ${GITHUB_TOKEN}\n  NODE_ENV: !literal production\n" {
		t.Errorf("gh.yaml =\n%s", got)
	}
	if got, _ := os.ReadFile(docs); !strings.HasSuffix(string(got), "  Authorization: Bearer ${DOCS_AUTHORIZATION}\n") {
		t.Errorf("docs.yaml =\n%s", got)
	}
	if p, err := planMCPLiterals(migrationScope{root: "."}); err != nil || len(p.changes)+len(p.skips) != 0 {
		t.Errorf("a second run must find nothing: %v %+v", err, p)
	}
}

func TestMigrate_SecretsSkipsWhatItCannotDecide(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	path := filepath.Join(dir, ".agnostic-ai", "mcps", "api.yaml")
	body := "name: api\ncommand: srv\nenv:\n  API_KEY: sk-live-abc\n  DB_URL: postgres://u:pw@${HOST}/db\n  MODE: fast\n"
	writeFile(t, path, body)

	out, err := runCLI(t, "migrate", "--only", "secrets")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	for _, want := range []string{
		"skipped .agnostic-ai/mcps/api.yaml: env API_KEY has a credential name; write a ${NAME} reference, or mark it !literal by hand",
		"skipped .agnostic-ai/mcps/api.yaml: env DB_URL holds a credential around a reference; move it into one ${NAME} by hand",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "sk-live-abc") || strings.Contains(out, "pw@") {
		t.Errorf("output quotes a value:\n%s", out)
	}
	if got, _ := os.ReadFile(path); string(got) != strings.Replace(body, "MODE: fast", "MODE: !literal fast", 1) {
		t.Errorf("api.yaml =\n%s\nwant only MODE marked", got)
	}
	if hint := pendingMigrationHint(projectMigrationScope(".")); !strings.Contains(hint, "needs a manual step (secrets-mcp-literals)") {
		t.Errorf("doctor hint = %q, want the skips named as a manual step", hint)
	}
}

func TestRedactMigrationLines_HidesMultilineFlowQuotedKeysAndDefaults(t *testing.T) {
	in := []string{
		"env: {",
		"  NODE_ENV: SENTINEL1,",
		"}",
		"'headers':",
		"  X-Mode: SENTINEL2",
		"env:",
		"  TOKEN: ${TOKEN:-SENTINEL3}",
	}
	for _, line := range redactMigrationLines(in) {
		if strings.Contains(line, "SENTINEL") {
			t.Errorf("value leaks: %q", line)
		}
	}
}

func TestRedactMigrationLines_HidesEnvAndHeadersValuesButKeepsTagsAndReferences(t *testing.T) {
	in := []string{
		"env:",
		"  NODE_ENV: production",
		"  MODE: !literal fast",
		"  TOKEN: ${TOKEN}",
		"  NOTE: |",
		"    line one",
		"headers: {X-Key: abc}",
		"description: kept",
	}
	want := []string{
		"env:",
		"  NODE_ENV: <redacted>",
		"  MODE: !literal <redacted>",
		"  TOKEN: ${TOKEN}",
		"  NOTE: <redacted>",
		"    <redacted>",
		"headers: <redacted>",
		"description: kept",
	}
	if got := redactMigrationLines(in); !slices.Equal(got, want) {
		t.Errorf("redacted =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The rewrite takes the credential's value out of the file and keeps no
// copy. The dry run says so, names the key and the file, never the value,
// and leaves the file as written, so the user can still save the value.
func TestMigrate_SecretsDryRunSaysTheLiteralValueIsRemovedAndMustBeSavedFirst(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	path := filepath.Join(dir, ".agnostic-ai", "mcps", "api.yaml")
	const secret = "sk-abcdefghijklmnopqrstuvwxyz123456"
	body := "name: api\ncommand: api-mcp\nenv:\n  API_TOKEN: " + secret + "\n"
	writeFile(t, path, body)

	for _, args := range [][]string{{"migrate", "--dry-run", "--only", "secrets"}, {"-q", "migrate", "--dry-run", "--only", "secrets"}} {
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if want := "note: applying this removes the literal value of env API_TOKEN in .agnostic-ai/mcps/api.yaml and keeps no copy; save each value first"; !strings.Contains(out, want) {
			t.Errorf("%v lacks %q:\n%s", args, want, out)
		}
		if strings.Contains(out, secret) {
			t.Errorf("%v quotes the value:\n%s", args, out)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Errorf("a dry run must leave the value in the file:\n%s", got)
	}

	out, err := runCLI(t, "migrate", "--only", "secrets")
	if err != nil || strings.Contains(out, secret) {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if want := "note: removed the literal value of env API_TOKEN in .agnostic-ai/mcps/api.yaml and kept no copy"; !strings.Contains(out, want) {
		t.Errorf("the run lacks %q:\n%s", want, out)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, ".agnostic-ai", "local")); len(entries) != 0 {
		t.Errorf("the run must not write the value anywhere else: %v", entries)
	}
	if out, err := runCLI(t, "migrate", "--only", "secrets"); err != nil || !strings.Contains(out, "no migrations apply") {
		t.Errorf("a second run must change nothing: %v\n%s", err, out)
	}
}

// Each file is written on its own. When a later write fails, the run
// still says which credential left the files it did write, under -q too,
// because a second run finds them already rewritten and cannot.
func TestMigrate_SecretsReportsTheRemovedValuesOfWrittenFilesWhenALaterWriteFails(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	first := filepath.Join(dir, ".agnostic-ai", "mcps", "alpha.yaml")
	second := filepath.Join(dir, ".agnostic-ai", "mcps", "beta.yaml")
	const firstSecret, secondSecret = "ghp_AAAAbbbbCCCC1111", "ghp_DDDDeeeeFFFF2222"
	writeFile(t, first, "name: alpha\ncommand: alpha-mcp\nenv:\n  ALPHA_TOKEN: "+firstSecret+"\n")
	secondBody := "name: beta\ncommand: beta-mcp\nenv:\n  BETA_TOKEN: " + secondSecret + "\n"
	writeFile(t, second, secondBody)

	scope := projectMigrationScope(".")
	pending := planMigrations(scope, []specMigration{secretsMCPLiteralsMigration})
	if len(pending) != 1 || len(pending[0].changes) != 2 {
		t.Fatalf("plan = %+v", pending)
	}
	// A save to the second file after the plan makes its write fail.
	changed := secondBody + "# saved since the plan\n"
	writeFile(t, second, changed)
	err := applyMigrations(scope, pending)
	if err == nil || !strings.Contains(err.Error(), "beta.yaml changed since the plan") {
		t.Fatalf("the second write must fail: %v", err)
	}
	if got, _ := os.ReadFile(second); string(got) != changed {
		t.Errorf("a failed write must leave the file untouched:\n%s", got)
	}

	var out bytes.Buffer
	printWrittenWarnings(&out, pending)
	want := "secrets-mcp-literals: note: removed the literal value of env ALPHA_TOKEN in .agnostic-ai/mcps/alpha.yaml and kept no copy; if you did not save it, recover it from version control or issue a new one\n"
	if out.String() != want {
		t.Errorf("warning =\n%s\nwant\n%s", out.String(), want)
	}
	if strings.Contains(out.String(), firstSecret) || strings.Contains(out.String(), secondSecret) || strings.Contains(err.Error(), secondSecret) {
		t.Errorf("the report quotes a value:\n%s\n%v", out.String(), err)
	}
}

// The command prints that report before it fails, with -q as well.
func TestMigrate_SecretsFailedRunStillPrintsTheRemovalWarningUnderQuiet(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "alpha.yaml"), "name: alpha\ncommand: alpha-mcp\nenv:\n  ALPHA_TOKEN: ghp_AAAAbbbbCCCC1111\n")
	second := filepath.Join(dir, ".agnostic-ai", "mcps", "beta.yaml")
	writeFile(t, second, "name: beta\ncommand: beta-mcp\nenv:\n  BETA_TOKEN: ghp_DDDDeeeeFFFF2222\n")
	// The second file changes between the plan and its write: the first
	// migration's own warning hook runs after the plan, before any write.
	registry := specMigrations
	trip := secretsMCPLiteralsMigration
	trip.Note = func(s migrationScope) string {
		writeFile(t, second, "name: beta\ncommand: beta-mcp\nenv:\n  BETA_TOKEN: ghp_DDDDeeeeFFFF2222\n# saved since the plan\n")
		return ""
	}
	specMigrations = []specMigration{trip}
	t.Cleanup(func() { specMigrations = registry })

	out, err := runCLI(t, "-q", "migrate")
	if err == nil || !strings.Contains(err.Error(), "beta.yaml changed since the plan") {
		t.Fatalf("migrate must fail on the second file: %v\n%s", err, out)
	}
	if !strings.Contains(out, "note: removed the literal value of env ALPHA_TOKEN in .agnostic-ai/mcps/alpha.yaml and kept no copy") || strings.Contains(out, "BETA_TOKEN") || strings.Contains(out, "ghp_") {
		t.Errorf("-q must name the key the run removed, and only that one:\n%s", out)
	}
}

// The report comes from the changes the plan built, not from a second
// scan. A second user file that stops parsing after the plan fails its
// write, and the run still names the key it removed from the first.
func TestMigrate_UserSecretsReportsTheRemovedKeyWhenASecondFileBreaksAfterThePlan(t *testing.T) {
	_, source := userAgentTestHome(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	first := filepath.Join(source, "mcps", "alpha.yaml")
	second := filepath.Join(source, "mcps", "beta.yaml")
	writeFile(t, first, "name: alpha\ncommand: alpha-mcp\nenv:\n  ALPHA_TOKEN: ghp_AAAAbbbbCCCC1111\n")
	writeFile(t, second, "name: beta\ncommand: beta-mcp\nenv:\n  BETA_TOKEN: ghp_DDDDeeeeFFFF2222\n")
	const malformed = "name: beta\nenv: [unclosed\n"
	// The note hook runs after the plan and before any write.
	registry := specMigrations
	trip := secretsMCPLiteralsMigration
	trip.Note = func(s migrationScope) string {
		writeFile(t, second, malformed)
		return secretsMCPLiteralsNote(s)
	}
	specMigrations = []specMigration{trip}
	t.Cleanup(func() { specMigrations = registry })

	out, err := runCLI(t, "-q", "migrate", "--scope", "user")
	if err == nil || !strings.Contains(err.Error(), "beta.yaml changed since the plan") {
		t.Fatalf("migrate must fail on the second file: %v\n%s", err, out)
	}
	if want := "secrets-mcp-literals: note: removed the literal value of env ALPHA_TOKEN in " + filepath.ToSlash(first) + " and kept no copy"; !strings.Contains(out, want) {
		t.Errorf("-q output lacks %q:\n%s", want, out)
	}
	if strings.Contains(out, "BETA_TOKEN") || strings.Contains(out, "ghp_") || strings.Contains(err.Error(), "ghp_") {
		t.Errorf("the report must name only the key the run removed, and no value:\n%s\n%v", out, err)
	}
	if got, _ := os.ReadFile(first); !strings.Contains(string(got), "ALPHA_TOKEN: ${ALPHA_TOKEN}") {
		t.Errorf("the first file was written before the failure:\n%s", got)
	}
	if got, _ := os.ReadFile(second); string(got) != malformed {
		t.Errorf("a failed write must leave the second file untouched:\n%s", got)
	}
}

// The values are classified from the specs as loaded. A literal the user
// replaced by a reference since then must not be overwritten, nor
// reported as a removed literal.
func TestMigrate_SecretsSkipsAFileWhoseValueChangedSinceItWasLoaded(t *testing.T) {
	dir := newProject(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	path := filepath.Join(dir, ".agnostic-ai", "mcps", "api.yaml")
	writeFile(t, path, "name: api\ncommand: api-mcp\nenv:\n  API_TOKEN: ghp_AAAAbbbbCCCC1111\n  MODE: fast\n")
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	scope := loadedMigrationScope(".", cfg, b)
	// Loading the layer caches the spec as it is now.
	if p, err := planMCPLiterals(scope); err != nil || len(p.changes) != 1 {
		t.Fatalf("first plan = %+v, %v", p, err)
	}
	edited := "name: api\ncommand: api-mcp\nenv:\n  API_TOKEN: ${NEW_TOKEN}\n  MODE: fast\n"
	writeFile(t, path, edited)

	pending := planMigrations(scope, []specMigration{secretsMCPLiteralsMigration})
	if len(pending) != 1 || len(pending[0].changes) != 0 || len(pending[0].skips) != 1 ||
		pending[0].skips[0].Reason != "env API_TOKEN: changed since it was loaded; run migrate again" {
		t.Fatalf("a file edited since the load must be a skip: %+v", pending)
	}
	if line := pending[0].warningLine(true); line != "" {
		t.Errorf("nothing is removed, so there is no warning: %q", line)
	}
	if err := applyMigrations(scope, pending); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != edited {
		t.Errorf("the user's reference must stay as written:\n%s", got)
	}
}
