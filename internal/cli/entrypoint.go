package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// writeAgnosticEntryPoints distributes the canonical entry-point body to
// every enabled target's native file (CLAUDE.md, AGENTS.md, GEMINI.md, ...).
//
// The body source is .agnostic-ai/AGNOSTIC_AI.md:
//   - If it exists, its content (header stripped) is used as-is. This lets
//     `import <target>` seed the file and have sync propagate that content.
//   - If it is absent, the generated template body is written to
//     AGNOSTIC_AI.md first, then distributed to targets.
//
// A target whose `outputs.<target>.rules-file` names its own
// entry-point file is skipped: the adapter owns that write. A
// rules-file pointing anywhere else is not a collision, so the target
// keeps its entry-point file.
//
// A hand-authored entry-point file (no agnostic-ai provenance marker)
// triggers a one-line warning before the overwrite so the user knows
// their content is about to be replaced. This is the same heuristic
// the importer uses to skip files it did not write.
func writeAgnosticEntryPoints(sess *adapters.Session, cfg *config.Config, b spec.Bundle, targets []string) error {
	_, err := writeEntryPointFiles(sess, cfg, b, targets, false, defaultOutput(), nil)
	return err
}

// writeEntryPointFiles is writeAgnosticEntryPoints returning the files it
// wrote, so the sync report can credit each file to the targets that read it.
func writeEntryPointFiles(sess *adapters.Session, cfg *config.Config, b spec.Bundle, targets []string, dryRun bool, out runOutput, builtins *builtinLayerResolver) ([]entryPointFile, error) {
	if slices.Contains(targets, "codebuddy") {
		if source, err := codebuddy.RootInstructionSource(b.For("codebuddy").Rules); err != nil {
			return nil, err
		} else if source != "" {
			body, err := previewAgnosticBodyWithAccess(sess.ProjectFileAccess())
			if err != nil {
				return nil, err
			}
			if _, err := renderEntryPointFilesWithSession(sess, cfg, b, targets, body, sess.Notes()); err != nil {
				return nil, err
			}
		}
	}

	body, err := resolveAgnosticBody(sess, dryRun)
	if err != nil {
		return nil, err
	}
	files, err := renderEntryPointFilesWithSession(sess, cfg, b, targets, body, sess.Notes())
	if err != nil {
		return nil, err
	}
	for i, f := range files {
		// A user-owned file is expected to be hand-authored. sess still
		// receives the write so it records the skip for the summary.
		if !cfg.IsUnmanaged(f.Path) {
			warnOnHandAuthoredEntryPoint(sess, f.Path, body, out, builtins)
		}
		// On a failed write, the files before it are on disk; the caller
		// may record them.
		if err := sess.WriteFile(f.Path, f.Content, dryRun); err != nil {
			return files[:i], fmt.Errorf("write entry-point %s: %w", f.Path, err)
		}
	}
	return files, nil
}

// entryPointFile pairs an entry-point path with the exact content sync
// writes there. Shared by writeAgnosticEntryPoints and the drift check
// so the two can never disagree on what a target's file should hold.
type entryPointFile struct {
	Path    string
	Content string
	// Readers are the targets that load Path.
	Readers []string
	// Layers is the text each source adds to Content, for lint's
	// instructions budget.
	Layers []instructionLayer
	// plain is set when Content is the instructions body, the model
	// tiers, and the local layer alone, with no rules, review, or
	// overview block.
	plain bool
	// fromDisk marks existing instructions measured without a source render.
	fromDisk bool
}

// renderEntryPointFiles returns every target entry-point file sync
// distributes for body, deduplicated by path in target order.
// AGNOSTIC_AI.md is excluded: it holds the canonical body and is
// written by resolveAgnosticBody, never with an overview appendix.
//
// When sync.target-overview is enabled, each file gains a generated
// sentinel-marked appendix listing the native artifact locations of
// every target consuming that path (a shared AGENTS.md lists each
// consumer separately).
//
// Targets with no native rules directory (codex, amp, warp, gemini,
// aider, opencode) get the rule bodies inlined into their entry-point
// file via a second sentinel-marked block, since that file is their
// only always-on context surface. The block is identical across the
// consumers of a shared path (rules are global), so the deduplicated
// write stays collision-free.
//
// The body may carry ::target fences (see spec.FilterFences). A fenced
// block reaches a path when any of that path's consumers is listed, so a
// shared AGENTS.md keeps a codex-only block for every AGENTS.md reader; a
// shared file is never split. AGNOSTIC_AI.md itself keeps the fences.
//
// When a model tier has a description, a sentinel-marked block after the
// body lists the described tiers, so import can drop it.
//
// The git-ignored `.agnostic-ai/local/AGNOSTIC_AI.md`, when present,
// extends the shared body in a sentinel-marked block after the rules
// block, so personal text has the last word and import can drop it.
// Fences and imports resolve in it exactly as in the shared body.
func renderEntryPointFiles(cfg *config.Config, b spec.Bundle, targets []string, body string, notes *adapters.Notes) ([]entryPointFile, error) {
	return renderEntryPointFilesWithSession(nil, cfg, b, targets, body, notes)
}

func renderEntryPointFilesWithSession(sess *adapters.Session, cfg *config.Config, b spec.Bundle, targets []string, body string, notes *adapters.Notes) ([]entryPointFile, error) {
	cfg = cfg.WithAdditionalTargets(targets...)
	noteUnterminatedMarkers(notes, adapters.AgnosticEntryPointPath, body)
	body = adapters.StripAuthoredAppendices(body)
	for _, rule := range b.Rules {
		noteUnterminatedMarkers(notes, rule.Path, rule.Body)
	}

	order, consumers := entryPointConsumers(cfg, targets)

	local, err := sess.ReadLocalInstructions()
	if err != nil {
		return nil, err
	}
	noteUnterminatedMarkers(notes, adapters.ProjectLocalEntryPointPath, local)

	tiers := adapters.RenderModelTiers(cfg.Models)
	files := make([]entryPointFile, 0, len(order))
	for _, path := range order {
		committed := adapters.CommitsKind(cfg, config.GitignoreInstructions, consumers[path]...)
		pathBundle := b
		if committed {
			pathBundle = b.WithoutLocal(config.GitignoreCommitKinds(), cfg.Models)
		}
		content, imports, err := entryPointViewWithImports(sess, cfg, path, consumers[path], body)
		if err != nil {
			return nil, err
		}
		layers := []instructionLayer{{Name: "AGNOSTIC_AI.md", Text: content, Sources: []instructionSource{{Path: adapters.AgnosticEntryPointPath, Text: content, Imports: imports}}}}
		content, layers = withModelTiers(content, layers, tiers)
		plain := !cfg.Sync.TargetOverview
		unchanged := content
		if inliners := pathRuleInliners(cfg, consumers[path]); len(inliners) > 0 {
			inlined, left := withoutPartialBuiltinRules(pathBundle, consumers[path])
			if !cfg.IsUnmanaged(path) {
				notePartialBuiltinRules(notes, path, left, consumers[path], inliners)
			}
			var rulesAppendix string
			for i, target := range inliners {
				next := adapters.RenderRulesAppendix(adapters.EntryPointRules(inlined, target, cfg))
				if i > 0 && next != rulesAppendix {
					return nil, fmt.Errorf("%s: target-specific root rules differ between readers; use compatible target conditions or separate worktrees", path)
				}
				rulesAppendix = next
			}
			adapters.NoteEntryPointVars(cfg, inlined, inliners[0], notes)
			content = adapters.AppendRulesAppendix(content, rulesAppendix)
			layers = append(layers, instructionLayer{Name: "rules", Text: rulesAppendix, Sources: ruleInstructionSources(adapters.EntryPointRules(inlined, inliners[0], cfg))})
		} else if importer := pathRulesImporter(cfg, consumers[path]); importer != "" {
			content = adapters.AppendRulesAppendix(content, adapters.RenderRulesImportAppendix(cfg, importer, adapters.EntryPointRules(pathBundle, importer, cfg)))
		} else if importer := pathLegacyRulesFileImporter(cfg, consumers[path]); importer != "" {
			content = adapters.AppendRulesAppendix(content, adapters.RenderLegacyRulesFileImportAppendix(cfg, importer))
		}
		plain = plain && content == unchanged
		if slices.Contains(consumers[path], "codex") {
			if section := adapters.RootReviewSectionFor(notes, pathBundle, cfg, targets...); section != "" {
				plain = false
				content = adapters.AppendReviewSection(content, section)
				layers = append(layers, instructionLayer{Name: "reviews", Text: section, Sources: reviewInstructionSources(cfg, pathBundle, targets...)})
			}
		}
		if local != "" && !committed {
			localView, imports, err := entryPointViewWithImports(sess, cfg, path, consumers[path], local)
			if err != nil {
				return nil, err
			}
			content = adapters.AppendLocalInstructions(content, localView)
			layers = append(layers, instructionLayer{Name: "local/AGNOSTIC_AI.md", Text: localView, Sources: []instructionSource{{Path: adapters.ProjectLocalEntryPointPath, Text: localView, Imports: imports}}})
		}
		memory, err := memoryBlockForWithAccess(cfg, path, consumers[path], sess.ProjectFileAccess())
		if err != nil {
			return nil, err
		}
		if memory != "" {
			content = adapters.AppendMemoryBlock(content, memory)
			layers = append(layers, instructionLayer{Name: "shared memory", Text: memory})
		}
		if cfg.Sync.TargetOverview {
			var sections []adapters.TargetArtifacts
			for _, t := range consumers[path] {
				sections = append(sections, adapters.TargetArtifacts{
					Target:    t,
					Artifacts: adapters.NativeArtifactsFor(t, cfg),
				})
			}
			content = adapters.AppendTargetOverview(content, adapters.RenderTargetOverview(sections))
		}
		if slices.Contains(consumers[path], "codebuddy") {
			source, err := codebuddy.RootInstructionSource(pathBundle.For("codebuddy").Rules)
			if err != nil {
				return nil, err
			}
			if source != "" {
				if len(consumers[path]) != 1 {
					return nil, fmt.Errorf("%s: codebuddy: native instructions in %s conflict with another reader of this path", path, source)
				}
				if strings.TrimSpace(content) != "" && !importer.IsEntryPointSeed(content) {
					return nil, fmt.Errorf("%s: codebuddy: native instructions in %s conflict with shared, local, rule, memory, model tier, or overview content; keep one instruction policy for this file", path, source)
				}
				continue
			}
		}
		// Mirror sess.WriteFile's trailing-newline normalization so Content
		// equals the bytes on disk and the drift check never false-positives
		// (an AGNOSTIC_AI.md ending in several newlines, fenced or not).
		rendered := renderContextInstructions(cfg, consumers[path], content, layers)
		if rendered != "" {
			rendered = strings.TrimRight(rendered, "\n") + "\n"
		}
		files = append(files, entryPointFile{
			Path:    path,
			Content: rendered,
			Readers: consumers[path],
			Layers:  layers,
			plain:   plain,
		})
	}
	agents, decide := agentsForClaudeImport(sess, cfg, b, consumers, body)
	if decide {
		files = append(files, agents)
	}
	files, err = importAgentsFromClaude(sess, cfg, files, body, local)
	if err != nil || !decide {
		return files, err
	}
	return slices.DeleteFunc(files, func(f entryPointFile) bool { return f.Path == agents.Path }), nil
}

func entryPointConsumers(cfg *config.Config, targets []string) ([]string, map[string][]string) {
	entryPoint := func(t string) string {
		if adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) {
			return ""
		}
		if path := adapters.EntryPointPath(cfg, t); path != adapters.AgnosticEntryPointPath {
			return path
		}
		return ""
	}
	var order []string
	consumers := map[string][]string{}
	for _, t := range targets {
		path := entryPoint(t)
		// Cursor writes no entry point, so a run that syncs it writes the
		// root file it leaves its rules to.
		if path == "" && adapters.EntryPointRuleInliner(cfg, t) != "" {
			path = adapters.RootInstructionsPath(cfg, t)
		}
		if path != "" {
			if _, ok := consumers[path]; !ok {
				order = append(order, path)
				consumers[path] = nil
			}
		}
	}
	// A partial run writes the same file a full one does: every
	// configured reader counts, so the rules block its own rule files
	// leave to that file stays in it.
	seen := map[string]bool{}
	for _, t := range append(slices.Clone(cfg.Targets), targets...) {
		path := entryPoint(t)
		if _, ok := consumers[path]; !ok || seen[t] {
			continue
		}
		seen[t] = true
		consumers[path] = append(consumers[path], t)
	}
	return order, consumers
}

// agentsForClaudeImport renders the root AGENTS.md another configured
// target writes, for a run that writes CLAUDE.md but leaves that target
// out. A full run makes CLAUDE.md import AGENTS.md, so the partial run
// needs it to write the same CLAUDE.md. The run does not write AGENTS.md,
// so CLAUDE.md imports it only while the file on disk is current; a
// missing or stale one, a failed render, keep the full text. A user-owned
// AGENTS.md is never written, so a full run's decision stands. Its notes
// belong to the run that writes it.
func agentsForClaudeImport(sess *adapters.Session, cfg *config.Config, b spec.Bundle, consumers map[string][]string, body string) (entryPointFile, bool) {
	if _, ok := consumers["CLAUDE.md"]; !ok {
		return entryPointFile{}, false
	}
	if _, ok := consumers["AGENTS.md"]; ok {
		return entryPointFile{}, false
	}
	for _, t := range cfg.Targets {
		if t == "claude" || adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) || adapters.EntryPointPath(cfg, t) != "AGENTS.md" {
			continue
		}
		files, err := renderEntryPointFilesWithSession(sess, cfg, b, []string{t}, body, adapters.DiscardNotes)
		if err != nil {
			return entryPointFile{}, false
		}
		for _, f := range files {
			if f.Path != "AGENTS.md" {
				continue
			}
			if cfg.IsUnmanaged(f.Path) {
				return f, true
			}
			disk, err := projectfs.ReadBounded(f.Path)
			if err != nil || strings.ReplaceAll(string(disk), "\r\n", "\n") != f.Content {
				return entryPointFile{}, false
			}
			return f, true
		}
		return entryPointFile{}, false
	}
	return entryPointFile{}, false
}

// withModelTiers appends the model tiers block to content and its layer
// to layers. The layer stays apart from AGNOSTIC_AI.md, which never holds
// the line.
func withModelTiers(content string, layers []instructionLayer, tiers string) (string, []instructionLayer) {
	if tiers == "" {
		return content, layers
	}
	return adapters.AppendModelTiers(content, tiers), append(layers, instructionLayer{Name: "model tiers", Text: tiers})
}

// importAgentsFromClaude rewrites the root CLAUDE.md as `@AGENTS.md` plus
// the text only Claude Code reads, when another target writes the root
// AGENTS.md. Cursor loads both files, so two full copies cost every Cursor
// session the instructions twice, and Claude Code expands the import to
// the same text. It applies only when both files hold the instructions
// alone and Claude Code would see exactly AGENTS.md's text around its own
// `::target claude` blocks; otherwise both keep the full text.
func importAgentsFromClaude(sess *adapters.Session, cfg *config.Config, files []entryPointFile, body, local string) ([]entryPointFile, error) {
	claudeAt, agentsAt := -1, -1
	for i, f := range files {
		switch {
		case f.Path == "CLAUDE.md" && slices.Equal(f.Readers, []string{"claude"}):
			claudeAt = i
		case f.Path == "AGENTS.md" && !slices.Contains(f.Readers, "claude"):
			agentsAt = i
		}
	}
	claudeCommitted := adapters.CommitsKind(cfg, config.GitignoreInstructions, "claude")
	if claudeAt >= 0 && agentsAt < 0 && files[claudeAt].plain && claudeOwnsAgentsCompanion(cfg) {
		if claudeCommitted {
			local = ""
		}
		// The project keeps its instructions in AGENTS.md, CLAUDE.md
		// imports it, and no other target writes AGENTS.md: Claude Code's
		// sync writes it, so an edit to AGENTS.md keeps reaching Claude.
		return claudeWritesAgents(sess, cfg, files, claudeAt, body, local)
	}
	if claudeAt < 0 || agentsAt < 0 || !files[claudeAt].plain || !files[agentsAt].plain {
		return files, nil
	}
	agents := files[agentsAt]
	if local != "" {
		// A committed CLAUDE.md decides on the shared text alone, so the
		// local text never changes its shape. A committed AGENTS.md
		// lacks the local text an ignored CLAUDE.md still needs.
		switch agentsCommitted := adapters.CommitsKind(cfg, config.GitignoreInstructions, agents.Readers...); {
		case claudeCommitted:
			local = ""
		case agentsCommitted:
			return files, nil
		}
	}
	parts := []string{"@AGENTS.md"}
	var companionLayers []instructionLayer
	for i, text := range []string{body, local} {
		if text == "" {
			continue
		}
		rest, only := spec.SplitReaderOnly(text, "claude", agents.Readers)
		claudeRest, err := entryPointView(sess, cfg, files[claudeAt].Path, []string{"claude"}, rest)
		if err != nil {
			return nil, err
		}
		agentsView, err := entryPointView(sess, cfg, agents.Path, agents.Readers, text)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(claudeRest) != strings.TrimSpace(agentsView) {
			return files, nil
		}
		if only != "" {
			parts = append(parts, only)
			name, source := "AGNOSTIC_AI.md", adapters.AgnosticEntryPointPath
			if i == 1 {
				name, source = "local/AGNOSTIC_AI.md", adapters.ProjectLocalEntryPointPath
			}
			companionLayers = append(companionLayers, instructionLayer{Name: name + " (Claude Code only)", Text: only, Sources: []instructionSource{{Path: source, Text: only}}})
		}
	}
	parts, err := appendMemoryPart(cfg, parts, files[claudeAt].Path, sess.ProjectFileAccess())
	if err != nil {
		return nil, err
	}
	companion := renderContextInstructions(cfg, files[claudeAt].Readers, strings.Join(parts, "\n\n")+"\n", companionLayers)
	files[claudeAt].Content = strings.TrimRight(companion, "\n") + "\n"
	files[claudeAt].Layers = companionLayers
	return files, nil
}

// claudeWritesAgents writes the shared body to AGENTS.md and makes
// CLAUDE.md `@AGENTS.md` plus the ::target claude blocks, the layout the
// project already has, instead of one CLAUDE.md with the whole text.
func claudeWritesAgents(sess *adapters.Session, cfg *config.Config, files []entryPointFile, claudeAt int, body, local string) ([]entryPointFile, error) {
	parts := []string{"@AGENTS.md"}
	var shared []string
	var sharedSources []instructionSource
	var companionLayers []instructionLayer
	for i, text := range []string{body, local} {
		if text == "" {
			continue
		}
		rest, only := spec.SplitReaderOnly(text, "claude", nil)
		view, imports, err := entryPointViewWithImports(sess, cfg, "AGENTS.md", nil, rest)
		if err != nil {
			return nil, err
		}
		shared = append(shared, view)
		name, source := "AGNOSTIC_AI.md", adapters.AgnosticEntryPointPath
		if i == 1 {
			name, source = "local/AGNOSTIC_AI.md", adapters.ProjectLocalEntryPointPath
		}
		sharedSources = append(sharedSources, instructionSource{Path: source, Text: view, Imports: imports})
		if only != "" {
			parts = append(parts, only)
			companionLayers = append(companionLayers, instructionLayer{Name: name + " (Claude Code only)", Text: only, Sources: []instructionSource{{Path: source, Text: only}}})
		}
	}
	if len(shared) == 0 {
		return files, nil
	}
	agentsText := shared[0]
	if len(shared) > 1 {
		agentsText = adapters.AppendLocalInstructions(agentsText, shared[1])
	}
	sharedLayers := []instructionLayer{{Name: "AGNOSTIC_AI.md", Text: agentsText, Sources: sharedSources}}
	agentsText, sharedLayers = withModelTiers(agentsText, sharedLayers, adapters.RenderModelTiers(cfg.Models))
	rendered := strings.TrimRight(renderContextInstructions(cfg, []string{"claude"}, agentsText, sharedLayers), "\n") + "\n"
	parts, err := appendMemoryPart(cfg, parts, files[claudeAt].Path, sess.ProjectFileAccess())
	if err != nil {
		return nil, err
	}
	companion := renderContextInstructions(cfg, files[claudeAt].Readers, strings.Join(parts, "\n\n")+"\n", companionLayers)
	files[claudeAt].Content = strings.TrimRight(companion, "\n") + "\n"
	files[claudeAt].Layers = companionLayers
	return append(files, entryPointFile{
		Path:    "AGENTS.md",
		Content: rendered,
		Readers: []string{"claude"},
		Layers:  sharedLayers,
		plain:   true,
	}), nil
}

// Reuse the renderer's source entries and section text rather than treating
// marker-looking comments inside authored bodies as section boundaries.
func ruleInstructionSources(b spec.Bundle) []instructionSource {
	var sources []instructionSource
	for _, r := range b.Rules {
		section := adapters.RenderRulesAppendix(spec.Bundle{Rules: []spec.Entry{r}})
		if section == "" {
			continue
		}
		section = strings.TrimPrefix(section, "<!-- agnostic-ai:rules:start -->\n\n## Rules\n\n")
		section = strings.TrimSuffix(section, "<!-- agnostic-ai:rules:end -->\n")
		sources = append(sources, instructionSource{Path: adapters.EntrySourcePath(r), Text: section})
	}
	return sources
}

func reviewInstructionSources(cfg *config.Config, b spec.Bundle, targets ...string) []instructionSource {
	var sources []instructionSource
	for _, r := range b.For("codex").Reviews {
		section := adapters.RootReviewSectionFor(adapters.DiscardNotes, spec.Bundle{Reviews: []spec.Entry{r}}, cfg, targets...)
		if section == "" {
			continue
		}
		section = strings.TrimPrefix(section, "<!-- agnostic-ai:reviews:start -->\n\n## Code Review Rules\n\n")
		section = strings.TrimSuffix(section, "\n\n<!-- agnostic-ai:reviews:end -->\n")
		sources = append(sources, instructionSource{Path: adapters.EntrySourcePath(r), Text: section})
	}
	return sources
}

// claudeImportsAgentsOnDisk reports whether the root CLAUDE.md is the
// `@AGENTS.md` companion, hand-written or synced, with AGENTS.md next to it.
func claudeImportsAgentsOnDisk() bool {
	raw, err := projectfs.ReadBounded("CLAUDE.md")
	if err != nil {
		return false
	}
	if _, err := os.Stat("AGENTS.md"); err != nil {
		return false
	}
	_, ok := adapters.SplitAgentsCompanion(header.Strip(adapters.StripGeneratedAppendices(string(raw))))
	return ok
}

// claudeOwnsAgentsCompanion reports whether sync writes the root
// AGENTS.md for Claude Code alone (see claudeWritesAgents).
func claudeOwnsAgentsCompanion(cfg *config.Config) bool {
	if !slices.Contains(cfg.Targets, "claude") || cfg.Sync.TargetOverview {
		return false
	}
	if adapters.EntryPointPath(cfg, "claude") != "CLAUDE.md" {
		return false
	}
	for _, t := range cfg.Targets {
		if t == "claude" || adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) {
			continue
		}
		if adapters.EntryPointPath(cfg, t) == "AGENTS.md" {
			return false
		}
	}
	return claudeImportsAgentsOnDisk()
}

// entryPointView returns text as the readers of path see it: ::target
// fences resolved for those readers, and `@path` imports rewritten per
// sync.resolve-imports when a reader cannot follow them.
func entryPointView(sess *adapters.Session, cfg *config.Config, path string, readers []string, text string) (string, error) {
	view, _, err := entryPointViewWithImports(sess, cfg, path, readers, text)
	return view, err
}

func entryPointViewWithImports(sess *adapters.Session, cfg *config.Config, path string, readers []string, text string) (string, []adapters.ImportSpan, error) {
	view := spec.FilterFences(text, readers)
	if pathSupportsFileImports(readers) {
		return view, nil, nil
	}
	resolved, spans, err := sess.ApplyImportModeWithSpans(view, cfg.Sync.ResolveImports)
	if err != nil {
		return "", nil, fmt.Errorf("resolve imports for %s: %w", path, err)
	}
	return resolved, spans, nil
}

// pathRuleInliners returns the targets consuming an entry-point path
// that inline rule bodies into it. A shared path (AGENTS.md) inlines
// when at least one consumer needs it; the block is identical for all.
//
// A consumer on the legacy concatenated rules-file layout is excluded:
// its adapter already owns rule delivery, so inlining the same bodies
// into the entry point would ship every rule twice. Mirrors the same
// predicate in render.go's entryPointRuleFile so `render` and `sync`
// never disagree on what the file holds.
func pathRuleInliners(cfg *config.Config, consumers []string) []string {
	var out []string
	for _, t := range consumers {
		if adapters.InlinesRulesIntoEntryPoint(t) && !adapters.HasLegacyRulesFile(cfg, t) {
			out = append(out, t)
		}
	}
	return out
}

// withoutPartialBuiltinRules returns b without each built-in rule that
// some readers of one entry-point file get and others do not, and the
// rules it left out. One file shows every reader the same text, and a
// built-in never fails sync, so such a rule stays out of the file. A
// project rule stays in, so sync still stops on it.
func withoutPartialBuiltinRules(b spec.Bundle, readers []string) (spec.Bundle, []spec.Entry) {
	kept := make([]spec.Entry, 0, len(b.Rules))
	var left []spec.Entry
	for _, r := range b.Rules {
		skips := func(t string) bool { return !r.EmitsTo(t) }
		if r.Layer == layerNameBuiltin && slices.ContainsFunc(readers, r.EmitsTo) && slices.ContainsFunc(readers, skips) {
			left = append(left, r)
			continue
		}
		kept = append(kept, r)
	}
	b.Rules = kept
	return b, left
}

// notePartialBuiltinRules tells each reader of path that inlines rules
// which built-in rule meant for it the file leaves out, and keeps that
// rule off the list of what the reader reads.
func notePartialBuiltinRules(notes *adapters.Notes, path string, left []spec.Entry, readers, inliners []string) {
	for _, r := range left {
		var others []string
		for _, t := range readers {
			if !r.EmitsTo(t) {
				others = append(others, t)
			}
		}
		verb := "reads"
		if len(others) > 1 {
			verb = "read"
		}
		for _, t := range inliners {
			if r.EmitsTo(t) {
				notes.Project(fmt.Sprintf("%s: built-in rule %s is left out of %s, which %s also %s; give %s its own file to load it", t, r.Name, path, strings.Join(others, ", "), verb, t))
				notes.EntryOmitted(t, spec.KindRule, r.Name)
			}
		}
	}
}

// pathLegacyRulesFileImporter returns the first consumer of an
// entry-point path whose legacy concatenated rules-file sits off that
// path and whose CLI resolves `@`-imports (claude), or "" when none
// does. Without the import line the concatenated file reaches no
// session: `.claude/RULES.md` is on no documented Claude Code load path.
func pathLegacyRulesFileImporter(cfg *config.Config, consumers []string) string {
	for _, t := range consumers {
		if adapters.RenderLegacyRulesFileImportAppendix(cfg, t) != "" {
			return t
		}
	}
	return ""
}

// pathSupportsFileImports reports whether every target consuming an
// entry-point path resolves `@path` file-imports natively. When false,
// sync applies the resolve-imports mode so non-resolving targets do not
// carry dead reference lines. Claude's CLAUDE.md has a single resolving
// consumer; shared paths (AGENTS.md) have none.
func pathSupportsFileImports(consumers []string) bool {
	for _, t := range consumers {
		if !adapters.SupportsFileImports(t) {
			return false
		}
	}
	return true
}

// pathRulesImporter returns the first consumer of an entry-point path
// that opted into `@`-import rule wiring (outputs.<target>.rules-mode:
// import), or "" when none did. Claude's CLAUDE.md has a single consumer,
// so the first match is the only one.
func pathRulesImporter(cfg *config.Config, consumers []string) string {
	for _, t := range consumers {
		if adapters.ImportsRulesIntoEntryPoint(cfg, t) {
			return t
		}
	}
	return ""
}

// entryPointPaths returns the entry-point files sync distributes: the
// canonical AGNOSTIC_AI.md plus each enabled target's native file
// (CLAUDE.md, AGENTS.md, GEMINI.md, ...), deduplicated and in target order.
// A target whose legacy concatenated rules-file names its own
// entry-point file is skipped because the adapter owns that write.
// Mirrors writeAgnosticEntryPoints' path selection so revert and check
// stay symmetric with sync (#389).
// User-owned paths (sync.unmanaged) are excluded so revert and cleanup
// never touch them.
// A Claude-only project whose CLAUDE.md imports AGENTS.md also lists that
// AGENTS.md, which Claude's sync writes as a companion.
func entryPointPaths(cfg *config.Config, targets []string) []string {
	seen := map[string]bool{adapters.AgnosticEntryPointPath: true}
	paths := []string{adapters.AgnosticEntryPointPath}
	for _, t := range targets {
		if adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) {
			continue
		}
		path := adapters.EntryPointPath(cfg, t)
		if path == "" || seen[path] || cfg.IsUnmanaged(path) {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	if slices.Contains(targets, "claude") && !seen["AGENTS.md"] && !cfg.IsUnmanaged("AGENTS.md") && claudeOwnsAgentsCompanion(cfg) {
		paths = append(paths, "AGENTS.md")
	}
	return paths
}

// warnOnHandAuthoredEntryPoint prints a single-line warning when path
// exists, has non-empty content, and lacks the agnostic-ai provenance
// marker. The marker is the same one `header.Has` uses to recognize a
// generated file. Read errors are swallowed: sync proceeds with the
// overwrite either way (preserving the historic behavior) but a quiet
// I/O failure does not block the user.
func warnOnHandAuthoredEntryPoint(sess *adapters.Session, path, captured string, out runOutput, builtins *builtinLayerResolver) {
	// Text AGNOSTIC_AI.md or the local layer holds is not lost, so there
	// is nothing to warn about.
	held, err := importer.HeldInstructionsWithSession(sess, captured)
	if err != nil {
		return
	}
	im := newCLIImporterWithAccess(defaultOutput(), sess.ProjectFileAccess(), builtins)
	if uncaptured, err := im.HandWrittenUncaptured(path, held); err != nil || !uncaptured {
		return
	}
	out.Summaryf("  ! %s appears hand-authored (no agnostic-ai header) — overwriting with the canonical pointer body. Move custom content into %s first to keep it.\n",
		path, adapters.AgnosticEntryPointPath)
}

// previewAgnosticBody is the body resolveAgnosticBody returns, without
// seeding a missing AGNOSTIC_AI.md.
func previewAgnosticBody() (string, error) {
	return previewAgnosticBodyWithAccess(projectfs.Access{})
}

func previewAgnosticBodyWithAccess(files projectfs.Access) (string, error) {
	preview := newProjectPredictingSession()
	preview.SetProjectFileAccess(files)
	preview.StartCapture()
	defer preview.StopCapture()
	return resolveAgnosticBody(preview, false)
}

// resolveAgnosticBody returns the raw (no header) body for entry-point files.
// When AGNOSTIC_AI.md exists its content drives all targets and is never
// rewritten; when absent the template is written to AGNOSTIC_AI.md without
// the provenance header, since it is the file the user edits.
func resolveAgnosticBody(sess *adapters.Session, dryRun bool) (string, error) {
	data, err := sess.ReadInstructionsFile(".", adapters.AgnosticEntryPointPath)
	if err == nil {
		return header.Strip(string(data)), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	body := adapters.EntryPointBody()
	if err := sess.WriteFile(adapters.AgnosticEntryPointPath, body, dryRun); err != nil {
		return "", fmt.Errorf("write %s: %w", adapters.AgnosticEntryPointPath, err)
	}
	return body, nil
}

// memoryBuiltin names the built-in whose shared memory index sync
// imports into entry points.
const memoryBuiltin = "memory"

// memoryBlockFor returns the shared memory import block for the
// entry-point file at path, or "" when the memory built-in is off or a
// reader of path cannot follow `@` lines. Those readers find the index
// through the always-on shared-memory rule instead, so the block never
// reaches a file resolve-imports rewrites.
//
// Claude Code, the one reader that follows `@` lines, loads the personal
// index itself once sync points its auto memory there: labeled as
// memory, cut at 200 lines, and cleaned of hidden characters. The block
// then imports the project index alone.
func memoryBlockFor(cfg *config.Config, path string, readers []string) (string, error) {
	return memoryBlockForWithAccess(cfg, path, readers, projectfs.Access{})
}

func memoryBlockForWithAccess(cfg *config.Config, path string, readers []string, files projectfs.Access) (string, error) {
	if !slices.Contains(cfg.Builtins, memoryBuiltin) || len(readers) == 0 || !pathSupportsFileImports(readers) {
		return "", nil
	}
	sess := newProjectSessionWithAccess(files, adapters.DiscardNotes)
	native, err := claude.AutoMemoryLoadsPersonalIndex(sess, cfg)
	if err != nil {
		return "", err
	}
	if native {
		return adapters.RenderMemoryBlock(path, ""), nil
	}
	dir, err := sess.PersonalMemoryDirFor(cfg, path, readers...)
	if err != nil {
		return "", err
	}
	return adapters.RenderMemoryBlock(path, filepath.Join(dir, "MEMORY.md")), nil
}

// appendMemoryPart adds the shared memory import block to the parts of
// the CLAUDE.md companion at path.
func appendMemoryPart(cfg *config.Config, parts []string, path string, files projectfs.Access) ([]string, error) {
	memory, err := memoryBlockForWithAccess(cfg, path, []string{"claude"}, files)
	if err != nil || memory == "" {
		return parts, err
	}
	return append(parts, strings.TrimRight(memory, "\n")), nil
}

// entryPointWantsHeader reports whether an instructions file carries the
// provenance header: unless every reader opts out with provenance-header: false.
func entryPointWantsHeader(cfg *config.Config, readers []string) bool {
	return len(readers) == 0 || slices.ContainsFunc(readers, cfg.ProvenanceHeaderEnabled)
}

// headerlessEntryPoints lists the entry-point files sync writes without
// the provenance header, so a check that reads the header still knows them.
func headerlessEntryPoints(cfg *config.Config) map[string]bool {
	readers := map[string][]string{}
	for _, t := range cfg.Targets {
		if adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) {
			continue
		}
		if path := adapters.EntryPointPath(cfg, t); path != "" && path != adapters.AgnosticEntryPointPath {
			readers[path] = append(readers[path], t)
		}
	}
	out := map[string]bool{}
	for path, rs := range readers {
		if !entryPointWantsHeader(cfg, rs) {
			out[filepath.ToSlash(path)] = true
		}
	}
	return out
}

func renderContextInstructions(cfg *config.Config, readers []string, text string, layers []instructionLayer) string {
	rendered, copied := text, []header.CopiedRange{{Length: len(text)}}
	if entryPointWantsHeader(cfg, readers) {
		rendered, copied = header.WithCopiedRanges(text, header.FormatMarkdown)
	}
	if len(layers) > 0 {
		layers[0].Rendering = &instructionRendering{Text: text, Copied: copied}
	}
	return rendered
}

// noteRunReaders predicts what other tools read from the planned files
// after collision and rules-file winners have been applied.
//
// Codex: a run that writes the file codex loads its rules from notes each
// rule there codex cannot scope. Codex's own emit keeps no such note, so a
// codex run whose file another target wins notes only what lands.
//
// VS Code: a run that writes either file VS Code chat loads, its native
// Copilot instructions file or AGENTS.md, notes that it loads both, once
// both exist after the run. A run without Copilot leaves
// the settings file alone, so the key's current value decides.
//
// Both read files, not settings: a configured path the run renders
// nothing for, such as a rules-file with no rules, is not written.
func noteRunReaders(sess *adapters.Session, cfg *config.Config, b spec.Bundle, run []string, files []entryPointFile) {
	notes := sess.Notes()
	written := func(path string) int {
		if path == "" || cfg.IsUnmanaged(path) {
			return -1
		}
		return slices.IndexFunc(files, func(f entryPointFile) bool { return samePath(f.Path, path) })
	}
	if slices.Contains(cfg.Targets, "codex") {
		if i := written(adapters.CodexRuleDestination(cfg)); i >= 0 {
			adapters.NoteCodexGlobFallbacks(notes, cfg, b, files[i].Content)
		}
	}
	existsAfter := func(path string) bool {
		if written(path) >= 0 {
			return true
		}
		_, err := os.Stat(path)
		return err == nil
	}
	if (written(vscodeCopilotInstructions) >= 0 || written("AGENTS.md") >= 0) &&
		existsAfter(vscodeCopilotInstructions) && existsAfter("AGENTS.md") && vscodeReadsRootAgents(sess, cfg, run) {
		noteVSCodeReadsBoth(notes)
	}
}

func noteVSCodeReadsBoth(notes *adapters.Notes) {
	notes.Project("copilot: .vscode/settings.json keeps chat.useAgentsMdFile on, so VS Code's local chat loads both " + vscodeCopilotInstructions + " and AGENTS.md; set it to false to load the instructions once")
}

// vscodeCopilotInstructions is the Copilot instructions file VS Code chat
// loads. It reads only this path, whatever outputs.copilot.file says.
const vscodeCopilotInstructions = adapters.CopilotInstructionsFile

// runWrittenFiles returns the final content of each path a run writes:
// its instructions files and its targets' adapter outputs, with each
// winner in place of the bytes it replaces.
func runWrittenFiles(run []string, runFiles []entryPointFile, written map[string]map[string]string, winners map[string]string) []entryPointFile {
	final := map[string]string{}
	for _, f := range runFiles {
		final[filepath.Clean(f.Path)] = f.Content
	}
	for path, byTarget := range written {
		for _, t := range run {
			if content, ok := byTarget[t]; ok {
				final[filepath.Clean(path)] = content
			}
		}
	}
	for path, content := range winners {
		if _, ok := final[filepath.Clean(path)]; ok {
			final[filepath.Clean(path)] = content
		}
	}
	files := make([]entryPointFile, 0, len(final))
	for _, path := range slices.Sorted(maps.Keys(final)) {
		files = append(files, entryPointFile{Path: path, Content: final[path]})
	}
	return files
}

// vscodeReadsRootAgents reports whether VS Code chat loads the root
// AGENTS.md after a run of targets. Only a run with Copilot sets the key.
func vscodeReadsRootAgents(sess *adapters.Session, cfg *config.Config, run []string) bool {
	if slices.Contains(run, "copilot") {
		return adapters.VSCodeReadsRootAgents(sess, cfg)
	}
	return adapters.VSCodeReadsRootAgentsNow(cfg)
}

func noteUnterminatedMarkers(notes *adapters.Notes, path, body string) {
	for _, marker := range adapters.UnterminatedGeneratedMarkers(body) {
		notes.Project(fmt.Sprintf("%s: %s has no end marker, so sync keeps the text after it; quote the marker in code or add its end marker", filepath.ToSlash(path), marker))
	}
}
