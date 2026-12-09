package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

func newRenderCmd() *cobra.Command {
	var targetFlags []string
	cmd := &cobra.Command{
		Use:   "render <spec>",
		Short: "Print the emission for a single spec to stdout, per target.",
		Long: "Loads one spec by path and prints what each chosen target would " +
			"write, without touching disk. Useful while iterating on a single " +
			"rule, agent, skill, hook, or MCP. <spec> is resolved relative to " +
			"the current directory.",
		Example: `  # Render a single rule for cursor
  agnostic-ai render rules/no-console-log.md --target cursor

  # Multi-target preview
  agnostic-ai render rules/no-console-log.md --target claude,codex

  # Default targets come from agnostic-ai.yaml
  agnostic-ai render rules/no-console-log.md`,
		Args: func(_ *cobra.Command, args []string) error {
			const example = "for example: agnostic-ai render rules/no-console-log.md -t claude"
			switch len(args) {
			case 1:
				return nil
			case 0:
				return fmt.Errorf("render needs one spec path, %s", example)
			}
			return fmt.Errorf("render takes one spec path, got %d, %s", len(args), example)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, bundle, err := loadProject(".", outputFor(cmd))
			if err != nil {
				return err
			}
			entry, err := findSpecEntry(args[0], bundle)
			if err != nil {
				if lost, ok := shadowedSpecEntry(args[0], bundle); ok {
					return fmt.Errorf("%s is replaced by %s, which has the same %s name %q; rename one of them",
						filepath.ToSlash(lost.Path), filepath.ToSlash(lost.ShadowedBy), lost.Kind, lost.Name)
				}
				return err
			}
			targets := onceEach(targetFlags)
			if len(targets) == 0 {
				targets = cfg.Targets
			}
			if len(targets) == 0 {
				return fmt.Errorf("the config lists no targets; add one under `targets` in %s, or pass -t <target>", config.ConfigFileName)
			}
			cfg = cfg.WithAdditionalTargets(targets...)
			if err := adapters.ValidateScopedRules(cfg, bundle, targets, projectLedger{}); err != nil {
				return err
			}
			single := singleEntryBundle(entry)
			out := cmd.OutOrStdout()
			anyOutput := false
			for _, t := range targets {
				adapter, err := adapters.Resolve(t)
				if err != nil {
					return err
				}
				captured, err := captureEmit(adapter, singleEntryBundle(flatCommandsAmong(bundle, []spec.Entry{entry}, t)[0]), cfg, outputFor(cmd).notes)
				if err != nil {
					return adapters.TargetError(t, err)
				}
				if extra, ok := entryPointRuleFile(cfg, t, entry, single); ok {
					captured = append(captured, extra)
				}
				if section := adapters.RootReviewSection(cfg, single, t); section != "" {
					captured = append(captured, adapters.CapturedFile{Path: adapters.EntryPointPath(cfg, t), Content: section})
				}
				if len(captured) == 0 {
					_, _ = fmt.Fprintf(out, "# target: %s — (no output for kind %s)\n", t, entry.Kind)
					continue
				}
				anyOutput = true
				for _, f := range captured {
					_, _ = fmt.Fprintf(out, "# target: %s — %s\n", t, term.Printable(filepath.ToSlash(f.Path)))
					content := term.SafeLines(preview.Display(f.Path, f.Content).Text)
					_, _ = fmt.Fprint(out, content)
					if !strings.HasSuffix(content, "\n") {
						_, _ = fmt.Fprintln(out)
					}
					_, _ = fmt.Fprintln(out)
				}
			}
			if !anyOutput {
				return fmt.Errorf("no targets produced output for spec %s", entry.Path)
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVarP(&targetFlags, "target", "t", nil, "Targets to render (default: all in config). Repeat or comma-separate.")
	registerTargetCompletion(cmd)
	addProjectOnlyScopeFlag(cmd, "`agnostic-ai sync --scope user --dry-run` previews user-level output")
	return cmd
}

// shadowedSpecEntry finds the spec input names among the ones a same-named
// spec of the same layer replaced. Call it only after findSpecEntry failed.
// The file is matched on disk, so an absolute path or another letter case
// names it too. The rules/x.md short form counts only when no file sits at
// that path, as in findSpecEntry.
func shadowedSpecEntry(input string, b spec.Bundle) (spec.Entry, bool) {
	if strings.HasPrefix(input, "builtin:") {
		return spec.Entry{}, false
	}
	var lost []spec.Entry
	for _, e := range b.Shadowed {
		if e.Path != "" && e.ShadowedBy != "" {
			lost = append(lost, e)
		}
	}
	for _, e := range lost {
		if sameFileOnDisk(input, e.Path) {
			return e, true
		}
	}
	if _, err := os.Stat(input); err == nil {
		return spec.Entry{}, false
	}
	return entryUnderSpecRoot(input, lost)
}

// findSpecEntry resolves the user-supplied path to a loaded spec entry.
// Tries direct equality first, then absolute-path equality, then falls
// back to a "did you mean" hint based on file basename.
func findSpecEntry(input string, b spec.Bundle) (spec.Entry, error) {
	all := b.All()
	if name, ok := strings.CutPrefix(input, "builtin:"); ok {
		for _, e := range all {
			if origin := builtinForEntry(e); origin != nil && origin.Name == name {
				return e, nil
			}
		}
		// Sync stamps `builtin:<spec name>`, so a copied marker resolves too.
		var named []spec.Entry
		for _, e := range all {
			if e.Layer == layerNameBuiltin && e.Name == name {
				named = append(named, e)
			}
		}
		switch len(named) {
		case 1:
			return named[0], nil
		case 0:
			return spec.Entry{}, fmt.Errorf("builtin %q is not enabled or has been overridden", name)
		}
		return spec.Entry{}, fmt.Errorf("builtin %q names several built-in specs; give each its own name", name)
	}
	for _, e := range all {
		if e.Path == input {
			return e, nil
		}
	}
	abs, _ := filepath.Abs(input)
	if abs != "" {
		for _, e := range all {
			ea, _ := filepath.Abs(e.Path)
			if ea == abs {
				return e, nil
			}
		}
	}
	if _, err := os.Stat(input); err == nil {
		return spec.Entry{}, fmt.Errorf("%s exists but is not loaded as a spec; ensure it lives under a configured source directory and uses a recognized extension", input)
	}
	if e, ok := entryUnderSpecRoot(input, all); ok {
		return e, nil
	}
	base := filepath.Base(input)
	var hints []string
	for _, e := range all {
		if filepath.Base(e.Path) == base {
			hints = append(hints, entrySourceText(e))
		}
	}
	if len(hints) == 0 {
		for _, e := range all {
			if e.Name == input {
				hints = append(hints, entrySourceText(e))
			}
		}
	}
	slices.Sort(hints)
	if len(hints) > 0 {
		return spec.Entry{}, fmt.Errorf("spec %q not found. Did you mean: %s", input, strings.Join(hints, ", "))
	}
	return spec.Entry{}, fmt.Errorf("spec %q not found", input)
}

// entryUnderSpecRoot finds the one spec whose path ends in input, so
// rules/tone.md names .agnostic-ai/rules/tone.md. Among several layers,
// such as a pack, the project spec, and its local/ layer, the project spec
// wins. A bare file name resolves to none.
func entryUnderSpecRoot(input string, all []spec.Entry) (spec.Entry, bool) {
	rel := filepath.ToSlash(filepath.Clean(input))
	if filepath.IsAbs(input) || !strings.Contains(rel, "/") || strings.HasPrefix(rel, "../") {
		return spec.Entry{}, false
	}
	var found []spec.Entry
	for _, e := range all {
		if strings.HasSuffix(filepath.ToSlash(e.Path), "/"+rel) {
			found = append(found, e)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	project := filepath.Join(config.SourceBaseDir, filepath.FromSlash(rel))
	for _, e := range found {
		if filepath.Clean(e.Path) == project {
			return e, true
		}
	}
	return spec.Entry{}, false
}

// entryPointRuleFile returns the entry-point contribution a rule spec
// makes for a target that inlines rules into its entry-point file
// (codex, amp, warp, gemini, aider, opencode), or that reads another
// target's inlined rules there in place of its own rule files. The
// adapter's Emit does not produce this output: rule inlining happens in
// the central sync layer, so render and graph reconstruct it here to
// mirror what `sync` actually writes. Returns ok=false for non-rule specs, non-inlining
// targets, and targets on the legacy concatenated rules-file layout
// (where the adapter owns the entry-point write instead).
func entryPointRuleFile(cfg *config.Config, target string, entry spec.Entry, single spec.Bundle) (adapters.CapturedFile, bool) {
	if entry.Kind != spec.KindRule || entry.EffectiveScope() != "" {
		return adapters.CapturedFile{}, false
	}
	path := adapters.EntryPointPath(cfg, target)
	inliner := adapters.EntryPointRuleInliner(cfg, target)
	if inliner != "" {
		path = adapters.RootInstructionsPath(cfg, target)
	}
	if path == "" {
		return adapters.CapturedFile{}, false
	}
	var appendix string
	inlined, _ := withoutPartialBuiltinRules(single, adapters.EntryPointReaders(cfg, target))
	switch {
	case adapters.InlinesRulesIntoEntryPoint(target) && !adapters.HasLegacyRulesFile(cfg, target):
		appendix = adapters.RenderRulesAppendix(adapters.EntryPointRules(inlined, target, cfg))
	case inliner != "":
		appendix = adapters.RenderRulesAppendix(adapters.EntryPointRules(inlined, inliner, cfg))
	case adapters.ImportsRulesIntoEntryPoint(cfg, target):
		appendix = adapters.RenderRulesImportAppendix(cfg, target, adapters.EntryPointRules(single, target, cfg))
	}
	if appendix == "" {
		return adapters.CapturedFile{}, false
	}
	return adapters.CapturedFile{Path: path, Content: appendix}, true
}

// singleEntryBundle returns a Bundle that contains only the given entry,
// dispatched into the correct kind bucket.
func singleEntryBundle(e spec.Entry) spec.Bundle {
	var b spec.Bundle
	switch e.Kind {
	case spec.KindAgent:
		b.Agents = []spec.Entry{e}
	case spec.KindSkill:
		b.Skills = []spec.Entry{e}
	case spec.KindRule:
		b.Rules = []spec.Entry{e}
	case spec.KindHook:
		b.Hooks = []spec.Entry{e}
	case spec.KindMCP:
		b.MCPs = []spec.Entry{e}
	case spec.KindCommand:
		b.Commands = []spec.Entry{e}
	case spec.KindSettings:
		b.Settings = []spec.Entry{e}
	case spec.KindReview:
		b.Reviews = []spec.Entry{e}
	case spec.KindEnvironment:
		b.Environments = []spec.Entry{e}
	case spec.KindIgnore:
		b.Ignores = []spec.Entry{e}
	}
	return b
}

// captureEmit runs an adapter's Emit under capture mode so output stays
// in memory instead of writing to disk. dryRun is false because dryRun
// prints to stdout, which would defeat the purpose of capturing. Every
// caller reads the written files only, so legacy tree sweeps are skipped.
func captureEmit(a adapters.Adapter, b spec.Bundle, cfg *config.Config, notes ...*adapters.Notes) ([]adapters.CapturedFile, error) {
	if len(notes) > 0 {
		return captureEmitSession(newProjectSession(notes[0]), a, b, cfg)
	}
	return captureEmitSession(newProjectPredictingSession(), a, b, cfg)
}

func captureEmitSession(sess *adapters.Session, a adapters.Adapter, b spec.Bundle, cfg *config.Config) ([]adapters.CapturedFile, error) {
	sess.StartWritesOnlyCapture()
	err := emitAdapter(sess, a, b, cfg, false)
	captured := sess.StopCapture()
	if err != nil {
		return nil, err
	}
	return captured, nil
}
