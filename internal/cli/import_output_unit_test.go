package cli

import (
	"io"
	"os"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/runout"
)

func importTestOutput(stdout io.Writer) importer.Output {
	return importer.Output{
		Verbosity: runout.LevelDefault,
		Out:       stdout,
		Err:       os.Stderr,
		Notes:     adapters.NewNotes(os.Stderr),
	}
}
