package cli

import (
	"io"
	"os"
)

// ledgerWarnOut receives the warning for a ledger entry outside the project.
var ledgerWarnOut io.Writer = os.Stderr
