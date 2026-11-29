package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/hookrun"
)

func TestHookRun_HelpListsTargetsSortedWithCommas(t *testing.T) {
	long := newHookRunCmd().Long
	if !strings.Contains(long, "Builds payloads for antigravity, augment, claude, ") || strings.Contains(long, " and claude and ") {
		t.Errorf("Long = %q", long)
	}
	for _, target := range hookrun.Targets() {
		if !strings.Contains(long, target) {
			t.Errorf("Long misses %s", target)
		}
	}
}
