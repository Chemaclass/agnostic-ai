//go:build unix

package cli

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestServe_StartsWhenTheConfigIsADanglingLink(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	if err := os.Symlink("gone.yaml", "agnostic-ai.yaml"); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd("test")
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"serve", "--api-only", "--addr", "127.0.0.1:0", "--stop-with-stdin"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at ") {
		t.Errorf("serve = %q, %v; want it to start and let requests report the link", out.String(), err)
	}
}

func TestServe_StartsWithoutReadingTheConfig(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	// Reading a pipe nobody writes to never returns.
	if err := syscall.Mkfifo("agnostic-ai.local.yaml", 0o600); err != nil {
		t.Skipf("no named pipe here: %v", err)
	}
	root := NewRootCmd("test")
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"serve", "--api-only", "--addr", "127.0.0.1:0", "--stop-with-stdin"})
	done := make(chan error, 1)
	go func() { done <- root.Execute() }()
	select {
	case err := <-done:
		if err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at ") {
			t.Errorf("serve = %q, %v", out.String(), err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not start: it reads the config before listening")
	}
}
