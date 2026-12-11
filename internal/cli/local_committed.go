package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// keptLocalSpec is a local layer source that gitignore.commit keeps out
// of the committed outputs of Targets. Its outputs that stay ignored
// still carry it.
type keptLocalSpec struct {
	Path    string
	Targets []string
}

func (k keptLocalSpec) String() string {
	return fmt.Sprintf("%s (%s)", k.Path, strings.Join(k.Targets, ", "))
}

// keptLocalSpecs lists the local layer specs, and the local
// AGNOSTIC_AI.md, that a committed output of targets leaves out.
func keptLocalSpecs(cfg *config.Config, b spec.Bundle, targets []string) []keptLocalSpec {
	return keptLocalSpecsWithSession(nil, cfg, b, targets)
}

func keptLocalSpecsWithSession(sess *adapters.Session, cfg *config.Config, b spec.Bundle, targets []string) []keptLocalSpec {
	var out []keptLocalSpec
	add := func(path, target string) {
		path = filepath.ToSlash(path)
		at := slices.IndexFunc(out, func(k keptLocalSpec) bool { return k.Path == path })
		if at < 0 {
			out = append(out, keptLocalSpec{Path: path})
			at = len(out) - 1
		}
		if !slices.Contains(out[at].Targets, target) {
			out[at].Targets = append(out[at].Targets, target)
		}
	}
	local, err := sess.ReadLocalInstructions()
	if err != nil {
		local = ""
	}
	for _, t := range targets {
		if local != "" && adapters.CommitsKind(cfg, config.GitignoreInstructions, t) {
			add(adapters.ProjectLocalEntryPointPath, t)
		}
		for _, e := range b.LocalEntries(b.SharedOnlyKinds(cfg.Gitignore, t)) {
			if e.EmitsTo(t) {
				add(e.Path, t)
			}
		}
	}
	return out
}

func noteKeptLocalSpecs(sess *adapters.Session, cfg *config.Config, b spec.Bundle, targets []string, out runOutput) {
	kept := keptLocalSpecsWithSession(sess, cfg, b, targets)
	if len(kept) == 0 {
		return
	}
	parts := make([]string, 0, len(kept))
	for _, k := range kept {
		parts = append(parts, k.String())
	}
	out.Summaryf("  ~ kept local specs out of the files gitignore.commit keeps in Git: %s\n", strings.Join(parts, "; "))
}

func reportKeptLocalSpecs(cmd *cobra.Command, cfg *config.Config, b spec.Bundle) {
	kept := keptLocalSpecs(cfg, b, cfg.Targets)
	if len(kept) == 0 {
		return
	}
	cmd.Println()
	cmd.Println("Local specs kept out of committed files:")
	for _, k := range kept {
		cmd.Printf("  ~ %s: left out of the files gitignore.commit keeps in Git for %s\n", k.Path, strings.Join(k.Targets, ", "))
	}
}

// keepLocalOutOfCommittedWithAccess records, per configured target, the kinds
// whose local specs stay out of its outputs: the kinds gitignore.commit
// lists for it, and each other kind whose output shares a file with a
// committed one, such as a settings spec writing the hooks file, or a
// rule of another target writing a committed scoped AGENTS.md. Finding
// them renders every target, so it waits for the first render. A render
// that fails there fails the sync itself, which reports it.
func keepLocalOutOfCommittedWithAccess(cfg *config.Config, b spec.Bundle, files projectfs.Access) spec.Bundle {
	b = b.WithSharedOnlyKinds(nil)
	if len(cfg.Gitignore.Commit) == 0 || len(b.LocalEntries(config.GitignoreCommitKinds())) == 0 {
		return b
	}
	plain := *cfg
	return b.WithSharedOnlyKinds(func() map[string][]string { return sharedOnlyKinds(&plain, b, files) })
}

func sharedOnlyKinds(cfg *config.Config, b spec.Bundle, files projectfs.Access) map[string][]string {
	committed, err := committedOutputs(cfg, b, cfg.Targets, files)
	if err != nil {
		return nil
	}
	shared := map[string][]string{}
	sess := newProjectPredictingSession()
	sess.SetProjectFileAccess(files)
	for _, t := range cfg.Targets {
		kinds := cfg.Gitignore.CommitKinds(t)
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		with, err := captureCommittedContent(sess, adapter, b, cfg)
		if err != nil {
			continue
		}
		for _, kind := range config.GitignoreCommitKinds() {
			if slices.Contains(kinds, kind) || len(b.LocalEntries([]string{kind})) == 0 {
				continue
			}
			without, err := captureCommittedContent(sess, adapter, b.WithoutLocal([]string{kind}, cfg.Models), cfg)
			if err != nil {
				continue
			}
			if changesCommitted(with, without, committed) {
				kinds = append(kinds, kind)
			}
		}
		shared[t] = kinds
	}
	return shared
}

func captureCommittedContent(sess *adapters.Session, adapter adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error) {
	sess.StartCommittedContentCapture()
	return finishAdapterCapture(sess, adapter, b, cfg)
}

// changesCommitted reports whether a committed path differs between two
// renders of one target.
func changesCommitted(with, without []adapters.CapturedFile, committed map[string]struct{}) bool {
	before := make(map[string]string, len(without))
	for _, f := range without {
		before[f.Path] = f.Content
	}
	for _, f := range with {
		_, listed := committed[normalizeGitignorePath(f.Path)]
		content, ok := before[f.Path]
		if listed && (!ok || content != f.Content) {
			return true
		}
		delete(before, f.Path)
	}
	for path := range before {
		if _, listed := committed[normalizeGitignorePath(path)]; listed {
			return true
		}
	}
	return false
}
