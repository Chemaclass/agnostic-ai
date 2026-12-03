package spec

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestResolveMCPCommandCandidates_SelectsFirstMatchingEntry(t *testing.T) {
	entry, err := ParseYAMLBytes(KindMCP, []byte(`name: phel
type: stdio
command-candidates:
  - command: ./vendor/bin/phel
    args: [mcp, 0755]
  - command: php
    args: [phel.phar, mcp]
    when-exists: phel.phar
  - command: phel
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, command string
		files         []string
		args          []any
	}{
		{"first", "./vendor/bin/phel", []string{"vendor/bin/phel", "phel.phar"}, []any{"mcp", "0755"}},
		{"condition", "php", []string{"phel.phar"}, []any{"phel.phar", "mcp"}},
		{"fallback", "phel", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, file := range tc.files {
				testutil.WriteFile(t, filepath.Join(root, file), "")
			}
			b := Bundle{MCPs: []Entry{entry}}
			if issues := b.ResolveMCPCommandCandidates(root); len(issues) != 0 || len(b.MCPs) != 1 {
				t.Fatalf("got %v servers, problems %v", b.MCPs, issues)
			}
			meta := b.MCPs[0].Meta
			args, _ := meta["args"].([]any)
			if meta["command"] != tc.command || !reflect.DeepEqual(args, tc.args) {
				t.Errorf("got command %q and args %v, want %q and %v", meta["command"], args, tc.command, tc.args)
			}
			if _, found := meta[MCPCommandCandidatesField]; found {
				t.Error("resolved entry still contains command-candidates")
			}
			if _, found := entry.Meta[MCPCommandCandidatesField]; !found {
				t.Error("resolution changed the input entry")
			}
		})
	}
}

func TestResolveMCPCommandCandidates_LeavesOutMissingServers(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, filepath.Join(root, "first", "child"), "")
	entry, err := ParseYAMLBytes(KindMCP, []byte(`name: phel
command-candidates:
  - command: ./first
  - command: php
    when-exists: phel.phar
`))
	if err != nil {
		t.Fatal(err)
	}
	b := Bundle{MCPs: []Entry{entry, {Name: "ordinary", Meta: map[string]any{"command": "server"}}}}
	issues := b.ResolveMCPCommandCandidates(root)
	if len(b.MCPs) != 1 || b.MCPs[0].Name != "ordinary" {
		t.Errorf("got servers %v, want only ordinary", b.MCPs)
	}
	if authored := b.AuthoredMCPs(); len(authored) != 2 || authored[0].Name != "phel" {
		t.Errorf("want phel still in authored specs, got %v", authored)
	}
	if len(issues) != 1 || !strings.Contains(issues[0].Message, "./first") || !strings.Contains(issues[0].Message, "phel.phar") {
		t.Errorf("missing candidate diagnostics: %v", issues)
	}
}

func TestResolveMCPCommandCandidates_RejectsFilesOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	testutil.WriteFile(t, outside, "")
	target, err := filepath.Rel(root, outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	entry, err := ParseYAMLBytes(KindMCP, []byte("name: phel\ncommand-candidates: [{command: ./linked}, {command: fallback}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	b := Bundle{MCPs: []Entry{entry}}
	if issues := b.ResolveMCPCommandCandidates(root); len(issues) != 0 || len(b.MCPs) != 1 || b.MCPs[0].Meta["command"] != "fallback" {
		t.Errorf("want fallback for an outside symlink, got %v and %v", b.MCPs, issues)
	}
}

func TestLoadLayered_MCPCommandModesRespectLocalOverrides(t *testing.T) {
	shared, local := t.TempDir(), t.TempDir()
	testutil.WriteFile(t, filepath.Join(shared, "mcps", "one.yaml"), "command-candidates: [{command: from-list}]\n")
	testutil.WriteFile(t, filepath.Join(shared, "mcps", "two.yaml"), "command: from-shared\nargs: [old]\n")
	testutil.WriteFile(t, filepath.Join(local, "mcps", "one.yaml"), "command: from-local\n")
	testutil.WriteFile(t, filepath.Join(local, "mcps", "two.yaml"), "command-candidates: [{command: local-list}]\n")
	sources := config.Sources{MCPs: "mcps"}
	b, err := LoadLayered([]Layer{
		{Name: "pack:phel", Root: shared, Sources: sources},
		{Name: "local", Root: local, Sources: sources, Extends: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if issues := b.ResolveMCPCommandCandidates(shared); len(issues) != 0 || len(b.MCPs) != 2 {
		t.Fatalf("got %v servers, problems %v", b.MCPs, issues)
	}
	if got := b.MCPs[0].Meta["command"]; got != "from-local" {
		t.Errorf("local command = %v, want from-local", got)
	}
	meta := b.MCPs[1].Meta
	if meta["command"] != "local-list" || meta["args"] != nil {
		t.Errorf("local candidate must replace the inherited launch fields, got %v", meta)
	}
}
