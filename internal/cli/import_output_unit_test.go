package cli

import (
	"bytes"
	"io"
	"os"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/runout"
)

func importTestOutput(stdout io.Writer) ImportRunOutput {
	return ImportRunOutput{
		Verbosity: runout.LevelDefault,
		Out:       stdout,
		Err:       os.Stderr,
		Notes:     adapters.NewNotes(os.Stderr),
	}
}

func newImportTestOutput() (*bytes.Buffer, ImportRunOutput) {
	buffer := &bytes.Buffer{}
	return buffer, importTestOutput(buffer)
}

func newImporterForTest(out ImportRunOutput) Importer {
	return Importer{Run: &ImportRun{Out: out}}
}

func newDefaultImportTestImporter() Importer {
	return newImporterForTest(importTestOutput(os.Stdout))
}
