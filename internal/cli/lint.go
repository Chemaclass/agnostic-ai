package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/external"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kimi"
	"github.com/chemaclass/agnostic-ai/internal/adapters/pi"
	"github.com/chemaclass/agnostic-ai/internal/adapters/zed"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// lintSeverity classifies the impact of a lint finding.
type lintSeverity int

const (
	lintWarn  lintSeverity = iota // non-zero exit only when --strict
	lintError                     // always non-zero exit
)

func (s lintSeverity) String() string {
	if s == lintError {
		return "error"
	}
	return "warn"
}

func (s lintSeverity) MarshalText() ([]byte, error) {
	return []byte(s.String()), nil
}

// lintFinding is one semantic issue reported by the linter.
type lintFinding struct {
	Code     string       `json:"code"`
	Severity lintSeverity `json:"severity"`
	Path     string       `json:"path"`
	Message  string       `json:"message"`
	// Line is the 1-based source line the finding is about, or 0 when
	// the check does not know it. Only the language server reads it.
	Line int `json:"-"`
}

func (f lintFinding) String() string {
	return fmt.Sprintf("%s [%s] %s: %s", f.Code, f.Severity, term.Printable(f.Path), term.PrintableLines(f.Message))
}

func newLintCmd() *cobra.Command {
	var strict, userLevel, asJSON, onlyFiles, neutralCapabilities bool
	cmd := &cobra.Command{
		Use:   "lint [--files <path>...]",
		Short: "Run semantic lint checks on source specs beyond schema validation.",
		Long: "Checks the quality of specs that already parse: empty and duplicate " +
			"specs, specs no enabled target reads, values a target cannot take, and " +
			"instructions over budget. Exit code 1 on an error finding, or on a warning " +
			"with --strict. validate checks that every spec parses and that hook events " +
			"exist, which lint does not, so run both. Each finding starts with a code: " +
			"`agnostic-ai explain <code>` prints its cause and fix, and " +
			"https://agnostic-ai.org/docs/cli-reference/lint-codes/ lists them all.",
		Example: `  # Lint all specs
  agnostic-ai lint

  # Treat warnings as errors (useful in CI)
  agnostic-ai lint --strict

  # Lint the user specs before sync --scope user writes them
  agnostic-ai lint --scope user

  # List finding codes in a script
  agnostic-ai lint --json | jq -r '.findings[].code'

  # Lint one spec, as an after-edit hook does
  agnostic-ai lint --files .agnostic-ai/skills/review/SKILL.md`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && !onlyFiles {
				return errs.Coded(errs.CodeFlagConflict, "lint takes paths only with --files")
			}
			if onlyFiles && userLevel {
				return errs.Coded(errs.CodeFlagConflict, "--files cannot be combined with --scope user")
			}
			// Checked here, before the guided upgrade can ask anything in
			// RunE. Paths read from stdin are checked once they are read.
			if onlyFiles && len(args) == 0 {
				return errs.Coded(errs.CodeFlagConflict, "--files needs at least one path; pass - to read them from stdin")
			}
			return checkLintFiles(slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "-" }))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if onlyFiles {
				files, err := lintFileArgs(cmd.InOrStdin(), args)
				if err != nil {
					return err
				}
				if len(files) == 0 {
					return errs.Coded(errs.CodeFlagConflict, "--files needs at least one path; pass - to read them from stdin")
				}
				if err := checkLintFiles(files); err != nil {
					return err
				}
				requirements := requirementsFor(cmd)
				findings, err := lintFindingsForFiles(files, requirements, outputFor(cmd))
				if err != nil {
					return err
				}
				if neutralCapabilities {
					scope, loadErr := loadCheckScopeWithRequirements(false, requirements, outputFor(cmd))
					if loadErr != nil {
						return loadErr
					}
					notes := lintNeutralCapabilities(scope.bundle)
					findings = append(findings, filterLintToFiles(notes, files)...)
				}
				if asJSON {
					return printLintJSON(cmd, "lint", findings, strict)
				}
				if len(findings) == 0 {
					if outputFor(cmd).Verbosity >= levelDefault {
						cmd.Printf("ok — %d file%s clean\n", len(files), english.Plural(len(files)))
					}
					return nil
				}
				printLintFindings(cmd, findings)
				return lintExitErr(findings, strict)
			}
			scope, err := loadCheckScopeWithRequirements(userLevel, requirementsFor(cmd), outputFor(cmd))
			if err != nil {
				return err
			}
			findings, err := lintScopeFindings(scope)
			if err != nil {
				return err
			}
			if neutralCapabilities {
				findings = append(findings, lintNeutralCapabilities(scope.bundle)...)
			}
			entries := scope.bundle.All()
			// A home or project with only AGNOSTIC_AI.md still loads it
			// every session, so its budget findings count without specs.
			empty := len(entries) == 0 && len(findings) == 0
			if empty {
				cmd.PrintErrln(scope.emptyHint())
			}
			if asJSON {
				return printLintJSON(cmd, "lint", findings, strict)
			}
			if empty {
				return nil
			}

			if len(findings) == 0 {
				if outputFor(cmd).Verbosity >= levelDefault {
					cmd.Printf("ok — %d spec%s clean\n", len(entries), english.Plural(len(entries)))
				}
				return nil
			}

			printLintFindings(cmd, findings)
			return lintExitErr(findings, strict)
		},
	}
	cmd.Flags().BoolVar(&neutralCapabilities, "suggest-capabilities", false, "Suggest neutral capability names for native tool aliases.")
	cmd.Flags().BoolVar(&strict, "strict", false, "Treat warnings as errors.")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print findings as JSON on stdout.")
	cmd.Flags().BoolVar(&onlyFiles, "files", false, "Report only findings on the paths given as arguments; - reads paths from stdin.")
	addScopeFlag(cmd, &userLevel, "Lint the user specs in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai) and its local/ layer, against the targets sync --scope user writes.")
	return cmd
}

// printLintFindings prints each finding and the count. --quiet drops the
// explain hint, which is advice and not part of the result.
func printLintFindings(cmd *cobra.Command, findings []lintFinding) {
	for _, f := range findings {
		cmd.Printf("%s\n", f)
	}
	errorCount, warnCount := countSeverity(findings, lintError), countSeverity(findings, lintWarn)
	cmd.Printf("\n%d finding%s: %d error%s, %d warning%s\n",
		len(findings), english.Plural(len(findings)), errorCount, english.Plural(errorCount), warnCount, english.Plural(warnCount))
	if outputFor(cmd).Verbosity >= levelDefault {
		cmd.Printf("Run `agnostic-ai explain %s` for a code's cause and fix.\n", findings[0].Code)
	}
}

// lintFileArgs expands a `-` argument to the paths stdin lists, one per
// line, so a hook can pipe `hook paths` in without word splitting.
// checkLintFiles refuses a --files path that cannot be read.
func checkLintFiles(files []string) error {
	for _, f := range files {
		if _, err := os.Stat(f); err != nil {
			return fmt.Errorf("--files: %w", err)
		}
	}
	return nil
}

func lintFileArgs(stdin io.Reader, args []string) ([]string, error) {
	var files []string
	for _, a := range args {
		if a != "-" {
			files = append(files, a)
			continue
		}
		raw, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if line = strings.TrimRight(line, "\r"); line != "" {
				files = append(files, line)
			}
		}
	}
	return files, nil
}

// lintJSONOutput is the --json schema of `lint`. Findings share their
// shape with the lint list of `doctor --json`.
type lintJSONOutput struct {
	Version  string        `json:"version"`
	Command  string        `json:"command"`
	Findings []lintFinding `json:"findings"`
}

func printLintJSON(cmd *cobra.Command, command string, findings []lintFinding, strict bool) error {
	if findings == nil {
		findings = []lintFinding{}
	}
	if err := writeIndentedJSON(cmd, lintJSONOutput{Version: "1", Command: command, Findings: slashLintPaths(findings)}); err != nil {
		return err
	}
	return lintExitErr(findings, strict)
}

// lintExitErr fails on any error finding, and on a warning with strict.
// Its text names the findings that failed the run, which the count
// printed above it does not say.
func lintExitErr(findings []lintFinding, strict bool) error {
	errorCount, warnCount := countSeverity(findings, lintError), 0
	if strict {
		warnCount = countSeverity(findings, lintWarn)
	}
	errorText := fmt.Sprintf("%d error%s", errorCount, english.Plural(errorCount))
	warnText := fmt.Sprintf("%d warning%s (--strict)", warnCount, english.Plural(warnCount))
	switch {
	case errorCount > 0 && warnCount > 0:
		return errors.New("lint failed on " + errorText + " and " + warnText)
	case errorCount > 0:
		return errors.New("lint failed on " + errorText)
	case warnCount > 0:
		return errors.New("lint failed on " + warnText)
	}
	return nil
}

// lintScopeFindings is every finding `lint` reports for a scope. doctor
// reads the same set, so it cannot pass while lint has findings.
func lintScopeFindings(scope checkScope) ([]lintFinding, error) {
	findings, _, err := lintScopeReport(scope)
	return findings, err
}

// lintScopeReport is lintScopeFindings plus the number of coverage notes
// coverage.accept matched, which doctor reports from the same emission.
func lintScopeReport(scope checkScope) ([]lintFinding, int, error) {
	if !scope.userLevel {
		defer holdCaptureState(priorStateFile())()
	}
	return collectLintScopeReport(scope)
}

func collectLintScopeReport(scope checkScope) ([]lintFinding, int, error) {
	budget, err := lintBudgetFindings(scope)
	if err != nil {
		return nil, 0, err
	}
	findings := collectLintFindings(scope.targets, scope.support, scope.bundle)
	if scope.userLevel {
		findings = slices.DeleteFunc(findings, func(f lintFinding) bool { return f.Code == "LINT038" })
		findings = append(findings, lintUserRuleFindings(scope.bundle.Rules, scope.targets)...)
		findings = append(findings, lintUserSettingsFindings(scope.bundle.Settings, scope.targets)...)
		for _, e := range scope.bundle.MCPs {
			if _, declared := e.Meta[spec.MCPCommandCandidatesField]; !declared {
				continue
			}
			if slices.ContainsFunc(findings, func(f lintFinding) bool { return f.Path == e.Path && f.Code == "LINT071" }) {
				continue
			}
			findings = append(findings, lintFinding{Code: "LINT071", Severity: lintError, Path: e.Path, Message: "`command-candidates` applies to project specs. Set `command` for user sync."})
		}
	}
	findings = append(findings, budget...)
	findings = append(findings, lintGitignoreCommitTargets(scope.cfg, gitignoreCommitSource("."))...)
	unmanagedPath, targetsPath := unmanagedSource("."), targetsSource(".")
	if scope.userLevel {
		unmanagedPath = userConfigPaths(scope.source)[0]
		targetsPath = unmanagedPath
	}
	findings = append(findings, lintUnmanagedDoubleStar(scope.cfg, unmanagedPath)...)
	findings = append(findings, lintClosingTargets(scope.cfg, targetsPath)...)
	accepted := 0
	if !scope.userLevel {
		nulls, err := lintLocalNulls()
		if err != nil {
			return nil, 0, err
		}
		findings = append(findings, nulls...)
		findings = append(findings, lintLocalOutsideFolders()...)
		permissions, err := lintCodexPermissions(scope.targets, scope.cfg, scope.bundle)
		if err != nil {
			return nil, 0, err
		}
		findings = append(findings, permissions...)
		coverage := matchCoverageAccept(scope.cfg, scope.bundle, scope.targets)
		findings = append(findings, lintCoverageAccept(coverage)...)
		accepted = coverage.accepted
		findings = append(findings, lintProtectedPaths(scope)...)
		findings = append(findings, lintKiroAgentResources(scope.cfg, scope.targets, scope.bundle)...)
		findings = append(findings, lintPortableHookForms(scope.migrationScope(), scope.cfg, scope.bundle)...)
		memory, err := lintMemory(projectMemoryReaders(scope.cfg, scope.bundle))
		if err != nil {
			return nil, 0, err
		}
		findings = append(findings, memory...)
		overlays, err := lintUnreadOverlays(".")
		if err != nil {
			return nil, 0, err
		}
		findings = append(findings, overlays...)
		findings = append(findings, lintUnreadSpecFolders(".", scope.cfg)...)
		findings = append(findings, lintProjectApprovals(".", os.Getenv)...)
		findings = append(findings, lintLinkedFiles(scope.cfg, scope.targets, scope.bundle)...)
	}
	findings = append(findings, lintGeminiAgentNames(scope.targets, scope.bundle)...)
	findings = append(findings, lintGeminiHookVariables(scope.cfg, scope.targets, scope.bundle)...)
	findings = append(findings, lintCursorHookEvents(scope.cfg, scope.bundle.Hooks, scope.targets)...)
	findings = append(findings, lintCodexMCPEnvironment(scope.targets, scope.bundle)...)
	findings = append(findings, lintMCPTimeoutSeconds(scope.targets, scope.bundle)...)
	configPath := config.ConfigFileName
	if scope.userLevel {
		configPath = userConfigPaths(scope.source)[0]
	}
	findings = append(findings, lintModels(scope.models, configPath, scope.targets, scope.support, scope.bundle)...)
	findings = append(findings, lintTargetRefusals(scope.cfg, scope.targets, scope.bundle, configPath)...)
	outputPaths := []string{configPath, config.LocalOverrideFileName}
	if scope.userLevel {
		outputPaths = userConfigPaths(scope.source)
	}
	findings = append(findings, lintRulesModes(scope.cfg, outputPaths)...)
	findings = append(findings, lintRulesFiles(scope.cfg, outputPaths)...)
	if !scope.userLevel {
		findings = append(findings, lintSharedRulesFiles(scope.cfg, scope.bundle, scope.targets, outputPaths)...)
	}
	return withoutBuiltinFindings(findings, scope.bundle), accepted, nil
}

// collectLintFindings runs every rule against a loaded bundle. Both `lint`
// and the LSP call it so the two cannot report different sets: before this
// existed the LSP silently lacked the newest rule.
func collectLintFindings(targets []string, support kindSupport, b spec.Bundle) []lintFinding {
	authored := b
	authored.MCPs = b.AuthoredMCPs()
	entries := authored.All()

	// Shadowed entries lost a same-layer name clash and reach no target.
	// They are absent from All(), so LINT003 only sees the clash when they
	// are folded back in (#582).
	withShadowed := make([]spec.Entry, 0, len(entries)+len(b.Shadowed))
	withShadowed = append(withShadowed, entries...)
	withShadowed = append(withShadowed, b.Shadowed...)

	var findings []lintFinding
	findings = append(findings, lintEmptySpecs(entries)...)
	findings = append(findings, lintTodoDescriptions(entries)...)
	findings = append(findings, lintWrongKindFields(entries)...)
	findings = append(findings, lintDuplicateNames(withShadowed)...)
	findings = append(findings, lintDeadSpecs(entries, targets, support)...)
	findings = append(findings, lintHookMatcherMisuse(b.Hooks)...)
	findings = append(findings, lintObjectMatcher(targets, support, b.Hooks)...)
	findings = append(findings, lintPortableHooks(b.Hooks, targets)...)
	findings = append(findings, lintAgentCapabilities(b.Agents, b.Settings)...)
	findings = append(findings, lintAgentLimits(b.Agents)...)
	findings = append(findings, lintHookCommands(b.Hooks)...)
	for _, issue := range skillCapabilityIssues(b.Skills) {
		findings = append(findings, lintFinding{Code: "LINT036", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	findings = append(findings, lintUnterminatedFrontmatter(entries)...)
	findings = append(findings, lintDuplicateKeys(entries)...)
	findings = append(findings, lintNearMissKeys(entries, targets)...)
	findings = append(findings, lintAgentDescriptions(entries, targets)...)
	findings = append(findings, lintMCPMissingRequiredField(b.MCPs, targets...)...)
	for _, issue := range b.MCPCommandCandidateIssues {
		findings = append(findings, lintFinding{Code: "LINT071", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	findings = append(findings, lintMCPNonJSONValues(authored.MCPs)...)
	for _, issue := range mcpRootsIssues(authored.MCPs) {
		findings = append(findings, lintFinding{Code: "LINT060", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	findings = append(findings, lintMCPToolRefs(targets, support, b.MCPs)...)
	findings = append(findings, lintMCPLiterals(authored.MCPs)...)
	findings = append(findings, lintAgentFileCredentials(b, targets)...)
	findings = append(findings, lintMCPCredentials(withoutEntries(b.MCPs, agentFileMCPs(b, targets)))...)
	findings = append(findings, lintEnvironmentRequirements(b.Environments)...)
	findings = append(findings, lintDevCommands(b.Environments, targets)...)
	findings = append(findings, lintCopilotSetupSteps(targets, b)...)
	findings = append(findings, lintSkillScopeKey(b.Skills)...)
	findings = append(findings, lintClaudeBodySyntax(b, targets, support)...)
	findings = append(findings, lintClaudeRefusedNames(b, targets)...)
	findings = append(findings, lintRuleFolderScope(b.Rules)...)
	findings = append(findings, lintMidWildcard(b.Settings)...)
	findings = append(findings, lintBareCapabilities(b.Settings, targets)...)
	for _, issue := range sessionRetentionIssues(b.Settings) {
		findings = append(findings, lintFinding{Code: "LINT045", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	for _, issue := range voiceIssues(b.Settings) {
		findings = append(findings, lintFinding{Code: "LINT054", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	findings = append(findings, lintMalformedGlobs(b.Rules)...)
	findings = append(findings, lintNativeSpecPaths(b)...)
	findings = append(findings, lintSpecRefs(targets, support, b)...)
	return withoutBuiltinFindings(findings, b)
}

// lintEmptySpecs flags specs with no body and no description (LINT001,
// warn). Settings, environment, and hook specs are fields alone, so they
// never have either; a hook with nothing to run is LINT052.
func lintEmptySpecs(entries []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, e := range entries {
		if e.Kind == spec.KindSettings || e.Kind == spec.KindEnvironment || e.Kind == spec.KindHook || hasHandler(e) {
			continue
		}
		body := strings.TrimSpace(e.Body)
		desc, _ := e.Meta["description"].(string)
		if body == "" && strings.TrimSpace(desc) == "" {
			out = append(out, lintFinding{
				Code:     "LINT001",
				Severity: lintWarn,
				Path:     e.Path,
				Message:  "empty spec — no body and no description",
			})
		}
	}
	return out
}

// hasHandler reports whether an MCP spec names what it runs or
// connects to. Its YAML fields are its content, so no body or
// description makes it empty.
func hasHandler(e spec.Entry) bool {
	if e.Kind != spec.KindMCP {
		return false
	}
	if kimi.IsPartialMCPOverride(e) {
		return true
	}
	for _, k := range []string{"command", spec.MCPCommandCandidatesField, "prompt", "server", "tool", "url", "agent"} {
		if v, ok := e.Meta[k]; ok && v != nil && v != "" {
			return true
		}
	}
	return false
}

// lintDuplicateNames flags two or more specs of the same kind sharing the
// same name, which causes later specs to silently overwrite earlier ones
// during layered loading (LINT003, error).
func lintDuplicateNames(entries []spec.Entry) []lintFinding {
	type key struct {
		kind spec.Kind
		name string
	}
	seen := map[key]string{} // key → first path
	var out []lintFinding
	for _, e := range entries {
		if e.Name == "" {
			continue // missing-name is reported by validate
		}
		k := key{e.Kind, e.Name}
		if prior, ok := seen[k]; ok {
			message := fmt.Sprintf(
				"duplicate %s name %q — also defined in %s; later spec shadows earlier one",
				e.Kind, e.Name, prior,
			)
			// The loader dropped this one, so say which file won, in
			// the words validate and sync use.
			if e.ShadowedBy != "" {
				message = shadowedSpecMessage(e)
			}
			out = append(out, lintFinding{Code: "LINT003", Severity: lintError, Path: e.Path, Message: message})
		} else {
			seen[k] = e.Path
		}
	}
	return out
}

// lintDeadSpecs flags individual specs whose kind is not supported by any
// enabled target (LINT004, warn), one finding per spec so the user can act
// on each file. validate reports the same specs (deadSpecIssues).
func lintDeadSpecs(entries []spec.Entry, targets []string, support kindSupport) []lintFinding {
	var out []lintFinding
	for _, e := range deadSpecs(entries, targets, support) {
		out = append(out, lintFinding{Code: "LINT004", Severity: lintWarn, Path: e.Path, Message: deadSpecMessage(e, support)})
	}
	return out
}

// deadSpecs returns the specs no enabled target reads. lint, validate and
// the web client all ask it, so they cannot disagree. It asks about the
// bundle sync hands each target (syncHandsTo), so a spec scoped away from
// a target, or a portable hook it maps to no event, does not count as
// read there. A built-in target reads what the support table says. An
// external adapter declares nothing, so a spec it is handed is not known
// to be unread and is left out, but only when its adapter resolves as
// sync resolves it (adapters.Resolve): sync skips a target it cannot.
func deadSpecs(entries []spec.Entry, targets []string, support kindSupport) []spec.Entry {
	resolved := map[string]bool{}
	for _, target := range targets {
		if _, builtin := adapters.Get(target); !builtin {
			_, err := adapters.Resolve(target)
			resolved[target] = err == nil
		}
	}
	var out []spec.Entry
	for _, e := range entries {
		read := slices.ContainsFunc(targets, func(target string) bool {
			if !syncHandsTo(e, target) {
				return false
			}
			if _, builtin := adapters.Get(target); !builtin {
				return resolved[target] && external.Receives(e.Kind)
			}
			_, supports := support[e.Kind][target]
			return supports
		})
		if !read {
			out = append(out, e)
		}
	}
	return out
}

func deadSpecMessage(e spec.Entry, support kindSupport) string {
	return fmt.Sprintf("%s spec not consumed by any enabled target; targets that support %s: %s",
		e.Kind, kindPlural(e.Kind), commaList(sortedKeys(support[e.Kind])))
}

// lintHookMatcherMisuse flags hook specs whose event does not consume a
// matcher but still set one. The matcher is silently ignored by the native
// CLI, so the spec author likely intended a different event or should drop
// the matcher (LINT005, warn).
func lintHookMatcherMisuse(hooks []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		matcher, _ := h.Meta["matcher"].(string)
		if event == "" || matcher == "" {
			continue
		}
		if _, ok := matcherAcceptingEvents[event]; ok {
			continue
		}
		out = append(out, lintFinding{
			Code:     "LINT005",
			Severity: lintWarn,
			Path:     h.Path,
			Message: fmt.Sprintf(
				"matcher %q set but event %q does not consume a matcher; drop the matcher or use a tool-call event (e.g. PreToolUse, PostToolUse)",
				matcher, event,
			),
		})
	}
	return out
}

// lintUnterminatedFrontmatter reports an unclosed block or a preserved
// opening block that is not a YAML mapping.
func lintUnterminatedFrontmatter(entries []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, e := range entries {
		if e.OpeningBlockKept {
			out = append(out, lintFinding{
				Code: "LINT056", Severity: lintWarn, Path: e.Path,
				Message: "opening `---` block is not a YAML mapping; sync keeps it as Markdown body text",
			})
		}
		// A local spec that extends a shared one is one entry from two
		// files, and its merged fields say nothing about either header.
		// A kept block in the local file does not clear the shared one.
		for src := &e; src != nil; src = src.Base {
			if !src.UnclosedFrontmatter {
				continue
			}
			out = append(out, lintFinding{
				Code:     "LINT006",
				Severity: lintError,
				Path:     src.Path,
				Message:  "frontmatter opens with `---` but is never closed; add the closing `---` or the block is emitted as body text",
			})
		}
	}
	return out
}

// lintMCPNonJSONValues flags an MCP spec value JSON cannot hold, such as
// a YAML .nan (LINT027, error). Sync fails on it; validate reports it too.
func lintMCPNonJSONValues(mcps []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, e := range mcps {
		if field, value, ok := spec.NonJSONValue(e.Meta); ok {
			out = append(out, lintFinding{Code: "LINT027", Severity: lintError, Path: e.Path, Message: nonJSONValueMessage(e.Name, field, value)})
		}
	}
	return out
}

func lintMCPMissingRequiredField(mcps []spec.Entry, targets ...string) []lintFinding {
	if len(targets) == 0 {
		for _, target := range importer.AllTargets {
			targets = append(targets, target.Name)
		}
	}
	var out []lintFinding
	for _, e := range mcps {
		if _, hasCandidates := e.Meta[spec.MCPCommandCandidatesField]; hasCandidates {
			continue
		}
		// Every MCP builder drops a nameless entry before it reads the
		// transport, so there is no missing field to report. A spec
		// loaded from a file always has one, derived from the filename.
		if e.Name == "" {
			continue
		}
		if pi.IsControlOnlyMCP(e) && onlyPiMCP(e, targets) {
			continue
		}
		if zed.IsExtensionMCP(e) && e.EmitsTo("zed") && slices.Contains(targets, "zed") &&
			len(mcpReadersBesides(e, targets, "zed")) == 0 {
			continue
		}
		var partialOthers []string
		if kimi.IsPartialMCPOverride(e) {
			partialOthers = mcpReadersBesides(e, targets, "kimi")
			if len(partialOthers) == 0 {
				continue
			}
		}
		transport, _ := e.Meta["type"].(string)
		if transport == "" {
			transport = "stdio"
		}
		switch transport {
		case "local":
			transport = "stdio"
		case "streamable-http", "remote":
			transport = "http"
		}
		field, verb := "url", "connect to"
		if transport == "stdio" {
			field, verb = "command", "start"
		} else if !remoteMCPTransports[transport] {
			out = append(out, lintFinding{
				Code:     "LINT008",
				Severity: lintError,
				Path:     e.Path,
				Message: fmt.Sprintf(
					"MCP server %q has unknown `type: %s`, so targets write no working server for it; use stdio, http, sse, or ws",
					e.Name, transport,
				),
			})
			continue
		}
		if value, _ := e.Meta[field].(string); value != "" {
			continue
		}
		if field == "command" {
			accepted, skipped := mcpCommandListTargets(e, targets)
			if accepted {
				if len(skipped) > 0 {
					severity := lintWarn
					// Pi refuses a server without a text command or URL.
					if slices.Contains(skipped, "pi") {
						severity = lintError
					}
					out = append(out, lintFinding{
						Code:     "LINT008",
						Severity: severity,
						Path:     e.Path,
						Message: fmt.Sprintf(
							"MCP server %q uses a list for `command:`. %s cannot use the list. Write the program as text and its arguments under `args:` to use it on those targets",
							e.Name, strings.Join(skipped, ", "),
						),
					})
				}
				continue
			}
		}
		if kind := wrongValueKind(e.Meta[field]); kind != "" && kind != "empty" {
			fix := "write it as text"
			if field == "command" && kind == "a list" {
				fix = "write the program as text and its arguments under `args:`"
			}
			out = append(out, lintFinding{
				Code:     "LINT008",
				Severity: lintError,
				Path:     e.Path,
				Message: fmt.Sprintf(
					"%s MCP server %q has `%s:` set to %s, so no target can %s it; %s",
					transport, e.Name, field, kind, verb, fix,
				),
			})
			continue
		}
		if url, _ := e.Meta["url"].(string); field == "command" && url != "" && e.Meta["type"] == nil {
			out = append(out, lintFinding{
				Code:     "LINT008",
				Severity: lintError,
				Path:     e.Path,
				Message: fmt.Sprintf(
					"MCP server %q has a `url:` and no `type:`, which reads as a stdio server with no command, so most targets write nothing for it; add `type: http`, `sse` or `ws`",
					e.Name,
				),
			})
			continue
		}
		if len(partialOthers) > 0 {
			out = append(out, lintFinding{
				Code:     "LINT008",
				Severity: lintError,
				Path:     e.Path,
				Message: fmt.Sprintf(
					"MCP server %q has no `%s:`, so %s cannot %s it; only kimi reads it as a partial override of a user server. Add `%s:`, or set `targets: [kimi]`",
					e.Name, field, strings.Join(partialOthers, ", "), verb, field,
				),
			})
			continue
		}
		out = append(out, lintFinding{
			Code:     "LINT008",
			Severity: lintError,
			Path:     e.Path,
			Message: fmt.Sprintf(
				"%s MCP server %q has no `%s:`, so no target can %s it; add `%s:` or drop the spec",
				transport, e.Name, field, verb, field,
			),
		})
	}
	return out
}

func mcpCommandListTargets(entry spec.Entry, targets []string) (accepted bool, skipped []string) {
	words, _ := entry.Meta["command"].([]any)
	if len(words) == 0 {
		return false, nil
	}
	for i, word := range words {
		text, ok := word.(string)
		if !ok || i == 0 && strings.TrimSpace(text) == "" {
			return false, nil
		}
	}
	for _, target := range targets {
		if _, ok := targetsSupportingKind[spec.KindMCP][target]; !ok || !entry.EmitsTo(target) {
			continue
		}
		if adapters.AcceptsMCPCommandList(target) {
			accepted = true
		} else {
			skipped = append(skipped, target)
		}
	}
	slices.Sort(skipped)
	return accepted, slices.Compact(skipped)
}

// mcpReadersBesides lists the selected targets, other than target, that
// read the MCP spec.
func mcpReadersBesides(entry spec.Entry, targets []string, target string) []string {
	var others []string
	for _, t := range targets {
		if t == target || !entry.EmitsTo(t) {
			continue
		}
		if _, ok := targetsSupportingKind[spec.KindMCP][t]; ok {
			others = append(others, t)
		}
	}
	slices.Sort(others)
	return slices.Compact(others)
}

func onlyPiMCP(entry spec.Entry, targets []string) bool {
	reachesPi := false
	for _, target := range targets {
		if !entry.EmitsTo(target) {
			continue
		}
		if target != "pi" {
			return false
		}
		reachesPi = true
	}
	return reachesPi
}

// remoteMCPTransports is the set of transports the spec format documents
// as carrying `url`. A transport outside it (and outside stdio) is
// unknown, and LINT008 reports it.
var remoteMCPTransports = map[string]bool{"http": true, "sse": true, "ws": true}

// midWildcardMessages are the LINT009 messages per list. In `allow`, a
// wildcard mid-command also matches options inserted at that spot, so
// `Bash(git * main)` approves `git push --force main`; Claude Code warns
// on the same shape at startup and the translating targets widen it
// silently. In `deny`, Claude Code matches that `*` literally, so the
// rule blocks nothing. Ask is skipped because widening it only prompts
// more.
var midWildcardMessages = map[string]string{
	"allow": "allow rule %q has a `*` before the end of the command, so it also approves any options inserted there; write the exact value or put `*` only at the end",
	"deny":  "deny rule %q has a `*` before the end of the command, which Claude Code matches literally there, so the rule blocks nothing; write the exact value or put `*` only at the end",
}

// lintMidWildcard flags an allowed or denied `Bash(...)` rule with a `*`
// anywhere but the end (LINT009, warn).
func lintMidWildcard(settings []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, e := range settings {
		perms, _ := e.Meta["permissions"].(map[string]any)
		// Sync writes x-claude.permissions into the same settings file.
		override, _ := e.Meta["x-claude"].(map[string]any)
		native, _ := override["permissions"].(map[string]any)
		for _, list := range []string{"allow", "deny"} {
			rules, _ := perms[list].([]any)
			more, _ := native[list].([]any)
			for _, raw := range slices.Concat(rules, more) {
				rule, _ := raw.(string)
				native, _ := spec.PermissionRules(list, rule)
				if len(native) != 1 {
					continue
				}
				scope, arg, ok := spec.SplitPermissionRule(native[0])
				if !ok || scope != "Bash" {
					continue
				}
				head := strings.TrimSuffix(strings.TrimSuffix(arg, "*"), ":")
				if !strings.Contains(head, "*") {
					continue
				}
				out = append(out, lintFinding{
					Code:     "LINT009",
					Severity: lintWarn,
					Path:     e.Path,
					Message:  fmt.Sprintf(midWildcardMessages[list], rule),
				})
			}
		}
	}
	return out
}

func countSeverity(findings []lintFinding, s lintSeverity) int {
	n := 0
	for _, f := range findings {
		if f.Severity == s {
			n++
		}
	}
	return n
}

// nearMiss describes a frontmatter key that looks like one the tool
// understands but is read by nothing. Use names the replacement: an
// agnostic-ai key when one exists, otherwise the x-<target> form that
// actually reaches the tool.
type nearMiss struct {
	Use   string
	Owned bool
	// ReadBy names the only targets that read the key, none of them
	// configured here.
	ReadBy []string
}

// nearMissKeys is the near-miss set. Passthrough is the right default
// for genuine extensions, but a near miss of a key the tool owns is not
// an extension: it parses, emits, and does nothing. Nine phel-lang
// agents ran with full tool access because `allowed_tools:` passed
// validate, lint --strict, sync --check and doctor for months (#617).
//
// `disallowedTools` has no agnostic-ai key. Without Claude Code it
// reaches a tool only under `x-junie`; with it, the Claude near-miss
// check names the top-level key Claude Code reads. `max_turns` is not
// listed: Gemini CLI reads it at the top level, and keyTypo suggests
// `maxTurns` without Gemini.
var nearMissKeys = map[string]nearMiss{
	"allowed_tools":    {Use: "tools", Owned: true},
	"allowedTools":     {Use: "tools", Owned: true},
	"allowed-tools":    {Use: "tools", Owned: true},
	"model_name":       {Use: "model", Owned: true},
	"disallowed_tools": {Use: "x-junie.disallowedTools"},
}

// agentNearMissKeys are near misses on agents only. `steps` is Kilo
// Code's and OpenCode's name for the portable `maxTurns`, read there only
// under `x-<target>`; on a skill or command it means something else.
var agentNearMissKeys = map[string]nearMiss{
	"steps": {Use: "maxTurns", Owned: true},
}

// keyTypo reports a key one edit from a documented spec field (two for
// longer names) as a near miss of that field: `glob:` parses, emits, and
// leaves a rule meant for Go files applying everywhere. Keys any kind
// documents are never typos, and environments and settings are skipped:
// they pass their keys through to native files the tool owns.
func keyTypo(kind spec.Kind, key string, targets []string) (nearMiss, bool) {
	if kind == spec.KindEnvironment || kind == spec.KindSettings ||
		strings.HasPrefix(key, "x-") || slices.Contains(kindKeys(kind), key) {
		return nearMiss{}, false
	}
	readers, targetOnly := targetKeys[key]
	if targetOnly && slices.ContainsFunc(readers, func(t string) bool { return slices.Contains(targets, t) }) {
		return nearMiss{}, false
	}
	s := suggest.Name(key, suggestKeys(kind))
	switch {
	case s == "":
		return nearMiss{}, false
	case targetOnly:
		return nearMiss{Use: s, ReadBy: readers}, true
	default:
		return nearMiss{Use: s, Owned: true}, true
	}
}

// lintNearMissKeys flags those keys at the top level of a spec's
// frontmatter (LINT007, warn). Warn rather than error because a
// target-native spelling can be legitimate: Junie really does document
// disallowedTools, just not at the top level. Keys already namespaced
// under x-<target> are deliberate and never flagged.
func lintNearMissKeys(entries []spec.Entry, targets []string) []lintFinding {
	var out []lintFinding
	for _, e := range entries {
		keys := slices.Sorted(maps.Keys(e.Meta))
		for _, k := range keys {
			if e.Kind == spec.KindSkill && k == "allowed-tools" || commandAllowedToolsWritten(e, k, targets) || readByATarget(e, k, targets) {
				continue
			}
			field, claude := claudeAgentNearMiss(e, k, targets)
			miss, ok := nearMiss{Use: field}, claude
			if !ok {
				miss, ok = nearMissKeys[k]
			}
			if !ok && e.Kind == spec.KindAgent {
				miss, ok = agentNearMissKeys[k]
			}
			if !ok {
				miss, ok = keyTypo(e.Kind, k, targets)
			}
			if !ok {
				continue
			}
			message := fmt.Sprintf("`%s:` is not a key agnostic-ai reads, so it has no effect.", k)
			if claude {
				message = fmt.Sprintf("`%s:` is not a field Claude Code reads, so it has no effect.", k)
			}
			advice := fmt.Sprintf("Use `%s:` instead.", miss.Use)
			switch {
			case len(miss.ReadBy) > 0:
				message = fmt.Sprintf("`%s:` is read only by %s, not a target here, so it has no effect.",
					k, strings.Join(miss.ReadBy, " and "))
				advice = fmt.Sprintf("Did you mean `%s:`?", miss.Use)
			case miss.Owned:
				advice = fmt.Sprintf("Did you mean `%s:`? If it is a target-native key, "+
					"move it under `x-<target>:` to keep it.", miss.Use)
			}
			out = append(out, lintFinding{
				Code:     "LINT007",
				Severity: lintWarn,
				Path:     e.Path,
				Message:  message + " " + advice,
			})
		}
	}
	return out
}
