package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// keepHandWrittenInstructions stops a sync before it writes over an
// instructions file, such as CLAUDE.md, that holds text agnostic-ai did
// not write and AGNOSTIC_AI.md does not have (#1611). The first sync
// after `init` used to replace it with the placeholder, which is what an
// agent asked to set agnostic-ai up runs. A file with the generated
// header, one an earlier sync wrote (the ledger lists it, and a hand edit
// to it is kept as `<path>.bak`), or one whose sections AGNOSTIC_AI.md
// already holds, is written as before. With backup, a file is replaced
// when its `<path>.bak` is free. --keep-edits keeps only a file the ledger
// or Git knows, so only those are exempt.
func keepHandWrittenInstructions(cfg *config.Config, b spec.Bundle, targets, ledgered []string, backup, keepEdits bool) error {
	return keepHandWrittenInstructionsWithAccess(cfg, b, targets, ledgered, backup, keepEdits, projectfs.Access{}, nil)
}

func keepHandWrittenInstructionsWithAccess(cfg *config.Config, b spec.Bundle, targets, ledgered []string, backup, keepEdits bool, files projectfs.Access, builtins *builtinLayerResolver) error {
	var sess *adapters.Session
	if files.Git != nil {
		sess = newProjectSessionWithAccess(files, adapters.DiscardNotes)
	}
	captured := ""
	if data, err := sess.ReadInstructionsFile(".", adapters.AgnosticEntryPointPath); err == nil {
		captured = header.Strip(string(data))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	entries, err := renderEntryPointFilesWithSession(sess, cfg, b, targets, captured, adapters.DiscardNotes)
	if err != nil {
		return err
	}
	held, err := heldInstructionsWithSession(sess, captured)
	if err != nil {
		return err
	}
	var stop handWrittenStop
	im := importer{files: files, builtins: builtins}
	for _, f := range entries {
		if cfg.IsUnmanaged(f.Path) || slices.Contains(ledgered, filepath.ToSlash(f.Path)) {
			continue
		}
		// --keep-edits keeps a file Git tracks when it differs from HEAD.
		if keepEdits {
			if sum := committedSum(f.Path); sum != "" && ledger.FileSum(f.Path) != sum {
				continue
			}
		}
		uncaptured, err := im.handWrittenUncaptured(f.Path, held)
		if err != nil {
			return nothingWritten{err}
		}
		if !uncaptured {
			continue
		}
		// --backup keeps the file as <path>.bak, unless that would replace
		// an earlier backup.
		if backup {
			if _, err := os.Lstat(f.Path + ".bak"); errors.Is(err, fs.ErrNotExist) {
				continue
			}
			stop = stop.add(f.Path, fmt.Sprintf("%s holds instructions agnostic-ai did not write, and %s.bak already exists, so --backup would replace it.\n  move %s.bak away, then run agnostic-ai sync --backup", f.Path, f.Path, f.Path))
			continue
		}
		stop = stop.add(f.Path, fmt.Sprintf("%s holds instructions agnostic-ai did not write, and %s does not have them.\n  keep them:    agnostic-ai import %s\n  replace them: agnostic-ai sync --backup, which keeps the file as %s.bak",
			f.Path, adapters.AgnosticEntryPointPath, importSourceFor(f), f.Path))
	}
	return stop.err()
}

// handWrittenStop is a stop on files holding config agnostic-ai did not
// write: one entry per file, each with its keep and replace steps.
type handWrittenStop []handWrittenFile

// handWrittenFile is one file a hand-written file guard stops on. Its
// message names the file on the first line and the steps on the rest.
type handWrittenFile struct {
	path, message string
}

func (s handWrittenStop) add(path, message string) handWrittenStop {
	return append(s, handWrittenFile{path: filepath.ToSlash(path), message: message})
}

// err is s as an error, or nil when no file stopped the run.
func (s handWrittenStop) err() error {
	if len(s) == 0 {
		return nil
	}
	return s
}

func (s handWrittenStop) messages() string {
	lines := make([]string, len(s))
	for i, f := range s {
		lines[i] = f.message
	}
	return strings.Join(lines, "\n")
}

func (s handWrittenStop) Error() string {
	return s.messages() + "\nnothing was written"
}

// nothingWritten is an error a hand-written file guard hit before any
// write.
type nothingWritten struct{ err error }

func (e nothingWritten) Error() string { return e.err.Error() + "; nothing was written" }

func (e nothingWritten) Unwrap() error { return e.err }

// withoutNothingWritten drops "nothing was written" from a hand-written
// file guard's error, for a run that never writes.
func withoutNothingWritten(err error) error {
	if stop, ok := errors.AsType[handWrittenStop](err); ok {
		return errors.New(stop.messages())
	}
	if read, ok := errors.AsType[nothingWritten](err); ok {
		return read.err
	}
	return err
}

// heldInstructions is captured, the AGNOSTIC_AI.md body, plus the local
// layer: personal text there reaches the same files, so it is held too,
// and import must not copy it into the shared body.
func heldInstructions(captured string) (string, error) {
	return heldInstructionsWithSession(nil, captured)
}

func heldInstructionsWithSession(sess *adapters.Session, captured string) (string, error) {
	local, err := sess.ReadLocalInstructions()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(local) == "" {
		return captured, nil
	}
	return captured + "\n\n" + local, nil
}

// importSourceFor names an import source that reads f: its first reader
// with an importer, else codex for the root AGENTS.md, which it reads.
func importSourceFor(f entryPointFile) string {
	for _, r := range f.Readers {
		if slices.Contains(importSourceNames, r) {
			return r
		}
	}
	if filepath.ToSlash(f.Path) == claudeAgentsMainFile {
		return "codex"
	}
	return "all"
}

// handWrittenUncaptured reports whether path holds hand-written text,
// without the generated header, whose sections captured, the
// AGNOSTIC_AI.md body, does not hold. A missing file holds none.
func handWrittenUncaptured(path, captured string) (bool, error) {
	return importer{}.handWrittenUncaptured(path, captured)
}

func (im importer) handWrittenUncaptured(path, captured string) (bool, error) {
	data, err := projectfs.ReadBounded(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if projectfs.NamesFile(err) {
		return false, projectfs.ReadError(path, err)
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if strings.TrimSpace(string(data)) == "" || header.Has(string(data)) {
		return false, nil
	}
	body := im.uncapturedEntryBody(".", path, captured, string(data))
	// A CLAUDE.md that pulls AGENTS.md in with @AGENTS.md adds only
	// what follows that line.
	if rest, ok := adapters.SplitAgentsCompanion(body); ok {
		body = rest
	}
	if strings.TrimSpace(body) == "" {
		return false, nil
	}
	_, missing, _ := markdown.FoldText(captured, captured, body)
	return len(missing) > 0, nil
}
