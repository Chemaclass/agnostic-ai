package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// detectCollisions checks whether two or more targets emit to the same
// output path and applies the collision policy of the targets that write
// it, the strictest one when they disagree (see collisionPolicy):
//
//   - prompt (default): error with a resolution hint. On non-interactive
//     stdin an extra CI hint is appended.
//   - prefer-spec: the last target in `targets:` that writes the path wins.
//     The returned winners map each contested path to that content; sync
//     writes it and `sync --check` expects it (Session.SetCollisionWinners).
//   - fail: hard error with no resolution hint.
//
// AGENTS.md is the canonical shared path: Codex, Amp, Warp, and OpenCode all
// default to it (Zed defaults to .rules, which it reads ahead of AGENTS.md,
// so it does not contend here). Their entry-point pointer body is
// byte-identical, so sync deduplicates the write and they do not collide. The same rule applies to
// adapter-emitted files: Codex and Amp both emit skills to
// `.agents/skills/<name>/SKILL.md`, and for a spec without divergent
// per-target overrides the bytes match, so the shared write is the dedup the
// tool exists for, not a conflict. A genuine collision is two adapters
// writing DIFFERENT content to one path (e.g. a conflicting
// outputs.<target>.rules-file: AGENTS.md, or a skill whose x-codex/x-amp
// overrides diverge), which would otherwise cause silent last-writer-wins
// and perpetual drift in `sync --check`.
func detectCollisions(cfg *config.Config, b spec.Bundle, targets []string) (winners map[string]string, err error) {
	renders := newTargetRenders(cfg, b, adapters.DiscardNotes)
	found, err := findRenderedCollisions(renders, cfg, targets, ".", readStateFile(".").Backups)
	if err == nil {
		found.notePlannedReaders(renders, cfg, targets)
	}
	return found.winners, err
}

// renderedOwners maps each path the targets render to the targets that
// write it, as the sync collision check sees them. A target that does not
// resolve or render is left out; its own sync reports why.
func renderedOwners(cfg *config.Config, renders *targetRenders, targets []string) map[string][]string {
	owners := map[string][]string{}
	for _, t := range targets {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		render := renders.captureQuiet(adapter, cfg)
		for _, f := range render.files {
			owners[f.Path] = append(owners[f.Path], t)
		}
	}
	return owners
}

// renderedCollisions is what findRenderedCollisions saw: the winners, the
// shared rules-files, and the instructions files the run writes.
type renderedCollisions struct {
	winners  map[string]string
	shared   []sharedRulesFile
	runFiles []entryPointFile
	written  map[string]map[string]string
}

func (found renderedCollisions) notePlannedReaders(renders *targetRenders, cfg *config.Config, targets []string) {
	files := runWrittenFiles(targets, found.runFiles, found.written, found.winners)
	noteRunReaders(renders.sess, cfg.WithAdditionalTargets(targets...), renders.b, targets, files)
}

func findRenderedCollisions(renders *targetRenders, cfg *config.Config, targets []string, root string, backups map[string]string) (found renderedCollisions, err error) {
	b := renders.b
	notes := renders.sess.Notes()
	cfg = cfg.WithAdditionalTargets(targets...)
	if err := adapters.ValidateScopedRulesWithAccess(cfg, b, targets, projectLedger{}, renders.sess.ProjectFileAccess()); err != nil {
		return found, err
	}
	readers := append(append([]string(nil), cfg.Targets...), targets...)
	// Every reader's instructions file is rendered to find collisions, but
	// only the run's own files, rendered below, report their notes.
	entryFiles, err := renderEntryPointFilesWithSession(renders.sess, cfg, b, readers, "", adapters.DiscardNotes)
	if err != nil {
		return found, err
	}
	shared := sharedRulesFiles(cfg, b, entryFiles)
	found.shared = shared
	var conflicts []string
	for _, s := range shared {
		if !s.kept {
			conflicts = append(conflicts, s.conflict())
		}
	}
	if len(conflicts) > 0 {
		return found, errs.Coded(errs.CodeOutputCollision, "output collision: %s", strings.Join(conflicts, "\n"))
	}
	rendered, err := captureCollisionOutputs(renders, cfg, targets)
	if err != nil {
		return found, err
	}
	owners := rendered.owners
	runFiles, err := renderEntryPointFilesWithSession(renders.sess, cfg, b, targets, "", notes)
	if err != nil {
		return found, err
	}
	found.runFiles = runFiles
	if err := outputPathCollisions(root, cfg, owners, entryFiles, backups); err != nil {
		return found, err
	}
	overwritten := entryPointOverwriteOwners(owners, shared, targets, notes)
	if err := entryPointOverwrites(cfg, runFiles, overwritten); err != nil {
		return found, err
	}
	// Only a file the run renders or a run target's adapter writes counts:
	// a configured path the target leaves empty, such as a rules-file with
	// no rules, is not written.
	replaced, err := replacedRulesFileWinners(renders.sess, cfg, b, shared, func(path string) bool {
		if slices.ContainsFunc(runFiles, func(f entryPointFile) bool { return samePath(f.Path, path) }) {
			return true
		}
		for p, ts := range owners {
			if samePath(p, path) && slices.ContainsFunc(ts, func(t string) bool { return slices.Contains(targets, t) }) {
				return true
			}
		}
		return false
	})
	if err != nil {
		return found, err
	}
	// When every target accepts prefer-spec the check reports nothing,
	// the Devin note included.
	if slices.ContainsFunc(cfg.Targets, func(t string) bool { return cfg.EffectiveCollisionPolicy(t) != "prefer-spec" }) {
		warnSharedAgentsTreeReaders(runOwners(owners, targets), targets, notes)
	}

	resolved := map[string]map[string]bool{}
	var lines []string
	policy := "prefer-spec"
	promptKeys := map[string]bool{}
	for path, ts := range owners {
		// Byte-identical writes from several targets dedupe into one
		// file; only divergent content is a real conflict.
		if len(ts) < 2 || len(rendered.contents[path]) < 2 {
			continue
		}
		pathPolicy := collisionPolicy(cfg, ts)
		if pathPolicy == "prefer-spec" {
			resolved[path] = rendered.contents[path]
			if found.winners == nil {
				found.winners = map[string]string{}
			}
			found.winners[filepath.Clean(path)] = rendered.last[path]
			continue
		}
		// Only a target the run selects can clash on a path no
		// prefer-spec settles.
		runContents := map[string]bool{}
		for _, t := range ts {
			if slices.Contains(targets, t) {
				runContents[rendered.written[path][t]] = true
			}
		}
		if len(runContents) < 2 {
			continue
		}
		policy = stricterCollisionPolicy(policy, pathPolicy)
		keys := collisionPolicyKeys(cfg, ts, pathPolicy)
		if pathPolicy != "fail" {
			for _, k := range keys {
				promptKeys[k] = true
			}
		}
		// Name the run's writers and any target outside the run that
		// made the policy strict.
		listed := slices.DeleteFunc(slices.Clone(ts), func(t string) bool {
			return !slices.Contains(targets, t) && collisionPolicyRank(cfg.EffectiveCollisionPolicy(t)) != collisionPolicyRank(pathPolicy)
		})
		slices.Sort(listed)
		line := fmt.Sprintf("  %s ← %s", path, strings.Join(listed, ", "))
		if !slices.Equal(keys, []string{"sync.collision-policy"}) {
			line += fmt.Sprintf(" (%s: %s)", strings.Join(keys, ", "), pathPolicy)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		noteCollisionWinners(notes, rendered.writers, runPaths(resolved, owners, targets), rendered.lastOwner, rendered.written)
		found.winners = withWinners(found.winners, replaced)
		found.written = rendered.written
		return found, nil
	}
	found.winners = nil
	slices.Sort(lines)

	if policy == "fail" {
		return found, errs.Coded(errs.CodeOutputCollision,
			"output collision: targets emit to the same path\n%s",
			strings.Join(lines, "\n"))
	}

	// prompt: error with resolution hint
	msg := "output collision: targets emit to the same path\n%s\n" +
		"resolve by dropping one from `targets:` in agnostic-ai.yaml, " +
		"or override the matching `outputs.<target>` path setting for that output"
	if !term.IsTerminal(os.Stdin.Fd()) {
		keys := slices.Sorted(maps.Keys(promptKeys))
		if slices.Equal(keys, []string{"sync.collision-policy"}) {
			msg += "\nfor CI use: set `sync.collision-policy: prefer-spec` in agnostic-ai.yaml"
		} else {
			msg += "\nfor CI use: set " + strings.Join(keys, ", ") + " to prefer-spec in agnostic-ai.yaml"
		}
	}
	return found, errs.Coded(errs.CodeOutputCollision, msg, strings.Join(lines, "\n"))
}

func entryPointOverwriteOwners(owners map[string][]string, shared []sharedRulesFile, targets []string, notes *adapters.Notes) map[string][]string {
	overwritten := maps.Clone(owners)
	for _, s := range shared {
		for path, ts := range overwritten {
			if filepath.Clean(path) == filepath.Clean(s.path) && slices.Contains(ts, s.owner) {
				// The note is about the owner's setting, so only a run that
				// writes the owner reports it.
				if slices.Contains(targets, s.owner) {
					notes.Project(s.noEffect())
				}
				overwritten[path] = slices.DeleteFunc(slices.Clone(ts), func(t string) bool { return t == s.owner })
			}
		}
	}
	return overwritten
}

type collisionOutputs struct {
	writers   []string
	owners    map[string][]string
	contents  map[string]map[string]bool
	last      map[string]string
	lastOwner map[string]string
	written   map[string]map[string]string
}

func captureCollisionOutputs(renders *targetRenders, cfg *config.Config, targets []string) (collisionOutputs, error) {
	// The winner must not depend on which targets one run selects, so
	// prefer-spec renders every configured target.
	preferSpec := slices.ContainsFunc(cfg.Targets, func(t string) bool {
		return cfg.EffectiveCollisionPolicy(t) == "prefer-spec"
	})
	writers := targets
	if preferSpec {
		writers = cfg.Targets
	}

	owners := map[string][]string{}
	contents := map[string]map[string]bool{}
	last := map[string]string{}
	lastOwner := map[string]string{}
	written := map[string]map[string]string{}
	for _, t := range writers {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		render := captureForRun(renders, adapter, cfg, slices.Contains(targets, t))
		if err := render.err; err != nil {
			// The target's own emit reports the error, after the others write.
			if preferSpec && (cfg.EffectiveCollisionPolicy(t) == "prefer-spec" || !slices.Contains(targets, t)) {
				continue
			}
			return collisionOutputs{}, adapters.TargetError(t, err)
		}
		for _, f := range render.files {
			owners[f.Path] = append(owners[f.Path], t)
			if contents[f.Path] == nil {
				contents[f.Path] = map[string]bool{}
			}
			contents[f.Path][f.Content] = true
			last[f.Path] = f.Content
			lastOwner[f.Path] = t
			if written[f.Path] == nil {
				written[f.Path] = map[string]string{}
			}
			written[f.Path][t] = f.Content
		}
	}
	return collisionOutputs{
		writers: writers, owners: owners, contents: contents,
		last: last, lastOwner: lastOwner, written: written,
	}, nil
}

// collisionPolicy is the policy for a path the given targets write:
// each target's outputs.<target>.collision-policy, else
// sync.collision-policy, and the strictest of those when they disagree,
// so one target cannot loosen another's rule.
func collisionPolicy(cfg *config.Config, targets []string) string {
	policy := "prefer-spec"
	for _, t := range targets {
		policy = stricterCollisionPolicy(policy, cfg.EffectiveCollisionPolicy(t))
	}
	return policy
}

// collisionPolicyKeys names the settings that give the targets the given
// policy, or one of the same strictness: each outputs.<target>.collision-policy set to it, and
// sync.collision-policy for a target that inherits it.
func collisionPolicyKeys(cfg *config.Config, targets []string, policy string) []string {
	var keys []string
	inherits := false
	for _, t := range targets {
		if collisionPolicyRank(cfg.EffectiveCollisionPolicy(t)) != collisionPolicyRank(policy) {
			continue
		}
		if o, ok := cfg.Outputs[t]; ok && o.CollisionPolicy != "" {
			keys = append(keys, "outputs."+t+".collision-policy")
		} else {
			inherits = true
		}
	}
	slices.Sort(keys)
	if inherits {
		keys = append(keys, "sync.collision-policy")
	}
	return keys
}

func runOwners(owners map[string][]string, targets []string) map[string][]string {
	out := make(map[string][]string, len(owners))
	for path, ts := range owners {
		for _, t := range ts {
			if slices.Contains(targets, t) {
				out[path] = append(out[path], t)
			}
		}
	}
	return out
}

func stricterCollisionPolicy(a, b string) string {
	if collisionPolicyRank(b) > collisionPolicyRank(a) {
		return b
	}
	return a
}

// collisionPolicyRank ranks fail over prompt over prefer-spec. An
// unknown value acts as prompt, the default.
func collisionPolicyRank(policy string) int {
	switch policy {
	case "fail":
		return 2
	case "prefer-spec":
		return 0
	}
	return 1
}

// replacedRulesFileWinners maps each kept shared rules-file to the
// instructions file its configured readers write there. The owner's
// adapter then writes those bytes in every run, so a run of the owner
// alone leaves the file as the full run wrote it, and a later sync finds
// no change there and no hand edit to back up. Only those readers are
// rendered, so another target's instructions file cannot stop the run.
func replacedRulesFileWinners(sess *adapters.Session, cfg *config.Config, b spec.Bundle, shared []sharedRulesFile, runWrites func(path string) bool) (map[string]string, error) {
	var out map[string]string
	var body *string
	for _, s := range shared {
		if !s.kept {
			continue
		}
		if body == nil {
			resolved, err := previewAgnosticBodyWithAccess(sess.ProjectFileAccess())
			if err != nil {
				return nil, err
			}
			body = &resolved
		}
		// The render also covers the owner's own instructions file, so it
		// keeps no notes. Only s.path's notes count, and only when the run
		// writes it: its readers alone render that one file again for them.
		files, err := renderEntryPointFilesWithSession(sess, cfg, b, append(slices.Clone(s.readers), s.owner), *body, adapters.DiscardNotes)
		if err != nil {
			return nil, err
		}
		if runWrites(s.path) && len(s.readers) > 0 {
			// The render above already succeeded with these inputs, so an
			// error here adds nothing.
			_, _ = renderEntryPointFilesWithSession(sess, cfg, b, slices.Clone(s.readers), *body, sess.Notes())
		}
		for _, f := range files {
			if samePath(f.Path, s.path) {
				if out == nil {
					out = map[string]string{}
				}
				out[filepath.Clean(f.Path)] = f.Content
			}
		}
	}
	return out, nil
}

func withWinners(winners, more map[string]string) map[string]string {
	if len(more) == 0 {
		return winners
	}
	if winners == nil {
		winners = map[string]string{}
	}
	maps.Copy(winners, more)
	return winners
}

// noteCollisionWinners names, per winning target, the contested paths it won
// and the targets whose different version it overrode, so a reorder of
// `targets:` is the visible way to change the outcome.
func noteCollisionWinners(notes *adapters.Notes, order []string, contents map[string]map[string]bool, lastOwner map[string]string, written map[string]map[string]string) {
	type won struct {
		paths      []string
		overridden map[string]bool
	}
	byWinner := map[string]*won{}
	for path, variants := range contents {
		if len(variants) < 2 {
			continue
		}
		winner := lastOwner[path]
		w := byWinner[winner]
		if w == nil {
			w = &won{overridden: map[string]bool{}}
			byWinner[winner] = w
		}
		w.paths = append(w.paths, filepath.ToSlash(filepath.Clean(path)))
		for t, content := range written[path] {
			if content != written[path][winner] {
				w.overridden[t] = true
			}
		}
	}
	for _, winner := range order {
		w := byWinner[winner]
		if w == nil {
			continue
		}
		delete(byWinner, winner)
		slices.Sort(w.paths)
		examples := w.paths[:min(len(w.paths), maxCollisionExamples)]
		list := strings.Join(examples, ", ")
		if len(w.paths) > len(examples) {
			list += ", ..."
		}
		var losers []string
		for _, t := range order {
			if w.overridden[t] {
				losers = append(losers, t)
			}
		}
		noun := "shared file uses"
		if len(w.paths) > 1 {
			noun = "shared files use"
		}
		notes.Project(fmt.Sprintf("prefer-spec: %d %s %s's version over %s (%s); reorder targets to change it",
			len(w.paths), noun, winner, strings.Join(losers, ", "), list))
	}
}

// runPaths keeps the resolved paths at least one target in the run
// writes. Every configured writer still takes part in picking the winner,
// but a run reports only the winners of files it writes.
func runPaths(resolved map[string]map[string]bool, owners map[string][]string, targets []string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for path, variants := range resolved {
		if slices.ContainsFunc(owners[path], func(t string) bool { return slices.Contains(targets, t) }) {
			out[path] = variants
		}
	}
	return out
}

// maxCollisionExamples caps the paths a prefer-spec note lists per winner.
const maxCollisionExamples = 3

// sharedAgentsTree is the project subagent root several vendors read.
const sharedAgentsTree = ".agents/agents/"

// Devin discovers shared profiles even when target filtering omits its native copy.
func warnSharedAgentsTreeReaders(owners map[string][]string, targets []string, collectors ...*adapters.Notes) {
	var notes *adapters.Notes
	if len(collectors) > 0 {
		notes = collectors[0]
	}
	if !slices.Contains(targets, "windsurf") {
		return
	}
	files := 0
	writers := map[string]bool{}
	for path, ts := range owners {
		if !strings.HasPrefix(filepath.ToSlash(path), sharedAgentsTree) {
			continue
		}
		counted := false
		for _, t := range ts {
			if t == "windsurf" {
				continue
			}
			writers[t] = true
			if !counted {
				files++
				counted = true
			}
		}
	}
	if files == 0 {
		return
	}
	names := slices.Sorted(maps.Keys(writers))
	verb := "are"
	if files == 1 {
		verb = "is"
	}
	notes.Project(fmt.Sprintf("%d agent file%s in %s written by %s %s also read by Devin; shared profiles may lack allowed-tools restrictions (check discovered profiles for duplicate names)",
		files, english.Plural(files), sharedAgentsTree, strings.Join(names, ", "), verb))
}

// entryPointOverwrites stops a run in which a target's adapter writes a
// file that sync then writes again as another target's instructions file.
// The collision policy cannot settle it: sync writes instructions files
// after every adapter, so the adapter's version would never survive.
func entryPointOverwrites(cfg *config.Config, files []entryPointFile, owners map[string][]string) error {
	byPath := map[string][]string{}
	for path, ts := range owners {
		byPath[filepath.Clean(path)] = ts
	}
	var lines []string
	for _, f := range files {
		ts := byPath[filepath.Clean(f.Path)]
		if len(ts) == 0 || cfg.IsUnmanaged(f.Path) {
			continue
		}
		ts = slices.Clone(ts)
		slices.Sort(ts)
		lines = append(lines, fmt.Sprintf("  %s ← %s, and the instructions file of %s", f.Path, strings.Join(ts, ", "), strings.Join(f.Readers, ", ")))
	}
	if len(lines) == 0 {
		return nil
	}
	slices.Sort(lines)
	return errs.Coded(errs.CodeOutputCollision,
		"output collision: an adapter writes a file sync also writes as an instructions file\n%s\n"+
			"point that output elsewhere, or set outputs.<target>.file for the readers", strings.Join(lines, "\n"))
}

// outputPathCollisions refuses outputs that would destroy a hand edit or
// fight over one file: an output at another output's `<path>.bak`, where
// sync saves a hand edit to the first; an output on a backup the ledger
// records, which holds a saved edit; and, where the filesystem ignores
// letter case, two outputs whose paths differ only in case. Backup paths
// match without regard to case on every filesystem.
func outputPathCollisions(root string, cfg *config.Config, owners map[string][]string, entryFiles []entryPointFile, backups map[string]string) error {
	if err := outputsInSourceTree(cfg); err != nil {
		return err
	}
	names := map[string][]string{}
	add := func(path, name string) {
		key := filepath.Clean(filepath.FromSlash(path))
		if !slices.Contains(names[key], name) {
			names[key] = append(names[key], name)
		}
	}
	for key, path := range cfg.ConfiguredOutputPaths() {
		if !directorySetting(key) {
			add(path, key)
		}
	}
	for path, ts := range owners {
		for _, t := range ts {
			add(path, t)
		}
	}
	for _, f := range entryFiles {
		add(f.Path, "the instructions file of "+strings.Join(f.Readers, ", "))
	}
	spellings := map[string][]string{}
	for path := range names {
		key := strings.ToLower(path)
		spellings[key] = append(spellings[key], path)
	}
	label := func(path string) string {
		ns := slices.Sorted(slices.Values(names[path]))
		return fmt.Sprintf("%s (%s)", filepath.ToSlash(path), strings.Join(ns, ", "))
	}
	if lines := caseAliasLines(root, spellings, label); len(lines) > 0 {
		return errs.Coded(errs.CodeOutputCollision,
			"output collision: outputs differ only in letter case, and this filesystem stores them as one file\n%s\n"+
				"spell both paths the same way, or point one of them elsewhere", strings.Join(lines, "\n"))
	}
	var lines []string
	for path := range names {
		for _, backup := range spellings[strings.ToLower(path+".bak")] {
			lines = append(lines, fmt.Sprintf("  %s is the backup sync saves for %s", label(backup), label(path)))
		}
	}
	if len(lines) > 0 {
		slices.Sort(lines)
		return errs.Coded(errs.CodeOutputCollision,
			"output collision: an output sits where sync saves another output's hand edit\n%s\n"+
				"point one of them elsewhere", strings.Join(lines, "\n"))
	}
	for bak := range backups {
		if filepath.IsAbs(bak) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, bak)); err != nil {
			continue
		}
		for _, path := range spellings[strings.ToLower(filepath.Clean(filepath.FromSlash(bak)))] {
			lines = append(lines, fmt.Sprintf("  %s is a backup sync saved for %s", label(path), filepath.ToSlash(strings.TrimSuffix(bak, ".bak"))))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	slices.Sort(lines)
	return errs.Coded(errs.CodeOutputCollision,
		"output collision: an output sits on a backup that holds a saved hand edit\n%s\n"+
			"move or delete that backup once you have kept what you need from it, or point the output elsewhere", strings.Join(lines, "\n"))
}

// caseAliasLines lists each group of spellings that name one file, when
// the filesystem at root ignores letter case.
func caseAliasLines(root string, spellings map[string][]string, label func(string) string) []string {
	var lines []string
	for _, group := range spellings {
		if len(group) < 2 {
			continue
		}
		if !caseInsensitiveFS(root) {
			return nil
		}
		group = slices.Sorted(slices.Values(group))
		labels := make([]string, len(group))
		for i, p := range group {
			labels[i] = label(p)
		}
		lines = append(lines, "  "+strings.Join(labels, " and "))
	}
	slices.Sort(lines)
	return lines
}

// outputsInSourceTree refuses a configured output path that resolves
// into .agnostic-ai or a spec folder, where sync would write over the
// files the user writes. It uses the check revert keeps them with.
func outputsInSourceTree(cfg *config.Config) error {
	inSource := sourceTree(cfg)
	var lines []string
	paths := cfg.ConfiguredOutputPaths()
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		path := paths[key]
		if readSetting(key) {
			continue
		}
		if inSource(filepath.FromSlash(path)) {
			lines = append(lines, fmt.Sprintf("  %s: %s", key, path))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return errs.Coded(errs.CodeOutputCollision,
		"output collision: an output path points into %s or a spec folder, where sync would overwrite your source files\n%s\n"+
			"point it outside the source folders", config.SourceBaseDir+"/", strings.Join(lines, "\n"))
}

// readSetting reports whether an outputs.<target>.<key> names a file
// sync reads and never writes, which belongs beside the specs.
func readSetting(key string) bool {
	return strings.HasSuffix(key, ".exec-policies-file")
}

// directorySetting reports whether an outputs.<target>.<key> names a
// folder. Sync writes files beneath it and never backs the folder up.
func directorySetting(key string) bool {
	return strings.HasSuffix(key, ".dir") || strings.HasSuffix(key, "-dir")
}

func caseInsensitiveFS(root string) bool { return filealias.CaseInsensitive(root) }
