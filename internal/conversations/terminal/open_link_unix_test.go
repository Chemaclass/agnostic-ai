//go:build darwin || linux

package terminal

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeXDGOpen puts an xdg-open that runs script first in PATH.
func fakeXDGOpen(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func openWebLink(t *testing.T) error {
	t.Helper()
	launcher := System("linux", Host{WebLink: func(string) bool { return true }})
	return launcher.OpenLink(t.Context(), "https://claude.ai/code/session_x")
}

func TestLinuxLauncher_AnswersWhileTheBrowserItStartedStillRuns(t *testing.T) {
	fakeXDGOpen(t, "sleep 20 &")

	began := time.Now()
	if err := openWebLink(t); err != nil {
		t.Fatal(err)
	}

	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("answered after %v, once the browser had ended", took)
	}
}

func TestLinuxLauncher_SaysWhenNoBrowserTakesTheLink(t *testing.T) {
	fakeXDGOpen(t, "exit 3")

	if err := openWebLink(t); err == nil {
		t.Error("a link nothing opened counts as opened")
	}
}

func TestHandOver_CountsAProgramThatStaysOpenAsTheApp(t *testing.T) {
	closed := filepath.Join(t.TempDir(), "closed")

	if err := handOver(t.Context(), 100*time.Millisecond, "sh", "-c", "sleep 1; touch "+closed); err != nil {
		t.Fatalf("a program that stays open counts as failed: %v", err)
	}

	for range 100 {
		if _, err := os.Stat(closed); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the app ended with the answer; want it left open")
}
