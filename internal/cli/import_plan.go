package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// previewImport prints the plan of `import --dry-run --diff` for args.
func previewImport(args []string, overwrite bool, requirements requirementOptions, outputs ...runOutput) error {
	return reportImportPlan(args, nil, overwrite, true, requirements, outputs...)
}

// dryRunImport prints the plan of `import --dry-run` for args: one line
// per path the import would write, sorted and listed once however many
// stages write it, ending with a count. Equivalent in shape to
// `sync --plan`. prepare, when set, runs in the copy before the import,
// as the scaffold of `init --from` does.
func dryRunImport(args []string, prepare func(atomicfile.Writer) error, overwrite bool, requirements requirementOptions, outputs ...runOutput) error {
	return reportImportPlan(args, prepare, overwrite, false, requirements, outputs...)
}

// reportImportPlan computes the plan of an import once and prints it in
// the short form or, with diff, the long one. Both read the same
// entries, the ones a real run checks before it keeps its writes, so the
// two views and the real run cannot disagree. A failure a real run
// answers by undoing its writes prints an empty plan; a failed source of
// several still prints what the others planned, then returns the error,
// as a real multi-source import does. Existing specs the import would replace
// fail the preview as they fail a real run without overwrite.
func reportImportPlan(args []string, prepare func(atomicfile.Writer) error, overwrite, diff bool, requirements requirementOptions, outputs ...runOutput) error {
	preview, err := planImport(args, prepare, requirements, outputs...)
	preview.overwrite = overwrite
	if prepare == nil {
		// The command that writes this plan. `init --from` previews through
		// here too, and its own output names its command.
		preview.command = "agnostic-ai import " + strings.Join(args, " ")
		if overwrite {
			preview.command += " --overwrite"
		}
	}
	if err != nil {
		// A real run that fails this way undoes its writes, so the plan
		// is empty; one that keeps the other sources' writes still fails,
		// so the plan ends without the command.
		if importUndoesWrites(err) {
			preview.entries = nil
		}
		preview.command = ""
	}
	if diff {
		printImportPreview(os.Stdout, preview)
	} else {
		printImportPlan(os.Stdout, preview)
	}
	if blocked := preview.blocked(); len(blocked) > 0 {
		return errors.Join(err, importOverwriteErrorf(blocked, func([]string) string { return importOverwriteRemedy(args) }, "so the import would stop before it writes any spec"))
	}
	return err
}

// planImportPreview runs the import in a copy of the project and
// compares the result with the project.
func planImportPreview(args []string) (importPreview, error) {
	return planImport(args, nil, requirementOptions{})
}

// planImport is planImportPreview with prepare run in the copy first.
// The importers print as they do in a real run, which reads as a
// finished import, so their output is held and only the lines a plan
// needs are printed (see withPlanOutput).
func planImport(args []string, prepare func(atomicfile.Writer) error, requirements requirementOptions, outputs ...runOutput) (importPreview, error) {
	var preview importPreview
	run := func(access importPreviewAccess) error {
		// An import takes the project lock first, which writes the lock
		// file and the fixed runtime entries of the root .gitignore, so a
		// project where it cannot stops there. `init --from` takes its own
		// in prepare.
		if prepare == nil {
			lock, err := acquireLedgerLockWithAccess(".", "import", access.planned)
			if err != nil {
				return err
			}
			defer func() { _ = lock.Close() }()
		} else if _, _, err := config.LoadWithAccess(".", access.planned); err != nil {
			// `init --from` loads the project it made before it imports,
			// here with the read checks on the project's files in place.
			return fmt.Errorf("load config after init: %w", err)
		}
		return withPlanOutput(access.run, selectOutput(outputs), requirements, func() error { return importArgsWithAccess(args, access) })
	}
	rec, err := runImportInCopy(run, prepare, func(access importPreviewAccess, rec *importRecorder) error {
		var err error
		preview, err = buildImportPreview(access, rec)
		return err
	})
	if preview.order == nil {
		preview.order = rec.order
	}
	return preview, err
}

// withPlanOutput runs fn, the importers of a preview, with the run's
// stdout, stderr and summary log held back, then prints the held lines
// except the ones that report progress, which start with an arrow, such
// as "→ importing from claude" and "→ AGNOSTIC_AI.md seeded from
// CLAUDE.md". Those say what an import did, and a preview did nothing.
// Warnings and notes stay. Output it cannot hold prints as it comes.
func withPlanOutput(run *importRun, output runOutput, requirements requirementOptions, fn func() error) error {
	run.out = output
	run.requirements = requirements
	held, err := os.CreateTemp("", "agnostic-ai-import-plan-")
	if err != nil {
		return fn()
	}
	defer func() { _ = held.Close(); _ = os.Remove(held.Name()) }()
	heldErr, err := os.CreateTemp("", "agnostic-ai-import-plan-err-")
	if err != nil {
		return fn()
	}
	defer func() { _ = heldErr.Close(); _ = os.Remove(heldErr.Name()) }()
	stdout, stderr := importer{run: run}.streams()
	log, diagnostics := output.Out, output.Err
	var logBuf, diagnosticsBuf bytes.Buffer
	if log == stdout {
		output.Out = held
	} else {
		output.Out = &logBuf
	}
	if diagnostics == stderr {
		output.Err = heldErr
	} else {
		output.Err = &diagnosticsBuf
	}
	run.out = output
	prevOut, prevErr := run.stdout, run.stderr
	run.stdout, run.stderr = held, heldErr
	runErr := func() error {
		defer func() { run.stdout, run.stderr = prevOut, prevErr }()
		return fn()
	}()
	// The real run drops what it printed when it undoes its writes (see
	// runGuardedImport), and ends with its error alone.
	if importUndoesWrites(runErr) {
		return runErr
	}
	if _, err := heldErr.Seek(0, io.SeekStart); err == nil {
		_, _ = io.Copy(stderr, heldErr)
	}
	_, _ = diagnostics.Write(diagnosticsBuf.Bytes())
	if _, err := held.Seek(0, io.SeekStart); err == nil {
		if data, err := io.ReadAll(held); err == nil {
			writePlanLines(stdout, data)
		}
	}
	writePlanLines(log, logBuf.Bytes())
	return runErr
}

// writePlanLines writes the lines of data a preview keeps.
func writePlanLines(w io.Writer, data []byte) {
	for _, line := range strings.Split(string(data), "\n") {
		if text := strings.TrimSpace(line); text != "" && !strings.HasPrefix(text, "\U00002192") {
			_, _ = fmt.Fprintln(w, line)
		}
	}
}
