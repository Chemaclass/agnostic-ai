package cli

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// importViewGuard remembers each file an import run writes as it was
// before the run, with the sources that wrote it.
type importViewGuard struct {
	access       projectfs.Access
	source       string
	files        map[string]*importViewFile
	appliedPacks importAppliedPacksView
	// nextSteps prints the post-import guidance once the guard has
	// settled, so it reports the specs as the run leaves them.
	nextSteps func(importer)
}

type importViewFile struct {
	before  []byte
	existed bool
	sources []string
	info    os.FileInfo
}

// currentInfo is the file info from before the run or, for a file the
// run created, what path holds now, so a later name for it links here.
// Caching it is safe because import writes files in place.
func (f *importViewFile) currentInfo(path string) os.FileInfo {
	if f.info == nil {
		f.info, _ = os.Stat(path)
	}
	return f.info
}

func (g *importViewGuard) beginSource(source string) {
	if g != nil {
		g.source = source
	}
}

// note records path before its first write in the run.
func (g *importViewGuard) note(path string) {
	if g == nil {
		return
	}
	im := importer{files: g.access}
	path = filepath.Clean(path)
	f, ok := g.files[path]
	if !ok {
		info, _ := os.Stat(path)
		for priorPath, prior := range g.files {
			if info != nil && os.SameFile(info, prior.currentInfo(priorPath)) {
				f = prior
				break
			}
		}
		if f == nil {
			f = &importViewFile{info: info}
			if data, err := im.readRegular(path); err == nil {
				f.before, f.existed = data, true
			}
		}
		g.files[path] = f
	}
	if g.source != "" && !slices.Contains(f.sources, g.source) {
		f.sources = append(f.sources, g.source)
	}
}

// withImportViewGuard runs fn, then settles each existing spec the run
// rewrote. When the tool files the spec gives each importing tool still
// hold what the last sync wrote there, nobody edited them, so the spec
// goes back byte for byte: it keeps what only other tools read, such as
// ::target blocks, workspaces, comments, and a format an older release
// wrote. When one was edited, the edit stays, and keys the tool never
// shows and comments go back into it (see carryBack).
func (im importer) withImportViewGuard(root string, access importPreviewAccess, fn func(importer) error) error {
	appliedPacks, err := im.hostForImport().AppliedPacks(root, access.packModes, im.output())
	if err != nil {
		return err
	}
	if appliedPacks != nil {
		defer appliedPacks.Close()
	}
	guard := &importViewGuard{access: im.files, files: map[string]*importViewFile{}, appliedPacks: appliedPacks}
	if rec := im.recorder(); rec != nil {
		rec.drops = map[string][]string{}
	}
	guards := im.guardScope()
	guards.view = guard
	runErr := fn(im.withGuardScope(guards))
	settleErr := guard.settle(im, root, access)
	if guard.nextSteps != nil {
		guard.nextSteps(im)
	}
	return errors.Join(runErr, settleErr)
}

// settle decides on each rewritten spec. Until the ledger and the
// project show otherwise, a spec counts as losing every ::target block,
// key, and comment the run left out, so a project that does not load,
// or a tool file sync never recorded, stops the import instead.
func (g *importViewGuard) settle(im importer, root string, access importPreviewAccess) error {
	paths := g.rewrittenSpecs(root, im.files)
	if len(paths) == 0 {
		return nil
	}
	nows := map[string][]byte{}
	for _, path := range paths {
		now, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		nows[path] = now
		before := g.files[path].before
		im.setImportDrops(path, carriedLosses(path, before, now, missingKeys(path, before, now), nil))
	}
	cfg, after, err := im.loadImportProject(root)
	if err != nil {
		return nil
	}
	// A preview copy has no .git, and the renders below ask Git whether a
	// tool file is tracked or ignored. They get the project's answers, so
	// the preview keeps the specs the real run keeps.
	files := access.forRender()
	host := im.hostForImport()
	after = host.KeepLocalOutOfCommitted(cfg, after, files)
	state := ledger.ReadStateFileWithAccess(root, im.files)
	defer host.HoldPriorState(root, state)()
	v := &importToolView{
		host:     host,
		cfg:      cfg,
		files:    files,
		mcpRoot:  im.importProjectFilesRoot(root),
		after:    after,
		sums:     state.OutputSums,
		specSums: state.SpecFileSums,
		entries:  entryIndex(after),
	}
	type candidate struct {
		path  string
		tools []adapters.Adapter
		old   spec.Entry
	}
	var specs []candidate
	var overlays []string
	for _, path := range paths {
		f := g.files[path]
		tools := importingTools(f.sources)
		if len(tools) == 0 {
			continue
		}
		entry, ok := v.entryAt(path)
		switch {
		case ok:
			old, err := entryWithBytes(entry, f.before, cfg)
			if err == nil {
				specs = append(specs, candidate{path: path, tools: tools, old: old})
			}
		case filealias.LexicallyUnder(path, filepath.Join(root, config.AgnosticOverlayDir)):
			overlays = append(overlays, path)
		}
	}
	olds := make([]spec.Entry, len(specs))
	for i, c := range specs {
		olds[i] = c.old
	}
	v.before = withEntries(after, olds)
	for _, path := range overlays {
		if v.toolsUnedited(importingTools(g.files[path].sources)) {
			restored, err := im.withoutOverlayCredentials(path, withoutGrantedRoots(path, g.files[path].before, importSyncRoots(root), root), root)
			if err != nil {
				return err
			}
			if err := g.rewrite(im, path, restored); err != nil {
				return err
			}
			im.setImportDrops(path, nil)
		}
	}
	// A spec is kept when every file its old bytes gave each tool that
	// wrote it holds what the last sync recorded. Specs render in groups,
	// so a run costs a few renders rather than one per spec.
	kept := make([]bool, len(specs))
	byTool := map[string][]int{}
	tools := map[string]adapters.Adapter{}
	for i, c := range specs {
		kept[i] = v.syncedAsIs(c.path, g.files[c.path])
		if !kept[i] {
			continue
		}
		for _, a := range c.tools {
			byTool[a.Name()] = append(byTool[a.Name()], i)
			tools[a.Name()] = a
		}
	}
	for name, idx := range byTool {
		olds := make([]spec.Entry, len(idx))
		for j, i := range idx {
			olds[j] = specs[i].old
		}
		for j, ok := range v.uneditedFor(tools[name], olds) {
			kept[idx[j]] = kept[idx[j]] && ok
		}
	}
	// Restoring one alias also restores every other name for that file.
	byFile := map[*importViewFile]bool{}
	for i, c := range specs {
		f := g.files[c.path]
		held, seen := byFile[f]
		byFile[f] = kept[i] && (!seen || held)
	}
	for i, c := range specs {
		kept[i] = byFile[g.files[c.path]]
	}
	for i, c := range specs {
		if kept[i] {
			if err := g.rewrite(im, c.path, g.files[c.path].before); err != nil {
				return err
			}
			im.setImportDrops(c.path, nil)
			continue
		}
		lost, err := g.carryBack(im, v, c.path, c.tools, c.old, nows[c.path])
		if err != nil {
			return err
		}
		im.setImportDrops(c.path, lost)
	}
	return nil
}

// rewrite writes data to path as a merge by each source that wrote it in
// the run, so the import records and the stop check name only those
// sources and a merge stays one.
func (g *importViewGuard) rewrite(im importer, path string, data []byte) error {
	im = im.merging()
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, source := range g.files[path].sources {
		if err := im.writeImportAs(source, path, data, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

// carryBack puts into the run's bytes at path what the old spec holds
// that the tools never show, so no edit in them removed it: top-level
// keys their files do not depend on, and the comments of keys still
// there. It returns what it cannot carry: ::target blocks, since a
// tool's file holds that tool's view of the body, keys whose effect it
// could not render, and comments it found no place for.
func (g *importViewGuard) carryBack(im importer, v *importToolView, path string, tools []adapters.Adapter, old spec.Entry, now []byte) ([]string, error) {
	before := g.files[path].before
	written := now
	if old.Kind == spec.KindMCP {
		now, _ = keepSyncedMCPEscapes(before, now, g.files[path].sources)
	}
	var hidden, unknown, discard []string
	for _, key := range missingKeys(path, before, now) {
		if old.Kind == spec.KindMCP && key == spec.MCPCommandCandidatesField {
			if v.keepsMCPLaunch(old, now) {
				hidden = append(hidden, key)
				discard = []string{"command", "args"}
			} else {
				unknown = append(unknown, key)
			}
			continue
		}
		if tool, ok := strings.CutPrefix(key, "x-"); ok && onlyDeleteMarkers(old.Meta[key]) && slices.Contains(g.files[path].sources, tool) {
			// The importing tool's own markers say what its file lacks. One
			// the file shows again is gone; one it still lacks stays.
			markers, _ := old.Meta[key].(map[string]any)
			shown := shownMarkers(now, markers, tool)
			if len(shown) < len(markers) {
				hidden = append(hidden, key)
				before = withoutMarkers(path, before, key, shown)
			}
			continue
		}
		if movedUnderScope(g.files[path].sources, now, key) {
			continue
		}
		switch hides, known := v.hidesKey(tools, old, key); {
		case !known:
			unknown = append(unknown, key)
		case hides:
			hidden = append(hidden, key)
		}
	}
	if merged, ok := mergeKeptYAML(path, before, now, hidden, discard...); ok {
		now = merged
	} else {
		unknown = append(unknown, hidden...)
	}
	if !bytes.Equal(now, written) {
		if err := g.rewrite(im, path, now); err != nil {
			return nil, err
		}
	}
	return carriedLosses(path, before, now, unknown, presentKeys(path, now)), nil
}

// staleAntigravityAgentKeys are the top-level keys an older Antigravity
// import left in an agent spec. None is a portable agent field, and the
// import now writes each under x-antigravity. `hooks` stays out: other
// tools read a top-level `hooks`.
var staleAntigravityAgentKeys = map[string]bool{"excludeDefaultComponents": true, "rules": true, "agents": true}

// movedUnderScope reports whether key is a stale top-level copy of a
// key this run's Antigravity import wrote under x-antigravity.
func movedUnderScope(sources []string, now []byte, key string) bool {
	if !staleAntigravityAgentKeys[key] || !slices.Contains(sources, "antigravity") {
		return false
	}
	mapping, _, ok := textedit.FrontmatterNode(now)
	return ok && textedit.MappingValue(textedit.MappingValue(mapping, "x-antigravity"), key) != nil
}

// keepsMCPLaunch reports whether an import preserved the selected command and arguments.
func (v *importToolView) keepsMCPLaunch(old spec.Entry, now []byte) bool {
	if old.Meta["command"] != nil {
		return false
	}
	current, err := entryWithBytes(old, now, v.cfg)
	if err != nil {
		return false
	}
	if transport, _ := current.Meta["type"].(string); transport != "" && transport != "stdio" && transport != "local" {
		return false
	}
	b := spec.NewBundle([]spec.Entry{old})
	if issues := b.ResolveMCPCommandCandidates(v.mcpRoot); len(issues) != 0 || len(b.MCPs) != 1 {
		return false
	}
	chosen := b.MCPs[0].Meta
	command, _ := current.Meta["command"].(string)
	expected, _ := chosen["command"].(string)
	args, isList := current.Meta["args"].([]any)
	previousArgs, _ := chosen["args"].([]any)
	if command == "" || command != expected || current.Meta["args"] != nil && !isList {
		return false
	}
	return slices.EqualFunc(args, previousArgs, func(left, right any) bool {
		arg, text := left.(string)
		return text && arg == right
	})
}

// shownMarkers lists the marker keys whose value now shows for tool: a
// single value, or a map with an entry for tool.
func shownMarkers(now []byte, markers map[string]any, tool string) []string {
	top, _, ok := textedit.SpecFrontmatterNode(now)
	if !ok {
		return nil
	}
	var shown []string
	for key := range markers {
		value := textedit.MappingValue(top, key)
		if value != nil && (value.Kind == yaml.ScalarNode || textedit.MappingValue(value, tool) != nil) {
			shown = append(shown, key)
		}
	}
	return shown
}

// withoutMarkers returns the spec at path with the shown markers removed
// from its key block, or it unchanged when it cannot edit it.
func withoutMarkers(path string, spec []byte, key string, shown []string) []byte {
	if len(shown) == 0 || filepath.Ext(path) != ".md" {
		return spec
	}
	top, rest, ok := textedit.SpecFrontmatterNode(spec)
	if !ok {
		return spec
	}
	block := textedit.MappingValue(top, key)
	if block == nil || block.Kind != yaml.MappingNode {
		return spec
	}
	for _, name := range shown {
		block = withoutMappingKey(block, name)
	}
	setOrDropKey(top, key, block)
	out, err := encodeFrontmatter(top, rest, key)
	if err != nil {
		return spec
	}
	return out
}

// onlyDeleteMarkers reports whether value is an `x-<tool>` block of
// nothing but `key: null` markers.
func onlyDeleteMarkers(value any) bool {
	block, ok := value.(map[string]any)
	if !ok || len(block) == 0 {
		return false
	}
	for _, v := range block {
		if v != nil {
			return false
		}
	}
	return true
}

// carriedLosses names what now loses from before that no tool file
// carries: ::target blocks, the given keys, and comments. With present
// set, only a comment of a key still in now, or of no key, counts.
func carriedLosses(path string, before, now []byte, keys []string, present []string) []string {
	var lost []string
	if filepath.Ext(path) == ".md" {
		_, beforeBody, _, _ := spec.SplitRawFrontmatter(before)
		_, nowBody, _, _ := spec.SplitRawFrontmatter(now)
		if len(spec.FenceTargets(string(beforeBody))) > 0 && !bytes.Equal(nowBody, beforeBody) {
			lost = append(lost, "::target blocks")
		}
	}
	lost = append(lost, keys...)
	nowComments := map[string]bool{}
	for _, c := range yamlComments(yamlPart(path, now)) {
		nowComments[c.text] = true
	}
	for _, c := range yamlComments(yamlPart(path, before)) {
		if nowComments[c.text] || present != nil && c.key != "" && !slices.Contains(present, c.key) {
			continue
		}
		lost = append(lost, "comments")
		break
	}
	return lost
}

// missingKeys lists the top-level keys of before that now lacks.
func missingKeys(path string, before, now []byte) []string {
	nowKeys := presentKeys(path, now)
	missing := []string{}
	for _, key := range presentKeys(path, before) {
		if !slices.Contains(nowKeys, key) {
			missing = append(missing, key)
		}
	}
	return missing
}

func presentKeys(path string, data []byte) []string {
	keys := []string{}
	m, err := frontmatterMapping(yamlPart(path, data))
	if err != nil || m == nil {
		return keys
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		keys = append(keys, m.Content[i].Value)
	}
	return keys
}

// yamlComment is one comment line of a spec's YAML and the top-level key
// it belongs to, "" for none.
type yamlComment struct {
	text, key string
}

func yamlComments(yamlBytes []byte) []yamlComment {
	var doc yaml.Node
	if len(bytes.TrimSpace(yamlBytes)) == 0 || yaml.Unmarshal(yamlBytes, &doc) != nil {
		return nil
	}
	var out []yamlComment
	var walk func(n *yaml.Node, key string)
	walk = func(n *yaml.Node, key string) {
		for _, c := range []string{n.HeadComment, n.LineComment, n.FootComment} {
			for _, line := range strings.Split(c, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					out = append(out, yamlComment{text: line, key: key})
				}
			}
		}
		for i, child := range n.Content {
			k := key
			if key == "" && n.Kind == yaml.MappingNode && n == topMapping(&doc) {
				k = n.Content[i-i%2].Value
			}
			walk(child, k)
		}
	}
	walk(&doc, "")
	return out
}

func topMapping(doc *yaml.Node) *yaml.Node {
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		return doc.Content[0]
	}
	return nil
}

// mergeKeptYAML drops replaced keys and restores hidden keys and comments in source order.
func mergeKeptYAML(path string, before, now []byte, hidden []string, discard ...string) ([]byte, bool) {
	beforeYAML, nowYAML := yamlPart(path, before), yamlPart(path, now)
	if len(bytes.TrimSpace(beforeYAML)) == 0 {
		return now, len(hidden) == 0
	}
	var beforeDoc, nowDoc yaml.Node
	if yaml.Unmarshal(beforeYAML, &beforeDoc) != nil || yaml.Unmarshal(nowYAML, &nowDoc) != nil {
		return nil, false
	}
	from, into := topMapping(&beforeDoc), topMapping(&nowDoc)
	if from == nil || into == nil || from.Kind != yaml.MappingNode || into.Kind != yaml.MappingNode {
		return nil, false
	}
	changed := false
	for _, key := range discard {
		if j := textedit.MappingIndex(into, key); j >= 0 {
			into.Content = slices.Delete(into.Content, j, j+2)
			changed = true
		}
	}
	for i := 0; i+1 < len(from.Content); i += 2 {
		key, value := from.Content[i], from.Content[i+1]
		j := textedit.MappingIndex(into, key.Value)
		if j < 0 {
			if !slices.Contains(hidden, key.Value) {
				continue
			}
			at := 0
			if i > 0 {
				if prev := textedit.MappingIndex(into, from.Content[i-2].Value); prev >= 0 {
					at = prev + 2
				} else {
					at = len(into.Content)
				}
			}
			into.Content = slices.Insert(into.Content, at, key, value)
			changed = true
			continue
		}
		changed = copyComments(into.Content[j], key) || changed
		changed = copyComments(into.Content[j+1], value) || changed
	}
	changed = copyComments(&nowDoc, &beforeDoc) || changed
	changed = copyComments(into, from) || changed
	if !changed {
		return now, true
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if enc.Encode(&nowDoc) != nil || enc.Close() != nil {
		return nil, false
	}
	if filepath.Ext(path) != ".md" {
		return buf.Bytes(), true
	}
	_, body, _, _ := spec.SplitRawFrontmatter(now)
	out := "---\n" + buf.String() + "---\n"
	if len(body) > 0 {
		out += "\n" + string(body)
	}
	return []byte(out), true
}

// copyComments gives to each comment slot of from that to leaves empty,
// and reports whether it set one.
func copyComments(to, from *yaml.Node) bool {
	changed := false
	for _, slot := range []struct{ to, from *string }{
		{&to.HeadComment, &from.HeadComment}, {&to.LineComment, &from.LineComment}, {&to.FootComment, &from.FootComment},
	} {
		if *slot.to == "" && *slot.from != "" {
			*slot.to = *slot.from
			changed = true
		}
	}
	return changed
}

// rewrittenSpecs lists existing spec files changed by the run, except AGNOSTIC_AI.md.
func (g *importViewGuard) rewrittenSpecs(root string, files projectfs.Access) []string {
	im := importer{files: files}
	specDirs := importViewSpecDirs(root, files)
	var paths []string
	for path, f := range g.files {
		if !f.existed || specPathKey(path) == agnosticMainFile || !inSpecDir(path, specDirs) {
			continue
		}
		if now, err := im.readRegular(path); err == nil && !bytes.Equal(now, f.before) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

// setImportDrops records what the run's bytes at path lose, keyed as
// replacesSpec looks it up, also in a preview of an outside source.
func (im importer) setImportDrops(path string, lost []string) {
	rec := im.recorder()
	if rec == nil {
		return
	}
	key := specPathKey(im.importOriginalSourcePath(path))
	if len(lost) == 0 {
		delete(rec.drops, key)
		return
	}
	rec.drops[key] = lost
}

// loadImportProject loads the project as the running import sees it: a
// preview reads source directories outside the project from their copies.
func (im importer) loadImportProject(root string) (*config.Config, spec.Bundle, error) {
	files := im.files
	out := im.output()
	_, stderr := im.streams()
	load := func(layers []spec.Layer) (spec.Bundle, error) {
		for i, layer := range layers {
			if layer.Name == spec.ProjectLayerName {
				layers[i].Sources = im.importMappedSources(root, layer.Sources)
			}
		}
		return spec.LoadLayeredWithAccess(layers, files)
	}
	return im.hostForImport().LoadProject(root, importProjectLoad{
		files:          files,
		load:           load,
		out:            out,
		warnings:       stderr,
		previewSources: true,
	})
}

// importViewSpecDirs lists the spec directories the running import
// writes, a preview's copies of outside source directories included.
func importViewSpecDirs(root string, files projectfs.Access) []string {
	im := importer{files: files}
	dirs := importSpecDirsWithAccess(root, files)
	cfg, _, err := config.LoadWithAccess(root, files)
	if err != nil {
		return dirs
	}
	for _, d := range sourceDirsByKind(im.importMappedSources(root, cfg.Sources)) {
		if d == "" {
			continue
		}
		for _, form := range specPathForms(d) {
			if !slices.Contains(dirs, form) {
				dirs = append(dirs, form)
			}
		}
	}
	return dirs
}

// importToolView answers, from the ledger the last sync wrote, whether a
// tool's files still hold what sync put there.
type importToolView struct {
	host     importHost
	files    projectfs.Access
	cfg      *config.Config
	mcpRoot  string
	after    spec.Bundle
	before   spec.Bundle
	sums     map[string]string
	specSums map[string]ledger.SpecFileSum
	entries  map[string]spec.Entry
	real     map[string]spec.Entry
	empty    map[string]map[string]string
	holds    map[string]bool
}

func entryIndex(b spec.Bundle) map[string]spec.Entry {
	index := map[string]spec.Entry{}
	for _, e := range b.All() {
		if e.Path != "" {
			index[specPathKey(e.Path)] = e
		}
	}
	return index
}

func (v *importToolView) entryAt(path string) (spec.Entry, bool) {
	if e, ok := v.entries[specPathKey(path)]; ok {
		return e, true
	}
	// The same file under another spelling, such as /var and /private/var.
	if v.real == nil {
		v.real = map[string]spec.Entry{}
		for _, e := range v.entries {
			if real := realPath(e.Path); real != "" {
				v.real[real] = e
			}
		}
	}
	e, ok := v.real[realPath(path)]
	return e, ok
}

// syncedAsIs reports whether the last sync rendered the spec's old bytes
// for every tool that wrote it, so the tools' files came from them.
func (v *importToolView) syncedAsIs(path string, f *importViewFile) bool {
	im := importer{files: v.files}
	rec, _, ok := specSumOf(v.specSums, im.importOriginalSourcePath(path))
	if !ok || rec.By != ledger.SpecSumBySync || rec.Sum != adapters.ContentSum(string(f.before)) {
		return false
	}
	return !slices.ContainsFunc(f.sources, func(s string) bool { return !slices.Contains(rec.Targets, s) })
}

// uneditedFor reports, for each of olds, whether every file it gives
// the tool still holds what the last sync recorded. Skills, agents, and
// commands render in groups that split only where an edited file shows.
// A spec that does not reach the tool, or gives it no file of its own,
// counts as edited, except a rule the tool inlines into its
// instructions file, which that file decides.
func (v *importToolView) uneditedFor(a adapters.Adapter, olds []spec.Entry) []bool {
	olds = flatCommandsAmong(v.after, olds, a.Name())
	out := make([]bool, len(olds))
	var group []int
	for i, e := range olds {
		switch {
		case !e.EmitsTo(a.Name()):
		case e.Kind == spec.KindSkill || e.Kind == spec.KindAgent || e.Kind == spec.KindCommand:
			group = append(group, i)
		default:
			out[i] = v.ownFilesHold(a, []spec.Entry{e})
		}
	}
	var settle func(idx []int)
	settle = func(idx []int) {
		entries := make([]spec.Entry, len(idx))
		for j, i := range idx {
			entries[j] = olds[i]
		}
		if v.ownFilesHold(a, entries) {
			for _, i := range idx {
				out[i] = true
			}
			return
		}
		if len(idx) > 1 {
			settle(idx[:len(idx)/2])
			settle(idx[len(idx)/2:])
		}
	}
	if len(group) > 0 {
		settle(group)
	}
	return out
}

// ownFilesHold renders entries for the tool and reports whether the
// files they add or change, at least one, hold what the ledger records.
// Rules also answer for the tool's instructions file, which sync writes
// on its own and which may inline them.
func (v *importToolView) ownFilesHold(a adapters.Adapter, entries []spec.Entry) bool {
	files, err := v.render(a, spec.NewBundle(entries))
	if err != nil {
		return false
	}
	base, err := v.renderNothing(a)
	if err != nil {
		return false
	}
	var paths []string
	for p, content := range files {
		if got, ok := base[p]; !ok || got != content {
			paths = append(paths, p)
		}
	}
	if slices.ContainsFunc(entries, func(e spec.Entry) bool { return e.Kind == spec.KindRule }) {
		paths = append(paths, v.entryPoint(a)...)
	}
	return v.recorded(paths, true)
}

// entryPoint is the tool's instructions file when the last sync
// recorded it.
func (v *importToolView) entryPoint(a adapters.Adapter) []string {
	p := adapters.EntryPointPath(v.cfg, a.Name())
	if _, ok := v.sums[p]; p == "" || !ok {
		return nil
	}
	return []string{p}
}

// toolsUnedited reports whether every file each tool got from the whole
// project before the run, its instructions file included, still holds
// what the last sync recorded, so no file of theirs was edited since. It
// renders each tool once per run.
func (v *importToolView) toolsUnedited(tools []adapters.Adapter) bool {
	for _, a := range tools {
		if held, ok := v.holds[a.Name()]; ok {
			if !held {
				return false
			}
			continue
		}
		files, err := v.render(a, v.before)
		held := err == nil && v.recorded(append(slices.Collect(maps.Keys(files)), v.entryPoint(a)...), true)
		if v.holds == nil {
			v.holds = map[string]bool{}
		}
		v.holds[a.Name()] = held
		if !held {
			return false
		}
	}
	return true
}

// recorded reports whether each of paths holds the bytes the ledger
// records for it, with at least one recorded. With all set, a path the
// ledger lacks fails.
func (v *importToolView) recorded(paths []string, all bool) bool {
	im := importer{files: v.files}
	matched := 0
	for _, p := range paths {
		sum, ok := v.sums[p]
		if !ok {
			if all {
				return false
			}
			continue
		}
		data, err := im.readRegular(filepath.FromSlash(p))
		if err != nil || adapters.ContentSum(string(data)) != sum {
			return false
		}
		matched++
	}
	return matched > 0
}

// hidesKey reports whether each tool renders e the same without key, and
// whether every render needed to tell succeeded.
func (v *importToolView) hidesKey(tools []adapters.Adapter, e spec.Entry, key string) (hides, known bool) {
	keys := e.LoadedKeys(key)
	without := e
	without.Meta = maps.Clone(e.Meta)
	for _, k := range keys {
		delete(without.Meta, k)
	}
	without.MetaKeys = slices.DeleteFunc(slices.Clone(e.MetaKeys), func(k string) bool { return slices.Contains(keys, k) })
	// An agent's mcpServers names MCP specs, so its render needs them.
	bundle := func(entry spec.Entry) spec.Bundle {
		entries := []spec.Entry{entry}
		if entry.Kind == spec.KindAgent {
			entries = append(entries, v.after.MCPs...)
		}
		return spec.NewBundle(entries)
	}
	for _, a := range tools {
		with, err := v.render(a, bundle(e))
		if err != nil {
			return false, false
		}
		got, err := v.render(a, bundle(without))
		if err != nil {
			return false, false
		}
		if !maps.Equal(with, got) {
			return false, true
		}
	}
	return true, true
}

// renderNothing is what the tool gets from no spec at all, once per tool.
func (v *importToolView) renderNothing(a adapters.Adapter) (map[string]string, error) {
	if files, ok := v.empty[a.Name()]; ok {
		return files, nil
	}
	files, err := v.render(a, spec.Bundle{})
	if err == nil {
		if v.empty == nil {
			v.empty = map[string]map[string]string{}
		}
		v.empty[a.Name()] = files
	}
	return files, err
}

func (v *importToolView) render(a adapters.Adapter, b spec.Bundle) (map[string]string, error) {
	if issues := b.ResolveMCPCommandCandidates(v.mcpRoot); len(issues) > 0 {
		return nil, fmt.Errorf("%s: %s", issues[0].Path, issues[0].Message)
	}
	captured, err := v.host.ToolFiles(v.files, a, b.WithSharedOnlyKindsFrom(v.after), v.cfg)
	if err != nil {
		return nil, err
	}
	files := make(map[string]string, len(captured))
	for _, f := range captured {
		files[f.Path] = f.Content
	}
	return files, nil
}

// withEntries is b with each of entries in place of the entry at its path.
func withEntries(b spec.Bundle, entries []spec.Entry) spec.Bundle {
	byPath := make(map[string]spec.Entry, len(entries))
	for _, e := range entries {
		byPath[e.Path] = e
	}
	all := b.All()
	for i, e := range all {
		if replaced, ok := byPath[e.Path]; ok {
			all[i] = replaced
		}
	}
	out := spec.NewBundle(all)
	out.Shadowed = b.Shadowed
	return out
}

// entryWithBytes is e as data would load, without writing data to disk.
func entryWithBytes(e spec.Entry, data []byte, cfg *config.Config) (spec.Entry, error) {
	var parsed spec.Entry
	var err error
	switch filepath.Ext(e.Path) {
	case ".md":
		parsed, err = spec.ParseMarkdownBytes(e.Kind, data)
	case ".yaml", ".yml":
		parsed, err = spec.ParseYAMLBytes(e.Kind, data)
	default:
		return spec.Entry{}, fmt.Errorf("%s: not a spec file", e.Path)
	}
	if err != nil {
		return spec.Entry{}, err
	}
	parsed = parsed.PathsAsGlobs()
	old := e
	old.Meta, old.MetaKeys, old.MetaStyles = parsed.Meta, parsed.MetaKeys, parsed.MetaStyles
	old.NestedKeys, old.Literals, old.Body, old.BodyLine = parsed.NestedKeys, parsed.Literals, parsed.Body, 0
	old.ModelTier = ""
	if parsed.Name != "" {
		old.Name = parsed.Name
	}
	b := spec.NewBundle([]spec.Entry{old})
	b.ApplyModelTiers(cfg.Models)
	return b.All()[0], nil
}

// importingTools resolves each source to its target, or returns nil when
// one has none, so no render speaks for it.
func importingTools(sources []string) []adapters.Adapter {
	var tools []adapters.Adapter
	for _, s := range sources {
		a, err := adapters.Resolve(s)
		if err != nil {
			return nil
		}
		tools = append(tools, a)
	}
	return tools
}

// yamlPart is the frontmatter of a markdown spec, the whole of a YAML
// one, and nothing for any other file.
func yamlPart(path string, data []byte) []byte {
	switch filepath.Ext(path) {
	case ".md":
		yamlBytes, _, _, _ := spec.SplitRawFrontmatter(data)
		return yamlBytes
	case ".yaml", ".yml":
		return data
	}
	return nil
}

// flatCommandsAmong gives each command in entries the name target writes
// it under when the whole bundle syncs, since a subset rendered alone can
// give a `group:name` command a flat name another command holds.
func flatCommandsAmong(b spec.Bundle, entries []spec.Entry, target string) []spec.Entry {
	all := b.For(target).Commands
	flat := adapters.FlatCommandNames(spec.Bundle{Commands: all}, target).Commands
	names := map[string]string{}
	for i, c := range all {
		if flat[i].Name != c.Name {
			names[c.Name] = flat[i].Name
		}
	}
	if len(names) == 0 {
		return entries
	}
	out := slices.Clone(entries)
	for i, e := range out {
		name, ok := names[e.Name]
		if e.Kind != spec.KindCommand || !ok {
			continue
		}
		if e.Meta["name"] == e.Name {
			e.Meta = maps.Clone(e.Meta)
			e.Meta["name"] = name
		}
		e.Name = name
		out[i] = e
	}
	return out
}
