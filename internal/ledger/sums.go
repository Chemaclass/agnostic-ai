package ledger

import (
	"io"
	"os"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
)

// FileSum is the content sum of the regular file at path, "" when there
// is none.
func FileSum(path string) string {
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return adapters.ContentSum(string(data))
}

// headerProbeBytes bounds how much of a tracked file the ledger-less scan
// reads. The header sits on the first lines, below frontmatter at most.
const headerProbeBytes = 8 << 10

// OwnedWithoutLedger reports whether path opens with the provenance header
// where the emitters write it. With no ledger there is no recorded sum, so
// this header is the only proof sync wrote the file. Only a bounded prefix
// is read.
func OwnedWithoutLedger(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head, err := io.ReadAll(io.LimitReader(f, headerProbeBytes))
	return err == nil && header.Leads(path, string(head))
}
