package cli

import (
	"bytes"
	"io"
	"os"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/runout"
)

func importTestOutput(stdout io.Writer) importRunOutput {
	return importRunOutput{
		Verbosity: runout.LevelDefault,
		Out:       stdout,
		Err:       os.Stderr,
		Notes:     adapters.NewNotes(os.Stderr),
	}
}

func newImportTestOutput() (*bytes.Buffer, importRunOutput) {
	buffer := &bytes.Buffer{}
	return buffer, importTestOutput(buffer)
}

func newImporterForTest(out importRunOutput) importer {
	return importer{run: &importRun{out: out}}
}

func newDefaultImportTestImporter() importer {
	return newImporterForTest(importTestOutput(os.Stdout))
}
