package conversations

import (
	"os"
	"testing"
)

const childVariable = "AGNOSTIC_AI_TEST_CHILD"

func TestMain(m *testing.M) {
	// This binary stands in for a tool: it saves its last argument.
	if out := os.Getenv(childVariable); out != "" {
		if err := os.WriteFile(out, []byte(os.Args[len(os.Args)-1]), 0o600); err != nil {
			os.Exit(1)
		}
		os.Exit(7)
	}
	shellSystem = "darwin"
	macOSVersion = func() string { return "" }
	os.Exit(m.Run())
}
