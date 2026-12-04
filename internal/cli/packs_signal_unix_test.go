//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const packSignalHelperEnv = "AGNOSTIC_AI_TEST_PACKS_SIGNAL_HELPER"

func TestPacksSignalHelperProcess(t *testing.T) {
	var args []string
	switch os.Getenv(packSignalHelperEnv) {
	case "add":
		args = []string{"packs", "add", "https://example.invalid/org/demo"}
	case "update":
		args = []string{"packs", "update", "demo", "--latest"}
	case "pinned":
		args = []string{"packs", "update", "demo"}
	default:
		t.Skip("helper process")
	}
	if out, err := runRoot(t, args...); err != nil {
		t.Fatalf("packs command: %v\n%s", err, out)
	}
}

func TestPacks_InterruptCleansStageAndKeepsInstalledPack(t *testing.T) {
	for _, tc := range []struct {
		name, command, phase, terminal string
		signal                         os.Signal
	}{
		{"interrupt clone", "add", "clone", "", syscall.SIGINT},
		{"terminate clone", "add", "clone", "", syscall.SIGTERM},
		{"terminate rev-parse", "update", "rev-parse", "", syscall.SIGTERM},
		{"terminate foreground clone", "add", "clone", "direct", syscall.SIGTERM},
		{"interrupt foreground pinned fetch", "pinned", "fetch", "vintr", syscall.SIGINT},
		{"suspend and resume foreground fallback clone", "pinned", "clone", "suspend", syscall.SIGINT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
			installed := filepath.Join(root, packsDir, "demo", "README")
			writeFile(t, installed, "installed pack")
			entry := packEntry{Name: "demo", Source: "https://example.invalid/org/demo"}
			if tc.command == "pinned" {
				entry.Sha = strings.Repeat("a", 40)
			}
			writeLock(t, root, entry)
			lock := filepath.Join(root, packsLockfile)
			before := readFile(t, lock)

			bin := t.TempDir()
			ready := filepath.Join(bin, "ready")
			for _, name := range []string{"mkdir", "sleep"} {
				tool, err := exec.LookPath(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(tool, filepath.Join(bin, name)); err != nil {
					t.Fatal(err)
				}
			}
			shim := `#!/bin/sh
set -eu
if [ "${3-}" = clone ]; then
    if [ "$PACK_TEST_PHASE" = fetch ]; then
        printf 'unexpected fallback clone\n' >&2
        exit 1
    fi
    for arg do dest=$arg; done
    mkdir -p "$dest"
    printf 'partial clone\n' > "$dest/README"
    [ "$PACK_TEST_PHASE" = clone ] || exit 0
elif [ "${1-}" = init ] && [ "${2-}" = --quiet ]; then
    mkdir -p "$3"
    exit 0
elif [ "${1-}" = -C ] && [ "${5-}" = fetch ]; then
    [ "$PACK_TEST_PHASE" = fetch ] || exit 1
elif [ "${1-}" = rev-parse ] && [ "${2-}" = HEAD ] && [ "$PACK_TEST_PHASE" = rev-parse ]; then
    :
else
    exit 128
fi
if [ -n "$PACK_TEST_PYTHON" ]; then
    exec "$PACK_TEST_PYTHON" "$PACK_TEST_DRIVER" git
fi
sleep 12 &
helper=$!
printf '%s\n' "$helper" > "$PACK_TEST_READY"
wait "$helper"
exit 1
`
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPacksSignalHelperProcess$")
			var python, driver string
			if tc.terminal != "" {
				var err error
				python, err = exec.LookPath("python3")
				if err != nil {
					t.Skip("python3 is needed to open the test pseudo-terminal")
				}
				bash, err := exec.LookPath("bash")
				if err != nil {
					t.Skip("bash is needed to exercise shell job control")
				}
				driver, err = filepath.Abs("testdata/packs_terminal.py")
				if err != nil {
					t.Fatal(err)
				}
				cmd = exec.CommandContext(ctx, python, driver, "drive", bash, os.Args[0])
			} else {
				cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			}
			cmd.Dir = root
			cmd.Env = append(cmd.Environ(),
				packSignalHelperEnv+"="+tc.command,
				"PACK_TEST_PHASE="+tc.phase,
				"PACK_TEST_READY="+ready,
				"PACK_TEST_PYTHON="+python,
				"PACK_TEST_DRIVER="+driver,
				"PACK_TEST_INTERRUPT="+tc.terminal,
				"PATH="+bin,
			)
			cmd.WaitDelay = 500 * time.Millisecond
			var log bytes.Buffer
			cmd.Stdout, cmd.Stderr = &log, &log
			if tc.terminal != "" {
				if err := cmd.Run(); err != nil {
					t.Errorf("foreground Git cancellation: %v\n%s", err, &log)
				}
			} else {
				signalPackHelper(t, ctx, cmd, ready, tc.signal, &log)
			}
			if got := readFile(t, installed); got != "installed pack" {
				t.Errorf("installed pack = %q", got)
			}
			if got := readFile(t, lock); got != before {
				t.Errorf("lockfile changed:\n%s", got)
			}
			stages, err := filepath.Glob(filepath.Join(root, packsDir, ".pack-*"))
			if err != nil || len(stages) > 0 {
				t.Errorf("staging directories = %v, %v", stages, err)
			}
		})
	}
}

func signalPackHelper(t *testing.T, ctx context.Context, cmd *exec.Cmd, ready string, sig os.Signal, log *bytes.Buffer) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	for {
		if data, err := os.ReadFile(ready); err == nil && len(bytes.TrimSpace(data)) > 0 {
			break
		}
		select {
		case <-ctx.Done():
			_ = cmd.Wait()
			t.Fatalf("git stand-in did not start:\n%s", log)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || !exit.Exited() || !strings.Contains(log.String(), "context canceled") {
		t.Errorf("helper should exit with a cancellation error, got %v\n%s", err, log)
	}
}
