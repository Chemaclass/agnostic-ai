//go:build unix

package cli

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A pipe or socket the import reads by name or meets in a walk stops the
// import and its preview with the same refusal, instead of waiting for a
// writer that never comes.
func TestImport_StopsOnAPipeOrSocketItReads(t *testing.T) {
	cases := []struct {
		path, tool, targets string
		socket              bool
	}{
		{path: ".gitignore", tool: "codex"},
		{path: ".codex/agents/a.toml", tool: "codex"},
		{path: ".codex/agents/a.toml", tool: "codex", socket: true},
		{path: ".agents/skills/s/SKILL.md", tool: "codex"},
		{path: ".windsurf/rules/a.md", tool: "windsurf", targets: "windsurf, codex"},
		{path: ".windsurf/rules/a.md", tool: "windsurf", targets: "windsurf, codex", socket: true},
		{path: "AGENTS.md", tool: "codex"},
		{path: "pkg/AGENTS.md", tool: "codex"},
		{path: ".claude/rules/p.md", tool: "claude"},
		{path: ".codex/config.toml", tool: "codex"},
		{path: "AGENTS.md", tool: "codex", socket: true},
		{path: "pkg/AGENTS.md", tool: "codex", socket: true},
		{path: ".claude/rules/p.md", tool: "claude", socket: true},
	}
	for _, tc := range cases {
		for _, preview := range []bool{false, true} {
			name := strings.ReplaceAll(tc.path, "/", "_") + " pipe"
			if tc.socket {
				name = strings.ReplaceAll(tc.path, "/", "_") + " socket"
			}
			args := []string{"import", tc.tool}
			if preview {
				name += " preview"
				args = append(args, "--dry-run", "--diff")
			}
			t.Run(name, func(t *testing.T) {
				testutil.Chdir(t, t.TempDir())
				targets := tc.targets
				if targets == "" {
					targets = "claude, codex"
				}
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+targets+"]\n")
				if tc.path != "AGENTS.md" {
					writeFile(t, "AGENTS.md", "# Project\n")
				}
				if err := os.MkdirAll(filepath.Dir(tc.path), 0o755); err != nil {
					t.Fatal(err)
				}
				if tc.socket {
					makeSocketFile(t, tc.path)
				} else if err := syscall.Mkfifo(tc.path, 0o644); err != nil {
					t.Skipf("mkfifo: %v", err)
				}

				out, err := runImportWithDeadline(t, tc.path, args...)

				if err == nil {
					t.Fatalf("import read past %s:\n%s", tc.path, out)
				}
				if want := "read " + tc.path + ": it is a pipe or a device, not a file"; !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to say %q", err, want)
				}
			})
		}
	}
}

func TestImport_StopsOnAPipeAsTheMainSource(t *testing.T) {
	for _, args := range [][]string{{"import", "codex"}, {"import", "codex", "--dry-run", "--diff"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\n")
			writeFile(t, "AGENTS.md", "# Project\n")
			pipe := filepath.Join(".agnostic-ai", "AGNOSTIC_AI.md")
			if err := os.MkdirAll(filepath.Dir(pipe), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(pipe, 0o644); err != nil {
				t.Skipf("mkfifo: %v", err)
			}

			out, err := runImportWithDeadline(t, pipe, args...)

			if err == nil || !strings.Contains(err.Error(), "it is a pipe or a device, not a file") {
				t.Fatalf("err = %v, want the pipe refused:\n%s", err, out)
			}
		})
	}
}

// The local guard reads a shared spec file before the import writes it,
// so a pipe there stops the import and its preview too.
func TestImport_StopsOnAPipeTheLocalGuardReads(t *testing.T) {
	for _, args := range [][]string{{"import", "claude"}, {"import", "claude", "--dry-run", "--diff"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\n")
			writeFile(t, "AGENTS.md", "# Project\n")
			writeFile(t, ".agnostic-ai/local/skills/other/SKILL.md", "---\nname: other\ndescription: Mine.\n---\nMine\n")
			writeFile(t, ".claude/skills/s/SKILL.md", "---\nname: s\ndescription: Native.\n---\nNative\n")
			writeFile(t, ".claude/skills/s/asset.txt", "asset\n")
			pipe := filepath.Join(".agnostic-ai", "skills", "s", "asset.txt")
			if err := os.MkdirAll(filepath.Dir(pipe), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(pipe, 0o644); err != nil {
				t.Skipf("mkfifo: %v", err)
			}

			out, err := runImportWithDeadline(t, pipe, args...)

			if err == nil || !strings.Contains(err.Error(), "it is a pipe or a device, not a file") {
				t.Fatalf("err = %v, want the pipe refused:\n%s", err, out)
			}
		})
	}
}

func TestImport_SkipsAPipeAsTheStateFile(t *testing.T) {
	for _, args := range [][]string{{"import", "codex"}, {"import", "codex", "--dry-run", "--diff"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\n")
			writeFile(t, "AGENTS.md", "# Project\n")
			if err := os.MkdirAll(".agnostic-ai", 0o755); err != nil {
				t.Fatal(err)
			}
			pipe := ledger.StateFilePath(".")
			if err := syscall.Mkfifo(pipe, 0o644); err != nil {
				t.Skipf("mkfifo: %v", err)
			}

			if out, err := runImportWithDeadline(t, pipe, args...); err != nil {
				t.Fatalf("import: %v\n%s", err, out)
			}
		})
	}
}

// A user file linked to the null device turns it off; it reads as empty,
// as it did before pipes and devices were turned away.
func TestImport_UserFileLinkedToTheNullDeviceReadsAsEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, os.DevNull, settings)

	if out, err := runCLI(t, "import", "claude", "--scope", "user"); err != nil {
		t.Fatalf("import --scope user: %v\n%s", err, out)
	}
}

// runImportWithDeadline runs the CLI and fails when it has not ended in
// time. A run blocked on pipe is then released and awaited, so it does
// not outlive its test unless it cannot be released.
func runImportWithDeadline(t *testing.T, pipe string, args ...string) (string, error) {
	t.Helper()
	// The preview copy, and any pipe it holds, lands here.
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := runCLI(t, args...)
		done <- result{out, err}
	}()
	select {
	case r := <-done:
		return r.out, r.err
	case <-time.After(20 * time.Second):
		giveUp := time.After(20 * time.Second)
		for {
			// A writer releases a blocked read, and a reader a blocked write.
			for _, p := range append(pipesUnder(tmp), pipe) {
				for _, flag := range []int{os.O_WRONLY, os.O_RDONLY} {
					if f, err := os.OpenFile(p, flag|syscall.O_NONBLOCK, 0); err == nil {
						_ = f.Close()
					}
				}
			}
			select {
			case <-done:
				t.Fatalf("%s waited on %s", strings.Join(args, " "), pipe)
			case <-giveUp:
				t.Fatalf("%s waited on %s and could not be released", strings.Join(args, " "), pipe)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

// pipesUnder lists the pipes in dir and below.
func pipesUnder(dir string) []string {
	var pipes []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&fs.ModeNamedPipe != 0 {
			pipes = append(pipes, path)
		}
		return nil
	})
	return pipes
}

// makeSocketFile leaves a socket file at path that nothing listens on.
func makeSocketFile(t *testing.T, path string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("listen: %v", err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l.Close()
}
