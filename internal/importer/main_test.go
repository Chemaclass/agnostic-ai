package importer

import (
	"os"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(testutil.RunWithIsolatedHome(m))
}
