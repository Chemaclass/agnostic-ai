package terminal

import (
	"context"
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

// windowsLauncher opens links with the app Windows registered for them
// and runs resume lines in a new PowerShell window. It cannot find or
// select a tab of a terminal on Windows.
type windowsLauncher struct {
	webLink func(string) bool
	run     func(ctx context.Context, name string, args ...string) (string, error)
	// start starts a program in a console window of its own and returns
	// without waiting for it.
	start func(name string, args ...string) error
}

func (l *windowsLauncher) OpenLink(ctx context.Context, link string) error {
	if err := CheckLink(link, l.webLink); err != nil {
		return err
	}
	_, err := l.run(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", link)
	return err
}

func (*windowsLauncher) OpenFolder(context.Context, string, string) error { return ErrNotHere }

func (*windowsLauncher) ActivateApp(context.Context, string) error { return ErrNotHere }

// RunInNewTerminal runs command in Windows PowerShell, which every
// Windows ships, and keeps the window open after it. The command is
// passed encoded, so no quoting of the Windows command line can change it.
func (l *windowsLauncher) RunInNewTerminal(_ context.Context, command string) error {
	units := utf16.Encode([]rune(powerShellLine(command)))
	raw := make([]byte, 0, 2*len(units))
	for _, unit := range units {
		raw = append(raw, byte(unit), byte(unit>>8))
	}
	// An npm install puts a .ps1 shim first, which the default Restricted
	// policy of Windows 11 refuses to run.
	return l.start("powershell.exe", "-NoExit", "-NoLogo", "-ExecutionPolicy", "RemoteSigned", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
}

func (*windowsLauncher) FocusTab(context.Context, string, string) (bool, error) {
	return false, ErrNotHere
}

func (*windowsLauncher) RunInNewTab(context.Context, string, string) error { return ErrNotHere }

func (*windowsLauncher) ShowTmuxPane(context.Context, int, string) (int, error) {
	return 0, ErrNotHere
}

func (*windowsLauncher) TitleTab(context.Context, string, string, string) (bool, error) {
	return false, ErrNotHere
}

func (*windowsLauncher) ReadTabNames(context.Context, string) ([]TerminalTab, error) {
	return nil, ErrNotHere
}

func (*windowsLauncher) TypeInTab(context.Context, string, string, string, bool) (bool, error) {
	return false, ErrNotHere
}

// powerShellLine rewrites a line resumeIn wrote for a POSIX shell, such
// as cd 'C:\app' && claude --resume x, for Windows PowerShell, which has
// no && and quotes a quote by doubling it. A quoted program runs with &.
// A variable set for the program alone, as in VAR='x' claude, is set
// with $env: and given back its earlier value when the program ends, so
// the window does not keep it. It stops before the tool when the folder is gone.
func powerShellLine(line string) string {
	prefix := ""
	if after, ok := strings.CutPrefix(line, "cd "); ok {
		if folder, rest, ok := cutShellQuoted(after); ok {
			if command, ok := strings.CutPrefix(rest, " && "); ok {
				prefix = "Set-Location -LiteralPath " + powerShellQuote(folder) + " -ErrorAction Stop; "
				line = command
			}
		}
	}
	name, value, rest, assigned := cutShellAssignment(line)
	if assigned {
		line = rest
	}
	if program, rest, ok := cutShellQuoted(line); ok {
		line = "& " + powerShellQuote(program) + rest
	}
	if assigned {
		// Assigning $null back removes a variable the window did not have.
		previous := "$previous_" + name
		line = previous + " = $env:" + name + "; try { $env:" + name + " = " + powerShellQuote(value) + "; " + line + " } finally { $env:" + name + " = " + previous + " }"
	}
	return prefix + line
}

// cutShellAssignment reads NAME='value' and the space after it at the
// start of s, as a POSIX line sets a variable for one command.
func cutShellAssignment(s string) (name, value, rest string, ok bool) {
	name, after, found := strings.Cut(s, "=")
	if !found || !shellVariableName(name) {
		return "", "", s, false
	}
	value, after, quoted := cutShellQuoted(after)
	if rest, spaced := strings.CutPrefix(after, " "); quoted && spaced {
		return name, value, rest, true
	}
	return "", "", s, false
}

// shellVariableName reports whether name is a POSIX variable name.
func shellVariableName(name string) bool {
	for i, r := range name {
		if r != '_' && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return name != ""
}

// cutShellQuoted reads the word shellQuote wrote at the start of s.
func cutShellQuoted(s string) (word, rest string, ok bool) {
	if !strings.HasPrefix(s, "'") {
		return "", s, false
	}
	var b strings.Builder
	for i := 1; ; {
		end := strings.IndexByte(s[i:], '\'')
		if end < 0 {
			return "", s, false
		}
		b.WriteString(s[i : i+end])
		i += end + 1
		if strings.HasPrefix(s[i:], `\''`) {
			b.WriteByte('\'')
			i += 3
			continue
		}
		return b.String(), s[i:], true
	}
}

// powerShellQuotes end a single-quoted string in PowerShell; each is
// doubled inside one.
var powerShellQuotes = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

func powerShellQuote(s string) string {
	return "'" + powerShellQuotes.Replace(s) + "'"
}

// CommandHere is a resume line as a person on goos runs it by hand.
func CommandHere(goos, line string) string {
	if goos != "windows" || line == "" {
		return line
	}
	return powerShellLine(line)
}
