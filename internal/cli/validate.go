package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

func newValidateCmd() *cobra.Command {
	var userLevel bool
	cmd := &cobra.Command{
		Use:   "validate",
		Args:  cobra.NoArgs,
		Short: "Validate agnostic specs.",
		Long: "Parses every spec and reports problems. Exit code 1 when any " +
			"issue is reported, so a CI step can gate on it.",
		Example: `  # Parse every spec, list any issues (exit 1 if any)
  agnostic-ai validate

  # Validate the user specs before sync --scope user writes them
  agnostic-ai validate --scope user`,
		RunE: func(cmd *cobra.Command, args []string) error {
			scope, err := loadCheckScope(userLevel)
			if err != nil {
				return err
			}
			b := scope.bundle
			entries := b.All()
			if !userLevel {
				reportNotes(cmd, missingSourceNotes("."))
				// A user or plugin skill is valid and invisible here.
				reportNotes(cmd, agentSkillTypos(b))
			}
			_, notes := splitOrphanIgnores(lintOrphanKinds(b, scope.targets, scope.support))
			reportNotes(cmd, notes)
			issues := scopeValidationIssues(scope)
			reportLoaded(cmd, len(entries), len(issues) == 0)
			reportIssues(cmd, issues)
			if len(entries) == 0 {
				cmd.PrintErrln(scope.emptyHint())
			}
			return issuesError(issues)
		},
	}
	addScopeFlag(cmd, &userLevel, "Validate the user specs in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai) and its local/ layer, against the targets sync --scope user writes")
	// --fix never had an issue to repair. It stays accepted, so a script
	// or a commit hook that passes it keeps running, and says so.
	cmd.Flags().Bool("fix", false, "")
	_ = cmd.Flags().MarkDeprecated("fix", "it never had an issue to repair, so it changes nothing; drop it")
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
	// Here, not in the command, so the web client's preview refuses the
	// same spec the command line does.
	issues = append(issues, unparsedFrontmatterIssues(entries)...)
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

// unparsedFrontmatterIssues reports each spec whose frontmatter never
// closes, which lint calls LINT006. Validate says it parses every spec,
// so a block that did not parse fails it too.
func unparsedFrontmatterIssues(entries []spec.Entry) []validationIssue {
	var out []validationIssue
	for _, f := range lintUnterminatedFrontmatter(entries) {
		if f.Severity != lintError {
			continue
		}
		out = append(out, validationIssue{Path: f.Path, Field: "frontmatter", Message: f.Message})
	}
	return out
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
// status. reportIssues already printed the count, so the error does not
// repeat it. A reporting command that always exits 0 cannot gate a CI
// step: a project pinned 24 versions behind printed 23 invalid specs
// and stayed green for months (#617).
func issuesError(issues []validationIssue) error {
	if len(issues) == 0 {
		return nil
	}
	return errors.New("validate failed")
}

// reportLoaded prints how many specs validate read, and the verdict when
// none has an issue, so a clean run is one line. --quiet drops the line.
func reportLoaded(cmd *cobra.Command, specs int, clean bool) {
	if verbosity < levelDefault {
		return
	}
	verdict := ""
	if clean {
		verdict = " ok."
	}
	cmd.Printf("loaded %d spec%s.%s\n", specs, plural(specs), verdict)
}

// reportIssues prints the issue list to the command's stdout. An empty
// list prints nothing: reportLoaded gives the verdict of a clean run.
func reportIssues(cmd *cobra.Command, issues []validationIssue) {
	if len(issues) == 0 {
		return
	}
	cmd.Printf("%d issue%s found:\n", len(issues), plural(len(issues)))
	for _, i := range issues {
		cmd.Printf("    %s: %s\n", i.Path, i.Message)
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

// validationIssue is one problem flagged by the linter.
type validationIssue struct {
	Path    string
	Field   string
	Message string
	entry   spec.Entry
}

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
			Message: "unknown hook event " + quote(event) + " for targets " + commaList(scoped) + "; supported events: " + supportedEventsHint(sortedKeys(allowed)),
		})
	}
	return out
}

// hookEventsShown caps the event names an unknown-event message lists.
// Three tools know 58 between them, which made one 900 character line.
const hookEventsShown = 5

// hookEventsFullList says how to print every supported event. It names
// no command: the message also prints for --scope user and in serve,
// where a fixed one would check something else. No docs page lists
// them all, so it names no URL either.
const hookEventsFullList = "rerun with -v for the full list"

// supportedEventsHint lists events. When there are more than fit one
// readable line it names the first few and how to see the rest, which
// --verbose prints in full.
func supportedEventsHint(events []string) string {
	if len(events) <= hookEventsShown || verbosity >= levelVerbose {
		return commaList(events)
	}
	return fmt.Sprintf("%s, +%d more (%s); or use on: for a portable event",
		commaList(events[:hookEventsShown]), len(events)-hookEventsShown, hookEventsFullList)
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
