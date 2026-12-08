package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImport_ProjectCommandNamespaceRoundTrip(t *testing.T) {
	for _, target := range []string{"qoder", "codebuddy"} {
		t.Run(target, func(t *testing.T) {
			testutil.TempCwd(t)
			silence(t)
			native := "custom/commands"
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\noutputs:\n  "+target+":\n    commands-dir: "+native+"\n")
			writeFile(t, filepath.Join(native, "flat.md"), "---\ndescription: Check flat.\n---\n\nFlat body.\n")
			meta := "argument-hint: files\n"
			if target == "qoder" {
				meta = "name: Display label\n"
				writeFile(t, filepath.Join(native, "bundled", "SKILL.md"), "---\nname: bundled\ndescription: Bundle.\n---\nBundle.\n")
				writeFile(t, filepath.Join(native, "bundled", "ignored.md"), "Ignored sibling.\n")
			}
			nested := filepath.Join(native, "team", "build", "check.md")
			writeFile(t, nested, "---\ndescription: Check nested.\n"+meta+"---\n\nNested body.\n")
			execCLI(t, "import", target)
			if err := os.Rename(native, "saved-native"); err != nil {
				t.Fatal(err)
			}
			execCLI(t, "lint")
			execCLI(t, "sync")
			execCLI(t, "sync", "--check")
			if got := readFile(t, nested); !strings.Contains(got, "Nested body.") || !strings.Contains(got, strings.TrimSpace(meta)) {
				t.Errorf("nested command lost metadata or body:\n%s", got)
			}
			if got := readFile(t, filepath.Join(native, "flat.md")); !strings.Contains(got, "Flat body.") {
				t.Errorf("flat command lost body:\n%s", got)
			}
			if _, err := os.Stat(filepath.Join(native, "bundled", "ignored.md")); !os.IsNotExist(err) {
				t.Errorf("imported ignored sibling: %v", err)
			}
		})
	}
}

func TestImport_CodebuddyKeepsFlatCommandNameOverride(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codebuddy]\n")
	const source = ".agnostic-ai/commands/alias.md"
	const native = ".codebuddy/commands/check.md"
	writeFile(t, source, "---\nname: check\ndescription: Check code.\n---\n\nCheck the project.\n")
	execCLI(t, "sync")
	if got := readFile(t, native); !strings.Contains(got, "Check the project.") || strings.Contains(got, "name: check") {
		t.Fatalf("unexpected native command:\n%s", got)
	}
	writeFile(t, native, "---\ndescription: Check code.\n---\n\nCheck the updated project.\n")
	if _, err := importNamespacedMarkdownCommands(filepath.Dir(native), filepath.Dir(source), "codebuddy", codebuddyReconciledFields, importCodebuddyCommand); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, source); !strings.Contains(got, "name: check") || !strings.Contains(got, "Check the updated project.") {
		t.Errorf("import lost the command name override:\n%s", got)
	}
	execCLI(t, "sync")
	execCLI(t, "sync", "--check")
	readFile(t, native)
}

func TestImport_ProjectCommandNamespaceRefusesDestinationCollision(t *testing.T) {
	root := t.TempDir()
	native := filepath.Join(root, "native")
	source := filepath.Join(root, "source")
	existing := "---\nname: reuse\n---\n\nKeep this body.\n"
	collision := filepath.Join(source, "team", "check.md")
	writeFile(t, collision, existing)
	writeFile(t, filepath.Join(native, "reuse.md"), "Flat native body.\n")
	writeFile(t, filepath.Join(native, "team", "check.md"), "Nested native body.\n")

	n, err := importNamespacedMarkdownCommands(native, source, "codebuddy", codebuddyReconciledFields, importCodebuddyCommand)
	if err == nil || !strings.Contains(err.Error(), "conflicts with") || n != 0 {
		t.Errorf("expected a collision before writing, got %d imports and %v", n, err)
	}
	if got := readFile(t, collision); got != existing {
		t.Errorf("changed an existing spec after a collision:\n%s", got)
	}
}

func TestImport_OpencodeWarnsAboutNestedMarkdown(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [opencode]\n")
	writeFile(t, ".opencode/agents/team/check.md", "Nested agent.\n")
	writeFile(t, ".opencode/command/team/check.md", "Nested command.\n")
	writeFile(t, ".opencode/agents/flat.md", "Flat agent.\n")
	var out string
	errLog := captureStderr(t, func() {
		out = captureStdout(t, func() {
			execCLI(t, "import", "opencode")
		})
	})
	for _, want := range []string{".opencode/agents/team/check.md", ".opencode/command/team/check.md", "slashes"} {
		if !strings.Contains(out+errLog, want) {
			t.Errorf("import output missing %q:\n%s%s", want, out, errLog)
		}
	}
	if !strings.Contains(out, "1 agent") || strings.Contains(out, "1 command") {
		t.Errorf("import counted skipped files or missed the flat control:\n%s", out)
	}
}

func TestImport_ContinueFindsNestedAndYmlMCPBlocks(t *testing.T) {
	root := t.TempDir()
	native := filepath.Join(root, continueMCPServersDir)
	writeFile(t, filepath.Join(native, "root.yml"), "mcpServers:\n  - name: root\n    command: echo\n")
	writeFile(t, filepath.Join(native, "team", "server.yaml"), "mcpServers:\n  - name: nested\n    command: echo\n")
	writeFile(t, filepath.Join(native, "other-team", "server.yaml"), "mcpServers:\n  - name: other\n    command: echo\n")
	writeFile(t, filepath.Join(native, "team", "ignored.json"), "{")
	dst := filepath.Join(root, "mcps")
	if n, err := importContinueMCPs(root, dst); err != nil || n != 3 {
		t.Fatalf("imported %d MCP blocks, error %v", n, err)
	}
	for _, name := range []string{"root", "nested", "other"} {
		got := readContinueImportedMCP(t, filepath.Join(dst, name+".yaml"))
		if got["name"] != name || got["command"] != "echo" {
			t.Errorf("imported %s as %#v", name, got)
		}
	}
}
