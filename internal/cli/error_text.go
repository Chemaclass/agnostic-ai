package cli

import (
	"errors"
	"os"

	"github.com/chemaclass/agnostic-ai/internal/config"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// ErrorText renders an error and its next step for the terminal. It is
// empty for a project binary that already printed its own report.
func ErrorText(err error) string {
	if _, ok := errors.AsType[*projectChildExit](err); ok {
		return ""
	}
	return term.PrintableLines(errorTextOf(err))
}

func errorTextOf(err error) string {
	text := err.Error()
	if errs.CodeOf(err) == errs.CodeRequiresUnmet {
		return text
	}
	if own, ok := errors.AsType[*fixedError](err); ok {
		return text + "\n  fix: " + own.fix
	}
	if dir, ok := projectAboveMissingConfig(err); ok {
		return text + "\n  fix: " + insideProjectHint(dir, "") + "."
	}
	if entry, ok := errs.Lookup(errs.CodeOf(err)); ok && entry.Fix != "" {
		text += "\n  fix: " + entry.Fix
	}
	return text
}

// fixedError carries the next step for one failure, for a command that
// knows more than the registry entry of the error's code. Its message
// and code stay those of err.
type fixedError struct {
	err error
	fix string
}

func (e *fixedError) Error() string { return e.err.Error() }
func (e *fixedError) Unwrap() error { return e.err }

// projectAboveMissingConfig returns the enclosing project when err says
// the working directory has no config, so the hint points there and not
// at init, which would start a second project. A missing config in any
// other folder, such as a --against tree, keeps the registry fix.
func projectAboveMissingConfig(err error) (string, bool) {
	var missing *config.MissingError
	if errs.CodeOf(err) != errs.CodeConfigMissing || !errors.As(err, &missing) {
		return "", false
	}
	cwd, werr := os.Getwd()
	if werr != nil || !sameDir(missing.Root, cwd) {
		return "", false
	}
	return enclosingProject(cwd)
}
