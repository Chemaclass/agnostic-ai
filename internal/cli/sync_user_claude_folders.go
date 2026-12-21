package cli

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// claudeFolderState records what sync owns in one listed Claude Code
// config folder, under the home that listed it.
type claudeFolderState struct {
	Home string `json:"home"`
	userState
}

// userPlanInput is what one user-level sync plans from.
type userPlanInput struct {
	home, source                 string
	targets, configured, dropped []string
	// claudeDirs are the folders claude-config-dirs lists. Empty writes
	// the one folder CLAUDE_CONFIG_DIR or ~/.claude names.
	claudeDirs    []string
	intro         []byte
	bundle        spec.Bundle
	old           userState
	explicit      bool
	warn          io.Writer
	onUnsupported string
	platform      string
	notes         *adapters.Notes
}

// userPlans is a user-level sync planned for every target and every
// Claude Code config folder.
type userPlans struct {
	main    *userPlan
	folders []*userPlan
	writes  []userWrite
	// old and next hold the ownership of the whole run: old flattened over
	// every folder, next as the state file records it.
	old, next userState
	// owned lists every file the run still owns afterwards.
	owned []string
	trees []string
}

// planUser plans the run. With claude-config-dirs set, each listed folder
// is planned on its own, against its own record of what sync placed
// there, and a recorded folder that left the list is emptied of it.
func planUser(in userPlanInput) (*userPlans, error) {
	old, folders := in.old, []claudeFolder(nil)
	targets := in.targets
	switch {
	case slices.Contains(targets, "claude") && len(in.claudeDirs)+len(old.ClaudeFolders) > 0:
		old, folders = claudeFolders(in)
		if len(in.claudeDirs) > 0 {
			targets = slices.DeleteFunc(slices.Clone(targets), func(t string) bool { return t == "claude" })
		}
	case slices.Contains(in.dropped, "claude") && len(old.ClaudeFolders) > 0:
		for _, dir := range slices.Sorted(maps.Keys(old.ClaudeFolders)) {
			folders = append(folders, claudeFolder{dir: dir, target: claudeTargetIn(in.home, dir), old: old.ClaudeFolders[dir].userState, dropped: true})
		}
	}
	warn := in.warn
	if len(folders) > 0 {
		warn = &onceWriter{to: warn, seen: map[string]bool{}}
	}
	main, err := runUserPlan(in.home, in.source, targets, in.configured, in.dropped, in.intro, in.bundle, old, agentFailure(in.explicit, warn), warn, in.onUnsupported, in.platform, in.notes)
	if err != nil {
		return nil, err
	}
	run := &userPlans{main: main, writes: main.writes, old: flatUserState(old, folders), next: main.next, owned: slices.Clone(main.next.Files)}
	for _, target := range slices.Concat(targets, in.dropped) {
		run.trees = append(run.trees, userTargets[target].trees(in.home)...)
	}
	if len(folders) == 0 {
		return run, nil
	}
	run.next.ClaudeFolders = map[string]claudeFolderState{}
	notes := in.notes
	if slices.Contains(targets, "claude") {
		notes = adapters.DiscardNotes
	}
	for _, folder := range folders {
		p, err := folder.plan(in, warn, notes)
		if err != nil {
			return nil, err
		}
		notes = adapters.DiscardNotes
		if err := run.addFolder(p); err != nil {
			return nil, err
		}
		if !folder.unlisted {
			run.next.ClaudeFolders[folder.dir] = claudeFolderState{Home: in.home, userState: p.next}
		}
	}
	if len(run.next.ClaudeFolders) == 0 {
		run.next.ClaudeFolders = nil
	}
	return run, nil
}

// skillFiles lists every skill file the run places.
func (r *userPlans) skillFiles() []string {
	var out []string
	for _, p := range append([]*userPlan{r.main}, r.folders...) {
		for _, paths := range p.next.Skills {
			out = append(out, paths...)
		}
	}
	return out
}

func (r *userPlans) addFolder(p *userPlan) error {
	for _, w := range p.writes {
		i := slices.IndexFunc(r.writes, func(have userWrite) bool { return have.path == w.path })
		if i < 0 {
			r.writes = append(r.writes, w)
			continue
		}
		if !bytes.Equal(r.writes[i].data, w.data) {
			return fmt.Errorf("%s: two user-level targets emit different content to one path", w.path)
		}
		r.writes[i].addTarget("claude")
	}
	r.folders = append(r.folders, p)
	r.owned = append(r.owned, p.next.Files...)
	g := p.target("claude")
	r.trees = append(r.trees, g.trees(p.home)...)
	for path, guard := range p.next.removalGuards {
		if r.next.removalGuards == nil {
			r.next.removalGuards = map[string]*diskSnapshot{}
		}
		r.next.removalGuards[path] = guard
	}
	return nil
}

// removals lists the files the run no longer owns. One that a link makes
// the same file as one still owned stays: folders of two accounts may
// share a skills folder.
func (r *userPlans) removals() []string {
	gone := removedUserFiles(r.old.Files, r.owned, r.writes...)
	if len(r.folders) == 0 || len(gone) == 0 {
		return gone
	}
	kept := map[string]bool{}
	for _, path := range r.owned {
		kept[config.ResolveSourceExisting(path)] = true
	}
	return slices.DeleteFunc(gone, func(path string) bool { return kept[config.ResolveSourceExisting(path)] })
}

// display is the plan the Apply confirm lists commands from: the main
// plan with what each folder runs added under claude.
func (r *userPlans) display(targets []string) *userPlan {
	if len(r.folders) == 0 {
		return r.main
	}
	p := *r.main
	p.targets = targets
	p.shown, p.next.MCP = maps.Clone(p.shown), maps.Clone(p.next.MCP)
	if p.next.MCP == nil {
		p.next.MCP = map[string]map[string]any{}
	}
	for _, folder := range r.folders {
		if records, ok := folder.shown["claude"]; ok {
			merged := maps.Clone(p.shown["claude"])
			if merged == nil {
				merged = map[string][]any{}
			}
			for name, items := range records {
				merged[name] = slices.Concat(merged[name], items)
			}
			p.shown["claude"] = merged
		}
		if servers := folder.next.MCP["claude"]; len(servers) > 0 {
			merged := maps.Clone(servers)
			maps.Copy(merged, p.next.MCP["claude"])
			p.next.MCP["claude"] = merged
		}
	}
	return &p
}

// claudeFolder is one Claude Code config folder a run plans.
type claudeFolder struct {
	dir    string
	target userTarget
	old    userState
	// unlisted marks a folder that left the list, which sync cleans up.
	unlisted bool
	// dropped marks a run whose home config no longer selects claude.
	dropped bool
}

func (f claudeFolder) plan(in userPlanInput, warn io.Writer, notes *adapters.Notes) (*userPlan, error) {
	bundle, intro := in.bundle, in.intro
	targets, dropped := []string{"claude"}, []string(nil)
	switch {
	case f.unlisted:
		bundle, intro = spec.Bundle{}, nil
	case f.dropped:
		targets, dropped = nil, []string{"claude"}
	}
	p := newUserPlan(in.home, in.source, in.platform, targets, intro, bundle, f.old, agentFailure(in.explicit, warn), warn, in.onUnsupported, notes)
	p.claude, p.unlisted = &f.target, f.unlisted
	p.dropped, p.configured = dropped, in.configured
	if p.configured == nil {
		p.configured = in.targets
	}
	if err := p.run(); err != nil {
		return nil, fmt.Errorf("%s: %w", f.dir, err)
	}
	return p, nil
}

// claudeFolders splits the recorded ownership by config folder and
// returns what is left for the main plan. Without a list the one folder
// in use returns to the main plan, and the others are cleaned up.
func claudeFolders(in userPlanInput) (userState, []claudeFolder) {
	var main userState
	var records map[string]userState
	listed := in.claudeDirs
	if len(listed) > 0 {
		main, records = splitClaudeState(in.old, in.home, listed)
	} else {
		main, records = joinClaudeState(in.old, currentClaudeDir(in.home))
	}
	var folders []claudeFolder
	for _, dir := range listed {
		folders = append(folders, claudeFolder{dir: dir, target: claudeTargetIn(in.home, dir), old: records[dir]})
	}
	for _, dir := range slices.Sorted(maps.Keys(records)) {
		if !slices.Contains(listed, dir) {
			folders = append(folders, claudeFolder{dir: dir, target: claudeTargetIn(in.home, dir), old: records[dir], unlisted: true})
		}
	}
	if len(listed) > 0 {
		shareLinkedSurfaces(in.home, folders)
	}
	return main, folders
}

// currentClaudeDir is the one folder sync writes without a list.
func currentClaudeDir(home string) string {
	if dir := os.Getenv(userTargets["claude"].rootEnv); dir != "" {
		return filepath.Clean(dir)
	}
	return filepath.Join(home, ".claude")
}

// claudeTargetIn is the claude target with every surface under dir,
// whatever CLAUDE_CONFIG_DIR says.
func claudeTargetIn(home, dir string) userTarget {
	g := userTargets["claude"]
	g.fixedRoot = dir
	// Claude Code reads ~/.claude.json only while CLAUDE_CONFIG_DIR is
	// unset, as it is for a session of its default folder.
	g.fixedDefault = conversations.DefaultClaudeDir(home, dir)
	return g
}

// listedClaudeDirs reads the folders sync writes the claude target to.
// skipBroken is set under -t, which works beside a broken home config,
// but never once folders are recorded: they would look unlisted.
func listedClaudeDirs(source, home string, old userState, targets []string, skipBroken io.Writer) ([]string, error) {
	if !slices.Contains(targets, "claude") {
		return nil, nil
	}
	dirs, err := loadUserClaudeDirs(source, home)
	if err == nil {
		return distinctClaudeDirs(dirs), nil
	}
	if skipBroken == nil || len(old.ClaudeFolders) > 0 {
		return nil, err
	}
	if _, werr := fmt.Fprintf(skipBroken, "warning: %v; writing one Claude Code config folder: $CLAUDE_CONFIG_DIR, or ~/.claude\n", err); werr != nil {
		return nil, fmt.Errorf("write user-level config warning: %w", werr)
	}
	return nil, nil
}

// distinctClaudeDirs drops a folder that a link makes the same as an
// earlier one.
func distinctClaudeDirs(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if resolved := config.ResolveSourceExisting(dir); !seen[resolved] {
			seen[resolved] = true
			out = append(out, dir)
		}
	}
	return out
}

// splitClaudeState moves what old records for claude into one record per
// folder. Files go to the folder that holds them; keys of user files go
// to the folder the last sync wrote.
func splitClaudeState(old userState, home string, listed []string) (userState, map[string]userState) {
	records := map[string]userState{}
	for dir, folder := range old.ClaudeFolders {
		records[dir] = folder.userState
	}
	main := old
	main.ClaudeFolders = nil
	root := recordedClaudeDir(old, home, listed)
	dirs := slices.Clone(listed)
	if !slices.Contains(dirs, root) {
		dirs = append(dirs, root)
	}
	others := map[string]bool{}
	for _, owned := range []map[string][]string{old.Agents, old.Skills, old.Commands, old.HookFiles} {
		for target, paths := range owned {
			for _, path := range paths {
				others[path] = others[path] || target != "claude"
			}
		}
	}
	main.Files, main.Created, main.Sums = slices.Clone(old.Files), slices.Clone(old.Created), maps.Clone(old.Sums)
	for _, dir := range dirs {
		if _, recorded := records[dir]; recorded {
			continue
		}
		g := claudeTargetIn(home, dir)
		trees, files := g.trees(home), append(g.filesForOS(home, ""), g.mcpPath(home))
		if dir == root {
			files = append(files, old.SettingsPaths["claude"], old.MCPPaths["claude"])
		}
		holds := func(path string) bool {
			return !others[path] && (inManagedTree(path, trees) || slices.Contains(files, path))
		}
		folder := userState{Version: userStateVersion, legacyHookContainers: old.legacyHookContainers && dir == root}
		folder.Files, folder.Created, folder.Sums = takePaths(&main, holds)
		folder.Agents = claudePaths(old.Agents, holds)
		folder.Skills = claudePaths(old.Skills, holds)
		folder.HookFiles = claudePaths(old.HookFiles, holds)
		if dir == root {
			folder.copyClaudeKeys(old)
		}
		if !folder.recordsNothing() {
			records[dir] = folder
		}
	}
	main.dropClaude()
	return main, records
}

// joinClaudeState returns the record of dir to the main state, for a run
// without a list, and the records of the other folders.
func joinClaudeState(old userState, dir string) (userState, map[string]userState) {
	main := old
	main.ClaudeFolders = nil
	records := map[string]userState{}
	for recorded, folder := range old.ClaudeFolders {
		if recorded != dir {
			records[recorded] = folder.userState
			continue
		}
		main.dropClaude()
		main.Files = slices.Concat(main.Files, folder.Files)
		main.Created = slices.Concat(main.Created, folder.Created)
		main.Sums = mergedMap(main.Sums, folder.Sums)
		main.Agents = mergedMap(main.Agents, folder.Agents)
		main.Skills = mergedMap(main.Skills, folder.Skills)
		main.HookFiles = mergedMap(main.HookFiles, folder.HookFiles)
		main.copyClaudeKeys(folder.userState)
	}
	return main, records
}

func mergedMap[V any](a, b map[string]V) map[string]V {
	out := maps.Clone(a)
	if out == nil {
		out = map[string]V{}
	}
	maps.Copy(out, b)
	return out
}

// takePaths moves the owned paths holds accepts out of s.
func takePaths(s *userState, holds func(string) bool) (files, created []string, sums map[string]string) {
	sums = map[string]string{}
	take := func(paths []string) (taken, left []string) {
		for _, path := range paths {
			if holds(path) {
				taken = append(taken, path)
			} else {
				left = append(left, path)
			}
		}
		return taken, left
	}
	files, s.Files = take(s.Files)
	created, s.Created = take(s.Created)
	for _, path := range files {
		if sum, ok := s.Sums[path]; ok {
			sums[path] = sum
			delete(s.Sums, path)
		}
	}
	return files, created, sums
}

func claudePaths(owned map[string][]string, holds func(string) bool) map[string][]string {
	var paths []string
	for _, path := range owned["claude"] {
		if holds(path) {
			paths = append(paths, path)
		}
	}
	// Never nil: a state without skill records predates them.
	if len(paths) == 0 {
		return map[string][]string{}
	}
	return map[string][]string{"claude": paths}
}

// copyClaudeKeys copies the hook entries, settings keys and MCP servers
// from records for claude, with the files that hold them.
func (s *userState) copyClaudeKeys(from userState) {
	s.Hooks = withClaude(s.Hooks, from.Hooks)
	s.HookContainers = withClaude(s.HookContainers, from.HookContainers)
	s.Settings = withClaude(s.Settings, from.Settings)
	s.PermissionRules = withClaude(s.PermissionRules, from.PermissionRules)
	s.SettingsOriginals = withClaude(s.SettingsOriginals, from.SettingsOriginals)
	s.SettingsParents = withClaude(s.SettingsParents, from.SettingsParents)
	s.SettingsPaths = withClaude(s.SettingsPaths, from.SettingsPaths)
	s.copyClaudeMCP(from)
}

func (s *userState) copyClaudeMCP(from userState) {
	s.MCP = withClaude(s.MCP, from.MCP)
	s.MCPPaths = withClaude(s.MCPPaths, from.MCPPaths)
}

func withClaude[V any](to, from map[string]V) map[string]V {
	value, ok := from["claude"]
	if !ok {
		return to
	}
	return mergedMap(to, map[string]V{"claude": value})
}

func withoutClaude[V any](m map[string]V) map[string]V {
	out := maps.Clone(m)
	delete(out, "claude")
	return out
}

// dropClaude forgets what s records under the claude target.
func (s *userState) dropClaude() {
	s.Agents, s.Skills, s.HookFiles = withoutClaude(s.Agents), withoutClaude(s.Skills), withoutClaude(s.HookFiles)
	s.Hooks, s.HookContainers = withoutClaude(s.Hooks), withoutClaude(s.HookContainers)
	s.Settings, s.PermissionRules = withoutClaude(s.Settings), withoutClaude(s.PermissionRules)
	s.SettingsOriginals, s.SettingsParents = withoutClaude(s.SettingsOriginals), withoutClaude(s.SettingsParents)
	s.SettingsPaths = withoutClaude(s.SettingsPaths)
	s.MCP, s.MCPPaths = withoutClaude(s.MCP), withoutClaude(s.MCPPaths)
}

func (s userState) recordsNothing() bool {
	return len(s.Files) == 0 && len(s.Hooks["claude"]) == 0 && len(s.HookContainers["claude"]) == 0 &&
		len(s.Settings["claude"]) == 0 && len(s.PermissionRules["claude"]) == 0 && len(s.SettingsOriginals["claude"]) == 0 &&
		len(s.SettingsParents["claude"]) == 0 && len(s.MCP["claude"]) == 0
}

// recordedClaudeDir is the folder the claude records of old belong to:
// the one that holds a recorded path, or the one sync writes without a
// list.
func recordedClaudeDir(old userState, home string, listed []string) string {
	if path := old.SettingsPaths["claude"]; path != "" {
		return filepath.Dir(path)
	}
	current := currentClaudeDir(home)
	candidates := append([]string{current, filepath.Join(home, ".claude")}, listed...)
	for _, paths := range [][]string{old.Agents["claude"], old.Skills["claude"], old.HookFiles["claude"], {old.MCPPaths["claude"]}} {
		for _, path := range paths {
			for _, dir := range candidates {
				if g := claudeTargetIn(home, dir); path == g.mcpPath(home) || inManagedTree(path, g.trees(home)) {
					return dir
				}
			}
		}
	}
	if agents := old.Agents["claude"]; len(agents) > 0 {
		return filepath.Dir(filepath.Dir(agents[0]))
	}
	for _, dir := range candidates {
		if slices.Contains(old.Files, filepath.Join(dir, "settings.json")) {
			return dir
		}
	}
	for _, dir := range candidates {
		if slices.Contains(old.Files, filepath.Join(dir, "CLAUDE.md")) {
			return dir
		}
	}
	return current
}

// flatUserState is old with the ownership of every planned folder in it,
// for the checks that read owned files without caring which folder.
func flatUserState(old userState, folders []claudeFolder) userState {
	flat := old
	flat.ClaudeFolders = nil
	if len(folders) == 0 {
		return flat
	}
	flat.Files, flat.Sums = slices.Clone(old.Files), mergedMap(old.Sums, nil)
	for _, folder := range folders {
		flat.Files = append(flat.Files, folder.old.Files...)
		maps.Copy(flat.Sums, folder.old.Sums)
	}
	return flat
}

// withCurrentClaude is s with the record of the folder this process's
// Claude Code uses under claude, for a reader that looks at one folder.
func (s userState) withCurrentClaude(home string) userState {
	dir := currentClaudeDir(home)
	if _, ok := s.ClaudeFolders[dir]; !ok {
		return s
	}
	s, _ = joinClaudeState(s, dir)
	return s
}

// onceWriter drops a message it already wrote, so a warning every folder
// raises shows once.
type onceWriter struct {
	to   io.Writer
	seen map[string]bool
}

func (w *onceWriter) Write(data []byte) (int, error) {
	if w.seen[string(data)] {
		return len(data), nil
	}
	w.seen[string(data)] = true
	return w.to.Write(data)
}

// shareLinkedSurfaces leaves a file or folder that two accounts share
// through a link to one of them, the one it really sits in, so the run
// does not merge into it twice. A listed folder comes before one that
// left the list, and takes over its record.
func shareLinkedSurfaces(home string, folders []claudeFolder) {
	order := make([]int, len(folders))
	for i := range order {
		order[i] = i
	}
	for _, surface := range claudeSurfaces {
		holds := func(i int) bool {
			f := folders[i]
			return filepath.Dir(config.ResolveSourceExisting(surface.path(f.target, home))) == config.ResolveSourceExisting(filepath.Dir(surface.path(f.target, home)))
		}
		slices.SortStableFunc(order, func(a, b int) int {
			if folders[a].unlisted != folders[b].unlisted {
				if folders[a].unlisted {
					return 1
				}
				return -1
			}
			if holds(a) != holds(b) {
				if holds(a) {
					return -1
				}
				return 1
			}
			return strings.Compare(folders[a].dir, folders[b].dir)
		})
		owners := map[string]int{}
		for _, i := range order {
			f := &folders[i]
			path := surface.path(f.target, home)
			resolved := config.ResolveSourceExisting(path)
			owner, shared := owners[resolved]
			if !shared {
				owners[resolved] = i
				continue
			}
			to := &folders[owner]
			handOver(&f.old, &to.old, path, surface.path(to.target, home))
			if surface.keys != nil {
				surface.keys(&f.old, &to.old, surface.path(to.target, home))
			}
			surface.clear(&f.target)
		}
	}
}

type claudeSurface struct {
	path  func(g userTarget, home string) string
	clear func(g *userTarget)
	// keys hands over records of keys inside the file.
	keys func(from, to *userState, path string)
}

var claudeSurfaces = []claudeSurface{
	{path: func(g userTarget, home string) string { return g.path(home, userTargets["claude"].instructions) }, clear: func(g *userTarget) { g.instructions = "" }},
	{path: func(g userTarget, home string) string { return g.path(home, userTargets["claude"].agents) }, clear: func(g *userTarget) { g.agents = "" }},
	{path: func(g userTarget, home string) string { return g.path(home, userTargets["claude"].skills) }, clear: func(g *userTarget) { g.skills = "" }},
	{
		path:  func(g userTarget, home string) string { return g.path(home, userTargets["claude"].hooks) },
		clear: func(g *userTarget) { g.hooks, g.settings.path = "", "" },
		keys: func(from, to *userState, path string) {
			if len(to.Hooks["claude"])+len(to.Settings["claude"])+len(to.PermissionRules["claude"]) > 0 {
				return
			}
			servers, file := to.MCP, to.MCPPaths
			to.copyClaudeKeys(*from)
			to.MCP, to.MCPPaths = servers, file
			if from.SettingsPaths["claude"] != "" {
				to.SettingsPaths = mergedMap(to.SettingsPaths, map[string]string{"claude": path})
			}
		},
	},
	{
		path:  func(g userTarget, home string) string { return g.mcpPath(home) },
		clear: func(g *userTarget) { g.mcp.path = "" },
		keys: func(from, to *userState, path string) {
			if len(to.MCP["claude"]) > 0 || len(from.MCP["claude"]) == 0 {
				return
			}
			to.copyClaudeMCP(*from)
			to.MCPPaths = mergedMap(to.MCPPaths, map[string]string{"claude": path})
		},
	},
}

// handOver moves ownership of the files at or under path from one
// folder's record to the other's, under the name the other gives them.
func handOver(from, to *userState, path, name string) {
	renamed := func(owned string) (string, bool) {
		if owned == path {
			return name, true
		}
		rest, below := strings.CutPrefix(owned, path+string(filepath.Separator))
		return filepath.Join(name, rest), below
	}
	move := func(paths, into []string) (left, moved []string) {
		moved = slices.Clone(into)
		for _, owned := range paths {
			switch at, ok := renamed(owned); {
			case !ok:
				left = append(left, owned)
			case !slices.Contains(moved, at):
				moved = append(moved, at)
			}
		}
		return left, moved
	}
	from.Sums, to.Sums = mergedMap(from.Sums, nil), mergedMap(to.Sums, nil)
	for owned, sum := range maps.Clone(from.Sums) {
		if at, ok := renamed(owned); ok {
			if _, has := to.Sums[at]; !has {
				to.Sums[at] = sum
			}
			delete(from.Sums, owned)
		}
	}
	from.Files, to.Files = move(from.Files, to.Files)
	from.Created, to.Created = move(from.Created, to.Created)
	for _, owned := range []struct{ from, to *map[string][]string }{{&from.Agents, &to.Agents}, {&from.Skills, &to.Skills}} {
		left, moved := move((*owned.from)["claude"], (*owned.to)["claude"])
		*owned.from = mergedMap(*owned.from, map[string][]string{"claude": left})
		*owned.to = mergedMap(*owned.to, map[string][]string{"claude": moved})
	}
}
