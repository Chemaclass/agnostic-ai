package cli

import (
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// targetRenders keeps each target's capture render of one bundle under
// one config for one run, so collision detection, shared skills, the
// gitignore planners, and the drift check share it. A render is keyed by
// the target and the config's target list. A config that differs from
// the run's in anything but its targets renders on its own, uncached.
type targetRenders struct {
	builtins *builtinLayerResolver
	base     config.Config
	b        spec.Bundle
	sess     *adapters.Session
	renders  map[string]targetRender
}

// targetRender is one target's captured files and removals, or the error
// its emit returned.
type targetRender struct {
	files    []adapters.CapturedFile
	removals []adapters.CapturedRemoval
	err      error
	// quiet marks a render whose notes stayed out of the run's report.
	quiet bool
}

func newTargetRenders(cfg *config.Config, b spec.Bundle, collectors ...*adapters.Notes) *targetRenders {
	var notes *adapters.Notes
	if len(collectors) > 0 {
		notes = collectors[0]
	}
	return newTargetRendersWithAccess(cfg, b, notes, projectfs.Access{})
}

func newTargetRendersWithAccess(cfg *config.Config, b spec.Bundle, notes *adapters.Notes, files projectfs.Access) *targetRenders {
	base := *cfg
	base.Targets = nil
	sess := newProjectSessionWithAccess(files, notes)
	return &targetRenders{base: base, b: b, sess: sess, renders: map[string]targetRender{}}
}

// capture returns the adapter's render under cfg and leaves its notes in
// the buffers. Callers read the files and never change them.
func (r *targetRenders) capture(adapter adapters.Adapter, cfg *config.Config) targetRender {
	return r.render(adapter, cfg, false)
}

// captureQuiet captures without adding notes to the run's collector.
func (r *targetRenders) captureQuiet(adapter adapters.Adapter, cfg *config.Config) targetRender {
	return r.render(adapter, cfg, true)
}

// captureForRun is capture for a target the run writes. A target outside
// the run, rendered only so its bytes take part in collision checks,
// keeps its notes and warnings out of the run's report.
func captureForRun(r *targetRenders, adapter adapters.Adapter, cfg *config.Config, inRun bool) targetRender {
	if inRun {
		return r.capture(adapter, cfg)
	}
	return r.captureQuiet(adapter, cfg)
}

func (r *targetRenders) render(adapter adapters.Adapter, cfg *config.Config, quiet bool) targetRender {
	if !r.runConfig(cfg) {
		return captureRender(r.captureSession(quiet), adapter, r.b, cfg, quiet)
	}
	key := adapter.Name() + "\x00" + strings.Join(cfg.Targets, "\x00")
	if got, ok := r.renders[key]; ok && (quiet || !got.quiet) {
		return got
	}
	sess := r.sess
	if quiet {
		sess = r.captureSession(true)
	}
	got := captureRender(sess, adapter, r.b, cfg, quiet)
	r.renders[key] = got
	return got
}

func (r *targetRenders) captureSession(quiet bool) *adapters.Session {
	notes := r.sess.Notes()
	if quiet {
		notes = adapters.NewNotes(io.Discard)
	}
	return newProjectSessionWithAccess(r.sess.ProjectFileAccess(), notes)
}

// runConfig reports whether cfg matches the run's config apart from its
// targets.
func (r *targetRenders) runConfig(cfg *config.Config) bool {
	other := *cfg
	other.Targets = nil
	return reflect.DeepEqual(other, r.base)
}

func captureRender(sess *adapters.Session, adapter adapters.Adapter, b spec.Bundle, cfg *config.Config, quiet bool) targetRender {
	sess.StartCapture()
	err := emitAdapter(sess, adapter, b, cfg, false)
	got := targetRender{files: sess.StopCapture(), removals: slices.Clone(sess.CapturedRemovals()), err: err, quiet: quiet}
	if err != nil {
		got.files = nil
	}
	return got
}
