package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

func newValidateCmd() *cobra.Command {
	var fix, userLevel bool
	cmd := &cobra.Command{
		Use:   "validate",
		Args:  cobra.NoArgs,
		Short: "Validate agnostic specs.",
		Long: "Parses every spec and reports problems. Exit code 1 when any " +
			"issue is reported, so a CI step can gate on it.",
		Example: `  # Parse every spec, list any issues (exit 1 if any)
  agnostic-ai validate

  # Reconcile autofixable issues in source spec files
  agnostic-ai validate --fix

  # Validate the user specs before sync --scope user writes them
  agnostic-ai validate --scope user`,
		RunE: func(cmd *cobra.Command, args []string) error {
			scope, err := loadCheckScope(userLevel)
			if err != nil {
				return err
			}
			b := scope.bundle
			entries := b.All()
			cmd.Printf("loaded %d entries.\n", len(entries))
			if !userLevel {
				reportNotes(cmd, missingSourceNotes("."))
				// A user or plugin skill is valid and invisible here.
				reportNotes(cmd, agentSkillTypos(b))
			}
			_, notes := splitOrphanIgnores(lintOrphanKinds(b, scope.targets, scope.support))
			reportNotes(cmd, notes)
			issues := scopeValidationIssues(scope)
			if len(entries) == 0 {
				reportIssues(cmd, issues)
				cmd.PrintErrln(scope.emptyHint())
				return issuesError(issues)
			}
			if !fix {
				reportIssues(cmd, issues)
				return issuesError(issues)
			}
			fixed, remaining, err := applyFixes(issues)
			if err != nil {
				return err
			}
			cmd.Printf("fixed %d issue%s.\n", fixed, plural(fixed))
			if len(remaining) > 0 {
				cmd.Printf("%d issue%s left (not autofixable):\n", len(remaining), plural(len(remaining)))
				for _, i := range remaining {
					cmd.Printf("    %s: %s\n", i.Path, i.Message)
				}
			}
			return issuesError(remaining)
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "Apply autofixable issues by rewriting source spec files")
	addScopeFlag(cmd, &userLevel, "Validate the user specs in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai) and its local/ layer, against the targets sync --scope user writes")
	return cmd
}

// scopeValidationIssues is every issue validate reports for scope: the
// scope-wide checks, then, when it holds specs, the per-entry ones.
func scopeValidationIssues(scope checkScope) []validationIssue {
	b := scope.bundle
	entries := b.All()
	var scopeIssues []validationIssue
	if scope.userLevel {
		scopeIssues = lintUserRules(b.Rules, scope.targets)
		if _, err := config.LoadHomeApprovals(scope.source); err != nil {
			scopeIssues = append(scopeIssues, validationIssue{Path: userConfigPaths(scope.source)[0], Field: "approvals", Message: err.Error()})
		}
		scopeIssues = append(scopeIssues, lintUserSettings(b.Settings, scope.targets)...)
	} else {
		scopeIssues = lintEntryPointFences(".", scope.cfg)
		scopeIssues = append(scopeIssues, approvalsValidationIssues(".")...)
		for _, conflict := range sharedRulesFileConflicts(scope.cfg, scope.bundle, scope.targets) {
			scopeIssues = append(scopeIssues, validationIssue{Path: config.ConfigFileName, Field: "rules-file", Message: conflict})
		}
		cfg := scope.cfg.WithAdditionalTargets(scope.targets...)
		entryFiles, _ := renderEntryPointFiles(cfg, b, cfg.Targets, "")
		var owners map[string][]string
		// Only a filesystem where case does not count stores two such
		// spellings as one file, so a case-sensitive one skips the render.
		if caseInsensitiveFS(".") {
			owners = renderedOwners(cfg, newTargetRenders(cfg, b), cfg.Targets)
		}
		if err := outputPathCollisions(".", cfg, owners, entryFiles, nil); err != nil {
			scopeIssues = append(scopeIssues, validationIssue{Path: config.ConfigFileName, Field: "outputs", Message: err.Error()})
		}
	}
	if len(entries) == 0 {
		return scopeIssues
	}
	issues := shadowedSpecIssues(b)
	issues = append(issues, lintEntries(entries)...)
	issues = append(issues, lintHookEvents(entries, scope.hookTargets)...)
	orphans, _ := splitOrphanIgnores(lintOrphanKinds(b, scope.targets, scope.support))
	issues = append(issues, orphans...)
	if !scope.userLevel {
		issues = append(issues, agentSkillClashes(scope.cfg, b, scope.targets)...)
		issues = append(issues, agentFileCredentialIssues(agentFileMCPs(b, scope.targets))...)
	}
	return append(issues, scopeIssues...)
}

// lintEntries scans loaded specs for validation problems that are specific
// to individual entries. Markdown specs intentionally do not require
// `name:` in frontmatter: the spec format documents the field as optional
// and the loader derives a stable name from the file path.
func lintEntries(entries []spec.Entry) []validationIssue {
	var out []validationIssue
	for _, e := range entries {
		if e.Kind == spec.KindSkill {
			out = append(out, skillCapabilityIssues([]spec.Entry{e})...)
			continue
		}
		if e.Kind == spec.KindAgent {
			out = append(out, agentCapabilityIssues([]spec.Entry{e})...)
			out = append(out, agentLimitIssues([]spec.Entry{e})...)
			continue
		}
		if e.Kind == spec.KindSettings {
			out = append(out, permissionCapabilityIssues([]spec.Entry{e})...)
			out = append(out, sessionRetentionIssues([]spec.Entry{e})...)
			out = append(out, voiceIssues([]spec.Entry{e})...)
			continue
		}
		if e.Kind == spec.KindHook {
			out = append(out, hookCommandIssues([]spec.Entry{e})...)
			continue
		}
		if e.Kind == spec.KindMCP {
			if field, value, ok := spec.NonJSONValue(e.Meta); ok {
				out = append(out, validationIssue{Path: e.Path, Field: field, Message: nonJSONValueMessage(e.Name, field, value), entry: e})
			}
			out = append(out, agentOnlyIssues([]spec.Entry{e})...)
			out = append(out, mcpRootsIssues([]spec.Entry{e})...)
			continue
		}
		if e.Kind != spec.KindRule {
			continue
		}
		issues := globsIssues(e)
		for _, key := range slices.Sorted(maps.Keys(issues)) {
			out = append(out, validationIssue{Path: e.Path, Field: key, Message: issues[key], entry: e})
		}
	}
	return out
}

func nonJSONValueMessage(server, field string, value any) string {
	return fmt.Sprintf("MCP server %q: %s is %v, which JSON cannot hold; sync fails on it, so write a number or a string", server, field, value)
}

// issuesError turns a non-empty issue list into the command's exit
// status. A reporting command that always exits 0 cannot gate a CI
// step: a project pinned 24 versions behind printed 23 invalid specs
// and stayed green for months (#617).
func issuesError(issues []validationIssue) error {
	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("%d spec issue%s found", len(issues), plural(len(issues)))
}

// reportIssues prints the issue list to the command's stdout. An empty
// list prints nothing so a clean validate run stays terse.
func reportIssues(cmd *cobra.Command, issues []validationIssue) {
	if len(issues) == 0 {
		return
	}
	cmd.Printf("%d issue%s found:\n", len(issues), plural(len(issues)))
	for _, i := range issues {
		marker := " "
		if i.Autofixable() {
			marker = "*"
		}
		cmd.Printf("  %s %s: %s\n", marker, i.Path, i.Message)
	}
	if slices.ContainsFunc(issues, validationIssue.Autofixable) {
		cmd.Printf("(* = autofixable; rerun with --fix)\n")
	}
}

// warnShadowedSpecs prints one warning per spec a same-layer peer replaced.
func warnShadowedSpecs(w io.Writer, b spec.Bundle) {
	for _, issue := range shadowedSpecIssues(b) {
		_, _ = fmt.Fprintf(w, "warning: %s: %s\n", issue.Path, issue.Message)
	}
}

// shadowedSpecIssues reports each spec a same-named peer in its layer
// replaced: the loader keeps the last one, so the other reaches no tool.
func shadowedSpecIssues(b spec.Bundle) []validationIssue {
	var out []validationIssue
	for _, e := range b.Shadowed {
		if e.Layer == layerNameBuiltin {
			continue
		}
		out = append(out, validationIssue{
			Path:    filepath.ToSlash(e.Path),
			Field:   "name",
			Message: fmt.Sprintf("duplicate %s name %q; %s wins and this spec reaches no tool", e.Kind, e.Name, filepath.ToSlash(e.ShadowedBy)),
			entry:   e,
		})
	}
	return out
}

// reportNotes prints findings that do not fail the run to stderr, so
// stdout keeps only the entry count and the issues.
func reportNotes(cmd *cobra.Command, notes []validationIssue) {
	for _, n := range notes {
		cmd.PrintErrf("note: %s: %s\n", n.Path, n.Message)
	}
}

// validationIssue is one problem flagged by the linter. A non-zero
// kind makes the issue autofixable; the kind enum decides which fix
// routine `--fix` will run.
type validationIssue struct {
	Path    string
	Field   string
	Message string
	kind    issueKind
	entry   spec.Entry
}

// Autofixable reports whether `validate --fix` knows how to repair the
// issue without further user input.
func (i validationIssue) Autofixable() bool {
	return i.kind != issueNone
}

type issueKind int

const (
	issueNone issueKind = iota
	issueMissingName
)

// lintHookEvents flags hook specs whose event, after each target's
// `x-<target>` override, no target the hook emits to knows. One target
// knowing it is enough, as sync writes it there and notes the others
// (e.g. claude's `Notification` is fine beside codex).
func lintHookEvents(entries []spec.Entry, targets []string) []validationIssue {
	var out []validationIssue
	for _, e := range entries {
		if e.Kind != spec.KindHook {
			continue
		}
		if spec.IsPortableHook(e.Meta) {
			out = append(out, portableHookIssues(e, targets)...)
			continue
		}
		event, _ := e.Meta["event"].(string)
		if event == "" {
			out = append(out, validationIssue{
				Path:    e.Path,
				Field:   "event",
				Message: "hook spec is missing required 'event:' field",
			})
			continue
		}
		scoped := hookTargetsFor(e, targets)
		allowed := unionEvents(scoped)
		if len(allowed) == 0 {
			continue // no hook-aware target enabled; the orphan-kind lint covers this
		}
		if knownHookEventFor(e, scoped) {
			continue
		}
		event = overriddenHookEvent(e, scoped, event)
		if target, canonical, ok := hookEventAlias(scoped, event); ok {
			out = append(out, validationIssue{
				Path:    e.Path,
				Field:   "event",
				Message: "hook event " + quote(event) + " is a " + target + " alias of " + quote(canonical) + "; use " + quote(canonical),
			})
			continue
		}
		if s := suggest.Name(event, sortedKeys(allowed)); s != "" {
			out = append(out, validationIssue{
				Path:    e.Path,
				Field:   "event",
				Message: fmt.Sprintf("unknown hook event %q (did you mean %s?)", event, s),
			})
			continue
		}
		out = append(out, validationIssue{
			Path:    e.Path,
			Field:   "event",
			Message: "unknown hook event " + quote(event) + " for targets " + commaList(scoped) + "; supported events: " + commaList(sortedKeys(allowed)),
		})
	}
	return out
}

// lintOrphanKinds reports each spec kind whose specs no enabled
// target consumes. Validation surfaces this once per kind, not per
// spec, so the message stays scannable.
func lintOrphanKinds(b spec.Bundle, targets []string, support kindSupport) []validationIssue {
	type kindCount struct {
		kind  spec.Kind
		count int
		path  string
	}
	counts := []kindCount{
		{spec.KindHook, len(b.Hooks), firstPath(b.Hooks)},
		{spec.KindMCP, len(b.MCPs), firstPath(b.MCPs)},
		{spec.KindCommand, len(b.Commands), firstPath(b.Commands)},
		{spec.KindSettings, len(b.Settings), firstPath(b.Settings)},
		{spec.KindReview, len(b.Reviews), firstPath(b.Reviews)},
		{spec.KindEnvironment, len(b.Environments), firstPath(b.Environments)},
		{spec.KindIgnore, len(b.Ignores), firstPath(b.Ignores)},
	}
	enabled := setOf(targets...)
	var out []validationIssue
	for _, kc := range counts {
		if kc.count == 0 {
			continue
		}
		if anyTargetSupports(kc.kind, enabled, support) {
			continue
		}
		supporters := sortedKeys(support[kc.kind])
		out = append(out, validationIssue{
			Path:    kc.path,
			Field:   string(kc.kind),
			Message: pluralize(kc.count, string(kc.kind)) + " configured but no enabled target supports " + kindPlural(kc.kind) + ". Enable one of: " + commaList(supporters),
		})
	}
	return out
}

// splitOrphanIgnores moves an ignore kind no target reads out of the
// failing issues: lint and sync accept it, so validate only notes it.
func splitOrphanIgnores(orphans []validationIssue) (issues, notes []validationIssue) {
	for _, o := range orphans {
		if o.Field == string(spec.KindIgnore) {
			notes = append(notes, o)
			continue
		}
		issues = append(issues, o)
	}
	return issues, notes
}

// hookEventAlias returns the first enabled target that accepts event as
// an alias, and the canonical event it stands for.
func hookEventAlias(targets []string, event string) (target, canonical string, ok bool) {
	for _, t := range targets {
		if canonical, ok := hookEventAliases[t][event]; ok {
			return t, canonical, true
		}
	}
	return "", "", false
}

func unionEvents(targets []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, t := range targets {
		for ev := range hookEventsByTarget[t] {
			out[ev] = struct{}{}
		}
	}
	return out
}

func anyTargetSupports(k spec.Kind, enabled map[string]struct{}, support kindSupport) bool {
	for t := range support[k] {
		if _, ok := enabled[t]; ok {
			return true
		}
	}
	return false
}

func firstPath(entries []spec.Entry) string {
	if len(entries) == 0 {
		return ""
	}
	return entries[0].Path
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortStrings(out)
	return out
}

func commaList(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	return strings.Join(items, ", ")
}

func quote(s string) string {
	return "\"" + s + "\""
}

func pluralize(n int, kind string) string {
	if n == 1 {
		return "1 " + kind + " spec"
	}
	return fmt.Sprintf("%d %s specs", n, kind)
}

// kindPlural returns the plural noun for a kind, leaving kinds that
// already end in "s" (e.g. "settings") unchanged so the message never
// reads "settingss".
func kindPlural(k spec.Kind) string {
	s := string(k)
	if strings.HasSuffix(s, "s") {
		return s
	}
	return s + "s"
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		j := i
		for j > 0 && s[j-1] > s[j] {
			s[j-1], s[j] = s[j], s[j-1]
			j--
		}
	}
}

// applyFixes runs the autofix routine for every issue whose kind is
// non-zero. Returns the count fixed and the remaining (non-autofixable)
// issues so the caller can report them.
func applyFixes(issues []validationIssue) (fixed int, remaining []validationIssue, err error) {
	for _, i := range issues {
		if !i.Autofixable() {
			remaining = append(remaining, i)
			continue
		}
		switch i.kind {
		case issueMissingName:
			if err := fixInjectName(i.entry); err != nil {
				return fixed, remaining, fmt.Errorf("%s: %w", i.Path, err)
			}
			fixed++
		default:
			remaining = append(remaining, i)
		}
	}
	return fixed, remaining, nil
}

// fixInjectName rewrites a markdown spec to include a `name:` key in
// its frontmatter, deriving the value from the file path. The rest of
// the frontmatter and the body are preserved byte-for-byte.
func fixInjectName(e spec.Entry) error {
	data, err := os.ReadFile(e.Path)
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}

	derived := derivedSpecName(e)
	if derived == "" {
		return fmt.Errorf("cannot derive name from %s", e.Path)
	}

	patched, err := injectFrontmatterName(data, derived)
	if err != nil {
		return err
	}
	return os.WriteFile(e.Path, patched, 0o644)
}

// derivedSpecName picks the name used to backfill missing frontmatter.
// Skills nest under `<skill>/SKILL.md` so the parent directory is the
// authoritative name; everything else uses the bare filename.
func derivedSpecName(e spec.Entry) string {
	if e.Kind == spec.KindSkill && filepath.Base(e.Path) == "SKILL.md" {
		return filepath.Base(filepath.Dir(e.Path))
	}
	base := filepath.Base(e.Path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// injectFrontmatterName parses the existing frontmatter (creating an
// empty block when none is present), sets `name`, and re-serializes
// the document. yaml.v3 round-trips comments and field order for
// existing keys; new keys land at the end of the block.
func injectFrontmatterName(data []byte, name string) ([]byte, error) {
	const delim = "---"
	yamlBytes, body, hadFrontmatter := splitFrontmatter(data)

	var node yaml.Node
	if hadFrontmatter && len(bytes.TrimSpace(yamlBytes)) > 0 {
		if err := yaml.Unmarshal(yamlBytes, &node); err != nil {
			return nil, fmt.Errorf("parse existing frontmatter: %w", err)
		}
	}
	if node.Kind == 0 {
		node = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if node.Kind != yaml.DocumentNode || len(node.Content) == 0 || node.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("frontmatter root must be a mapping")
	}
	mapping := node.Content[0]

	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"}
	valueNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}
	updated := false
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "name" {
			mapping.Content[i+1] = valueNode
			updated = true
			break
		}
	}
	if !updated {
		mapping.Content = append([]*yaml.Node{keyNode, valueNode}, mapping.Content...)
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&node); err != nil {
		return nil, fmt.Errorf("encode frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	out.WriteString(delim + "\n")
	out.Write(buf.Bytes())
	out.WriteString(delim + "\n")
	out.WriteString(body)
	return out.Bytes(), nil
}

// splitFrontmatter mirrors spec.splitFrontmatter but returns the raw
// frontmatter bytes (rather than parsed meta) so the writer can
// preserve the existing layout. hadFrontmatter is false when the file
// has no leading `---` block.
func splitFrontmatter(data []byte) (yamlBytes []byte, body string, hadFrontmatter bool) {
	const delim = "---"
	if !bytes.HasPrefix(data, []byte(delim)) {
		return nil, string(data), false
	}
	rest := data[len(delim):]
	before, after, ok := bytes.Cut(rest, []byte("\n"+delim))
	if !ok {
		return nil, string(data), false
	}
	yamlBytes = before
	body = string(bytes.TrimLeft(after, "\n"))
	return yamlBytes, body, true
}

// agentSkillClashes reports an agent and a skill of one name on a target
// that writes agents as skills, where both would write one folder.
func agentSkillClashes(cfg *config.Config, b spec.Bundle, targets []string) []validationIssue {
	var out []validationIssue
	for _, t := range targets {
		if !adapters.WritesAgentsAsSkills(cfg, t) {
			continue
		}
		skills := map[string]bool{}
		for _, sk := range b.Skills {
			if sk.EmitsTo(t) {
				skills[sk.Name] = true
			}
		}
		for _, a := range b.Agents {
			if a.EmitsTo(t) && skills[a.Name] {
				out = append(out, validationIssue{Path: a.Path, Field: "name", Message: fmt.Sprintf(
					"agent and skill %q both write the %s skill folder %q, since outputs.%s.agents is skill; rename one", a.Name, t, a.Name, t)})
			}
		}
	}
	return out
}
