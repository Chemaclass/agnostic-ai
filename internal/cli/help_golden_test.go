package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// helpGolden holds the help and usage text of every command, hidden ones
// included, as main printed it with pflag 1.0.9. A pflag or cobra bump
// must leave it byte for byte the same. After a deliberate help change,
// capture it again:
//
//	UPDATE_GOLDEN=1 go test ./internal/cli -run TestHelp_EveryCommandMatchesGolden
const helpGolden = "testdata/help.golden"

// commandPaths lists the path below the root of every command in the tree.
func commandPaths(cmd *cobra.Command, prefix []string) [][]string {
	var out [][]string
	for _, sub := range cmd.Commands() {
		path := append(append([]string{}, prefix...), sub.Name())
		out = append(out, path)
		out = append(out, commandPaths(sub, path)...)
	}
	return out
}

func TestHelp_EveryCommandMatchesGolden(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	testutil.TempCwd(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())

	var got bytes.Buffer
	paths := append([][]string{nil}, commandPaths(NewRootCmd("test"), nil)...)
	for _, path := range paths {
		name := strings.TrimSpace("agnostic-ai " + strings.Join(path, " "))

		var buf bytes.Buffer
		root := NewRootCmd("test")
		root.SetOut(&buf)
		root.SetErr(&buf)
		root.SetArgs(append(append([]string{}, path...), "--help"))
		runErr := root.Execute()
		got.WriteString("=== " + name + " --help ===\n")
		got.Write(buf.Bytes())
		if runErr != nil {
			got.WriteString("error: " + runErr.Error() + "\n")
		}

		cmd, _, err := NewRootCmd("test").Find(path)
		if err != nil {
			t.Fatalf("find %q: %v", name, err)
		}
		got.WriteString("=== " + name + " usage ===\n")
		got.WriteString(cmd.UsageString())
	}

	golden := wd + string(os.PathSeparator) + helpGolden
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read %s: %v (run with UPDATE_GOLDEN=1 to create it)", helpGolden, err)
	}
	if got.String() == string(want) {
		return
	}
	gotLines, wantLines := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
	for i := range max(len(gotLines), len(wantLines)) {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Fatalf("help differs from %s at line %d:\nwant %q\ngot  %q", helpGolden, i+1, w, g)
		}
	}
}
