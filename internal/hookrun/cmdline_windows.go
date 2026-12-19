package hookrun

import (
	"os/exec"
	"slices"
	"strings"
	"syscall"
)

// rawCmdLine hands an argv a target builds as cmd.exe ... /s /c to
// cmd.exe with its command as one quoted string, since
// Go would escape inner quotes as \", which cmd.exe does not read. A
// lone command string stays raw; a program with arguments is escaped
// word by word.
func rawCmdLine(cmd *exec.Cmd, argv []string) {
	i := slices.Index(argv, "/c")
	if i < 0 {
		return
	}
	rest := argv[i+1:]
	if len(rest) > 1 {
		rest = slices.Clone(rest)
		for j, arg := range rest {
			rest[j] = syscall.EscapeArg(arg)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(cmd.Path) + " " + strings.Join(argv[1:i+1], " ") + ` "` + strings.Join(rest, " ") + `"`}
}
