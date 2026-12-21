package terminal

import (
	"context"
	"encoding/base64"
	"slices"
	"testing"
	"unicode/utf16"
)

func TestPowerShellLine_TurnsAResumeLineIntoPowerShell(t *testing.T) {
	for name, tc := range map[string]struct{ line, want string }{
		"a resume in a folder": {
			`cd 'C:\Users\me\app' && claude --resume x`,
			`Set-Location -LiteralPath 'C:\Users\me\app' -ErrorAction Stop; claude --resume x`,
		},
		"a folder with a quote": {
			`cd 'C:\it'\''s' && codex resume x`,
			`Set-Location -LiteralPath 'C:\it''s' -ErrorAction Stop; codex resume x`,
		},
		"a quoted program": {
			`cd 'C:\app' && 'C:\Program Files\agnostic-ai\agnostic-ai.exe' conversations run b1`,
			`Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; & 'C:\Program Files\agnostic-ai\agnostic-ai.exe' conversations run b1`,
		},
		"no folder": {`claude --resume x`, `claude --resume x`},
		"a folder with a curly quote": {
			"cd 'C:\\x’;calc;‘' && claude --resume x",
			"Set-Location -LiteralPath 'C:\\x’’;calc;‘‘' -ErrorAction Stop; claude --resume x",
		},
		"a line already for PowerShell": {
			`Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; claude --resume x`,
			`Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; claude --resume x`,
		},
		"a config folder": {
			`cd 'C:\app' && CLAUDE_CONFIG_DIR='C:\Users\me\.claude-personal' claude --resume x`,
			`Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; $previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = 'C:\Users\me\.claude-personal'; claude --resume x } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }`,
		},
		"a config folder and no folder": {
			`CLAUDE_CONFIG_DIR='C:\Users\me\.claude-personal' claude attach ab12`,
			`$previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = 'C:\Users\me\.claude-personal'; claude attach ab12 } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }`,
		},
		"a config folder with a quote": {
			`CLAUDE_CONFIG_DIR='C:\it'\''s' claude --resume x`,
			`$previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = 'C:\it''s'; claude --resume x } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }`,
		},
		"a config folder and a quoted program": {
			`CLAUDE_CONFIG_DIR='C:\c' 'C:\Program Files\claude.exe' --resume x`,
			`$previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = 'C:\c'; & 'C:\Program Files\claude.exe' --resume x } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }`,
		},
		"a line already for PowerShell with a config folder": {
			`Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; $previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = 'C:\c'; claude --resume x } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }`,
			`Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; $previous_CLAUDE_CONFIG_DIR = $env:CLAUDE_CONFIG_DIR; try { $env:CLAUDE_CONFIG_DIR = 'C:\c'; claude --resume x } finally { $env:CLAUDE_CONFIG_DIR = $previous_CLAUDE_CONFIG_DIR }`,
		},
		"an unquoted assignment is left alone": {`A=b claude --resume x`, `A=b claude --resume x`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := powerShellLine(tc.line); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestWindowsLauncher_RunsANewPowerShellWindowThatStaysOpen(t *testing.T) {
	var got []string
	launcher := windowsLauncher{start: func(name string, args ...string) error {
		got = append([]string{name}, args...)
		return nil
	}}

	if err := launcher.RunInNewTerminal(context.Background(), `cd 'C:\app' && claude --resume x`); err != nil {
		t.Fatal(err)
	}

	if len(got) != 7 || !slices.Equal(got[:6], []string{"powershell.exe", "-NoExit", "-NoLogo", "-ExecutionPolicy", "RemoteSigned", "-EncodedCommand"}) {
		t.Fatalf("started %q", got)
	}
	raw, err := base64.StdEncoding.DecodeString(got[6])
	if err != nil || len(raw)%2 != 0 {
		t.Fatalf("encoded command %q: %v", got[4], err)
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	if line := string(utf16.Decode(units)); line != `Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; claude --resume x` {
		t.Errorf("runs %q", line)
	}
}

func TestWindowsLauncher_OpensALinkWithTheRegisteredApp(t *testing.T) {
	var ran [][]string
	launcher := windowsLauncher{run: func(_ context.Context, name string, args ...string) (string, error) {
		ran = append(ran, append([]string{name}, args...))
		return "", nil
	}}

	if err := launcher.OpenLink(context.Background(), "codex://threads/x"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"rundll32.exe", "url.dll,FileProtocolHandler", "codex://threads/x"}}
	if !slices.EqualFunc(ran, want, slices.Equal[[]string]) {
		t.Errorf("ran %q, want %q", ran, want)
	}
	if err := launcher.OpenLink(context.Background(), "file:///C:/Windows/System32/calc.exe"); err == nil {
		t.Error("a file link was opened")
	}
}

func TestCommandHere_GivesWindowsALineForPowerShell(t *testing.T) {
	line := `cd 'C:\app' && claude --resume x`
	if got := CommandHere("darwin", line); got != line {
		t.Errorf("macOS got %q", got)
	}
	if got := CommandHere("windows", line); got != `Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; claude --resume x` {
		t.Errorf("Windows got %q", got)
	}
	if got := CommandHere("windows", ""); got != "" {
		t.Errorf("no command became %q", got)
	}
}
