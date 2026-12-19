package hookrun

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRawCmdLine_KeepsQuotesForCmd(t *testing.T) {
	for name, tc := range map[string]struct {
		argv []string
		want string
	}{
		"lone command":     {[]string{"cmd.exe", "/d", "/s", "/c", `node "C:\Program Files\guard.js"`}, ` /d /s /c "node "C:\Program Files\guard.js""`},
		"command and args": {[]string{"cmd.exe", "/d", "/s", "/v:off", "/c", `C:\a b\guard.bat`, "a^&b", "x y"}, ` /d /s /v:off /c ""C:\a b\guard.bat" a^&b "x y""`},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(tc.argv[0], tc.argv[1:]...)
			rawCmdLine(cmd, tc.argv)
			if got := cmd.SysProcAttr.CmdLine; !strings.HasSuffix(got, tc.want) {
				t.Errorf("CmdLine = %q, want suffix %q", got, tc.want)
			}
		})
	}
}
