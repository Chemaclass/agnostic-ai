package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/adapters/junie"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func buildUserWrites(home, source string, targets []string, intro []byte, b spec.Bundle, old userState, agentErr func(string, error) error, warn io.Writer, onUnsupported string, notes *adapters.Notes) ([]userWrite, userState, error) {
	return buildUserWritesForPlatform(home, source, targets, intro, b, old, agentErr, warn, onUnsupported, runtime.GOOS, notes)
}
func buildUserWritesForPlatform(home, source string, targets []string, intro []byte, b spec.Bundle, old userState, agentErr func(string, error) error, warn io.Writer, onUnsupported, platform string, notes *adapters.Notes) ([]userWrite, userState, error) {
	p, err := runUserPlan(home, source, targets, nil, nil, intro, b, old, agentErr, warn, onUnsupported, platform, notes)
	switch {
	case p == nil:
		return nil, userState{}, err
	case err != nil:
		return nil, p.next, err
	}
	return p.writes, p.next, nil
}

// runUserPlan runs the user planner and returns it, with its writes,
// next state and the records the Apply confirm shows; nil when it could
// not start.
func runUserPlan(home, source string, targets, configured, dropped []string, intro []byte, b spec.Bundle, old userState, agentErr func(string, error) error, warn io.Writer, onUnsupported, platform string, notes *adapters.Notes) (*userPlan, error) {
	for _, target := range targets {
		if err := userTargets[target].instructionsRootError(platform); err != nil {
			return nil, adapters.TargetError(target, err)
		}
		if validate := userTargets[target].mcp.validate; validate != nil {
			if err := validate(b.For(target).MCPs); err != nil {
				return nil, err
			}
		}
	}
	p := newUserPlan(home, source, platform, targets, intro, b, old, agentErr, warn, onUnsupported, notes)
	p.dropped = dropped
	p.configured = configured
	if configured == nil {
		p.configured = targets
	}
	return p, p.run()
}

// run plans every step for the targets.
func (p *userPlan) run() error {
	// A folder that left the list gets no reviewer key either.
	if !p.unlisted {
		if err := p.loadPlanApprovals(); err != nil {
			return err
		}
	}
	p.carryOverState()
	p.sweepOwnedSurfaces()
	if err := p.eachTarget(p.planAgents, p.planInstructions, p.planRules, p.planSkills, p.planCommands, p.planHookFiles, p.planJSONHooks); err != nil {
		return err
	}
	// User settings and MCP servers merge last: a file may also hold
	// hooks or agent efforts this run changed, so each edit starts from
	// that planned content.
	if slices.Contains(p.targets, "grok") {
		g := userTargets["grok"]
		if err := p.snapshotTOML("grok", []string{g.path(p.home, g.settings.path), g.mcpPath(p.home), p.old.SettingsPaths["grok"], p.old.MCPPaths["grok"]}); err != nil {
			return err
		}
	}
	if err := p.eachTarget(p.snapshotTargetTOML, p.planSettings, p.planKiroReview, p.planTOMLArrays, p.planMCP); err != nil {
		return err
	}
	p.finalize()
	return nil
}

// userPlan is one run of the user planner: the writes it plans and
// the ownership state it records for the next run.
type userPlan struct {
	// claude is the claude target in one listed config folder; nil uses
	// the folder the environment names.
	claude *userTarget
	// unlisted marks a run that empties a folder no longer listed.
	unlisted               bool
	home, source, platform string
	targets                []string
	// dropped are targets the home config no longer lists; the skills
	// and agents they placed are removed.
	dropped []string
	// configured are the home config's targets, before --only and
	// --except: another target's files stay from an earlier run.
	configured []string
	bundle     spec.Bundle
	old, next  userState
	writes     []userWrite
	seen       map[string]int
	// emptied holds hooks files the hooks merge left with nothing in
	// them, which a settings edit must start from instead of the disk.
	emptied map[string]bool
	// current is the target whose surfaces the planner is placing.
	current string
	// initialTOML is each TOML file as it was before any merge edited it.
	initialTOML   map[string]*diskSnapshot
	warn          io.Writer
	notes         *adapters.Notes
	onUnsupported string
	agentErr      func(string, error) error
	// approvals is the home approvals block, which picks native reviewers.
	approvals config.ApprovalsConfig
	// body is the instructions text; managed wraps it in the user block.
	body, managed string
	// shown holds, per target and hook name, the records sync writes for
	// each spec hook; a target in it lists no hook it did not render.
	shown          map[string]map[string][]any
	vibeMCPAliases map[string]string
}

// target is the surfaces of name in this plan.
func (p *userPlan) target(name string) userTarget {
	if name == "claude" && p.claude != nil {
		return *p.claude
	}
	return userTargets[name]
}

// showHook keeps record, which target gets for the spec hook name.
func (p *userPlan) showHook(target, name string, record any) {
	if p.shown[target] == nil {
		p.shown[target] = map[string][]any{}
	}
	p.shown[target][name] = append(p.shown[target][name], record)
}

// showsHooks marks target as one whose hook records the confirm reads.
func (p *userPlan) showsHooks(target string) {
	if p.shown[target] == nil {
		p.shown[target] = map[string][]any{}
	}
}

func newUserPlan(home, source, platform string, targets []string, intro []byte, b spec.Bundle, old userState, agentErr func(string, error) error, warn io.Writer, onUnsupported string, notes *adapters.Notes) *userPlan {
	next := userState{TOMLArrays: maps.Clone(old.TOMLArrays), HookPaths: maps.Clone(old.HookPaths), Version: userStateVersion, Files: append([]string(nil), old.Files...), Hooks: map[string]map[string][]any{}, Agents: map[string][]string{}, Skills: map[string][]string{}, Commands: map[string][]string{}, HookFiles: map[string][]string{}, AgentEfforts: map[string]map[string]string{}, Settings: map[string]map[string]any{}, PermissionRules: map[string]map[string][]string{}, SettingsOriginals: map[string]map[string]userSettingOriginal{}, SettingsParents: map[string][]string{}, MCP: map[string]map[string]any{}, SettingsPaths: map[string]string{}, MCPPaths: map[string]string{}, ReviewPolicies: map[string]userReviewPolicy{}, Created: slices.Clone(old.Created), ClaudeFolders: old.ClaudeFolders}
	if next.TOMLArrays == nil {
		next.TOMLArrays = map[string]map[string]tomlArrayLayout{}
	}
	if next.HookPaths == nil {
		next.HookPaths = map[string]string{}
	}
	body := strings.TrimSpace(string(intro))
	return &userPlan{
		home: home, source: source, platform: platform, targets: targets, bundle: b, old: old, next: next,
		seen: map[string]int{}, emptied: map[string]bool{}, initialTOML: map[string]*diskSnapshot{}, shown: map[string]map[string][]any{},
		warn: warn, notes: notes, onUnsupported: onUnsupported, agentErr: agentErr,
		body: body, managed: userStart + "\n" + body + "\n" + userEnd,
	}
}

// eachTarget runs every step for one target before the next target.
func (p *userPlan) eachTarget(steps ...func(target string, g userTarget) error) error {
	for _, target := range p.targets {
		p.current = target
		g := p.target(target)
		for _, step := range steps {
			if err := step(target, g); err != nil {
				return err
			}
		}
	}
	return nil
}

// keepUnselected copies into dst what src records for each target left
// out of this run.
func keepUnselected[V any](dst, src map[string]V, targets []string, clone func(V) V) {
	for target, value := range src {
		if !slices.Contains(targets, target) {
			dst[target] = clone(value)
		}
	}
}

func sharedValue[V any](v V) V { return v }

func copyPaths(paths []string) []string { return append([]string(nil), paths...) }

// carryOverState keeps what the last run recorded for targets this run
// leaves out.
func (p *userPlan) carryOverState() {
	old, next, targets := p.old, &p.next, p.targets
	keepUnselected(next.Agents, old.Agents, targets, copyPaths)
	keepUnselected(next.Skills, old.Skills, targets, copyPaths)
	keepUnselected(next.Commands, old.Commands, targets, copyPaths)
	keepUnselected(next.HookFiles, old.HookFiles, targets, slices.Clone[[]string])
	keepUnselected(next.AgentEfforts, old.AgentEfforts, targets, sharedValue)
	keepUnselected(next.Settings, old.Settings, targets, sharedValue)
	keepUnselected(next.SettingsParents, old.SettingsParents, targets, slices.Clone[[]string])
	keepUnselected(next.PermissionRules, old.PermissionRules, targets, sharedValue)
	keepUnselected(next.SettingsOriginals, old.SettingsOriginals, targets, sharedValue)
	keepUnselected(next.MCP, old.MCP, targets, sharedValue)
	keepUnselected(next.SettingsPaths, old.SettingsPaths, targets, sharedValue)
	keepUnselected(next.MCPPaths, old.MCPPaths, targets, sharedValue)
	keepUnselected(next.ReviewPolicies, old.ReviewPolicies, targets, sharedValue)
	for _, target := range p.dropped {
		delete(next.Agents, target)
		delete(next.Skills, target)
		delete(next.Commands, target)
	}
	for target, hooks := range old.Hooks {
		next.Hooks[target] = cloneHookState(hooks)
	}
	for target, created := range old.HookContainers {
		if next.HookContainers == nil {
			next.HookContainers = map[string][]string{}
		}
		next.HookContainers[target] = slices.Clone(created)
	}
}

// sweepOwnedSurfaces drops every surface the synced targets own before
// emitting any of them, so a file the sources no longer produce is swept
// rather than kept alive by its own prior record. Targets left out of
// this run keep theirs. This runs before the emit pass because several
// targets share one skills directory.
func (p *userPlan) sweepOwnedSurfaces() {
	old, next := p.old, &p.next
	for _, target := range p.targets {
		g := p.target(target)
		next.Files = removePaths(next.Files, old.Agents[target])
		next.Files = removePaths(next.Files, old.Skills[target])
		next.Files = removePaths(next.Files, old.Commands[target])
		hooks := old.HookFiles[target]
		if g.hooks != "" && len(hooks) > 0 {
			dir := filepath.Join(filepath.Dir(g.path(p.home, g.hooks)), "hooks")
			hooks = slices.DeleteFunc(slices.Clone(hooks), func(path string) bool {
				if inManagedTree(path, []string{dir}) {
					return false
				}
				// The old hooks document can still refer to these scripts after a root move.
				next.HookFiles[target] = append(next.HookFiles[target], path)
				return true
			})
		}
		ownLegacyScripts, otherLegacyScripts := p.legacyHookScripts(target)
		hooks = slices.DeleteFunc(slices.Clone(hooks), func(path string) bool { return otherLegacyScripts[path] })
		next.Files = removePaths(next.Files, hooks)
		keep := p.othersKeep(target, ownLegacyScripts, otherLegacyScripts)
		for _, tree := range g.trees(p.home) {
			// A state without per-target skill records predates them,
			// so its skills tree is swept whole, as before.
			if old.Skills != nil && g.skills != "" && tree == g.path(p.home, g.skills) {
				continue
			}
			// Every state that can hold commands records them per target.
			if g.commands != "" && tree == g.path(p.home, g.commands) {
				continue
			}
			next.Files = removePathPrefix(next.Files, tree+string(filepath.Separator), keep)
		}
		next.Files = removePaths(next.Files, g.filesForOS(p.home, p.platform))
	}
	for _, target := range p.dropped {
		next.Files = removePaths(next.Files, old.Agents[target])
		next.Files = removePaths(next.Files, old.Skills[target])
		next.Files = removePaths(next.Files, old.Commands[target])
	}
}

// othersKeep reports the paths target's prefix sweep leaves to other
// targets: files they record or always write, and files in a configured
// target's folder that a config folder variable nests strictly inside
// one of target's. That owner's own sweep clears what target left there.
func (p *userPlan) othersKeep(target string, ownLegacyScripts, otherLegacyScripts map[string]bool) func(path string) bool {
	claimed := map[string]bool{}
	var movedInstructions []string
	var nested []string
	own := p.target(target).trees(p.home)
	for other, g := range userTargets {
		if other == target {
			continue
		}
		if g.rootEnv != "" && g.instructions != "" {
			path := g.pathForOS(p.home, g.instructions, p.platform, os.Getenv)
			if path != "" {
				movedInstructions = append(movedInstructions, filepath.Base(path))
			}
		}
		paths := append(g.filesForOS(p.home, p.platform), g.mcpPath(p.home), g.path(p.home, g.settings.path),
			p.old.SettingsPaths[other], p.old.MCPPaths[other], p.old.HookPaths[other])
		for _, records := range [][]string{paths, p.old.Agents[other], p.old.Skills[other], p.old.Commands[other], p.old.HookFiles[other]} {
			for _, path := range records {
				claimed[path] = true
			}
		}
		if !slices.Contains(p.configured, other) {
			continue
		}
		for _, tree := range g.trees(p.home) {
			for _, mine := range own {
				if strings.HasPrefix(tree, mine+string(filepath.Separator)) {
					nested = append(nested, tree+string(filepath.Separator))
				}
			}
		}
	}
	return func(path string) bool {
		if claimed[path] || otherLegacyScripts[path] {
			return true
		}
		if slices.Contains(movedInstructions, filepath.Base(path)) {
			// State stores instructions in the flat list even when the vendor root moves.
			before, err := snapshotFile(path)
			if err != nil || strings.HasPrefix(userBlock(before.data), userStart) {
				return true
			}
		}
		return !ownLegacyScripts[path] &&
			slices.ContainsFunc(nested, func(prefix string) bool { return strings.HasPrefix(path, prefix) })
	}
}

// legacyHookScripts recovers script paths from hook entries in states without script records.
func (p *userPlan) legacyHookScripts(target string) (own, others map[string]bool) {
	own, others = map[string]bool{}, map[string]bool{}
	for owner, events := range p.old.Hooks {
		if len(p.old.HookFiles[owner]) > 0 {
			continue
		}
		paths := others
		if owner == target {
			paths = own
		} else if slices.Contains(p.targets, owner) {
			continue
		}
		for _, entries := range events {
			for _, entry := range entries {
				collectLegacyHookPaths(paths, entry)
			}
		}
	}
	return own, others
}

func collectLegacyHookPaths(paths map[string]bool, value any) {
	switch value := value.(type) {
	case map[string]any:
		for _, child := range value {
			collectLegacyHookPaths(paths, child)
		}
	case []any:
		for _, child := range value {
			collectLegacyHookPaths(paths, child)
		}
	case string:
		if filepath.IsAbs(value) {
			paths[filepath.Clean(value)] = true
		}
		command, err := syntax.NewParser().Parse(strings.NewReader(value), "")
		if err != nil {
			return
		}
		syntax.Walk(command, func(node syntax.Node) bool {
			if word, ok := node.(*syntax.Word); ok {
				if path, err := expand.Literal(nil, word); err == nil && filepath.IsAbs(path) {
					paths[filepath.Clean(path)] = true
				}
			}
			return true
		})
	}
}

// guardRemoval records a file this run removes as the plan read it, so a
// write another program made since stops the removal.
func (p *userPlan) guardRemoval(path string, snap *diskSnapshot) {
	if p.next.removalGuards == nil {
		p.next.removalGuards = map[string]*diskSnapshot{}
	}
	p.next.removalGuards[path] = snap
}

// place plans data at path for the current target. It reports false when
// another target already placed the same content there.
func (p *userPlan) place(path string, data []byte, mode fs.FileMode) (bool, error) {
	for target, commands := range p.old.Commands {
		if target != p.current && slices.Contains(commands, path) {
			return false, fmt.Errorf("%s: user-level command belongs to %s", path, target)
		}
	}
	if i, ok := p.seen[path]; ok {
		if !bytes.Equal(p.writes[i].data, data) {
			return false, fmt.Errorf("%s: two user-level targets emit different content to one path", path)
		}
		p.writes[i].addTarget(p.current)
		return false, nil
	}
	p.seen[path] = len(p.writes)
	p.writes = append(p.writes, userWrite{path: path, data: data, mode: mode, targets: []string{p.current}})
	return true, nil
}

// add places a file sync owns whole.
func (p *userPlan) add(path string, data []byte, mode fs.FileMode) error {
	placed, err := p.place(path, data, mode)
	if placed {
		p.writes[len(p.writes)-1].owned = true
		p.next.Files = append(p.next.Files, path)
	}
	return err
}

// addInstructions places the managed block in an instructions file and
// returns the file as it read it.
func (p *userPlan) addInstructions(path, managed string) (*diskSnapshot, error) {
	before, err := snapshotFile(path)
	if err != nil {
		return nil, err
	}
	merged, err := mergeUserBlockData(path, managed, before.data)
	if err != nil {
		return nil, err
	}
	if merged == "" {
		if !before.absent && slices.Contains(p.old.Files, path) {
			p.guardRemoval(path, before)
		}
		return before, nil
	}
	if err := p.add(path, []byte(merged), 0o644); err != nil {
		return nil, err
	}
	w := &p.writes[p.seen[path]]
	w.keepMode = true
	if w.planned == nil {
		w.planned = before
	}
	return before, nil
}

func (p *userPlan) planAgents(target string, g userTarget) error {
	if g.agents == "" {
		return nil
	}
	b, next := p.bundle, &p.next
	dir := g.agentsPath(p.home)
	if err := adapters.ReportAgentWidening(target, b.Agents, p.onUnsupported, p.notes); err != nil {
		return err
	}
	files, renderErr := adapters.RenderAgents(target, b.Agents, dir, p.notes)
	if renderErr != nil {
		if err := p.agentErr(target, renderErr); err != nil {
			return err
		}
		// Keep what the last successful sync placed.
		next.Agents[target] = append([]string(nil), p.old.Agents[target]...)
	}
	for _, file := range files {
		if err := p.add(file.Path, []byte(file.Content), 0o644); err != nil {
			return err
		}
		next.Agents[target] = append(next.Agents[target], file.Path)
	}
	if g.agentEfforts == "" {
		return nil
	}
	return p.planAgentEfforts(target, g, renderErr == nil)
}

func (p *userPlan) planAgentEfforts(target string, g userTarget, rendered bool) error {
	efforts := p.old.AgentEfforts[target]
	if rendered {
		var err error
		if efforts, err = adapters.AgentEffortLevels(target, p.bundle.Agents); err != nil {
			return err
		}
	}
	// The settings file is the user's own, so ownership is per
	// key and the file never enters Files or removal.
	path := g.path(p.home, g.agentEfforts)
	doc, dropsComments, err := mergeUserAgentEfforts(path, efforts, p.old.AgentEfforts[target])
	if err != nil {
		return err
	}
	if doc != nil {
		placed, err := p.place(path, doc, 0o644)
		if err != nil {
			return err
		}
		if placed {
			p.writes[len(p.writes)-1].dropsComments = dropsComments
		}
	}
	if len(efforts) > 0 {
		p.next.AgentEfforts[target] = efforts
	}
	return nil
}

func (p *userPlan) planInstructions(_ string, g userTarget) error {
	if g.instructions == "" {
		return nil
	}
	path := g.pathForOS(p.home, g.instructions, p.platform, os.Getenv)
	legacy := g.legacyInstructionsPath(p.home, p.platform)
	legacyOwned := legacy != "" && slices.Contains(p.old.Files, legacy)
	aliased := legacyOwned && aliasedUserFile(legacy, path)
	var legacyBefore *diskSnapshot
	if legacyOwned && !aliased {
		var err error
		legacyBefore, err = p.addInstructions(legacy, userStart+"\n\n"+userEnd)
		if err != nil {
			return err
		}
	}
	before, err := p.addInstructions(path, p.managed)
	if err != nil {
		return err
	}
	// A missing legacy file may appear through an alias when the active file is created.
	if aliased || legacyBefore != nil && legacyBefore.absent {
		if i, written := p.seen[path]; written {
			p.writes[i].keepAliases = append(p.writes[i].keepAliases, legacy)
		} else if legacyBefore != nil {
			p.guardRemoval(legacy, legacyBefore)
		} else {
			p.guardRemoval(legacy, before)
		}
	}
	return nil
}

func (p *userPlan) planRules(_ string, g userTarget) error {
	if g.rules == "" {
		return nil
	}
	dir := g.path(p.home, g.rules)
	for _, rule := range p.bundle.Rules {
		out := filepath.Join(dir, rule.Name+".md")
		if err := p.add(out, []byte(strings.TrimSpace(rule.Body)+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (p *userPlan) planSkills(target string, g userTarget) error {
	if g.skills == "" {
		return nil
	}
	b, home := p.bundle, p.home
	skills, err := adapters.PrepareSkillCapabilities(target, b.Skills, p.onUnsupported, p.notes)
	if err != nil {
		return err
	}
	if target == "junie" {
		if err := junie.ValidateSkillNames(skills); err != nil {
			return err
		}
	}
	dir := g.path(home, g.skills)
	adapters.NoteDroppedSkillFields(target, skills, sharedUserSkillsDir(home, dir), p.notes)
	if err := adapters.NoteManualOnlySkillDrops(target, b.Skills, sharedUserSkillsDir(home, dir), p.notes); err != nil {
		return err
	}
	if err := adapters.ReportUserSkillSyntax(target, b.Skills, p.onUnsupported, home, dir, p.notes); err != nil {
		return err
	}
	addSkill := func(path string, data []byte, mode fs.FileMode) error {
		if err := p.add(path, data, mode); err != nil {
			return err
		}
		p.next.Skills[target] = append(p.next.Skills[target], path)
		return nil
	}
	for _, skill := range skills {
		if !skill.EmitsTo(target) {
			continue
		}
		overlays, err := userSkillOverlays(home, dir, skill)
		if err != nil {
			return err
		}
		if p.claude != nil {
			own, err := adapters.RenderSkillSidecars(target, skill)
			if err != nil {
				return err
			}
			maps.Copy(overlays, own)
		}
		if err := addUserSkill(filepath.Join(dir, skill.Name), skill, target, sharedUserSkillsDir(home, dir), overlays, addSkill, p.notes); err != nil {
			return err
		}
	}
	return nil
}

func (p *userPlan) planCommands(target string, g userTarget) error {
	if g.commands == "" {
		return nil
	}
	files, err := adapters.RenderCommands(target, p.bundle.Commands, g.path(p.home, g.commands), p.onUnsupported, p.notes)
	if err != nil {
		return err
	}
	for i, file := range files {
		path := norm.NFC.String(file.Path)
		collision := slices.IndexFunc(files[:i], func(prior adapters.CapturedFile) bool {
			return strings.EqualFold(norm.NFC.String(prior.Path), path)
		})
		if collision >= 0 {
			return fmt.Errorf("%s and %s: command filenames collide", files[collision].Path, file.Path)
		}
		if slices.Contains(p.old.Files, file.Path) && !slices.Contains(p.old.Commands[target], file.Path) {
			return fmt.Errorf("%s: user-level command collides with another managed file", file.Path)
		}
		if err := p.add(file.Path, []byte(file.Content), 0o644); err != nil {
			return err
		}
		p.next.Commands[target] = append(p.next.Commands[target], file.Path)
	}
	return nil
}

func (p *userPlan) planHookFiles(target string, g userTarget) error {
	if g.hooksDir == "" {
		return nil
	}
	hooks := adapters.TargetHooksForEmit(target, p.bundle.HooksFor(target), p.notes)
	adapters.NotePortableHookGaps(target, p.bundle.Hooks, p.notes)
	dir := g.path(p.home, g.hooksDir)
	namedJSONHooks := target == "kiro" || target == "grok"
	if namedJSONHooks {
		p.showsHooks(target)
	}
	addHookFile := func(path string, data []byte, mode fs.FileMode) error {
		if err := p.add(path, data, mode); err != nil {
			return err
		}
		p.next.HookFiles[target] = append(p.next.HookFiles[target], path)
		// Kiro and Grok write one file per hook, named after it.
		if name, ok := strings.CutSuffix(filepath.Base(path), ".json"); ok && namedJSONHooks && filepath.Dir(path) == dir {
			var record any
			if json.Unmarshal(data, &record) == nil {
				p.showHook(target, name, record)
			}
		}
		return nil
	}
	return addUserHookFiles(p.home, p.source, target, g, hooks, p.onUnsupported, addHookFile, p.notes)
}

func (p *userPlan) planJSONHooks(target string, g userTarget) error {
	if g.hooks == "" {
		return nil
	}
	b, old, next := p.bundle, p.old, &p.next
	next.Hooks[target] = map[string][]any{}
	path := g.path(p.home, g.hooks)
	if g.hooksFormat == "antigravity" {
		b.Hooks = slices.DeleteFunc(slices.Clone(b.Hooks), func(h spec.Entry) bool { return !explicitAntigravityHomeHook(h) })
	}
	hooks := adapters.TargetHooksForEmit(target, b.HooksFor(target), p.notes)
	if target == "codebuddy" {
		if err := codebuddy.ValidateUserHooks(hooks); err != nil {
			return err
		}
	}
	adapters.NotePortableHookGaps(target, b.Hooks, p.notes)
	keepTarget := false
	if target == "cursor" {
		var err error
		if hooks, keepTarget, err = p.withoutDroppedCursorHooks(hooks, g.hooks); err != nil {
			return err
		}
	}
	if g.hooksFormat == "augment" {
		augment.NoteUserHookGaps(hooks, p.notes)
	}
	if g.hooksFormat == "openhands" {
		hooks = p.openhandsUserHooks(hooks)
	}
	scriptsDir := filepath.Join(filepath.Dir(path), "hooks")
	if err := p.planHookScripts(target, g, hooks, scriptsDir); err != nil {
		return err
	}
	if err := adapters.ReportHookProjectRoot(target, hooks, p.onUnsupported, true, p.notes); err != nil {
		return err
	}
	if g.hooksFormat == "antigravity" {
		return p.planAntigravityHooks(path, scriptsDir, hooks)
	}
	hookTarget := userHookTarget{notes: p.notes, name: target, mode: g.hookTarget, args: g.hookArgs, foldArgs: g.hookFoldArgs, timeout: g.hookTimeout, specHooks: len(hooks), keepTarget: keepTarget, ownFile: g.hooks != g.settings.path && g.hooks != g.mcp.path, scriptsDir: scriptsDir, goos: p.platform}
	if !strings.HasSuffix(g.hooksFormat, "-toml") {
		p.showsHooks(target)
		hookTarget.record = func(entry spec.Entry, item any) { p.showHook(target, entry.Name, item) }
	}
	if g.bridge && p.body != "" {
		bridge, command, script, mode := userContextBridge(filepath.Dir(path), p.body, g.bridgeKey)
		if err := p.add(bridge, []byte(script), mode); err != nil {
			return err
		}
		hooks = append(append([]spec.Entry{}, hooks...), spec.Entry{Meta: map[string]any{"event": g.bridgeEvent, "command": command}})
	}
	if strings.HasSuffix(g.hooksFormat, "-toml") {
		return nil
	}
	if g.hooksFormat == "openhands" {
		return p.planOpenhandsSDKHooks(path, hookTarget, hooks)
	}
	merge, err := mergeUserHooks(path, g.hooksFormat, hookTarget, hooks, old.Hooks[target], next.Hooks[target], old.HookContainers[target], old.legacyHookContainers, p.warn)
	if next.HookContainers == nil {
		next.HookContainers = map[string][]string{}
	}
	next.HookContainers[target] = merge.created
	if len(merge.created) == 0 {
		delete(next.HookContainers, target)
	}
	doc := merge.data
	if errors.Is(err, errUserFileUnchanged) {
		if slices.Contains(old.Files, path) {
			next.Files = append(next.Files, path)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if doc == nil {
		p.emptied[path] = true
		if merge.read != nil && !merge.read.absent {
			p.guardRemoval(path, merge.read)
		}
		return nil
	}
	if target == "codex" {
		codex.NoteHookTrust(path, doc, p.notes)
	}
	// Ownership of a hooks file is per entry, so it carries no sum.
	placed, err := p.place(path, doc, 0o644)
	if err != nil {
		return err
	}
	if placed {
		next.Files = append(next.Files, path)
	}
	// The write stops if the file changed after the merge read it.
	if w := &p.writes[p.seen[path]]; w.planned == nil {
		w.planned = merge.read
	}
	return nil
}

// planHookScripts places the portable wrapper and each neutral script the
// target's hooks run from scriptsDir.
func (p *userPlan) planHookScripts(target string, g userTarget, hooks []spec.Entry, scriptsDir string) error {
	if wrapper, ok := adapters.PortableHookWrapperScript(hooks, target, scriptsDir); ok {
		if err := p.addHookScript(target, wrapper.Path, wrapper.Body, wrapper.Mode); err != nil {
			return err
		}
	}
	for _, hook := range hooks {
		if target == "copilot" || strings.HasSuffix(g.hooksFormat, "-toml") {
			hook.Meta = adapters.ResolveMeta(hook.Meta, target)
		}
		if event, _ := hook.Meta["event"].(string); event == "" {
			continue
		}
		type sourceCommand struct {
			value   string
			literal bool
		}
		var commands []sourceCommand
		literal := len(jsonvalue.StringSlice(hook.Meta["args"])) > 0
		for _, command := range userHookCommands(hook.Meta["command"]) {
			commands = append(commands, sourceCommand{command, literal})
		}
		if target == "codex" || target == "copilot" || target == "vibe" || target == "kimi" {
			if windows, _ := hook.Meta["commandWindows"].(string); windows != "" {
				windowsLiteral := false
				if target == "vibe" || target == "kimi" {
					windowsLiteral = literal
				}
				commands = append(commands, sourceCommand{windows, windowsLiteral})
			}
		}
		for _, command := range commands {
			scripts, err := adapters.NeutralHookScriptsFor(hook, command.value, target, filepath.Join(p.source, "scripts"), scriptsDir, command.literal)
			if err != nil {
				return err
			}
			for _, script := range scripts {
				if err := p.addHookScript(target, script.Path, script.Body, script.Mode); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (p *userPlan) addHookScript(target, path string, body []byte, mode fs.FileMode) error {
	if err := p.add(path, body, mode); err != nil {
		return err
	}
	p.next.HookFiles[target] = append(p.next.HookFiles[target], path)
	return nil
}

// snapshotTOML records each path as it is before any merge edits it.
func (p *userPlan) snapshotTOML(target string, paths []string) error {
	g := p.target(target)
	old := p.old
	for _, path := range paths {
		if path == "" || p.initialTOML[path] != nil {
			continue
		}
		snapshot, err := snapshotFile(path)
		if err != nil {
			return err
		}
		p.initialTOML[path] = snapshot
		if target == "vibe" && (path == g.mcpPath(p.home) || path == old.MCPPaths[target] || path == g.path(p.home, g.settings.path) || path == old.SettingsPaths[target]) {
			if err := validateVibeMCPDocument(path, snapshot.data); err != nil {
				return err
			}
		}
	}
	return nil
}

// snapshotTargetTOML snapshots every TOML file a target with TOML arrays
// may edit, at its current and its recorded paths.
func (p *userPlan) snapshotTargetTOML(target string, g userTarget) error {
	if g.mcp.format != "toml-array" && !strings.HasSuffix(g.hooksFormat, "-toml") {
		return nil
	}
	paths := []string{p.old.SettingsPaths[target], p.old.MCPPaths[target], p.old.HookPaths[target]}
	if g.settings.path != "" {
		paths = append(paths, g.path(p.home, g.settings.path))
	}
	if g.mcp.path != "" {
		paths = append(paths, g.mcpPath(p.home))
	}
	if g.hooks != "" {
		paths = append(paths, g.path(p.home, g.hooks))
	}
	return p.snapshotTOML(target, paths)
}

// placeEdit plans a key-level edit of a user file another program may
// also write.
func (p *userPlan) placeEdit(path string, m userSettingsMerge, mode fs.FileMode) error {
	return p.placeEditFromSnapshot(path, m, mode, nil)
}

func (p *userPlan) placeEditFromSnapshot(path string, m userSettingsMerge, mode fs.FileMode, snapshot *diskSnapshot) error {
	if m.data == nil && len(m.adopted) == 0 {
		return nil
	}
	next := &p.next
	i, planned := p.seen[path]
	if !planned {
		data := m.data
		if data == nil {
			var err error
			if data, err = os.ReadFile(path); err != nil {
				return fmt.Errorf("read %s: %w", path, err)
			}
		}
		p.seen[path] = len(p.writes)
		p.writes = append(p.writes, userWrite{path: path, data: data, mode: mode})
		i = len(p.writes) - 1
	} else if m.data != nil {
		p.writes[i].data = m.data
	}
	w := &p.writes[i]
	if w.planned == nil {
		if snapshot == nil {
			snapshot = p.initialTOML[path]
		}
		if snapshot == nil {
			var err error
			snapshot, err = snapshotFile(path)
			if err != nil {
				return err
			}
		}
		w.planned = snapshot
	}
	// A user file this run creates is recorded, so a later run can
	// remove it once nothing is left in it.
	if w.planned.absent {
		if !slices.Contains(next.Files, path) {
			next.Files = append(next.Files, path)
		}
		if !slices.Contains(next.Created, path) {
			next.Created = append(next.Created, path)
		}
	}
	w.addTarget(p.current)
	w.changes = append(w.changes, m.changes...)
	w.adopted = append(w.adopted, m.adopted...)
	w.conflicts = append(w.conflicts, m.conflicts...)
	// A file a removal would sweep, such as a hooks file with no
	// hooks left, stays while it holds managed keys.
	if slices.Contains(p.old.Files, path) {
		next.Files = append(next.Files, path)
	}
	return nil
}

// baseFor returns the content a merge into path starts from: what this
// run planned there, or nil to read the disk.
func (p *userPlan) baseFor(path string) []byte {
	if i, planned := p.seen[path]; planned {
		return p.writes[i].data
	}
	if p.emptied[path] {
		return []byte("{}\n")
	}
	if initial, ok := p.initialTOML[path]; ok {
		if initial.data == nil {
			return []byte{}
		}
		return initial.data
	}
	return nil
}

func (p *userPlan) planSettings(target string, g userTarget) error {
	b, old, next, home, warn := p.bundle, p.old, &p.next, p.home, p.warn
	want := userSettingsFor(target, g, b.Settings, p.notes)
	var wantRules map[string][]string
	if g.settings.permissionLists {
		var err error
		wantRules, err = userPermissionRules(target, b.Settings, p.onUnsupported, p.notes)
		if err != nil {
			return err
		}
	}
	if g.settings.path == "" {
		return nil
	}
	path := g.path(home, g.settings.path)
	previous := old.Settings[target]
	if g.settings.toolOwned && len(want) == 0 && len(previous) == 0 && old.SettingsPaths[target] == "" {
		if mode, _ := homeToolMode(p.approvals, target); mode != config.ApprovalsReview {
			return nil
		}
	}
	previousRules := old.PermissionRules[target]
	originals := old.SettingsOriginals[target]
	parents := jsonParents{created: old.SettingsParents[target]}
	// Keys recorded in a file the root no longer resolves to go
	// from that file, and the new one starts unowned.
	if moved := old.SettingsPaths[target]; moved != "" && moved != path {
		m, _, err := mergeUserPersonal(moved, g.settings.format, p.baseFor(moved), nil, previous, originals, parents, nil, target, warn, p.notes)
		if err != nil {
			return err
		}
		if m, _, err = withUserPermissionRules(moved, m, p.baseFor(moved), nil, previousRules, parents); err != nil {
			return err
		}
		if err := p.placeEdit(moved, m, g.settings.fileMode()); err != nil {
			return err
		}
		previous = nil
		previousRules = nil
		originals = nil
		parents = jsonParents{}
	}
	want, previous, err := p.approvalsReviewSetting(target, path, g.settings.format, want, previous)
	if err != nil {
		return err
	}
	m, originals, err := mergeUserPersonal(path, g.settings.format, p.baseFor(path), want, previous, originals, parents, personalNativeKeys(target, g.settings, b.Settings), target, warn, p.notes)
	if err != nil {
		return err
	}
	if originals != nil {
		next.SettingsOriginals[target] = originals
	}
	var rules map[string][]string
	if g.settings.permissionLists {
		if m, rules, err = withUserPermissionRules(path, m, p.baseFor(path), wantRules, previousRules, parents); err != nil {
			return err
		}
	}
	if len(rules) > 0 {
		next.PermissionRules[target] = rules
		next.SettingsPaths[target] = path
	}
	if len(m.owned) > 0 {
		next.Settings[target] = m.owned
		next.SettingsPaths[target] = path
	}
	if len(m.parents) > 0 {
		next.SettingsParents[target] = m.parents
	}
	mode := g.settings.fileMode()
	if g.mcp.private && path == g.mcpPath(home) {
		mode = 0o600
	}
	return p.placeEdit(path, m, mode)
}

func (p *userPlan) planTOMLArrays(target string, g userTarget) error {
	if g.mcp.format == "toml-array" {
		if err := p.planMCPArray(target, g); err != nil {
			return err
		}
	}
	if strings.HasSuffix(g.hooksFormat, "-toml") {
		return p.planHookArray(target, g)
	}
	return nil
}

func (p *userPlan) planMCPArray(target string, g userTarget) error {
	path := g.mcpPath(p.home)
	previous := p.old.MCP[target]
	if moved := p.old.MCPPaths[target]; moved != "" && moved != path {
		if _, err := p.planArray(target, moved, g.mcp.key, nil, previous); err != nil {
			return err
		}
		previous = nil
	}
	records, err := adapters.UserMCPArrayRecords(target, p.bundle.MCPs, p.notes)
	if err != nil {
		return err
	}
	want, err := textedit.NamedTOMLRecords(path, records)
	if err != nil {
		return err
	}
	m, err := p.planArray(target, path, g.mcp.key, want, previous)
	if err != nil {
		return err
	}
	if len(m.owned) > 0 {
		p.next.MCP[target] = m.owned
		p.next.MCPPaths[target] = path
	}
	return nil
}

func (p *userPlan) planHookArray(target string, g userTarget) error {
	old, next := p.old, &p.next
	path := g.path(p.home, g.hooks)
	previous, err := textedit.NamedTOMLAnyRecords(path, old.Hooks[target]["records"])
	if target == "kimi" {
		previous, err = kimiHookPrevious(path, old.Hooks[target]["records"])
	}
	if err != nil {
		return err
	}
	if moved := old.HookPaths[target]; moved != "" && moved != path {
		if _, err := p.planArray(target, moved, "hooks", nil, previous); err != nil {
			return err
		}
		previous = nil
	}
	p.showsHooks(target)
	var records []map[string]any
	for _, hook := range p.bundle.HooksFor(target) {
		native, err := adapters.UserHookArrayRecordsForPlatform(target, []spec.Entry{hook}, filepath.Join(filepath.Dir(path), "hooks"), p.platform, p.notes)
		if err != nil {
			return err
		}
		records = append(records, native...)
		for _, record := range native {
			p.showHook(target, hook.Name, adapters.CanonicalUserArrayRecord(target, "hooks", record))
		}
	}
	want, err := textedit.NamedTOMLRecords(path, records)
	if target == "kimi" {
		want, err = kimiHookRecordsByID(records), nil
	}
	if err != nil {
		return err
	}
	m, err := p.planArray(target, path, "hooks", want, previous)
	if err != nil {
		return err
	}
	next.Hooks[target] = map[string][]any{}
	delete(next.HookPaths, target)
	for _, name := range slices.Sorted(maps.Keys(m.owned)) {
		next.Hooks[target]["records"] = append(next.Hooks[target]["records"], m.owned[name])
	}
	if len(m.owned) > 0 {
		next.HookPaths[target] = path
	}
	return nil
}

// planArray merges the records sync owns into the TOML array of tables
// at parent in path, keeping each record's recorded layout.
func (p *userPlan) planArray(target, path, parent string, want map[string]map[string]any, previous map[string]any) (userSettingsMerge, error) {
	next := &p.next
	var snapshot *diskSnapshot
	base := p.baseFor(path)
	if i, ok := p.seen[path]; ok {
		snapshot = p.writes[i].planned
	}
	if snapshot == nil {
		snapshot = p.initialTOML[path]
	}
	if snapshot == nil {
		var err error
		snapshot, err = snapshotFile(path)
		if err != nil {
			return userSettingsMerge{}, err
		}
	}
	if base == nil {
		base = snapshot.data
	}
	key := path + "\x00" + parent
	unnamed := target == "kimi" && parent == "hooks"
	if unnamed {
		doc, err := textedit.DecodeTOMLDocument(path, base)
		if err != nil {
			return userSettingsMerge{}, err
		}
		records, err := textedit.NativeTOMLRecords(path, parent, doc[parent])
		if err != nil {
			return userSettingsMerge{}, err
		}
		for id, desired := range want {
			for _, have := range records {
				if jsonvalue.SameSetting(adapters.CanonicalUserArrayRecord(target, parent, have), adapters.CanonicalUserArrayRecord(target, parent, desired)) {
					want[id] = have
					break
				}
			}
		}
	}
	existing, _, err := scanTOMLArrayWithIdentity(path, base, parent, want, previous, unnamed)
	if err != nil {
		return userSettingsMerge{}, err
	}
	if target == "vibe" && parent == "mcp_servers" {
		if p.vibeMCPAliases == nil {
			p.vibeMCPAliases = map[string]string{}
		}
		want, err = reconcileVibeMCPNames(path, want, existing, previous, p.vibeMCPAliases)
		if err != nil {
			return userSettingsMerge{}, err
		}
	}
	for id, desired := range want {
		if have, ok := existing[id]; ok && jsonvalue.SameSetting(adapters.CanonicalUserArrayRecord(target, parent, have.value), adapters.CanonicalUserArrayRecord(target, parent, desired)) {
			want[id] = have.value
		}
	}
	rebased, err := rebaseTOMLArrayLayouts(path, parent, snapshot.data, base, next.TOMLArrays[key], want, previous, unnamed)
	if err != nil {
		return userSettingsMerge{}, err
	}
	m, layouts, err := mergeTOMLArrayRecords(path, base, parent, want, previous, rebased, unnamed)
	if err != nil {
		return m, err
	}
	if target == "vibe" && parent == "mcp_servers" {
		final := m.data
		if final == nil {
			final = base
		}
		if err := validateVibeMCPDocument(path, final); err != nil {
			return m, err
		}
	}
	if len(m.owned) > 0 && slices.Contains(p.old.Files, path) {
		next.Files = append(next.Files, path)
	}
	if len(layouts) > 0 {
		next.TOMLArrays[key] = layouts
	} else {
		delete(next.TOMLArrays, key)
	}
	if err := p.placeEdit(path, m, 0o600); err != nil {
		return m, err
	}
	if i, ok := p.seen[path]; ok {
		p.writes[i].planned = snapshot
	}
	return m, nil
}

func (p *userPlan) planMCP(target string, g userTarget) error {
	old := p.old
	if g.mcp.path == "" || g.mcp.format == "toml-array" || (g.mcp.retired != "" && len(old.MCP[target]) == 0) {
		return nil
	}
	path := g.mcpPath(p.home)
	previous := old.MCP[target]
	mcps := p.bundle.MCPs
	if g.mcp.retired != "" {
		mcps = nil
	}
	if moved := old.MCPPaths[target]; moved != "" && moved != path {
		if _, err := p.planMCPEdit(moved, target, g.mcp, nil, previous); err != nil {
			return err
		}
		previous = nil
	}
	m, err := p.planMCPEdit(path, target, g.mcp, mcps, previous)
	if err != nil {
		return err
	}
	if len(m.owned) > 0 {
		p.next.MCP[target] = m.owned
		p.next.MCPPaths[target] = path
	}
	return nil
}

func (p *userPlan) planMCPEdit(path, target string, file userMCPFile, mcps []spec.Entry, previous map[string]any) (userSettingsMerge, error) {
	base := p.baseFor(path)
	var snapshot *diskSnapshot
	if file.guardRead && base == nil {
		var err error
		snapshot, err = snapshotFile(path)
		if err != nil {
			return userSettingsMerge{}, err
		}
		base = snapshot.data
		if snapshot.absent {
			base = []byte{}
		}
	}
	merge, err := mergeUserMCP(path, file, base, target, mcps, previous, p.notes)
	if err != nil {
		return userSettingsMerge{}, err
	}
	return merge, p.placeEditFromSnapshot(path, merge, file.fileMode(), snapshot)
}

// finalize drops user files left empty, then settles the owned file
// list, the created list, and the sums.
func (p *userPlan) finalize() {
	old, next := p.old, &p.next
	// A user file sync created goes once nothing is left in it, rather
	// than staying behind as an empty document.
	for i := 0; i < len(p.writes); i++ {
		w := p.writes[i]
		if w.owned || !emptyUserDocument(w.data) || !slices.Contains(next.Created, w.path) {
			continue
		}
		p.writes = slices.Delete(p.writes, i, i+1)
		i--
		next.Files = removePaths(next.Files, []string{w.path})
		next.Created = removePaths(next.Created, []string{w.path})
		if w.planned != nil && !w.planned.absent {
			p.guardRemoval(w.path, w.planned)
		}
	}
	for _, paths := range next.Agents {
		next.Files = append(next.Files, paths...)
	}
	for _, paths := range next.Skills {
		next.Files = append(next.Files, paths...)
	}
	for _, paths := range next.Commands {
		next.Files = append(next.Files, paths...)
	}
	for _, paths := range next.HookFiles {
		next.Files = append(next.Files, paths...)
	}
	slices.Sort(next.Files)
	next.Files = slices.Compact(next.Files)
	// Always a list, so the state file keeps one spelling for no files.
	if next.Files == nil {
		next.Files = []string{}
	}
	next.Created = slices.DeleteFunc(next.Created, func(path string) bool { return !slices.Contains(next.Files, path) })
	slices.Sort(next.Created)
	next.Created = slices.Compact(next.Created)
	if len(next.Created) == 0 {
		next.Created = nil
	}
	next.Sums = map[string]string{}
	for _, path := range next.Files {
		if sum, ok := old.Sums[path]; ok {
			next.Sums[path] = sum
		}
	}
	for _, w := range p.writes {
		delete(next.Sums, w.path)
		if w.owned {
			next.Sums[w.path] = next.ownedFileSum(w.path, w.data)
		}
	}
}
