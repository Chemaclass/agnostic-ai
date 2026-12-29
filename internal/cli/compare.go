package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// compareCoverage states what `compare` inspects, so a clean report is
// never read as "the whole project ports".
const compareCoverage = "agent and skill fields, rule scope/activation, hook configuration, MCP connection fields, and portable permissions; " +
	"commands, other settings, reviews, environments, and ignore files are not compared"

// compareCaveat keeps "preserved" from reading as a behavior guarantee.
const compareCaveat = "preserved means the field is written under the same key; it does not prove the tools behave the same or that a hook ran or an MCP server connects"

type compareStatus string

// partlyPrefix opens the reason of a translation that keeps only part of
// the field.
const partlyPrefix = "partly: "

const (
	// statusPreserved: the target writes the field under its own name.
	statusPreserved compareStatus = "preserved"
	// statusTranslated: the field changes the output, under another name
	// or location, or only partly survives.
	statusTranslated compareStatus = "translated"
	// statusUnsupported: the target has no home for the field or kind.
	statusUnsupported compareStatus = "unsupported"
	// statusExcluded: the spec does not reach the target at all.
	statusExcluded compareStatus = "excluded"
	// statusUnknown: the emission gives no evidence either way.
	statusUnknown compareStatus = "unknown"
)

// compareStatusLegend is the help's one line per status, in the order
// the statuses are declared.
var compareStatusLegend = []struct {
	status  compareStatus
	meaning string
}{
	{statusPreserved, "written under the same key with the same values"},
	{statusTranslated, "written under another key or file, with rewritten values, or only in part"},
	{statusUnsupported, "the target has no place for the field or the kind"},
	{statusExcluded, "the spec does not reach the target, or sets no value for it"},
	{statusUnknown, "the written files do not show either way"},
}

// compareStatusHelp renders compareStatusLegend for the command help.
func compareStatusHelp() string {
	var b strings.Builder
	b.WriteString("Each result is one of:\n")
	for _, l := range compareStatusLegend {
		fmt.Fprintf(&b, "  %-11s  %s\n", l.status, l.meaning)
	}
	return b.String()
}

// ruleActivationFields are the portable rule fields that decide where and
// when a rule loads. Other rule fields carry text, not activation.
var ruleActivationFields = map[string]bool{
	"scope": true, "paths": true, "globs": true, "alwaysApply": true,
}

// compareSkippedFields identify specs and route them.
var compareSkippedFields = map[string]bool{
	"name": true, "target": true, "targets": true, "target-exclude": true, "targets-exclude": true,
}

type compareResult struct {
	Target string        `json:"target"`
	Status compareStatus `json:"status"`
	Paths  []string      `json:"paths,omitempty"`
	Reason string        `json:"reason,omitempty"`
	Next   string        `json:"next,omitempty"`
	// authorOmitted marks a field the spec itself withholds from the
	// target. It is the author's choice, so it is no difference when the
	// other target carries the value it was given.
	authorOmitted bool
	// noTransportKey marks an MCP `type` result for a server the target
	// writes without any transport key.
	noTransportKey     bool
	permissionMeaning  string
	permissionComplete bool
}

type compareField struct {
	Field   string          `json:"field"`
	Differs bool            `json:"differs"`
	Results []compareResult `json:"results"`
}

type compareNote struct {
	Target string `json:"target"`
	Text   string `json:"text"`
}

type compareSpec struct {
	Kind    string         `json:"kind"`
	Name    string         `json:"name"`
	Path    string         `json:"path"`
	Builtin *builtinRef    `json:"builtin,omitempty"`
	Fields  []compareField `json:"fields"`
	Notes   []compareNote  `json:"notes,omitempty"`
}

// compareOutput is the JSON envelope for `compare --json`.
type compareOutput struct {
	Version     string        `json:"version"`
	Command     string        `json:"command"`
	Targets     []string      `json:"targets"`
	Coverage    string        `json:"coverage"`
	Caveat      string        `json:"caveat"`
	Specs       []compareSpec `json:"specs"`
	Fields      int           `json:"fields"`
	Differences int           `json:"differences"`
}

func newCompareCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "compare <target> <target>",
		Short: "Compare fields, rule activation, hooks, MCP connections, and permissions.",
		Long: "Emits agents, skills, rules with scope or activation fields, hooks, MCP servers, and portable permissions " +
			"to both targets in memory, then reports one result per field and target. " +
			"Uses the project's specs, output options, and x-<target> " +
			"overrides. Writes nothing.\n\n" +
			compareStatusHelp() + "\n" +
			"Coverage includes agent and skill fields, rule scope/activation, hook configuration, MCP connection fields, and portable permissions. " +
			"A preserved field is written under the same key; that does not " +
			"prove both tools behave the same, that a hook ran, or that an MCP server connects. " +
			"MCP values are not printed.",
		Example: `  # Before switching from Claude Code to Cursor
  agnostic-ai compare claude cursor

  # Machine-readable, for scripts
  agnostic-ai compare claude codex --json`,
		Args: cobra.ExactArgs(2),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) >= 2 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return adapters.Names(), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkCompareTargets(args); err != nil {
				return err
			}
			cfg, bundle, err := loadProjectFor(cmd, ".")
			if err != nil {
				return err
			}
			out, err := compareTargets(cfg, bundle, args)
			if err != nil {
				return err
			}
			if jsonOut {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(out)
			}
			writeCompareReport(cmd.OutOrStdout(), out)
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON for scripts.")
	addProjectOnlyScopeFlag(cmd, "`agnostic-ai sync --scope user --dry-run` previews user-level output")
	return cmd
}

// checkCompareTargets accepts exactly two distinct built-in targets.
// External adapters are refused: their behavior is not ours to report.
func checkCompareTargets(targets []string) error {
	for _, t := range targets {
		if _, ok := adapters.Get(t); !ok {
			if err := config.ClosedTargetError("", t, ""); err != nil {
				return err
			}
			return fmt.Errorf("unknown target %q: compare accepts built-in targets (%s)", t, strings.Join(adapters.Names(), ", "))
		}
	}
	if targets[0] == targets[1] {
		return fmt.Errorf("compare needs two different targets, got %q twice", targets[0])
	}
	return nil
}

// compareTargets builds the report. Unsupported fields are report data,
// so the on-unsupported policy is forced to warn: an `error` policy would
// otherwise turn the first gap into a failed command.
//
// Cross-target reader checks (sync's ValidateScopedRules) are skipped on
// purpose: they guard targets written side by side, and compare writes
// nothing. An invalid spec still fails, from inside the emission.
//
// Every field of every spec costs one emit per target, and each emit asks
// the prior-state hooks, so the state file is read once and held: read
// per emit, it made the command quadratic in the spec count.
func compareTargets(cfg *config.Config, b spec.Bundle, targets []string) (compareOutput, error) {
	return compareTargetsWithLedger(cfg, b, targets, projectLedger{})
}

func compareTargetsWithLedger(cfg *config.Config, b spec.Bundle, targets []string, prior adapters.PriorLedger) (compareOutput, error) {
	defer holdStateFile(".")()
	return compareEntriesAcross(cfg, b, targets, prior)
}

func compareEntriesAcross(cfg *config.Config, b spec.Bundle, targets []string, prior adapters.PriorLedger) (compareOutput, error) {
	view := *cfg
	view.OnUnsupported = "warn"

	out := compareOutput{
		Version: "1", Command: "compare", Targets: targets,
		Coverage: compareCoverage, Caveat: compareCaveat, Specs: []compareSpec{},
	}
	permissionBaselines := map[string]permissionCapture{}
	for _, e := range compareEntries(b) {
		if e.Kind != spec.KindSettings && !slices.ContainsFunc(targets, e.EmitsTo) {
			continue
		}
		fields := comparedFields(e, targets)
		if len(fields) == 0 {
			continue
		}
		ref := entrySourceRef(e)
		s := compareSpec{Kind: string(e.Kind), Name: e.Name, Path: ref.Path, Builtin: ref.Builtin}
		perTarget := make([]map[string]compareResult, len(targets))
		for i, t := range targets {
			var results map[string]compareResult
			var notes []compareNote
			var err error
			if e.Kind == spec.KindSettings {
				results, err = classifyPermissions(&view, b, e, fields, t, permissionBaselines, prior)
			} else {
				results, notes, err = classifyEntry(&view, b, e, fields, t, prior)
			}
			if err != nil {
				return compareOutput{}, adapters.TargetError(t, err)
			}
			perTarget[i] = results
			s.Notes = append(s.Notes, notes...)
		}
		for _, f := range fields {
			cf := compareField{Field: f}
			for i := range targets {
				cf.Results = append(cf.Results, perTarget[i][f])
			}
			cf.Differs = cf.Results[0].Status != cf.Results[1].Status &&
				!omittedAgainstCarried(cf.Results[0], cf.Results[1]) && !omittedAgainstCarried(cf.Results[1], cf.Results[0])
			if e.Kind == spec.KindMCP && f == "type" && mcpTransportUnstated(e, targets) &&
				(implicitTransportPair(cf.Results[0], cf.Results[1]) || implicitTransportPair(cf.Results[1], cf.Results[0])) {
				cf.Differs = false
			}
			if e.Kind == spec.KindSettings {
				cf.Differs = cf.Differs || cf.Results[0].permissionMeaning != cf.Results[1].permissionMeaning ||
					cf.Results[0].permissionComplete != cf.Results[1].permissionComplete
			}
			if cf.Differs {
				out.Differences++
			}
			out.Fields++
			s.Fields = append(s.Fields, cf)
		}
		out.Specs = append(out.Specs, s)
	}
	return out, nil
}

// carriesValue reports whether r shows the field's whole value in the
// target's output. A partial translation is a loss, so it does not count.
func carriesValue(r compareResult) bool {
	switch r.Status {
	case statusPreserved:
		return true
	case statusTranslated:
		return !strings.HasPrefix(r.Reason, partlyPrefix)
	}
	return false
}

// omittedAgainstCarried reports whether omitted is a field the spec
// withholds from its target while other carries the value it was given.
// Only then is the pair no difference: a target that loses its own value
// still counts.
func omittedAgainstCarried(omitted, other compareResult) bool {
	return omitted.authorOmitted && carriesValue(other)
}

// compareEntries keeps kind order and sorts each kind by source path.
func compareEntries(b spec.Bundle) []spec.Entry {
	byPath := func(es []spec.Entry) []spec.Entry {
		out := append([]spec.Entry(nil), es...)
		sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		return out
	}
	out := append(byPath(b.Agents), byPath(b.Skills)...)
	out = append(out, byPath(b.Rules)...)
	out = append(out, byPath(b.Hooks)...)
	out = append(out, byPath(b.MCPs)...)
	return append(out, byPath(b.Settings)...)
}

// comparedFields lists the fields to report for e in source order. A
// rule's directory-derived scope counts as its `scope` field.
func comparedFields(e spec.Entry, targets []string) []string {
	if e.Kind == spec.KindSettings {
		return comparedPermissionFields(e)
	}
	keys := append([]string(nil), e.MetaKeys...)
	var extra []string
	for k := range e.Meta {
		if !slices.Contains(keys, k) {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	keys = append(keys, extra...)

	if e.Kind == spec.KindMCP {
		return comparedMCPFields(e, keys, targets)
	}
	var out []string
	if e.Kind == spec.KindRule && e.Scope != "" {
		out = append(out, "scope")
	}
	for _, k := range keys {
		if _, ok := e.Meta[k]; !ok || strings.HasPrefix(k, "x-") || slices.Contains(out, k) {
			continue
		}
		switch e.Kind {
		case spec.KindAgent, spec.KindSkill:
			if !compareSkippedFields[k] {
				out = append(out, k)
			}
		case spec.KindRule:
			if ruleActivationFields[k] {
				out = append(out, k)
			}
		case spec.KindHook:
			if hookCompareFields[k] {
				out = append(out, k)
			}
		}
	}
	return out
}

// classifyEntry reports, for one target, what happens to each field of
// e. It emits e alone, then e minus one field at a time, and reads the
// difference together with the coverage notes the adapter raised. The
// adapters stay the only source of truth: no capability table here.
func classifyEntry(cfg *config.Config, b spec.Bundle, e spec.Entry, fields []string, target string, prior adapters.PriorLedger) (map[string]compareResult, []compareNote, error) {
	results := make(map[string]compareResult, len(fields))
	fill := func(r compareResult) {
		r.Target = target
		for _, f := range fields {
			results[f] = r
		}
	}
	src := filepath.ToSlash(e.Path)
	if !e.EmitsTo(target) {
		next := "edit target, targets, target-exclude, or targets-exclude in " + src
		if b := builtinForEntry(e); b != nil {
			next = "add a project " + string(e.Kind) + " named " + e.Name + " to change this, or remove " + b.Name + " from builtins in agnostic-ai.yaml"
		}
		fill(compareResult{
			Status: statusExcluded,
			Reason: "the spec's target filter skips " + target,
			Next:   next,
		})
		return results, nil, nil
	}
	adapter, _ := adapters.Get(target)
	base, notes, omitted, err := captureEntry(adapter, cfg, b, target, e, prior)
	if err != nil {
		if e.Kind == spec.KindMCP {
			return nil, nil, compareMCPError{path: src, err: err}
		}
		return nil, nil, err
	}
	if e.Kind == spec.KindMCP {
		return classifyMCPEntry(cfg, b, e, fields, target, adapter, base, notes, omitted, prior)
	}
	if e.Kind == spec.KindHook {
		if _, reason := e.NativeHook(target); reason != "" {
			fill(compareResult{Status: statusUnsupported, Reason: reason})
			return results, nil, nil
		}
	}
	if len(base) == 0 {
		fill(noOutputResult(notes, e.Kind, target))
		return results, nil, nil
	}
	var specNotes []compareNote
	for _, n := range notes {
		switch n.Shape {
		case adapters.NoteSurface:
			specNotes = append(specNotes, compareNote{Target: target, Text: fmt.Sprintf("not %s (%s)", n.Surface, n.Reason)})
		case adapters.NoteGap:
			specNotes = append(specNotes, compareNote{Target: target, Text: n.Reason})
		}
	}
	for _, f := range fields {
		r := compareResult{Target: target}
		if e.Kind == spec.KindHook {
			if direct, ok := compareHookField(e, f, target, base, notes); ok {
				results[f] = direct
				continue
			}
		}
		if adapters.TargetMapOmits(e.Meta, f, target) {
			r.Status, r.authorOmitted = statusExcluded, true
			r.Reason = "the spec sets no " + f + " for " + target
			if f == "model" && e.ModelTier != "" {
				r.Reason = "model tier " + e.ModelTier + " sets no model for " + target
			}
			results[f] = r
			continue
		}
		projection := withoutField(e, f, target)
		if e.Kind == spec.KindHook && f == "command" {
			projection = compareHookCommandVariant(e, target)
		}
		variant, _, _, err := captureEntry(adapter, cfg, b, target, projection, prior)
		if err != nil {
			r.Status = statusUnknown
			r.Reason = "cannot emit the spec without this field: " + err.Error()
			results[f] = r
			continue
		}
		changed, landed := fieldEffect(base, variant)
		note, noted := fieldNote(notes, f)
		keyed, verbatim := pathsWithKey(base, f, resolvedValue(e, f, target))
		if e.Kind == spec.KindHook {
			keyed, verbatim = hookChangedKeyPaths(base, variant, f, resolvedValue(e, f, target))
		}
		switch {
		case noted && !changed:
			r.Status, r.Reason = statusUnsupported, note
		case noted:
			r.Status, r.Paths, r.Reason = statusTranslated, landed, partlyPrefix+note
		case len(keyed) > 0 && verbatim:
			r.Status, r.Paths = statusPreserved, keyed
		case len(keyed) > 0:
			r.Status, r.Paths = statusTranslated, keyed
			r.Reason = "same key, rewritten values"
		case changed:
			r.Status, r.Paths = statusTranslated, landed
		default:
			// No output changed and the adapter raised no note: that is
			// no evidence of a loss. The value may be the target default.
			r.Status = statusUnknown
			r.Reason = "the output is the same without this field"
		}
		results[f] = r
	}
	return results, specNotes, nil
}

// noOutputResult explains a spec the target emits nothing for, from the
// notes the adapter raised while skipping it.
func noOutputResult(notes []adapters.Note, kind spec.Kind, target string) compareResult {
	for _, n := range notes {
		switch n.Shape {
		case adapters.NoteUnsupportedKind:
			return compareResult{Target: target, Status: statusUnsupported, Reason: fmt.Sprintf("%s has no native %s support", target, kind)}
		case adapters.NoteGap:
			r := compareResult{Target: target, Status: statusExcluded, Reason: n.Reason}
			if strings.HasPrefix(n.Reason, "outputs.") {
				r.Reason = "reaches " + target + " only via " + n.Reason
				r.Next = "set " + n.Reason + " in agnostic-ai.yaml"
			}
			return r
		}
	}
	return compareResult{Target: target, Status: statusUnknown, Reason: target + " writes no output for this spec and reports no reason"}
}

// captureEntry emits e alone the way `render` does, adapter output plus
// any entry-point rule block, and returns the notes raised meanwhile.
func captureEntry(a adapters.Adapter, cfg *config.Config, b spec.Bundle, target string, e spec.Entry, prior adapters.PriorLedger) ([]adapters.CapturedFile, []adapters.Note, bool, error) {
	single := singleEntryBundle(e).WithSharedOnlyKindsFrom(b)
	notes := adapters.NewNotes(io.Discard)
	sess := adapters.NewSession(notes)
	sess.SetPriorLedger(prior)
	files, err := captureEmitSession(sess, a, single, cfg)
	if err != nil {
		return nil, nil, false, err
	}
	if extra, ok := entryPointRuleFile(cfg, target, e, single); ok {
		files = append(files, extra)
	}
	return files, notes.DrainNotes(), notes.OmittedEntry(target, e.Kind, e.Name), nil
}

// withoutField returns a copy of e with field removed, both at the top
// level and from the target's own x-<target> override, so an override
// cannot keep the field alive in the variant.
func withoutField(e spec.Entry, field, target string) spec.Entry {
	meta := make(map[string]any, len(e.Meta))
	for k, v := range e.Meta {
		if k != field {
			meta[k] = v
		}
	}
	xKey := "x-" + target
	if override, ok := meta[xKey].(map[string]any); ok {
		trimmed := make(map[string]any, len(override))
		for k, v := range override {
			if k != field {
				trimmed[k] = v
			}
		}
		meta[xKey] = trimmed
	}
	e.Meta = meta
	var keys []string
	for _, k := range e.MetaKeys {
		if k != field {
			keys = append(keys, k)
		}
	}
	e.MetaKeys = keys
	if field == "scope" {
		e.Scope = ""
	}
	return e
}

// fieldNote returns the reason of the first field no-op note for field.
func fieldNote(notes []adapters.Note, field string) (string, bool) {
	for _, n := range notes {
		if n.Shape == adapters.NoteField && n.Field == field {
			return n.Reason, true
		}
	}
	// A note on one entry of a list field, such as `can: delete`, is a
	// note on the field when none covers the whole field.
	for _, n := range notes {
		if n.Shape == adapters.NoteField && strings.HasPrefix(n.Field, field+": ") {
			return n.Reason, true
		}
	}
	return "", false
}

// fieldEffect compares the capture with a field (base) to the capture
// without it (variant). It reports whether any output differs and lists,
// sorted, the base paths that carry the difference: where the field lands.
func fieldEffect(base, variant []adapters.CapturedFile) (bool, []string) {
	without := make(map[string]string, len(variant))
	for _, f := range variant {
		without[filepath.ToSlash(f.Path)] = f.Content
	}
	var landed []string
	for _, f := range base {
		p := filepath.ToSlash(f.Path)
		if other, ok := without[p]; !ok || other != f.Content {
			landed = append(landed, p)
		}
		delete(without, p)
	}
	slices.Sort(landed)
	return len(landed) > 0 || len(without) > 0, landed
}

// pathsWithKey lists, sorted, the captured files that declare field as a
// key: a YAML, TOML, or JSON key line, or a TOML table header. Markdown
// files are searched in their frontmatter only, so a body line that
// happens to start with the word never counts. verbatim reports whether
// every such file also spells out every scalar in value, so a key kept
// with rewritten values (tool names mapped to the target's own) does not
// pass as preserved.
func pathsWithKey(files []adapters.CapturedFile, field string, value any) (keyed []string, verbatim bool) {
	q := regexp.QuoteMeta(field)
	re := regexp.MustCompile(`(?m)^\s*(?:["']?` + q + `["']?\s*[:=]|\[` + q + `[\].])`)
	want := scalarStrings(value)
	verbatim = true
	for _, f := range files {
		content := f.Content
		if ext := filepath.Ext(f.Path); ext == ".md" || ext == ".mdc" {
			content = frontmatterBlock(content)
		}
		if !re.MatchString(content) {
			continue
		}
		keyed = append(keyed, filepath.ToSlash(f.Path))
		for _, w := range want {
			if !strings.Contains(content, w) {
				verbatim = false
			}
		}
	}
	slices.Sort(keyed)
	return keyed, verbatim
}

// scalarStrings spells out the scalars of a frontmatter value: the value
// itself, or each element of a list. Maps return nil: their layout varies
// too much per format to check by substring.
func scalarStrings(value any) []string {
	switch v := value.(type) {
	case nil, map[string]any:
		return nil
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, scalarStrings(x)...)
		}
		return out
	case []string:
		return v
	default:
		return []string{fmt.Sprint(v)}
	}
}

// resolvedValue returns field's value as target sees it: the target's
// x-<target> override when it sets the field, the top-level value
// otherwise.
func resolvedValue(e spec.Entry, field, target string) any {
	if override, ok := e.Meta["x-"+target].(map[string]any); ok {
		if v, ok := override[field]; ok {
			return v
		}
	}
	return e.Meta[field]
}

// frontmatterBlock returns the leading `---` delimited block of a
// Markdown document, or "" when there is none.
func frontmatterBlock(content string) string {
	if !strings.HasPrefix(content, "---\n") {
		return ""
	}
	end := strings.Index(content[4:], "\n---")
	if end < 0 {
		return ""
	}
	return content[4 : 4+end]
}

// writeCompareReport renders the human report: coverage boundary first,
// then one block per spec with each field's per-target result.
func writeCompareReport(w io.Writer, out compareOutput) {
	a, b := out.Targets[0], out.Targets[1]
	_, _ = fmt.Fprintf(w, "compare %s %s\n", a, b)
	_, _ = fmt.Fprintf(w, "coverage: %s\n", compareCoverage)
	_, _ = fmt.Fprintf(w, "note: %s\n", compareCaveat)
	if len(out.Specs) == 0 {
		_, _ = fmt.Fprintln(w, "\nno agents, skills, scoped rules, hooks, MCP servers, or portable permissions to compare")
		return
	}
	width := max(len(a), len(b))
	for _, s := range out.Specs {
		source := s.Path
		if s.Builtin != nil {
			source = s.Builtin.String()
		}
		_, _ = fmt.Fprintf(w, "\n%s %s  %s\n", s.Kind, term.Printable(s.Name), term.Printable(source))
		for _, f := range s.Fields {
			label := f.Field
			if f.Differs {
				label += " (differs)"
			}
			_, _ = fmt.Fprintf(w, "  %s\n", label)
			for _, r := range f.Results {
				detail := strings.Join(r.Paths, ", ")
				if r.Reason != "" {
					detail = strings.TrimSpace(strings.Join([]string{detail, r.Reason}, " "))
				}
				_, _ = fmt.Fprintf(w, "    %-*s  %-11s  %s\n", width, r.Target, r.Status, term.Printable(detail))
				if r.Next != "" {
					_, _ = fmt.Fprintf(w, "    %-*s  %-11s  next: %s\n", width, "", "", term.Printable(r.Next))
				}
			}
		}
		for _, n := range s.Notes {
			_, _ = fmt.Fprintf(w, "  note: %s: %s\n", n.Target, term.Printable(n.Text))
		}
	}
	verb := "differ"
	if out.Differences == 1 {
		verb = "differs"
	}
	_, _ = fmt.Fprintf(w, "\n%d of %d field%s %s between %s and %s\n", out.Differences, out.Fields, english.Plural(out.Fields), verb, a, b)
}
