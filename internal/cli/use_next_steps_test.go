package cli

import (
	"strings"
	"testing"
)

// use syncs and prints its own closing lines, so the import inside it
// prints no next steps block.
func TestUse_ImportPrintsNoNextSteps(t *testing.T) {
	claudeOnlyProject(t)
	log := captureLog(t)

	if out, err := runCLI(t, "use", "claude"); err != nil {
		t.Fatalf("use claude: %v\n%s", err, out)
	}
	if strings.Contains(log.String(), "next steps:") {
		t.Errorf("use printed the import's next steps:\n%s", log.String())
	}
	if !strings.Contains(log.String(), "claude now reads") {
		t.Errorf("use lacks its own summary:\n%s", log.String())
	}
}
