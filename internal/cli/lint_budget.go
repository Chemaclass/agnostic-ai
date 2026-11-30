package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/trae"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// agentSkillsDescriptionLimit is the Agent Skills specification's cap on
// a skill description (agentskills.io/specification: "Max 1024
// characters").
const agentSkillsDescriptionLimit = 1024

// instructionByteCap is a vendor's published limit on one instructions
// file. Past it the tool drops or truncates text, so the budget finding
// names it for that target.
type instructionByteCap struct {
	bytes  int
	format string
}

var instructionByteCaps = map[string]instructionByteCap{
	// developers.openai.com/codex/guides/agents-md: Codex "stops adding
	// files once the combined size reaches the limit defined by
	// `project_doc_max_bytes` (32 KiB by default)".
	"codex": {bytes: 32 * 1024, format: "Codex stops reading AGENTS.md at %d bytes (project_doc_max_bytes); this is %d bytes."},
	// antigravity.google/docs/rules: "Antigravity truncates any single
	// rule file that exceeds 24,000 bytes", and AGENTS.md and GEMINI.md
	// are rule files there.
	"antigravity": {bytes: 24000, format: "Antigravity truncates a rule file past %d bytes; this is %d bytes."},
}

// agentDescriptionCap is a vendor's published limit on the combined
// agent descriptions it lists in a session. Vendors count tokens, and
// lint counts characters, so the finding says it is an estimate.
type agentDescriptionCap struct {
	tokens int
	format string
}

// charsPerToken is the usual English rule of thumb for turning
// characters into tokens.
const charsPerToken = 4

var agentDescriptionCaps = map[string]agentDescriptionCap{
	// code.claude.com/docs/en/sub-agents: "When the combined descriptions
	// of your subagents, except the built-in ones, exceed 15,000 tokens,
	// Claude Code shows a warning at startup".
	"claude": {tokens: 15000, format: "claude lists about %d tokens of agent descriptions (estimate at %d characters per token); Claude Code warns at startup past %d tokens. Shorten descriptions and move detail into the agent body."},
}

// wordCount is one named source of always-loaded words.
type wordCount struct {
	name  string
	words int
}

// sessionLoad is the text one target loads at the start of every
// session: its instructions file, broken down by the layers that feed
// it, and the parts it loads beside that file.
type sessionLoad struct {
	target string
	// path is where the finding points: the measured file, or the
	// source the user edits when there is none.
	path string
	// file labels the instructions file in the message; empty when the
	// target loads none.
	file string
	// agentDescriptionChars counts the characters of the agent
	// descriptions this target lists.
	agentDescriptionChars int
	fileWords             int
	fileBytes             int
	fileLayers            []wordCount
	parts                 []wordCount
	context               []contextContribution
	// inlinedRules are the sources of rules the measured file already
	// holds: they load at startup, and their words count in the file.
	inlinedRules []string
}

func (l sessionLoad) total() int {
	n := l.fileWords
	for _, p := range l.parts {
		n += p.words
	}
	return n
}

func (l *sessionLoad) setFile(label, text string, layers []instructionLayer) {
	l.file, l.fileWords, l.fileBytes = label, wordsIn(text), len(text)
	for _, layer := range layers {
		l.fileLayers = append(l.fileLayers, wordCount{layer.Name, wordsIn(layer.Text)})
	}
	l.addFileContext(label, text, layers)
}

func (l *sessionLoad) add(name string, words int) {
	if words > 0 {
		l.parts = append(l.parts, wordCount{name, words})
	}
}

func wordsIn(text string) int {
	return len(strings.Fields(text))
}

// lintBudgetFindings checks the scope's always-loaded text against the
// budgets its config sets (LINT011, LINT012).
func lintBudgetFindings(scope checkScope) ([]lintFinding, error) {
	var (
		budgets config.LintConfig
		loads   []sessionLoad
		err     error
	)
	source := adapters.AgnosticEntryPointPath
	var agentsPath string
	if scope.userLevel {
		if budgets, err = loadUserLint(scope.source); err != nil {
			return nil, err
		}
		source = filepath.Join(scope.source, "AGNOSTIC_AI.md")
		agentsPath = filepath.Join(scope.source, "agents")
		loads, err = userSessionLoads(scope.source, scope.targets, scope.models, scope.bundle)
	} else {
		budgets = scope.cfg.Lint
		agentsPath = scope.cfg.Sources.Agents
		loads, err = projectSessionLoads(scope.cfg, scope.support, scope.bundle)
	}
	var findings []lintFinding
	if err != nil {
		// sync reports the same error; lint keeps its other findings.
		findings = append(findings, lintFinding{
			Code:     "LINT011",
			Severity: lintWarn,
			Path:     source,
			Message:  fmt.Sprintf("cannot measure the always-loaded instructions: %v", err),
		})
	} else {
		findings = lintInstructionBudget(loads, budgets.InstructionsWordBudget())
		findings = append(findings, lintAgentDescriptionBudget(loads, agentsPath)...)
		if !scope.userLevel {
			chain, chainErr := lintCodexChain(scope.cfg, scope.bundle, loads, budgets.CodexChainByteBudget())
			if chainErr != nil {
				chain = []lintFinding{{
					Code:     "LINT011",
					Severity: lintWarn,
					Path:     source,
					Message:  fmt.Sprintf("cannot measure the AGENTS.md chain Codex reads: %v", chainErr),
				}}
			}
			findings = append(findings, chain...)
		}
	}
	return append(findings, lintDescriptionBudget(scope.bundle, budgets.DescriptionCharBudget())...), nil
}

// projectedVSCodeFiles returns the two files VS Code chat loads for
// Copilot, the native instructions file and AGENTS.md, as a full sync
// leaves them: adapter outputs and rendered entry points, after collision
// winners, combined the way sync's VS Code note combines them. A
// rendered file with the same bytes is kept for its layer attribution.
// A collision stops sync before it writes, so no projection exists then,
// and the rendered entry points are the nearest source. They are also the
// source while an external target is configured: measuring must not run
// its binary, and it could write either path.
func projectedVSCodeFiles(cfg *config.Config, b spec.Bundle, files []entryPointFile, native, agents *entryPointFile) (*entryPointFile, *entryPointFile) {
	if slices.ContainsFunc(cfg.Targets, func(t string) bool { _, builtin := adapters.Get(t); return !builtin }) {
		return native, agents
	}
	restore := adapters.SetAsideNotes()
	found, err := findRenderedCollisions(newTargetRenders(cfg, b), cfg, cfg.Targets, ".", readStateFile(".").Backups)
	restore()
	if err != nil {
		return native, agents
	}
	final := runWrittenFiles(cfg.Targets, files, found.written, found.winners)
	pick := func(match func(string) bool, rendered *entryPointFile) *entryPointFile {
		for _, f := range final {
			if cfg.IsUnmanaged(f.Path) || !match(f.Path) {
				continue
			}
			if rendered != nil && rendered.Content == f.Content {
				return rendered
			}
			return &f
		}
		return nil
	}
	isAgents := func(p string) bool { return filepath.Clean(p) == "AGENTS.md" }
	return pick(adapters.IsVSCodeCopilotInstructions, native), pick(isAgents, agents)
}

// projectSessionLoads measures each configured target from the
// entry-point files sync writes, so the count is the file's own.
func projectSessionLoads(cfg *config.Config, support kindSupport, b spec.Bundle) ([]sessionLoad, error) {
	sess := adapters.NewSession()
	sess.StartCapture()
	body, err := resolveAgnosticBody(sess, false)
	sess.StopCapture()
	if err != nil {
		return nil, err
	}
	files, err := renderEntryPointFiles(cfg, b, cfg.Targets, body)
	if err != nil {
		return nil, err
	}
	fileOf := map[string]entryPointFile{}
	// vscodeFile is .github/copilot-instructions.md, the one Copilot
	// file VS Code chat loads, whichever target writes it.
	var agentsFile, vscodeFile *entryPointFile
	for i, f := range files {
		// A user-owned file holds whatever the user wrote, not this.
		if cfg.IsUnmanaged(f.Path) {
			continue
		}
		if f.Path == "AGENTS.md" {
			agentsFile = &files[i]
		}
		if adapters.IsVSCodeCopilotInstructions(f.Path) {
			vscodeFile = &files[i]
		}
		for _, t := range f.Readers {
			// Trae reads AGENTS.md only once its switch is on.
			if t == "trae" && f.Path == "AGENTS.md" && !adapters.TraeReadsEntryPoint(cfg) {
				continue
			}
			// The first file a target reads is its entry point; a
			// CLAUDE.md that imports AGENTS.md comes before it.
			if _, seen := fileOf[t]; !seen {
				fileOf[t] = f
			}
		}
	}
	vscodeAgentsFile := agentsFile
	if slices.Contains(cfg.Targets, "copilot") {
		vscodeFile, vscodeAgentsFile = projectedVSCodeFiles(cfg, b, files, vscodeFile, agentsFile)
	}
	loads := make([]sessionLoad, 0, len(cfg.Targets))
	for _, t := range cfg.Targets {
		load := sessionLoad{target: t, path: adapters.AgnosticEntryPointPath}
		if t == "trae" {
			load.path = trae.RulesDir(cfg)
		}
		f, ok := fileOf[t]
		// VS Code chat loads the native file, whichever target writes it,
		// and never a Copilot file moved elsewhere.
		vscodeAgents := false
		if t == "copilot" {
			f, ok = entryPointFile{}, vscodeFile != nil
			if ok {
				f = *vscodeFile
			}
			vscodeAgents = vscodeAgentsFile != nil && adapters.VSCodeAgentsMdOnAfter(cfg, true)
			if !ok && vscodeAgents {
				f, ok, vscodeAgents = *vscodeAgentsFile, true, false
			}
		}
		if ok {
			load.path = f.Path
			load.setFile(f.Path, f.Content, f.Layers)
			// `@AGENTS.md` in the entry point loads that file whole too.
			if agentsFile != nil && f.Path != agentsFile.Path && adapters.SupportsFileImports(t) && importsAgents(f.Content) {
				load.add("AGENTS.md import", wordsIn(agentsFile.Content))
				load.addFileContext(agentsFile.Path, agentsFile.Content, agentsFile.Layers)
			}
		}
		if vscodeAgents && f.Path != vscodeAgentsFile.Path {
			load.add("AGENTS.md", wordsIn(vscodeAgentsFile.Content))
			load.addFileContext(vscodeAgentsFile.Path, vscodeAgentsFile.Content, vscodeAgentsFile.Layers)
		}
		// Cursor reads the project-root AGENTS.md that another tool writes.
		if t == "cursor" && agentsFile != nil && fileOf[t].Path != agentsFile.Path {
			if _, ok := fileOf[t]; !ok {
				load.path = agentsFile.Path
				load.setFile(agentsFile.Path, agentsFile.Content, agentsFile.Layers)
			} else {
				load.add("AGENTS.md", wordsIn(agentsFile.Content))
				load.addFileContext(agentsFile.Path, agentsFile.Content, agentsFile.Layers)
			}
		}
		// When the measured file is the target's own rules-file, the
		// rules it already holds count once, in the file.
		rules := alwaysOnRules(cfg, b, t)
		if ok && adapters.HasLegacyRulesFile(cfg, t) && samePath(f.Path, cfg.Outputs[t].RulesFile) {
			rules = slices.DeleteFunc(rules, func(r spec.Entry) bool {
				if !inlinesRule(f.Content, r) {
					return false
				}
				load.inlinedRules = append(load.inlinedRules, adapters.EntrySourcePath(r))
				return true
			})
		}
		ruleWords := 0
		for _, r := range rules {
			ruleWords += wordsIn(r.Body)
			load.context = append(load.context, measuredContext("always-on rule", "startup", adapters.EntrySourcePath(r), r.Body))
		}
		load.add("always-on rule files", ruleWords)
		addDescriptions(&load, support, b.For(t))
		loads = append(loads, load)
	}
	return loads, nil
}

// userSessionLoads measures each target sync --scope user writes. Every
// target with an instructions file gets the same managed block.
func userSessionLoads(source string, targets []string, tiers map[string]config.ModelTier, b spec.Bundle) ([]sessionLoad, error) {
	layers, err := userInstructionLayers(source, tiers, b.Rules)
	if err != nil {
		return nil, err
	}
	texts := make([]string, 0, len(layers))
	for _, l := range layers {
		texts = append(texts, l.Text)
	}
	instructions := strings.Join(texts, "\n\n")
	support := userKindSupport()
	loads := make([]sessionLoad, 0, len(targets))
	for _, t := range targets {
		load := sessionLoad{target: t, path: filepath.Join(source, "AGNOSTIC_AI.md")}
		g := userTargets[t]
		switch {
		case g.instructions != "":
			load.setFile("instructions", instructions, layers)
		case g.rules != "":
			var words int
			for _, r := range b.Rules {
				words += wordsIn(r.Body)
			}
			load.add("always-on rule files", words)
		}
		addDescriptions(&load, support, b.For(t))
		loads = append(loads, load)
	}
	return loads, nil
}

func importsAgents(content string) bool {
	for _, line := range strings.Split(withoutCodeFences(content), "\n") {
		if strings.TrimSpace(line) == "@AGENTS.md" {
			return true
		}
	}
	return false
}

// addDescriptions counts the skill and agent descriptions a target
// lists in every session so the model can pick one.
func addDescriptions(load *sessionLoad, support kindSupport, b spec.Bundle) {
	if _, ok := support[spec.KindSkill][load.target]; ok {
		load.add("skill descriptions", descriptionWords(b.Skills, load.target))
		load.addEntryContext(b.Skills, "skill")
	}
	if _, ok := support[spec.KindAgent][load.target]; ok {
		load.add("agent descriptions", descriptionWords(b.Agents, load.target))
		load.agentDescriptionChars = descriptionChars(b.Agents, load.target)
		load.addEntryContext(b.Agents, "agent")
	}
}

func descriptionWords(entries []spec.Entry, target string) int {
	n := 0
	for _, e := range entries {
		meta := adapters.ResolveMeta(e.Meta, target)
		if !listedAtStartup(meta, target) {
			continue
		}
		desc, _ := meta["description"].(string)
		n += wordsIn(desc)
	}
	return n
}

// manualOnlyUnlisted names the targets that keep a disable-model-invocation
// entry's description out of context until the user invokes it. Claude
// Code documents this; Codex still lists every skill's description.
var manualOnlyUnlisted = map[string]bool{"claude": true}

// listedAtStartup reports whether target puts the entry's description
// in context at session start.
func listedAtStartup(meta map[string]any, target string) bool {
	manual, _ := meta["disable-model-invocation"].(bool)
	return !manual || !manualOnlyUnlisted[target]
}

func descriptionChars(entries []spec.Entry, target string) int {
	n := 0
	for _, e := range entries {
		desc, _ := adapters.ResolveMeta(e.Meta, target)["description"].(string)
		n += utf8.RuneCountInString(strings.TrimSpace(desc))
	}
	return n
}

// legacyRulesFileScoped names the targets whose legacy rules file keeps
// only always-on rules; scoped rules still get their own files.
var legacyRulesFileScoped = map[string]bool{"copilot": true}

// alwaysOnRuleWords counts the rules a target loads from its own rule
// files in every session. A legacy concatenated rules file and rule
// files `@`-imported into the entry point load whole; otherwise the
// adapter that renders each rule's activation decides. A rule the
// entry point already carries has no rule file.
func alwaysOnRuleWords(cfg *config.Config, b spec.Bundle, target string) int {
	n := 0
	for _, r := range alwaysOnRules(cfg, b, target) {
		n += wordsIn(r.Body)
	}
	return n
}

// inlinesRule reports whether a rules-file's content carries r's whole
// body.
func inlinesRule(content string, r spec.Entry) bool {
	body := strings.TrimSpace(r.Body)
	return body != "" && strings.Contains(content, body)
}

func alwaysOnRules(cfg *config.Config, b spec.Bundle, target string) []spec.Entry {
	legacyWhole := adapters.HasLegacyRulesFile(cfg, target) && !legacyRulesFileScoped[target]
	whole := legacyWhole || adapters.ImportsRulesIntoEntryPoint(cfg, target)
	inEntryPoint := adapters.RulesInEntryPoint(cfg, b, target)
	var rules []spec.Entry
	for _, r := range adapters.EntryPointRules(b, target, cfg).Rules {
		if whole || adapters.AlwaysOnRule(target, r) && !inEntryPoint[r.Name] {
			rules = append(rules, r)
		}
	}
	return rules
}

// lintInstructionBudget reports the targets whose always-loaded text
// passes the word budget or the target's published byte cap (LINT011,
// warn). Targets with the same file and the same numbers share one
// line, so a shared AGENTS.md reports once.
func lintInstructionBudget(loads []sessionLoad, budget int) []lintFinding {
	type group struct {
		path, detail string
		total        int
		targets      []string
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, l := range loads {
		limit, capped := instructionByteCaps[l.target]
		overCap := capped && l.file != "" && l.fileBytes > limit.bytes
		if l.total() <= budget && !overCap {
			continue
		}
		detail := describeLoad(l, budget)
		if overCap {
			detail += " " + fmt.Sprintf(limit.format, limit.bytes, l.fileBytes)
		}
		key := l.path + "\x00" + detail
		g, ok := byKey[key]
		if !ok {
			g = &group{path: l.path, detail: detail, total: l.total()}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.targets = append(g.targets, l.target)
	}
	out := make([]lintFinding, 0, len(groups))
	for _, g := range groups {
		verb := "load"
		if len(g.targets) == 1 {
			verb = "loads"
		}
		out = append(out, lintFinding{
			Code:     "LINT011",
			Severity: lintWarn,
			Path:     g.path,
			Message:  fmt.Sprintf("%s %s %d words every session: %s", strings.Join(g.targets, ", "), verb, g.total, g.detail),
		})
	}
	return out
}

func describeLoad(l sessionLoad, budget int) string {
	var parts []string
	if l.file != "" {
		file := fmt.Sprintf("%s %d", l.file, l.fileWords)
		var layers []string
		for _, layer := range l.fileLayers {
			if layer.words > 0 {
				layers = append(layers, fmt.Sprintf("%s %d", layer.name, layer.words))
			}
		}
		if len(layers) > 0 {
			file += " (" + strings.Join(layers, ", ") + ")"
		}
		parts = append(parts, file)
	}
	for _, p := range l.parts {
		parts = append(parts, fmt.Sprintf("%s %d", p.name, p.words))
	}
	return fmt.Sprintf("%s; budget %d (lint.instructions-words).", strings.Join(parts, ", "), budget)
}

// lintAgentDescriptionBudget reports the targets whose agent
// descriptions pass the vendor's combined limit (LINT011, warn).
// agentsPath is the source the user edits to shorten them.
func lintAgentDescriptionBudget(loads []sessionLoad, agentsPath string) []lintFinding {
	var out []lintFinding
	for _, l := range loads {
		limit, capped := agentDescriptionCaps[l.target]
		if !capped || l.agentDescriptionChars <= limit.tokens*charsPerToken {
			continue
		}
		out = append(out, lintFinding{
			Code:     "LINT011",
			Severity: lintWarn,
			Path:     agentsPath,
			Message:  fmt.Sprintf(limit.format, l.agentDescriptionChars/charsPerToken, charsPerToken, limit.tokens),
		})
	}
	return out
}

// lintDescriptionBudget flags a skill or agent description longer than
// the budget, and a skill description past the Agent Skills limit
// whatever the budget (LINT012, warn). Targets list every description
// in every session, so a long one costs context even when it never
// runs. Each `x-<target>.description` is checked too, since that is the
// text its target lists.
func lintDescriptionBudget(b spec.Bundle, budget int) []lintFinding {
	entries := make([]spec.Entry, 0, len(b.Skills)+len(b.Agents))
	entries = append(entries, b.Skills...)
	entries = append(entries, b.Agents...)
	var out []lintFinding
	for _, e := range entries {
		for _, key := range descriptionKeys(e.Meta) {
			desc := descriptionAt(e.Meta, key)
			n := utf8.RuneCountInString(strings.TrimSpace(desc))
			overBudget := n > budget
			overSpec := e.Kind == spec.KindSkill && n > agentSkillsDescriptionLimit
			if !overBudget && !overSpec {
				continue
			}
			message := fmt.Sprintf("%s %s is %d characters", e.Kind, key, n)
			switch {
			case overBudget && overSpec:
				message += fmt.Sprintf("; budget %d (lint.description-chars). The Agent Skills spec allows at most %d.", budget, agentSkillsDescriptionLimit)
			case overBudget:
				message += fmt.Sprintf("; budget %d (lint.description-chars).", budget)
			default:
				message += fmt.Sprintf("; the Agent Skills spec allows at most %d.", agentSkillsDescriptionLimit)
			}
			out = append(out, lintFinding{Code: "LINT012", Severity: lintWarn, Path: e.Path, Message: message})
		}
	}
	return out
}

// descriptionKeys names every description a spec carries, sorted:
// `description`, then `x-<target>.description` for each override.
func descriptionKeys(meta map[string]any) []string {
	var keys []string
	if _, ok := meta["description"].(string); ok {
		keys = append(keys, "description")
	}
	var overrides []string
	for k, v := range meta {
		if x, ok := v.(map[string]any); ok && strings.HasPrefix(k, "x-") {
			if _, ok := x["description"].(string); ok {
				overrides = append(overrides, k+".description")
			}
		}
	}
	slices.Sort(overrides)
	return append(keys, overrides...)
}

// descriptionAt reads the description descriptionKeys named key.
func descriptionAt(meta map[string]any, key string) string {
	if xKey, ok := strings.CutSuffix(key, ".description"); ok {
		x, _ := meta[xKey].(map[string]any)
		desc, _ := x["description"].(string)
		return desc
	}
	desc, _ := meta[key].(string)
	return desc
}
