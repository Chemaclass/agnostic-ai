package hookrun

import (
	"os/exec"
	"testing"
)

func TestRawCmdLine_KeepsQuotesForCmd(t *testing.T) {
	argv := []string{"cmd.exe", "/d", "/s", "/c", `node "C:\Program Files\guard.js"`}
	cmd := exec.Command(argv[0], argv[1:]...)
	rawCmdLine(cmd, argv)
	want := ` /d /s /c "node "C:\Program Files\guard.js""`
	if got := cmd.SysProcAttr.CmdLine; len(got) < len(want) || got[len(got)-len(want):] != want {
		t.Errorf("CmdLine = %q, want suffix %q", got, want)
	}
}
