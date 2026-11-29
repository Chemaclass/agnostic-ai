package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImportQoder_RoundTripFixedPoint emits a bundle to qoder, wipes the
// source specs, imports the emitted tree back, then re-emits. The
// second emit must byte-match the first: import reconstructs rules
// (from `.qoder/rules/`), agents (from `.qoder/agents/`), skills (from
// `.qoder/skills/<name>/SKILL.md`, target-audit 2026-08-08, #558), and
// commands (from `.qoder/commands/*.md`, #630).
//
// The agent carries a `tools` list deliberately: qoder is the one
// target that renders `tools` as a comma-separated string
// (`tools: Read, Grep, Bash`) instead of agnostic-ai's generic list
// form. Without splitting it back into a list on import, the
// re-emitted `tools` would still match (qoder joins either shape the
// same way), but the reconstructed *source* spec would carry a single
// string that every other target's generic tools passthrough silently
// mishandles on its own next sync: a regression this fixed point alone
// cannot see, so the source-side assertion below checks it directly.
func TestImportQoder_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\ndescription: Reviews diffs.\nmodel: sonnet\ntools: [Read, Grep, Bash]\n---\n\nagent body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "deploy.md"),
		"---\ndescription: Deploy the app.\n---\n\nDeploy command body.\n")

	execCLI(t, "sync", "-t", "qoder")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".qoder/rules/r1.md"]; !ok {
		t.Fatalf("first emit produced no rule file: %v", keys(first))
	}
	agentOut, ok := first[".qoder/agents/reviewer.md"]
	if !ok {
		t.Fatalf("first emit produced no agent file: %v", keys(first))
	}
	if !strings.Contains(agentOut, "tools: Read, Grep, Bash") {
		t.Fatalf("expected qoder's comma-separated tools form, got:\n%s", agentOut)
	}
	if _, ok := first[".qoder/skills/my-skill/SKILL.md"]; !ok {
		t.Fatalf("first emit produced no skill folder: %v", keys(first))
	}
	if _, ok := first[".qoder/commands/deploy.md"]; !ok {
		t.Fatalf("first emit produced no command file: %v", keys(first))
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "qoder")

	rule := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"))
	if !strings.Contains(rule, "rule one body") {
		t.Errorf("rule not reconstructed:\n%s", rule)
	}
	agent := readFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"))
	if !strings.Contains(agent, "agent body") {
		t.Errorf("agent body not reconstructed:\n%s", agent)
	}
	if !strings.Contains(agent, "qoder: sonnet") {
		t.Errorf("agent model not reconstructed:\n%s", agent)
	}
	// The critical assertion: the reconstructed *source* spec must carry
	// a list, not qoder's on-disk comma-separated string, so every other
	// target's generic tools passthrough keeps working.
	if !strings.Contains(agent, "tools: [Read, Grep, Bash]") {
		t.Errorf("expected tools reconstructed as a list, got:\n%s", agent)
	}
	if strings.Contains(agent, "tools: Read, Grep, Bash\n") {
		t.Errorf("tools must not stay a bare comma string in the source spec, got:\n%s", agent)
	}
	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "description: An example skill") || !strings.Contains(skill, "Skill body here.") {
		t.Errorf("skill not reconstructed:\n%s", skill)
	}
	command := readFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "deploy.md"))
	if !strings.Contains(command, "description: Deploy the app.") || !strings.Contains(command, "Deploy command body.") {
		t.Errorf("command not reconstructed:\n%s", command)
	}

	execCLI(t, "sync", "-t", "qoder")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
}

// TestImportQoder_AgentWithoutToolsRoundTrips covers the common case
// (no tools at all): the frontmatter must not gain a spurious `tools:`
// key.
func TestImportQoder_AgentWithoutToolsRoundTrips(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "plain.md"),
		"---\nname: plain\n---\n\nplain agent body\n")

	execCLI(t, "sync", "-t", "qoder")
	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "qoder")

	agent := readFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "plain.md"))
	if strings.Contains(agent, "tools:") {
		t.Errorf("expected no tools: key, got:\n%s", agent)
	}
	if !strings.Contains(agent, "plain agent body") {
		t.Errorf("agent body not reconstructed:\n%s", agent)
	}
}

// qoder must stay a known import source.
func TestImportQoder_KnownSourceWiredIn(t *testing.T) {
	if !isKnownImportSource("qoder") {
		t.Error("qoder should be a known import source")
	}
	sources := importSources()
	if !strings.Contains(sources, "qoder") {
		t.Errorf("importSources() missing %q: %s", "qoder", sources)
	}
}

func TestRewriteQoderAgentTools(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "comma string becomes a list",
			in:   "---\nname: a\ntools: Read, Grep, Bash\n---\n\nbody\n",
			want: "---\nname: a\ntools: [Read, Grep, Bash]\n---\n\nbody\n",
		},
		{
			name: "single tool",
			in:   "---\nname: a\ntools: Read\n---\n\nbody\n",
			want: "---\nname: a\ntools: [Read]\n---\n\nbody\n",
		},
		{
			name: "already a flow list is untouched",
			in:   "---\nname: a\ntools: [Read, Grep]\n---\n\nbody\n",
			want: "---\nname: a\ntools: [Read, Grep]\n---\n\nbody\n",
		},
		{
			name: "already a block sequence is untouched",
			in:   "---\nname: a\ntools:\n  - Read\n  - Grep\n---\n\nbody\n",
			want: "---\nname: a\ntools:\n  - Read\n  - Grep\n---\n\nbody\n",
		},
		{
			name: "no tools key is untouched",
			in:   "---\nname: a\ndescription: d\n---\n\nbody\n",
			want: "---\nname: a\ndescription: d\n---\n\nbody\n",
		},
		{
			name: "no frontmatter at all is untouched",
			in:   "plain body, no frontmatter\n",
			want: "plain body, no frontmatter\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rewriteQoderAgentTools(c.in); got != c.want {
				t.Errorf("rewriteQoderAgentTools(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestImportQoder_RuleActivationSurvivesSync(t *testing.T) {
	for _, tc := range []struct {
		name  string
		front string
	}{
		{"manual", "trigger: manual"},
		{"manual_compatibility", "alwaysApply: false"},
		{"model", "trigger: model_decision\ndescription: Use when reviewing migrations"},
		{"glob_scalar", "trigger: glob\nglob: 'src/**/*.go'"},
		{"glob_list", "trigger: glob\nglob: ['src/**/*.go', 'tests/**/*.go']"},
		{"paths_scalar", "paths: 'src/**/*.go'"},
		{"paths_list", "paths: ['src/**/*.go', 'tests/**/*.go']"},
		{"trigger_precedence", "trigger: manual\nalwaysApply: true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
			nativePath := filepath.Join(dir, ".qoder/rules/activation.md")
			original := "---\n" + tc.front + "\n---\n\nConditional guidance.\n"
			writeFile(t, nativePath, original)
			want, err := spec.ParseMarkdownBytes(spec.KindRule, []byte(original))
			if err != nil {
				t.Fatal(err)
			}

			execCLI(t, "import", "qoder")
			imported, err := spec.ParseMarkdownBytes(spec.KindRule, []byte(readFile(t, filepath.Join(dir, ".agnostic-ai/rules/activation.md"))))
			if err != nil {
				t.Fatal(err)
			}
			native, _ := imported.Meta["x-qoder"].(map[string]any)
			for key, value := range want.Meta {
				got := imported.Meta[key]
				if key == "trigger" || key == "glob" || key == "paths" {
					got = native[key]
				}
				if !reflect.DeepEqual(got, value) {
					t.Errorf("imported %s = %#v, want %#v", key, got, value)
				}
			}

			execCLI(t, "sync", "-t", "qoder")
			first := readFile(t, nativePath)
			got, err := spec.ParseMarkdownBytes(spec.KindRule, []byte(first))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Meta, want.Meta) {
				t.Errorf("activation = %#v, want %#v", got.Meta, want.Meta)
			}
			if !strings.Contains(got.Body, "Conditional guidance.") {
				t.Error("rule body lost")
			}
			execCLI(t, "import", "qoder")
			execCLI(t, "sync", "-t", "qoder")
			if second := readFile(t, nativePath); second != first {
				t.Errorf("repeated import-sync changed rule:\n%s", second)
			}
		})
	}
}

func TestSyncQoder_PortableScopeUnionsNativePaths(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/rules/scoped.md"), "---\nname: scoped\nscope: src\nx-qoder:\n  trigger: manual\n  alwaysApply: true\n  paths: ['**']\n---\nScoped guidance.\n")
	execCLI(t, "sync", "-t", "qoder")
	got, err := spec.ParseMarkdownBytes(spec.KindRule, []byte(readFile(t, filepath.Join(dir, ".qoder/rules/src/scoped.md"))))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"paths": []any{"**"}}
	if !reflect.DeepEqual(got.Meta, want) {
		t.Errorf("scoped activation = %#v, want %#v", got.Meta, want)
	}
}

func TestImportQoder_NativeMCPJSONCRoundTripsInFreshProject(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	log := captureSummary(t)
	cfg := "version: 1\ntargets: [qoder]\nsources:\n  mcps: portable/servers\n  settings: portable/settings\n"
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), cfg)
	native := `{
 // Keep these native settings in place.
 "model": {"name": "qoder-model"},
 "permissions": {"allow": ["Read(**)"]},
 "customSetting": {"enabled": true},
 "mcpServers": {
   "local": {"command": "echo", "args": ["probe"], "cwd": "src", "env": {"TOKEN": "${TOKEN}"}},
   "remote": {"type": "http", "url": "https://example.com/mcp", "protocolVersion": "2026-07-28", "disabled": true, "timeout": 5000, "oauth": {"enabled": true, "clientId": "public-client", "authorizationUrl": "https://example.com/authorize", "scopes": ["read"]}, "headers": {"Authorization": "${AUTHORIZATION}"}},
 },
}`
	nativePath := filepath.Join(dir, ".qoder/settings.json")
	writeFile(t, nativePath, native)
	execCLI(t, "import", "qoder")
	if got := readFile(t, nativePath); got != native {
		t.Errorf("import changed native settings: %s", got)
	}
	if !strings.Contains(log.String(), "2 MCP servers") {
		t.Errorf("import summary lacks MCP count: %s", log.String())
	}
	assertQoderMCPProtocolVersion(t, filepath.Join(dir, "portable/servers/remote.yaml"))
	fresh := t.TempDir()
	writeFile(t, filepath.Join(fresh, "agnostic-ai.yaml"), cfg)
	for _, name := range []string{"local", "remote"} {
		path := filepath.Join("portable/servers", name+".yaml")
		writeFile(t, filepath.Join(fresh, path), readFile(t, filepath.Join(dir, path)))
	}
	settingsPath := "portable/settings/qoder.yaml"
	writeFile(t, filepath.Join(fresh, settingsPath), readFile(t, filepath.Join(dir, settingsPath)))
	testutil.Chdir(t, fresh)
	execCLI(t, "sync", "-t", "qoder")
	var got map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(fresh, ".qoder/settings.json"))), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{}
	if err := json.Unmarshal([]byte(`{"local":{"command":"echo","args":["probe"],"cwd":"src","env":{"TOKEN":"${TOKEN}"}},"remote":{"type":"http","url":"https://example.com/mcp","protocolVersion":"2026-07-28","disabled":true,"timeout":5000,"oauth":{"enabled":true,"clientId":"public-client","authorizationUrl":"https://example.com/authorize","scopes":["read"]},"headers":{"Authorization":"${AUTHORIZATION}"}}}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got["mcpServers"], want) {
		t.Errorf("fresh MCP servers = %#v, want %#v", got["mcpServers"], want)
	}
	if !reflect.DeepEqual(got["model"], map[string]any{"name": "qoder-model"}) {
		t.Errorf("portable model lost: %#v", got["model"])
	}
	if !reflect.DeepEqual(got["permissions"], map[string]any{"allow": []any{"Read(**)"}}) {
		t.Errorf("portable permissions lost: %#v", got["permissions"])
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
}

func assertQoderMCPProtocolVersion(t *testing.T, path string) {
	t.Helper()
	imported, err := spec.ParseYAMLBytes(spec.KindMCP, []byte(readFile(t, path)))
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := imported.Meta["protocolVersion"]; exists {
		t.Errorf("protocolVersion should only appear under x-qoder: %#v", imported.Meta)
	}
	native, _ := imported.Meta["x-qoder"].(map[string]any)
	if got := native["protocolVersion"]; got != "2026-07-28" {
		t.Errorf("x-qoder.protocolVersion = %#v, want 2026-07-28", got)
	}
}

func TestImportUser_QoderMCPProtocolVersionRoundTrips(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, qoderSettingsFile)
	native := `{"mcpServers":{"pinned":{"type":"http","url":"https://example.invalid/mcp","protocolVersion":"2026-07-28"}}}` + "\n"
	writeFile(t, path, native)
	if _, warnings, err := runImportUserTest("qoder"); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	assertQoderMCPProtocolVersion(t, filepath.Join(source, "mcps/pinned.yaml"))
	if _, warnings, err := runUserAgentTest("--only", "qoder"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if got := readFile(t, path); got != native {
		t.Errorf("native settings changed: %s", got)
	}
	if _, warnings, err := runUserAgentTest("--only", "qoder", "--check"); err != nil {
		t.Errorf("sync --check: %v\n%s", err, warnings)
	}
}

func TestSync_QoderMCPKeepsLegacyProtocolVersion(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
	cases := []struct {
		name     string
		override string
		want     any
	}{
		{name: "legacy", want: "2025-11-25"},
		{name: "overridden", override: "x-qoder: {protocolVersion: '2026-07-28'}\n", want: "2026-07-28"},
		{name: "cleared", override: "x-qoder: {protocolVersion: null}\n"},
	}
	for _, tc := range cases {
		writeFile(t, filepath.Join(dir, ".agnostic-ai/mcps", tc.name+".yaml"),
			"name: "+tc.name+"\ntype: http\nurl: https://example.invalid/mcp\nprotocolVersion: '2025-11-25'\n"+tc.override)
	}
	execCLI(t, "sync")
	var got struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, qoderSettingsFile))), &got); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		server, exists := got.Servers[tc.name]
		if !exists {
			t.Errorf("missing %s server", tc.name)
		}
		if version, set := server["protocolVersion"]; set != (tc.want != nil) || version != tc.want {
			t.Errorf("%s protocolVersion = %#v (set: %t), want %#v", tc.name, version, set, tc.want)
		}
	}
	execCLI(t, "sync", "--check")
}

func TestImportQoder_MCPCredentialsBecomeReferences(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
	writeFile(t, filepath.Join(dir, ".qoder/settings.json"), `{"mcpServers":{"local":{"command":"echo","env":{"API_TOKEN":"test-credential"}}}}`)
	execCLI(t, "import", "qoder")
	got := readFile(t, filepath.Join(dir, ".agnostic-ai/mcps/local.yaml"))
	if !strings.Contains(got, "${API_TOKEN}") || strings.Contains(got, "test-credential") {
		t.Errorf("credential was not replaced with a reference: %s", got)
	}
}

func TestImportQoder_MCPSettingsBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		native    string
		wantError bool
	}{
		{name: "missing file"},
		{name: "settings without servers", native: `{"customSetting":true}`},
		{name: "non-object server", native: `{"mcpServers":{"invalid":false}}`},
		{name: "invalid JSON", native: `{"mcpServers":`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			nativePath := filepath.Join(dir, qoderSettingsFile)
			if tc.native != "" {
				writeFile(t, nativePath, tc.native)
			}
			count, err := importQoderMCP(dir, dir)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), nativePath) {
					t.Fatalf("expected parse error naming settings file, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Errorf("imported %d MCPs, want 0", count)
			}
			if _, err := os.Stat(filepath.Join(dir, "invalid.yaml")); !os.IsNotExist(err) {
				t.Errorf("non-object server produced a spec: %v", err)
			}
		})
	}
}

func TestImportQoder_OAuthCredentialsLeaveServerOut(t *testing.T) {
	for _, tc := range []struct{ name, value string }{
		{"literal", "test-credential"},
		{"reference-default", "${CLIENT_SECRET:-test-credential}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			log := captureSummary(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qoder]\n")
			native, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"api": map[string]any{"type": "http", "url": "https://example.test/mcp", "oauth": map[string]any{"enabled": true, "clientSecret": tc.value}}}})
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, ".qoder/settings.json"), string(native))
			execCLI(t, "import", "qoder")
			if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/mcps/api.yaml")); !os.IsNotExist(err) {
				t.Errorf("OAuth credential-bearing server produced a spec: %v", err)
			}
			if strings.Contains(log.String(), "test-credential") {
				t.Error("import output exposed the OAuth credential")
			}
			if !strings.Contains(log.String(), "oauth.clientSecret") || !strings.Contains(log.String(), "left out") {
				t.Error("import omitted the actionable OAuth field warning")
			}
		})
	}
}

// A Qoder-managed gateway URL wins over `url`, so losing it on import
// sent the server back to its plain endpoint after the next sync.
func TestImportUser_QoderMCPGatewayURLRoundTrips(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, qoderSettingsFile)
	native := `{"mcpServers":{"routed":{"type":"http","url":"https://example.invalid/mcp","qoder_url":"https://gateway.example.invalid/mcp"}}}` + "\n"
	writeFile(t, path, native)
	if _, warnings, err := runImportUserTest("qoder"); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	spec := readFile(t, filepath.Join(source, "mcps/routed.yaml"))
	if !strings.Contains(spec, "x-qoder:") || strings.HasPrefix(spec, "qoder_url") || strings.Contains(spec, "\nqoder_url") {
		t.Errorf("qoder_url must sit under x-qoder:\n%s", spec)
	}
	if _, warnings, err := runUserAgentTest("--only", "qoder"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if got := readFile(t, path); !strings.Contains(got, `"qoder_url"`) {
		t.Errorf("sync dropped the gateway URL: %s", got)
	}
	if _, warnings, err := runUserAgentTest("--only", "qoder", "--check"); err != nil {
		t.Errorf("sync --check: %v\n%s", err, warnings)
	}
}
