package conversations

import "testing"

func TestResumeLine_IsForPowerShellOnWindows(t *testing.T) {
	if got := resumeLine("windows", `C:\app`, "claude --resume x"); got != `Set-Location -LiteralPath 'C:\app' -ErrorAction Stop; claude --resume x` {
		t.Errorf("Windows got %q", got)
	}
	if got := resumeLine("linux", "/app", "claude --resume x"); got != `cd '/app' && claude --resume x` {
		t.Errorf("Linux got %q", got)
	}
}
