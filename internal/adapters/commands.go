package adapters

import (
	"fmt"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// CommandEmitter writes only native command files to the supplied directory.
type CommandEmitter interface {
	EmitCommands(sess *Session, commands []spec.Entry, dir string, dryRun bool) error
}

// RenderCommands returns the command files target writes under dir for
// user-level sync. It reports dropped fields and Claude Code body syntax
// as project sync does, and fails on the syntax under mode error.
func RenderCommands(target string, commands []spec.Entry, dir, mode string, collectors ...*Notes) ([]CapturedFile, error) {
	notes := emit.FirstNotes(collectors)
	b := (spec.Bundle{Commands: commands}).For(target)
	if len(b.Commands) == 0 {
		return nil, nil
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("%s commands: native directory %q must be absolute", target, dir)
	}
	a, err := Resolve(target)
	if err != nil {
		return nil, err
	}
	emitter, ok := a.(CommandEmitter)
	if !ok {
		return nil, fmt.Errorf("%s: native command emission is unsupported", target)
	}
	if coverage, ok := a.(interface {
		CommandFieldCoverage() emit.CommandFieldCoverage
	}); ok {
		notes.NoteDroppedCommandFields(target, coverage.CommandFieldCoverage(), b.Commands)
	}
	if err := notes.ReportClaudeBodySyntax(target, spec.KindCommand, b.Commands, mode); err != nil {
		return nil, err
	}
	sess := NewSession(notes)
	sess.SetUserTier()
	sess.StartCapture()
	if err := emitter.EmitCommands(sess, b.Commands, dir, false); err != nil {
		return nil, fmt.Errorf("%s commands: %w", target, err)
	}
	return sess.StopCapture(), nil
}
