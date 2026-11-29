package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

// graphEdge is one spec → target → file relationship.
type graphEdge struct {
	Spec   string `json:"spec"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Path   string `json:"path"`
}

const (
	graphFormatText    = "text"
	graphFormatMermaid = "mermaid"
	graphFormatDOT     = "dot"
	graphFormatJSON    = "json"
)

func newGraphCmd() *cobra.Command {
	var (
		format       string
		targetFilter string
		specFilter   string
		kindFilter   string
		jsonOut      bool
	)
	cmd := &cobra.Command{
		Use:   "graph",
		Args:  cobra.NoArgs,
		Short: "Render the spec → target → file dependency graph.",
		Long: "Walks the loaded spec bundle, asks every configured target adapter " +
			"which files each spec would produce, and prints the resulting graph. " +
			"Read-only: no Emit side effects, no disk writes.",
		Example: `  # Default aligned matrix
  agnostic-ai graph

  # Mermaid for embedding in docs
  agnostic-ai graph --format mermaid

  # Graphviz for rendering with dot(1)
  agnostic-ai graph --format dot | dot -Tsvg > graph.svg

  # Machine-readable
  agnostic-ai graph --json

  # Narrow the view
  agnostic-ai graph --target claude
  agnostic-ai graph --spec no-console-log
  agnostic-ai graph --kind rule`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := formatWithJSONFlag(cmd, format, jsonOut, graphFormatJSON)
			if err != nil {
				return err
			}
			if err := validateGraphFormat(format); err != nil {
				return err
			}
			if err := validateGraphKind(kindFilter); err != nil {
				return err
			}
			cfg, bundle, err := loadProject(".")
			if err != nil {
				return err
			}
			if targets := graphTargets(cfg); targetFilter != "" && !slices.Contains(targets, targetFilter) {
				return notATargetError(targetFilter, targets)
			}
			edges, err := computeGraphEdges(bundle, cfg, graphFilter{spec: specFilter, target: targetFilter, kind: kindFilter})
			if err != nil {
				return err
			}
			sortGraphEdges(edges)
			return renderGraph(cmd.OutOrStdout(), format, graphData{edges: edges, targets: cfg.Targets})
		},
	}
	cmd.Flags().StringVar(&format, "format", graphFormatText, "Output format: text, mermaid, dot, json.")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Same as --format json.")
	cmd.Flags().StringVar(&targetFilter, "target", "", "Restrict to one configured target.")
	cmd.Flags().StringVar(&specFilter, "spec", "", "Restrict to one spec name.")
	cmd.Flags().StringVar(&kindFilter, "kind", "", "Restrict to one spec kind (agent, skill, rule, hook, mcp, command, settings, review, environment, ignore).")
	registerTargetCompletion(cmd)
	addProjectOnlyScopeFlag(cmd, "`agnostic-ai list --scope user` lists user-level specs and their layers")
	return cmd
}

func validateGraphFormat(f string) error {
	switch f {
	case graphFormatText, graphFormatMermaid, graphFormatDOT, graphFormatJSON:
		return nil
	}
	return fmt.Errorf("unknown --format %q (want text, mermaid, dot, or json)", f)
}

func validateGraphKind(kind string) error {
	if kind == "" {
		return nil
	}
	kinds := make([]string, 0, len(spec.AllKinds))
	for _, k := range spec.AllKinds {
		kinds = append(kinds, string(k))
	}
	if slices.Contains(kinds, kind) {
		return nil
	}
	if s := suggest.Name(kind, kinds); s != "" {
		return fmt.Errorf("unknown --kind %q (did you mean %s?); expected one of: %s", kind, s, strings.Join(kinds, ", "))
	}
	return fmt.Errorf("unknown --kind %q; expected one of: %s", kind, strings.Join(kinds, ", "))
}

// graphFilter narrows the graph to one spec, target, or kind. An empty
// field matches everything.
type graphFilter struct {
	spec, target, kind string
}

// graphTargets returns the configured targets, or every adapter when the
// config names none.
func graphTargets(cfg *config.Config) []string {
	if len(cfg.Targets) == 0 {
		return adapters.Names()
	}
	return cfg.Targets
}

// computeGraphEdges asks every configured target which files each spec
// in the bundle would produce. Strategy mirrors `explain`: render each
// adapter once per spec under capture mode, never touching disk. Each
// edge depends only on its own spec and target, so the filter skips the
// emits it would drop.
func computeGraphEdges(b spec.Bundle, cfg *config.Config, f graphFilter) ([]graphEdge, error) {
	// Suppress per-adapter "X not supported" warnings; the matrix
	// already conveys what each target emits.
	adapters.SetWarner(io.Discard)
	defer adapters.SetWarner(os.Stderr)
	defer holdStateFile(".")()

	targets := graphTargets(cfg)
	if err := adapters.ValidateScopedRules(cfg, b, targets); err != nil {
		return nil, err
	}
	var edges []graphEdge
	for _, t := range targets {
		if f.target != "" && t != f.target {
			continue
		}
		adapter, err := adapters.Resolve(t)
		if err != nil {
			// Skip unknown targets in the user's config rather than failing
			// the whole graph; an unknown target is a config issue better
			// surfaced by `validate`.
			continue
		}
		for _, e := range b.All() {
			if f.spec != "" && e.Name != f.spec || f.kind != "" && string(e.Kind) != f.kind {
				continue
			}
			single := singleEntryBundle(e)
			captured, err := captureEmit(adapter, single, cfg)
			if err != nil {
				if len(cfg.Targets) == 0 {
					edges = slices.DeleteFunc(edges, func(e graphEdge) bool { return e.Target == t })
					break
				}
				return nil, adapters.TargetError(t, err)
			}
			if extra, ok := entryPointRuleFile(cfg, t, e, single); ok {
				captured = append(captured, extra)
			}
			seen := make(map[string]struct{}, len(captured))
			for _, f := range captured {
				p := filepath.ToSlash(f.Path)
				if _, dup := seen[p]; dup {
					continue
				}
				seen[p] = struct{}{}
				edges = append(edges, graphEdge{
					Spec:   e.Name,
					Kind:   string(e.Kind),
					Target: t,
					Path:   p,
				})
			}
		}
	}
	return edges, nil
}

func sortGraphEdges(edges []graphEdge) {
	sort.SliceStable(edges, func(i, j int) bool {
		if edges[i].Spec != edges[j].Spec {
			return edges[i].Spec < edges[j].Spec
		}
		if edges[i].Target != edges[j].Target {
			return edges[i].Target < edges[j].Target
		}
		return edges[i].Path < edges[j].Path
	})
}

// graphData is what a renderer needs: the edges, already filtered and
// sorted, and the targets in the order their columns print.
type graphData struct {
	edges   []graphEdge
	targets []string
}

func renderGraph(w io.Writer, format string, g graphData) error {
	switch format {
	case graphFormatJSON:
		return renderGraphJSON(w, g.edges)
	case graphFormatMermaid:
		return renderGraphMermaid(w, g.edges)
	case graphFormatDOT:
		return renderGraphDOT(w, g.edges)
	default:
		return renderGraphText(w, g)
	}
}

func renderGraphJSON(w io.Writer, edges []graphEdge) error {
	if edges == nil {
		edges = []graphEdge{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(edges)
}

// renderGraphMermaid prints a Mermaid LR graph. Each edge becomes
//
//	S_<spec>["spec"] --> T_<target>["target"] --> F_<n>["path"]
//
// Node IDs are sanitized; labels keep the original text.
func renderGraphMermaid(w io.Writer, edges []graphEdge) error {
	if _, err := fmt.Fprintln(w, "graph LR"); err != nil {
		return err
	}
	if len(edges) == 0 {
		return nil
	}
	pathID := make(map[string]string, len(edges))
	nextID := 0
	for _, e := range edges {
		sNode := "S_" + sanitizeMermaidID(e.Spec)
		tNode := "T_" + sanitizeMermaidID(e.Target)
		id, ok := pathID[e.Path]
		if !ok {
			id = fmt.Sprintf("F_%d", nextID)
			nextID++
			pathID[e.Path] = id
		}
		if _, err := fmt.Fprintf(w, "  %s[%q] --> %s[%q] --> %s[%q]\n",
			sNode, e.Spec, tNode, e.Target, id, e.Path); err != nil {
			return err
		}
	}
	return nil
}

// renderGraphDOT prints a graphviz directed graph. No external deps;
// just plain text the user can pipe to `dot`.
func renderGraphDOT(w io.Writer, edges []graphEdge) error {
	if _, err := fmt.Fprintln(w, "digraph agnostic_ai {"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "  rankdir=LR;"); err != nil {
		return err
	}
	for _, e := range edges {
		if _, err := fmt.Fprintf(w, "  %q -> %q -> %q;\n", e.Spec, e.Target, e.Path); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w, "}"); err != nil {
		return err
	}
	return nil
}

// graphRow identifies one matrix row. Two specs of different kinds may
// share a name, so the name alone is not a key.
type graphRow struct {
	spec, kind string
}

// renderGraphText prints an aligned matrix:
//
//	spec | target1 target2 ...
//	name | <kind>  -        ...
//
// A cell holds the spec kind when that target emits the spec, or `-`
// when nothing was produced. A name that more than one row uses prints
// as `name (kind)`.
func renderGraphText(w io.Writer, g graphData) error {
	rows, targets := graphAxes(g)
	if len(rows) == 0 || len(targets) == 0 {
		_, err := fmt.Fprintln(w, "(no spec → target edges to display)")
		return err
	}

	type cellKey struct {
		row    graphRow
		target string
	}
	emitted := make(map[cellKey]struct{}, len(g.edges))
	for _, e := range g.edges {
		emitted[cellKey{graphRow{e.Spec, e.Kind}, e.Target}] = struct{}{}
	}
	cell := func(r graphRow, target string) string {
		if _, ok := emitted[cellKey{r, target}]; ok {
			return r.kind
		}
		return "-"
	}
	labels := graphRowLabels(rows)

	specCol := "spec"
	specWidth := len(specCol)
	for _, l := range labels {
		specWidth = max(specWidth, len(l))
	}
	colWidth := make([]int, len(targets))
	for i, t := range targets {
		colWidth[i] = len(t)
		for _, r := range rows {
			colWidth[i] = max(colWidth[i], len(cell(r, t)))
		}
	}

	// The last column is not padded, so no line ends with a space.
	var b strings.Builder
	writeLine := func(label string, value func(target string) string) {
		var line strings.Builder
		fmt.Fprintf(&line, "%-*s |", specWidth, label)
		for i, t := range targets {
			fmt.Fprintf(&line, " %-*s", colWidth[i], value(t))
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteByte('\n')
	}
	writeLine(specCol, func(t string) string { return t })
	for n, r := range rows {
		writeLine(labels[n], func(t string) string { return cell(r, t) })
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// graphRowLabels returns the text for each row: the spec name, with the
// kind added when another row has the same name.
func graphRowLabels(rows []graphRow) []string {
	uses := make(map[string]int, len(rows))
	for _, r := range rows {
		uses[r.spec]++
	}
	labels := make([]string, len(rows))
	for i, r := range rows {
		labels[i] = r.spec
		if uses[r.spec] > 1 {
			labels[i] = fmt.Sprintf("%s (%s)", r.spec, r.kind)
		}
	}
	return labels
}

// graphAxes derives the spec rows and target columns for the matrix.
// Targets keep the order of g.targets so the matrix matches the project
// layout; rows sort by spec name, then kind. Both come from the edges,
// so a filtered view does not show empty rows or columns for the rest.
func graphAxes(g graphData) (rows []graphRow, targets []string) {
	rowSet := make(map[graphRow]struct{})
	targetSet := make(map[string]struct{})
	for _, e := range g.edges {
		rowSet[graphRow{e.Spec, e.Kind}] = struct{}{}
		targetSet[e.Target] = struct{}{}
	}
	for r := range rowSet {
		rows = append(rows, r)
	}
	sortGraphRows(rows)
	for _, t := range g.targets {
		if _, ok := targetSet[t]; ok {
			targets = append(targets, t)
		}
	}
	return rows, targets
}

func sortGraphRows(rows []graphRow) {
	slices.SortFunc(rows, func(a, b graphRow) int {
		return cmp.Or(strings.Compare(a.spec, b.spec), strings.Compare(a.kind, b.kind))
	})
}

// sanitizeMermaidID returns a Mermaid-safe node ID for s. Replaces any
// character outside [A-Za-z0-9_] with `_`. Empty input maps to `_`.
func sanitizeMermaidID(s string) string {
	if s == "" {
		return "_"
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
