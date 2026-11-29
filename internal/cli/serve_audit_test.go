package cli

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestServe_FailsBeforeListeningOutsideAProject(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	sub := filepath.Join(project, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"empty folder": t.TempDir(), "project subfolder": sub} {
		testutil.Chdir(t, dir)
		out, err := runCLI(t, "serve", "--addr", "127.0.0.1:0")
		if errs.CodeOf(err) != errs.CodeConfigMissing || strings.Contains(out, "Serving") {
			t.Errorf("%s: error = %v, output %q; want AAI-003 and no listener", name, err, out)
		}
	}
}

func TestServe_StartsWithAConfigErrorThePageReports(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [not-a-tool]\n")
	root := NewRootCmd("test")
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"serve", "--api-only", "--addr", "127.0.0.1:0", "--stop-with-stdin"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at ") {
		t.Errorf("serve with an invalid config = %q, %v; want it to start as before", out.String(), err)
	}
}

func TestServe_SaysWhatToDoWhenTheAddressIsInUse(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	other := t.TempDir()
	for name, identity := range map[string]*viewServer{
		"another program":      nil,
		"an agnostic-ai serve": {OK: true, Root: other, UI: true},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		if identity != nil {
			servePeer(t, ln, *identity)
		} else {
			t.Cleanup(func() { _ = ln.Close() })
		}
		_, err = runCLI(t, "serve", "--addr", addr)
		if err == nil {
			t.Fatalf("%s: serve started on a taken address", name)
		}
		text := err.Error()
		if strings.Contains(text, "listen tcp") || !strings.Contains(text, addr+" is already in use") || !strings.Contains(text, "--addr 127.0.0.1:<port>") {
			t.Errorf("%s: error = %q", name, text)
		}
		if named := strings.Contains(text, other); named != (identity != nil) {
			t.Errorf("%s: error = %q, names the served root = %t", name, text, named)
		}
		// view finds the listen error underneath.
		var listenErr *net.OpError
		if !errors.As(err, &listenErr) || listenErr.Op != "listen" {
			t.Errorf("%s: error %v does not wrap the listen error", name, err)
		}
	}
}

func TestDirFlag_NamesAMissingFolderInOneMessage(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	missing := filepath.Join(t.TempDir(), "gone")
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "x")
	for _, args := range [][]string{{"serve", "--addr", "127.0.0.1:0"}, {"mcp", "tools"}} {
		_, err := runCLI(t, append(args, "--dir", missing)...)
		if want := "--dir " + missing + ": no such directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %v, want %q", args, err, want)
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v: error %v does not wrap the missing file error", args, err)
		}
		_, err = runCLI(t, append(args, "--dir", file)...)
		if want := "--dir " + file + ": not a directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %v, want %q", args, err, want)
		}
	}
}

func TestServe_HelpSaysServeAndPointsToView(t *testing.T) {
	out, err := runCLI(t, "serve", "--help")
	if err != nil {
		t.Fatal(err)
	}
	long, _, _ := strings.Cut(out, "\nUsage:")
	if strings.Contains(long, "  ") || !strings.Contains(long, "agnostic-ai view") {
		t.Errorf("long help = %q", long)
	}
	if short := newServeCmd().Short; !strings.HasPrefix(short, "Serve ") {
		t.Errorf("short help = %q", short)
	}
}
