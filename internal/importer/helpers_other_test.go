//go:build !windows

package importer

import (
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil/importtest"
)

func makeSpecialFile(t *testing.T, path, kind string) {
	t.Helper()
	importtest.MakeSpecialFile(t, path, kind)
}

func releasePipesAfter(d time.Duration, roots ...string) func() bool {
	return importtest.ReleasePipesAfter(d, roots...)
}
