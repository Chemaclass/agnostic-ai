package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A release published as latest by whoever can write release assets must
// not skip the check by claiming a version from before it existed.
func TestUpgrade_RefusesALatestReleaseThatPredatesProvenance(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_VERIFY_ATTESTATION", "")
	deps := upgradeDeps{
		detect: func(version string) (upgradeInfo, error) {
			return upgradeInfo{Path: "/tmp/agnostic-ai", Method: installBinary, Version: version, Latest: "0.74.9"}, nil
		},
		run: func(io.Writer, string) error { t.Error("ran a command"); return nil },
		install: func(io.Writer, string, string, string, *http.Client) error {
			t.Error("installed a latest release that predates build provenance")
			return nil
		},
	}
	err := runUpgradeWithDeps(&bytes.Buffer{}, false, "", "0.89.0", deps)
	if err == nil || !strings.Contains(err.Error(), "predates build provenance") {
		t.Fatalf("error = %v, want a refusal", err)
	}
}
