package cli

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
	"github.com/chemaclass/agnostic-ai/internal/term"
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
		cfg          *config.Config
		bundle       spec.Bundle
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
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) (checkErr error) {
			// RunE reads the resolved format.
			var err error
			if format, err = formatWithJSONFlag(cmd, format, jsonOut, graphFormatJSON); err != nil {
				return err
			}
			if err := validateGraphFormat(format); err != nil {
				return err
			}
			if err := validateGraphKind(kindFilter); err != nil {
				return err
			}
			cfg = nil
			if targetFilter == "" && specFilter == "" {
				return nil
			}
			defer cleanupFailedProjectCheck(&checkErr)
			cfg, bundle, err = loadProjectFor(cmd, ".")
			if err != nil {
				return err
			}
			if targets := graphTargets(cfg); targetFilter != "" && !slices.Contains(targets, targetFilter) {
				return notATargetError(targetFilter, targets)
			}
			return validateGraphSpec(specFilter, bundle)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cfg == nil {
				var err error
				cfg, bundle, err = loadProjectFor(cmd, ".")
				if err != nil {
					return err
				}
			}
			filter := graphFilter{spec: specFilter, target: targetFilter, kind: kindFilter}
			edges, err := computeGraphEdges(bundle, cfg, filter)
			if err != nil {
				return err
			}
			sortGraphEdges(edges)
			return renderGraph(cmd.OutOrStdout(), format, graphData{
				edges: edges,
				rows:  graphRows(bundle, filter),
				// Edges come from every adapter when the config names no
				// target, so the columns must offer the same set.
				targets:    graphColumns(graphTargets(cfg), filter),
				configured: graphColumns(cfg.Targets, filter),
			})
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
	return errs.Coded(errs.CodeFlagConflict, "--format: expected %q, %q, %q, or %q, got %q", "text", "mermaid", "dot", "json", f)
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
		return errs.Coded(errs.CodeFlagConflict, "unknown --kind %q (did you mean %s?); expected one of: %s", kind, s, strings.Join(kinds, ", "))
	}
	return errs.Coded(errs.CodeFlagConflict, "unknown --kind %q; expected one of: %s", kind, strings.Join(kinds, ", "))
}

// validateGraphSpec rejects a --spec name that no loaded spec has, so a
// typo does not look like a spec without outputs.
func validateGraphSpec(name string, b spec.Bundle) error {
	if name == "" {
		return nil
	}
	entries := b.All()
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Name == name {
			return nil
		}
		names = append(names, e.Name)
	}
	if s := suggest.Name(name, names); s != "" {
		return errs.Coded(errs.CodeFlagConflict, "unknown --spec %q (did you mean %s?)", name, s)
	}
	return errs.Coded(errs.CodeFlagConflict, "unknown --spec %q; run `agnostic-ai list` to see the spec names", name)
}

// graphFilter narrows the graph to one spec, target, or kind. An empty
// field matches everything.
type graphFilter struct {
	spec, target, kind string
}

// matches reports whether e passes the spec and kind filters.
func (f graphFilter) matches(e spec.Entry) bool {
	return (f.spec == "" || e.Name == f.spec) && (f.kind == "" || string(e.Kind) == f.kind)
}

// graphRows lists the specs the filter keeps, whether or not a target
// emits them, so a spec without outputs still gets a matrix row.
func graphRows(b spec.Bundle, f graphFilter) []graphRow {
	var rows []graphRow
	for _, e := range b.All() {
		if f.matches(e) {
			rows = append(rows, graphRow{e.Name, string(e.Kind)})
		}
	}
	return rows
}

// graphColumns lists the targets in names that the filter keeps, in
// that order, leaving out names no adapter matches.
func graphColumns(names []string, f graphFilter) []string {
	var cols []string
	for _, t := range names {
		if f.target != "" && t != f.target {
			continue
		}
		if _, err := adapters.Resolve(t); err == nil {
			cols = append(cols, t)
		}
	}
	return cols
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
	defer holdStateFile(".")()

	targets := graphTargets(cfg)
	if err := adapters.ValidateScopedRules(cfg, b, targets, projectLedger{}); err != nil {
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
			if !f.matches(e) {
				continue
			}
			single := singleEntryBundle(e).WithSharedOnlyKindsFrom(b)
			captured, err := captureEmit(adapter, single, cfg, adapters.DiscardNotes)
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
// sorted, the specs the filter keeps, and the configured targets the
// filter keeps in the order their columns print.
type graphData struct {
	edges []graphEdge
	rows  []graphRow
	// targets are the columns a target with an edge can take.
	targets []string
	// configured are the columns shown when no target emits anything.
	configured []string
}

func renderGraph(w io.Writer, format string, g graphData) error {
	switch format {
	case graphFormatJSON:
		return renderGraphJSON(w, g.edges)
	case graphFormatMermaid:
		return renderGraphMermaid(w, g)
	case graphFormatDOT:
		return renderGraphDOT(w, g)
	default:
		return renderGraphText(w, g)
	}
}

func renderGraphJSON(w io.Writer, edges []graphEdge) error {
	if edges == nil {
		edges = []graphEdge{}
	}
	return writeEscapedJSON(w, edges)
}

// graphFile is one output file of one target. Two targets may write the
// same path, so the path alone is not a key.
type graphFile struct {
	target, path string
}

// graphPicture is the node view of the edges that Mermaid and DOT
// share: one node per spec, the files grouped by target, and each
// spec → file link once.
type graphPicture struct {
	specs   []graphRow
	labels  []string
	targets []string
	files   map[string][]string
	links   [][2]int // spec index, then file index from fileIdx
	fileIdx map[graphFile]int
}

func newGraphPicture(g graphData) graphPicture {
	p := graphPicture{files: map[string][]string{}, fileIdx: map[graphFile]int{}}
	specIdx := map[graphRow]int{}
	linked := map[[2]int]struct{}{}
	for _, e := range g.edges {
		r := graphRow{e.Spec, e.Kind}
		si, ok := specIdx[r]
		if !ok {
			si = len(p.specs)
			specIdx[r] = si
			p.specs = append(p.specs, r)
		}
		f := graphFile{e.Target, e.Path}
		fi, ok := p.fileIdx[f]
		if !ok {
			fi = len(p.fileIdx)
			p.fileIdx[f] = fi
			p.files[e.Target] = append(p.files[e.Target], e.Path)
		}
		link := [2]int{si, fi}
		if _, dup := linked[link]; !dup {
			linked[link] = struct{}{}
			p.links = append(p.links, link)
		}
	}
	p.labels = graphRowLabels(p.specs)
	// Targets in the order of g.targets, then any other in name order.
	for _, t := range g.targets {
		if _, ok := p.files[t]; ok && !slices.Contains(p.targets, t) {
			p.targets = append(p.targets, t)
		}
	}
	var rest []string
	for t := range p.files {
		if !slices.Contains(p.targets, t) {
			rest = append(rest, t)
		}
	}
	slices.Sort(rest)
	p.targets = append(p.targets, rest...)
	return p
}

// renderGraphMermaid prints a Mermaid LR graph: one node per spec, one
// subgraph per target holding the files it writes, and one
//
//	S_<n> --> F_<n>
//
// link per file a spec produces. Node IDs are counters, so two names
// never share a node; labels keep the original text.
func renderGraphMermaid(w io.Writer, g graphData) error {
	p := newGraphPicture(g)
	var b strings.Builder
	b.WriteString("graph LR\n")
	for i, label := range p.labels {
		fmt.Fprintf(&b, "  S_%d[%q]\n", i, label)
	}
	for i, t := range p.targets {
		fmt.Fprintf(&b, "  subgraph T_%d[%q]\n", i, t)
		for _, path := range p.files[t] {
			fmt.Fprintf(&b, "    F_%d[%q]\n", p.fileIdx[graphFile{t, path}], path)
		}
		b.WriteString("  end\n")
	}
	for _, l := range p.links {
		fmt.Fprintf(&b, "  S_%d --> F_%d\n", l[0], l[1])
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// renderGraphDOT prints a graphviz directed graph. No external deps;
// just plain text the user can pipe to `dot`. Node IDs carry the kind
// (`spec:<kind>:<name>`) or the target (`file:<target>:<path>`), so a
// spec named like a target, or like another spec, stays its own node.
func renderGraphDOT(w io.Writer, g graphData) error {
	p := newGraphPicture(g)
	specID := func(i int) string { return "spec:" + p.specs[i].kind + ":" + p.specs[i].spec }
	fileIDs := make([]string, len(p.fileIdx))
	for f, i := range p.fileIdx {
		fileIDs[i] = "file:" + f.target + ":" + f.path
	}
	var b strings.Builder
	b.WriteString("digraph agnostic_ai {\n  rankdir=LR;\n")
	for i, label := range p.labels {
		fmt.Fprintf(&b, "  %q [label=%q];\n", specID(i), label)
	}
	for _, t := range p.targets {
		fmt.Fprintf(&b, "  subgraph %q {\n    label=%q;\n", "cluster_"+t, t)
		for _, path := range p.files[t] {
			fmt.Fprintf(&b, "    %q [label=%q];\n", fileIDs[p.fileIdx[graphFile{t, path}]], path)
		}
		b.WriteString("  }\n")
	}
	for _, l := range p.links {
		fmt.Fprintf(&b, "  %q -> %q;\n", specID(l[0]), fileIDs[l[1]])
	}
	b.WriteString("}\n")
	_, err := io.WriteString(w, b.String())
	return err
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
	for i, l := range labels {
		labels[i] = term.Printable(l)
	}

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
// Rows are the specs the filter keeps, sorted by name, then kind, so a
// spec no target emits shows a row of `-`. Columns keep the order of
// g.targets and hold the targets that emit something. When none does,
// every configured target gets a column.
func graphAxes(g graphData) (rows []graphRow, targets []string) {
	rowSet := make(map[graphRow]struct{})
	targetSet := make(map[string]struct{})
	for _, r := range g.rows {
		rowSet[r] = struct{}{}
	}
	for _, e := range g.edges {
		rowSet[graphRow{e.Spec, e.Kind}] = struct{}{}
		targetSet[e.Target] = struct{}{}
	}
	for r := range rowSet {
		rows = append(rows, r)
	}
	sortGraphRows(rows)
	if len(targetSet) == 0 {
		return rows, g.configured
	}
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
