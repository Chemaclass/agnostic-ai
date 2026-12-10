package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

type contextSize struct {
	Words int `json:"words"`
	Bytes int `json:"bytes"`
}

type contextContribution struct {
	Source   string `json:"source"`
	Category string `json:"category"`
	Load     string `json:"load"`
	contextSize
	text string
}

type explainContextOutput struct {
	Version       string                `json:"version"`
	Command       string                `json:"command"`
	Target        string                `json:"target"`
	File          string                `json:"file,omitempty"`
	FileNote      string                `json:"file_note,omitempty"`
	Note          string                `json:"note"`
	Startup       contextSize           `json:"startup"`
	FileScope     contextSize           `json:"file_scope"`
	OnDemand      contextSize           `json:"on_demand"`
	Contributions []contextContribution `json:"contributions"`
	Opportunities []contextOpportunity  `json:"opportunities"`
}

const contextEstimateNote = "Estimates from generated instruction layers and spec text, using lint's word accounting, not model tokens or live context. " +
	"On-demand bodies are excluded from startup totals. Runtime context, external imports, and host truncation are unknown."

func measuredContext(category, load, source, text string) contextContribution {
	return contextContribution{Source: filepath.ToSlash(source), Category: category, Load: load, contextSize: contextSize{Words: wordsIn(text), Bytes: len(text)}, text: text}
}

func (l *sessionLoad) addEntryContext(entries []spec.Entry, kind string) {
	for _, e := range entries {
		meta := adapters.ResolveMeta(e.Meta, l.target)
		desc, _ := meta["description"].(string)
		load := "startup"
		if !listedAtStartup(meta, l.target) {
			load = "on-demand"
		}
		l.context = append(l.context, measuredContext(kind+" discovery", load, adapters.EntrySourcePath(e), desc))
		l.context = append(l.context, measuredContext(kind+" body", "on-demand", adapters.EntrySourcePath(e), e.Body))
	}
}

// addFileContext counts disjoint spans from the rendered document. Source
// identities come from the renderer, never comments in an authored body.
func (l *sessionLoad) addFileContext(file entryPointFile) {
	text, layers := file.Content, file.Layers
	remaining := contextSize{Words: wordsIn(text), Bytes: len(text)}
	cursor := 0
	original := text
	copied := []header.CopiedRange{{Length: len(text)}}
	if len(layers) > 0 && layers[0].Rendering != nil {
		original = layers[0].Rendering.Text
		copied = layers[0].Rendering.Copied
	}
	renderedSpan := func(start, end int) string {
		var out strings.Builder
		for _, r := range copied {
			left, right := max(start, r.Input), min(end, r.Input+r.Length)
			stop := min(r.Output+right-r.Input, len(text))
			begin := r.Output + left - r.Input
			if left < right && begin < stop {
				out.WriteString(text[begin:stop])
			}
		}
		return out.String()
	}
	for _, layer := range layers {
		sources := layer.Sources
		if sources == nil {
			source := filepath.Join(".agnostic-ai", strings.TrimSuffix(layer.Name, " (Claude Code only)"))
			if layer.Name == "shared memory" {
				source = ".agnostic-ai/memory"
			}
			sources = []instructionSource{{Path: source, Text: layer.Text}}
		}
		category := "entry-point layer"
		if layer.Name == "rules" || layer.Name == "reviews" {
			category = layer.Name + " section"
		}
		for _, source := range sources {
			span := strings.TrimRight(source.Text, "\n")
			if span == "" {
				continue
			}
			prefixTrim := 0
			at := strings.Index(original[cursor:], span)
			if at < 0 {
				trimmed := strings.TrimSpace(span)
				prefixTrim = strings.Index(span, trimmed)
				span = trimmed
				if span == "" {
					continue
				}
				at = strings.Index(original[cursor:], span)
			}
			if at < 0 {
				continue
			}
			sourceStart := cursor + at
			cursor = sourceStart + len(span)
			if category == "entry-point layer" {
				var parent strings.Builder
				end := 0
				for _, imported := range source.Imports {
					start, stop := imported.Start-prefixTrim, imported.End-prefixTrim
					if start < end || stop > len(span) {
						continue
					}
					parent.WriteString(renderedSpan(sourceStart+end, sourceStart+start))
					c := measuredContext("inline import", "startup", imported.Path, renderedSpan(sourceStart+start, sourceStart+stop))
					l.context = append(l.context, c)
					remaining.Words -= c.Words
					remaining.Bytes -= c.Bytes
					end = stop
				}
				parent.WriteString(renderedSpan(sourceStart+end, sourceStart+len(span)))
				span = parent.String()
			} else {
				span = renderedSpan(sourceStart, sourceStart+len(span))
			}
			c := measuredContext(category, "startup", source.Path, span)
			l.context = append(l.context, c)
			remaining.Words -= c.Words
			remaining.Bytes -= c.Bytes
		}
	}
	if remaining.Words != 0 || remaining.Bytes != 0 {
		category := "generated framing"
		if file.fromDisk {
			category = "instructions on disk"
		}
		l.context = append(l.context, contextContribution{Source: filepath.ToSlash(file.Path), Category: category, Load: "startup", contextSize: remaining})
	}
}

func explainContext(cfg *config.Config, b spec.Bundle, target, file string) (explainContextOutput, error) {
	if !slices.Contains(cfg.Targets, target) {
		return explainContextOutput{}, notATargetError(target, cfg.Targets)
	}
	loads, err := projectSessionLoads(cfg, projectKindSupport(cfg), b)
	if err != nil {
		return explainContextOutput{}, err
	}
	report := explainContextOutput{Version: "1", Command: "explain", Target: target, Note: contextEstimateNote, Contributions: []contextContribution{}}
	startupRules := map[string]bool{}
	for _, load := range loads {
		if load.target == target {
			report.Contributions = append(report.Contributions, load.context...)
			for _, source := range load.inlinedRules {
				startupRules[filepath.ToSlash(source)] = true
			}
		}
	}
	for _, c := range report.Contributions {
		if c.Load == "startup" {
			startupRules[c.Source] = true
		}
	}
	outputs, err := contextRuleOutputs(cfg, b, target, startupRules)
	if err != nil {
		return explainContextOutput{}, err
	}
	var scope explainFileOutput
	if file != "" {
		scope, err = explainFileScope(file, target, cfg, b, ".", true)
		if err != nil {
			return explainContextOutput{}, err
		}
	}
	for _, r := range b.For(target).Rules {
		source := filepath.ToSlash(adapters.EntrySourcePath(r))
		if !startupRules[source] && len(outputs[source]) > 0 {
			report.Contributions = append(report.Contributions, measuredContext("conditional rule body", "on-demand", source, r.Body))
		}
	}
	if file != "" {
		report.File, report.FileNote = scope.File, scope.FileNote
		matched := map[string]bool{}
		for _, item := range scope.Instructions {
			if item.Status == contextMatch && slices.Contains(outputs[item.Source], filepath.ToSlash(item.Output)) {
				matched[item.Source] = true
			}
		}
		for i := range report.Contributions {
			c := &report.Contributions[i]
			if c.Category == "conditional rule body" && matched[c.Source] {
				c.Category, c.Load = "scoped rule", "file-scope"
			}
		}
	}
	for _, c := range report.Contributions {
		if c.Load == "startup" {
			report.Startup.Words += c.Words
			report.Startup.Bytes += c.Bytes
		}
		if c.Load == "file-scope" {
			report.FileScope.Words += c.Words
			report.FileScope.Bytes += c.Bytes
		}
		if c.Load == "on-demand" {
			report.OnDemand.Words += c.Words
			report.OnDemand.Bytes += c.Bytes
		}
	}
	report.Opportunities = duplicatedStartupPassages(target, report.Contributions)
	slices.SortFunc(report.Contributions, func(a, b contextContribution) int {
		if contextLoadRank(a.Load) != contextLoadRank(b.Load) {
			return contextLoadRank(a.Load) - contextLoadRank(b.Load)
		}
		if a.Words != b.Words {
			return b.Words - a.Words
		}
		if a.Bytes != b.Bytes {
			return b.Bytes - a.Bytes
		}
		if a.Source != b.Source {
			return strings.Compare(a.Source, b.Source)
		}
		return strings.Compare(a.Category, b.Category)
	})
	return report, nil
}

func contextLoadRank(load string) int {
	switch load {
	case "startup":
		return 0
	case "file-scope":
		return 1
	default:
		return 2
	}
}

func runExplainContext(cmd *cobra.Command, cfg *config.Config, b spec.Bundle, target, file string, jsonOut bool) error {
	// Every rule renders alone, and each render reads the state file
	// through the prior-state hooks unless it is held.
	defer holdStateFile(".")()
	report, err := explainContext(cfg, b, target, file)
	if err != nil {
		return codeFileFlagError(err)
	}
	if jsonOut {
		return writeEscapedJSON(cmd.OutOrStdout(), report)
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s estimated context\n%s\n\nStartup: %d words, %d bytes\nFile scope (additional): %d words, %d bytes\nOn demand: %d words, %d bytes\n", target, report.Note, report.Startup.Words, report.Startup.Bytes, report.FileScope.Words, report.FileScope.Bytes, report.OnDemand.Words, report.OnDemand.Bytes)
	if report.File != "" {
		_, _ = fmt.Fprintf(out, "File: %s\n", term.Printable(report.File))
		if report.FileNote != "" {
			_, _ = fmt.Fprintf(out, "note: %s\n", term.Printable(report.FileNote))
		}
	}
	for _, c := range report.Contributions {
		_, _ = fmt.Fprintf(out, "  [%s] %d words, %d bytes: %s (%s)\n", c.Load, c.Words, c.Bytes, term.Printable(c.Source), c.Category)
	}
	if len(report.Opportunities) == 0 {
		_, _ = fmt.Fprintln(out, "\nOpportunities: none found.")
		return nil
	}
	_, _ = fmt.Fprintln(out, "\nOpportunities:")
	for _, o := range report.Opportunities {
		_, _ = fmt.Fprintf(out, "  [%s] duplicate passage, %d copies of %d words, %d bytes, could drop %d words, %d bytes: %s\n", o.Load, o.Copies, o.Size.Words, o.Size.Bytes, o.Reduction.Words, o.Reduction.Bytes, term.Printable(opportunitySources(o)))
		_, _ = fmt.Fprintf(out, "    %s\n    %s\n", strings.ReplaceAll(o.Passage, "\n", "\n    "), o.Suggestion)
	}
	return nil
}
