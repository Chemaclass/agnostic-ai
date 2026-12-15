package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/term"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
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
	preview.Overwrite = overwrite
	if prepare == nil {
		// The command that writes this plan. `init --from` previews through
		// here too, and its own output names its command.
		preview.Command = "agnostic-ai import " + strings.Join(args, " ")
		if overwrite {
			preview.Command += " --overwrite"
		}
	}
	if err != nil {
		// A real run that fails this way undoes its writes, so the plan
		// is empty; one that keeps the other sources' writes still fails,
		// so the plan ends without the command.
		if importer.ImportUndoesWrites(err) {
			preview.Entries = nil
		}
		preview.Command = ""
	}
	if diff {
		printImportPreview(os.Stdout, preview)
	} else {
		printImportPlan(os.Stdout, preview)
	}
	if blocked := preview.Blocked(); len(blocked) > 0 {
		return errors.Join(err, importer.ImportOverwriteErrorf(blocked, func([]string) string { return importer.ImportOverwriteRemedy(args) }, "so the import would stop before it writes any spec"))
	}
	return err
}

// printImportStop ends a plan a real run would not carry out. It is the
// last line, so a reader of the total cannot take the plan for a clean
// import.
func printImportStop(w io.Writer, blocked int) {
	verb := "need"
	if blocked == 1 {
		verb = "needs"
	}
	_, _ = fmt.Fprintf(w, "dry-run: the import would stop: %d existing spec%s %s --overwrite to be replaced; nothing was written\n",
		blocked, english.Plural(blocked), verb)
}

// printImportPlan writes the short report: the paths the import would
// create or change and a closing count. A destination the import leaves
// as it is counts as unchanged and is not listed, as a real re-import
// reports no change for it. A plan a real run would stop on marks each
// spec that stops it and ends by saying so instead of counting writes.
func printImportPlan(w io.Writer, p importer.ImportPreview) {
	blocked := p.Blocked()
	for _, e := range p.Entries {
		switch {
		case e.Status() == "unchanged":
		case e.Overwrites && !p.Overwrite:
			_, _ = fmt.Fprintf(w, "  would replace %s (needs --overwrite)\n", term.Printable(filepath.FromSlash(e.Path)))
		default:
			_, _ = fmt.Fprintf(w, "  would write %s\n", term.Printable(filepath.FromSlash(e.Path)))
		}
	}
	if len(blocked) > 0 {
		printImportStop(w, len(blocked))
		return
	}
	printImportOverwrites(w, p.Overwrites())
	writes, unchanged := p.Writes(), len(p.Entries)-p.Writes()
	switch {
	case writes == 0 && unchanged > 0:
		_, _ = fmt.Fprintf(w, "dry-run: no file would change (%d unchanged)\n", unchanged)
	case unchanged > 0:
		_, _ = fmt.Fprintf(w, "dry-run: %d file%s would be written (%d unchanged)\n", writes, english.Plural(writes), unchanged)
	default:
		_, _ = fmt.Fprintf(w, "dry-run: %d file%s would be written\n", writes, english.Plural(writes))
	}
	if p.Command != "" && writes > 0 {
		_, _ = fmt.Fprintf(w, "nothing was written; run %s to write this plan\n", p.Command)
	}
}

// printImportPreview writes the report: import order, one line per
// destination with its writers, the conflicts, a diff per created or
// changed destination, and a closing count. A source conflict is two
// sources proposing different content for one destination. A spec a real
// run would stop on shows as `replace`, and the report then ends by
// saying the import would stop.
func printImportPreview(w io.Writer, p importer.ImportPreview) {
	numbered := make([]string, len(p.Order))
	for i, s := range p.Order {
		numbered[i] = fmt.Sprintf("%d. %s", i+1, s)
	}
	_, _ = fmt.Fprintf(w, "import order: %s\n", strings.Join(numbered, ", "))

	counts := map[string]int{}
	conflicts := 0
	for _, e := range p.Entries {
		counts[e.Status()]++
		status := e.Status()
		if e.Overwrites && !p.Overwrite {
			// A real run stops on this one instead of changing it.
			status = "replace"
		}
		_, _ = fmt.Fprintf(w, "  %-9s %s  (%s)\n", status, term.Printable(e.Path), strings.Join(e.Sources, ", "))
	}
	for _, e := range p.Entries {
		if !e.Conflict {
			continue
		}
		conflicts++
		_, _ = fmt.Fprintf(w, "  ! conflict %s: %s propose different content; %s (last) is kept\n",
			term.Printable(e.Path), strings.Join(e.Sources, ", "), e.Winner)
	}
	if p.Overwrite {
		printImportOverwrites(w, p.Overwrites())
	}
	for _, e := range p.Entries {
		if e.Status() != "unchanged" {
			_, _ = fmt.Fprint(w, importPreviewDiff(e))
		}
	}
	_, _ = fmt.Fprintf(w, "dry-run: %d file%s checked (%d created, %d changed, %d unchanged), %d source conflict%s; nothing was written\n",
		len(p.Entries), english.Plural(len(p.Entries)), counts["create"], counts["change"], counts["unchanged"], conflicts, english.Plural(conflicts))
	if blocked := p.Blocked(); len(blocked) > 0 {
		printImportStop(w, len(blocked))
		return
	}
	if p.Command != "" && p.Writes() > 0 {
		_, _ = fmt.Fprintf(w, "run %s to write this plan\n", p.Command)
	}
}

// importPreviewDiff renders one destination's change. Binary content
// gets a size line instead of a diff.
func importPreviewDiff(e importer.ImportPreviewEntry) string {
	name := term.Printable(e.Path)
	if !e.Linked && (isBinary(e.Before) || isBinary(e.After)) {
		return fmt.Sprintf("binary %s: %d -> %d bytes\n", name, len(e.Before), len(e.After))
	}
	afterLabel := name + " (after import)"
	if e.Linked {
		return fmt.Sprintf("--- %s (current)\n+++ %s\n(linked file not shown)\n", name, afterLabel)
	}
	if !e.Existed {
		return textedit.QuotedDiff(e.Path, "/dev/null", afterLabel, "", string(e.After), true, textedit.DiffBodyMax, term.SafeLines)
	}
	return textedit.QuotedDiff(e.Path, name+" (current)", afterLabel, string(e.Before), string(e.After), false, textedit.DiffBodyMax, term.SafeLines)
}

// isBinary reports whether data is not printable as text.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data)
}

// printImportOverwrites lists, in an import preview, the existing specs
// an import with --overwrite replaces.
func printImportOverwrites(w io.Writer, entries []importer.ImportPreviewEntry) {
	for _, e := range entries {
		_, _ = fmt.Fprintf(w, "  ! replaces %s, which holds different content (%s)\n", term.Printable(e.Path), strings.Join(e.Sources, ", "))
	}
}

// planImportPreview runs the import in a copy of the project and
// compares the result with the project.
func planImportPreview(args []string) (importer.ImportPreview, error) {
	return planImport(args, nil, requirementOptions{})
}

// planImport is planImportPreview with prepare run in the copy first.
// The importers print as they do in a real run, which reads as a
// finished import, so their output is held and only the lines a plan
// needs are printed (see withPlanOutput).
func planImport(args []string, prepare func(atomicfile.Writer) error, requirements requirementOptions, outputs ...runOutput) (importer.ImportPreview, error) {
	var preview importer.ImportPreview
	out := selectOutput(outputs)
	run := func(access importer.ImportPreviewAccess) error {
		// An import takes the project lock first, which writes the lock
		// file and the fixed runtime entries of the root .gitignore, so a
		// project where it cannot stops there. `init --from` takes its own
		// in prepare.
		if prepare == nil {
			lock, err := acquireLedgerLockWithAccess(".", "import", access.Planned)
			if err != nil {
				return err
			}
			defer func() { _ = lock.Close() }()
		} else if _, _, err := config.LoadWithAccess(".", access.Planned); err != nil {
			// `init --from` loads the project it made before it imports,
			// here with the read checks on the project's files in place.
			return fmt.Errorf("load config after init: %w", err)
		}
		return withPlanOutput(access.Run, out, func() error { return importArgsWithAccess(args, access) })
	}
	rec, err := importer.RunImportInCopy(&cliImportHost{requirements: requirements}, out, cliImportFiles(), run, prepare, func(access importer.ImportPreviewAccess, rec *importer.ImportRecorder) error {
		var err error
		preview, err = importer.BuildImportPreview(access, rec)
		return err
	})
	if preview.Order == nil {
		preview.Order = rec.Order
	}
	return preview, err
}

// withPlanOutput runs fn, the importers of a preview, with the run's
// stdout, stderr and summary log held back, then prints the held lines
// except the ones that report progress, which start with an arrow, such
// as "→ importing from claude" and "→ AGNOSTIC_AI.md seeded from
// CLAUDE.md". Those say what an import did, and a preview did nothing.
// Warnings and notes stay. Output it cannot hold prints as it comes.
func withPlanOutput(run *importer.ImportRun, output runOutput, fn func() error) error {
	run.Out = output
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
	stdout, stderr := importer.Importer{Run: run}.Streams()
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
	run.Out = output
	prevOut, prevErr := run.Stdout, run.Stderr
	run.Stdout, run.Stderr = held, heldErr
	runErr := func() error {
		defer func() { run.Stdout, run.Stderr = prevOut, prevErr }()
		return fn()
	}()
	// The real run drops what it printed when it undoes its writes (see
	// RunGuardedImport), and ends with its error alone.
	if importer.ImportUndoesWrites(runErr) {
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
