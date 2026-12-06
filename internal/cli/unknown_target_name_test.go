package cli

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// An unknown target name in agnostic-ai.yaml reaches the terminal quoted,
// in every command that names it, never with a control character a
// terminal would act on (#4764).
func TestUnknownTargetName_PrintsNoRawControl(t *testing.T) {
	names := []string{"a\r\nb", "a\r\nb\x1b[31mc", "a\x1b[31mb", "a\u202eb\u2028c", "a\nb"}
	commands := [][]string{
		{"doctor"},
		{"doctor", "--json"},
		{"status"},
		{"status", "--json"},
		{"sync"},
		{"sync", "--dry-run"},
		{"sync", "--plan"},
		{"sync", "--check"},
		{"sync", "--check", "--format", "github"},
		{"validate"},
		{"list"},
	}
	for _, name := range names {
		for _, args := range commands {
			t.Run(strconv.Quote(name)+" "+strings.Join(args, " "), func(t *testing.T) {
				useDryRunProject(t)
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, "+strconv.Quote(name)+"]\n")
				writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")

				stdout, stderr, errText := runStreams(t, args...)

				for stream, text := range map[string]string{"stdout": stdout, "stderr": stderr, "error": errText} {
					if i := strings.IndexFunc(text, actsOnTerminal); i >= 0 {
						t.Errorf("%s holds %q at %d:\n%q", stream, text[i:i+1], i, text)
					}
					// A raw line break fakes a line of its own.
					if strings.Contains(text, name) {
						t.Errorf("%s holds the name unquoted:\n%q", stream, text)
					}
				}
			})
		}
	}
}

// actsOnTerminal reports a rune a terminal acts on instead of printing,
// a line break and a tab aside.
func actsOnTerminal(r rune) bool {
	return r != '\n' && r != '\t' && !strconv.IsPrint(r)
}

// runStreams runs the CLI and returns standard output, standard error and
// the error text main would print.
func runStreams(t *testing.T, args ...string) (stdout, stderr, errText string) {
	t.Helper()
	var err error
	stderr = captureStderr(t, func() {
		stdout = captureStdout(t, func() {
			prev, prevV := logOut, verbosity
			logOut = os.Stdout
			defer func() { logOut, verbosity = prev, prevV }()
			root := NewRootCmd("test")
			root.SetIn(strings.NewReader(""))
			root.SetOut(os.Stdout)
			root.SetErr(os.Stderr)
			root.SetArgs(args)
			err = root.Execute()
		})
	})
	if err != nil {
		errText = ErrorText(err)
	}
	return stdout, stderr, errText
}
