package builtins_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Gemini CLI runs hooks through powershell.exe when pwsh.exe is missing,
// and appends the exit code check.
func TestGeminiHooks_RunThroughWindowsPowerShell(t *testing.T) {
	sh := gitShFolder(t)
	// The second form pipes a byte order mark before the script.
	encodings := map[string]string{"default": "", "utf8 with mark": "$OutputEncoding = New-Object Text.UTF8Encoding $true; "}
	for encoding, prefix := range encodings {
		for _, tc := range geminiHookCases() {
			t.Run(encoding+"/"+tc.name, func(t *testing.T) {
				root, below := geminiHookProject(t, tc.stub)
				installed := t.TempDir()
				if err := os.WriteFile(filepath.Join(installed, "agnostic-ai"), []byte("#!/bin/sh\necho not the project binary\nexit 9\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				command := prefix + geminiCommand(t, tc.builtin) + "; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }"
				cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command)
				cmd.Dir = below
				cmd.Env = append(os.Environ(),
					"PATH="+sh+string(os.PathListSeparator)+installed+string(os.PathListSeparator)+os.Getenv("PATH"),
					"GEMINI_PROJECT_DIR="+root)
				stdout, stderr, code := runGeminiHook(t, cmd)
				stdout, stderr = strings.ReplaceAll(stdout, "\r\n", "\n"), strings.ReplaceAll(stderr, "\r\n", "\n")
				if stdout != tc.stdout || stderr != tc.stderr || code != tc.code {
					t.Errorf("got %q, %q, %d; want %q, %q, %d", stdout, stderr, code, tc.stdout, tc.stderr, tc.code)
				}
			})
		}
	}
}

// gitShFolder walks up from git.exe, since Git for Windows keeps it in
// cmd, bin, mingw64\\bin or ucrt64\\bin.
func gitShFolder(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for dir := filepath.Dir(git); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		sh := filepath.Join(dir, "usr", "bin")
		if _, err := os.Stat(filepath.Join(sh, "sh.exe")); err == nil {
			return sh
		}
	}
	t.Fatalf("no usr/bin/sh.exe above %s", git)
	return ""
}
