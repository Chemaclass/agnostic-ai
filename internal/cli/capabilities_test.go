package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func syncedAgentTree(t *testing.T, target, field string) (map[string]string, error) {
	t.Helper()
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\ndescription: Reviews a diff.\n"+field+"\n---\n\nReview the diff.\n")
	_, err := runCLI(t, "sync", "--gitignore=off")
	tree := snapshotTree(t, dir)
	for rel := range tree {
		if strings.HasPrefix(rel, ".agnostic-ai"+string(filepath.Separator)) || rel == "agnostic-ai.yaml" {
			delete(tree, rel)
		}
	}
	return tree, err
}

func TestSync_CapabilitiesWriteTheSameFilesAsTheClaudeNames(t *testing.T) {
	if testing.Short() {
		t.Skip("full sync for every target")
	}
	cases := []struct{ name, can, tools, codebuddyError, grokError, vibeError string }{
		{"read-only", "can: [read]", "tools: [Read]", "", "", ""},
		{"scoped-shell", "can: [read, shell(git diff *)]", "tools: [Read, Bash(git diff *)]", "has no verified native mapping", "would restore all tools", ""},
		{"server-tools", "can: [read, edit, write, shell, web, Grep, mcp:github, mcp:github/get_issue]",
			"tools: [Read, Edit, Write, Bash, WebFetch, WebSearch, Grep, mcp__github, mcp__github__get_issue]", "", "would restore all tools", ""},
		{"multiline", "can:\n  - read\n  - 'shell(go test ./...)'", "tools:\n  - Read\n  - 'Bash(go test ./...)'", "has no verified native mapping", "would restore all tools", ""},
		{"empty", "can: []", "tools: []", "empty tools list gives every tool before CodeBuddy 2.179.0", "empty tools would inherit all tools", "no supported allowed tools"},
		{"exact-tools", "can: [read, edit, write, shell, web, Grep, mcp:github/get_issue]",
			"tools: [Read, Edit, Write, Bash, WebFetch, WebSearch, Grep, mcp__github__get_issue]", "", "would restore all tools", ""},
	}
	for _, target := range adapters.Names() {
		t.Run(target, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					neutral, neutralErr := syncedAgentTree(t, target, tc.can)
					legacy, legacyErr := syncedAgentTree(t, target, tc.tools)
					if target == "kimi" && (tc.name == "scoped-shell" || tc.name == "multiline") {
						if neutralErr == nil || legacyErr == nil {
							t.Fatalf("Kimi scoped restrictions must reject both aliases: can=%v tools=%v", neutralErr, legacyErr)
						}
						return
					}
					expectedError := ""
					switch target {
					case "codebuddy":
						expectedError = tc.codebuddyError
					case "grok":
						expectedError = tc.grokError
					case "vibe":
						expectedError = tc.vibeError
					}
					if expectedError != "" {
						for _, err := range []error{neutralErr, legacyErr} {
							if err == nil || !strings.Contains(err.Error(), expectedError) {
								t.Errorf("expected equivalent rejection containing %q, got %v", expectedError, err)
							}
						}
						for _, tree := range []map[string]string{neutral, legacy} {
							for path := range tree {
								if path != ".gitignore" {
									t.Errorf("rejected restriction wrote native output: %s", path)
								}
							}
						}
						return
					}
					if neutralErr != nil || legacyErr != nil {
						t.Fatalf("expected both forms to sync: can=%v; tools=%v", neutralErr, legacyErr)
					}
					if target == "codebuddy" && tc.name == "exact-tools" && !strings.Contains(neutral[filepath.Join(".codebuddy", "agents", "reviewer.md")], "mcp__github__get_issue") {
						t.Error("verified native agent tools were not emitted")
					}
					if target == "codebuddy" && tc.name == "server-tools" && !strings.Contains(neutral[filepath.Join(".codebuddy", "agents", "reviewer.md")], ", mcp__github,") {
						t.Error("whole-server MCP restriction was not emitted")
					}
					for rel, want := range legacy {
						if got, ok := neutral[rel]; !ok || got != want {
							t.Errorf("%s differs:\n%s\nwant:\n%s", rel, got, want)
						}
					}
					for rel := range neutral {
						if _, ok := legacy[rel]; !ok {
							t.Errorf("can: wrote %s, which tools: does not", rel)
						}
					}
				})
			}
		})
	}
}

func TestSync_KiroNotesTheAccessACategoryAdds(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	buf := new(bytes.Buffer)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "writer.md"), "---\nname: writer\ndescription: Writes docs.\ncan: [read, edit]\n---\n\nWrite docs.\n")
	mustSyncWithStderr(t, buf)
	if want := "kiro: " + filepath.Join(".agnostic-ai", "agents", "writer.md") + ": edit becomes Kiro's write category, which also allows delete_file"; !strings.Contains(buf.String(), want) {
		t.Errorf("sync output misses %q:\n%s", want, buf.String())
	}
}

func TestSync_StopsOnACapabilityItCannotRead(t *testing.T) {
	cases := []struct{ field, want string }{
		{"can: [raed]", `unknown capability "raed" for can (did you mean read?)`},
		{"can: [read]\ntools: [Read]", "sets both can: and tools:; keep one"},
		{"can: read", "can: must be a list"},
		{"can: [shell()]", `can: "shell()" needs a command pattern`},
		{"can: [write(src/**)]", `can: "write(src/**)": Claude Code checks file writes against Edit rules only`},
		{"can: [mcp:git hub]", `can: "mcp:git hub" needs an MCP server and tool name`},
		{"x-claude:\n  can: [read]", "x-claude.can is not read"},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "a.md"), "---\nname: a\ndescription: A.\n"+tc.field+"\n---\n\nBody.\n")
			out, err := runCLI(t, "sync", "--gitignore=off")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("sync: %v\n%s", err, out)
			}
			if exists(filepath.Join(dir, ".claude", "agents", "a.md")) {
				t.Error("sync must not write an agent whose can: it cannot read")
			}
			if out, err := runCLI(t, "lint"); err == nil || !strings.Contains(out, "LINT036 [error] "+filepath.Join(".agnostic-ai", "agents", "a.md")+": ") {
				t.Errorf("lint: %v\n%s", err, out)
			}
			if out, err := runCLI(t, "validate"); err == nil || !strings.Contains(out, tc.want) {
				t.Errorf("validate: %v\n%s", err, out)
			}
		})
	}
}

func TestMigrate_CapabilitiesRewritesToolsInPlaceAndKeepsAliases(t *testing.T) {
	dir := migrationFixture(t, "capabilities-agent-tools")
	silence(t)

	out, err := runCLI(t, "migrate", "--only", "capabilities", "--dry-run")
	if err != nil {
		t.Fatalf("migrate --dry-run: %v\n%s", err, out)
	}
	for _, want := range []string{
		"would rewrite .agnostic-ai/agents/reviewer.md",
		"would rewrite .agnostic-ai/agents/writer.md",
		"skipped .agnostic-ai/agents/explorer.md: keeps tools: as written: no entry has a capability of its own",
		"would rewrite .agnostic-ai/agents/reviewer.md\n    keeps Grep as an alias: no capability stands for it alone",
		"would rewrite .agnostic-ai/agents/writer.md\n    keeps WebFetch as an alias: web also grants WebSearch",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run misses %q:\n%s", want, out)
		}
	}
	if out, err := runCLI(t, "migrate", "--only", "capabilities"); err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	for name, want := range map[string]string{
		"reviewer.md": "---\n# Keep this comment: migrations must not reformat frontmatter.\nname: reviewer\ndescription: Reviews a diff.\n" +
			"can: [read, Grep, shell(git diff *), mcp:github, mcp:github/get_issue, web]   # least privilege\n---\n\nReview the diff and report findings with `file:line`.\n",
		"writer.md":   "---\nname: writer\ndescription: Writes docs.\ncan:\n  - read     # look first\n  - 'edit'\n  - \"write\"\n  - WebFetch\n  - shell\n---\n\nWrite the docs page the task asks for.\n",
		"explorer.md": "---\nname: explorer\ndescription: Maps the codebase.\ntools: [Grep, Glob]\n---\n\nList the files that matter for the task.\n",
	} {
		got, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "agents", name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s =\n%s\nwant:\n%s", name, got, want)
		}
	}
}

func TestMigrate_CapabilitiesSkipsBothFormsAndLocalExtensions(t *testing.T) {
	dir := migrationFixture(t, "capabilities-agent-tools")
	silence(t)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "agents", "writer.md"), "---\nmodel: opus\n---\n")
	both := filepath.Join(dir, ".agnostic-ai", "agents", "both.md")
	writeFile(t, both, "---\nname: both\ndescription: Both.\ntools: [Read]\ncan: [read]\n---\n\nBody.\n")

	out, err := runCLI(t, "migrate", "--only", "capabilities")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	for _, want := range []string{
		"skipped .agnostic-ai/agents/both.md: sets both tools: and can:; keep one by hand",
		"a local/ spec extends this agent; rewrite both files by hand",
		"rewrote .agnostic-ai/agents/reviewer.md",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "rewrote .agnostic-ai/agents/writer.md") {
		t.Errorf("an extended agent must stay as written:\n%s", out)
	}
}
