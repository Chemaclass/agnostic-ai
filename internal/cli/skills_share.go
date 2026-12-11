package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// skillLink describes one planned symlink: path becomes a relative
// symlink pointing at canonical, the folder that keeps the real files.
type skillLink struct {
	path      string
	canonical string
	outputs   []string
	changed   bool
}

// targetCapture pairs a target name with the files its adapter would
// write, collected via a capture-mode render (no IO).
type targetCapture struct {
	target string
	files  []adapters.CapturedFile
}

// sharedSkillsState carries the per-sync shared-skills plan between the
// pre-emit reconcile and the post-emit link swap.
type sharedSkillsState struct {
	files     projectfs.Access
	enabled   bool
	coversAll bool
	links     []skillLink
	// captured maps every rendered output path to the set of contents
	// the enabled targets would write there. Used by partial-run
	// reconciliation to detect writes that would diverge through an
	// existing link.
	captured map[string]map[string]bool
	// unmanaged holds the sync.unmanaged patterns. A skill folder that
	// could hold a user-owned file is never linked, and an existing link
	// there becomes a real copy before emission.
	unmanaged []string
}

// planSharedSkills renders every effective target in capture mode and
// computes which emitted skill folders can collapse into symlinks.
// Returns an inert state when sync.shared-skills is off. Links are only
// planned on full runs (every configured target emitted): a partial run
// cannot see all participants, so it must not pick a canonical copy.
// A target whose adapter does not load counts as not emitted.
func planSharedSkills(cfg *config.Config, renders *targetRenders, targets []string) (*sharedSkillsState, error) {
	loaded := make([]string, 0, len(targets))
	for _, t := range targets {
		if _, err := adapters.Resolve(t); err == nil {
			loaded = append(loaded, t)
		}
	}
	st := &sharedSkillsState{
		files:     renders.sess.ProjectFileAccess(),
		enabled:   cfg.Sync.SharedSkills,
		coversAll: coversAllConfiguredTargets(loaded, cfg.Targets),
		unmanaged: cfg.Sync.Unmanaged,
	}
	if !st.enabled {
		return st, nil
	}
	captures, err := captureRenders(cfg, renders, loaded)
	if err != nil {
		return nil, err
	}
	if st.coversAll {
		st.links = planSkillLinks(captures, cfg.Sync.Unmanaged)
	}
	st.captured = map[string]map[string]bool{}
	for _, tc := range captures {
		for _, f := range tc.files {
			if st.captured[f.Path] == nil {
				st.captured[f.Path] = map[string]bool{}
			}
			st.captured[f.Path][f.Content] = true
		}
	}
	return st, nil
}

// captureRenders returns each resolvable target's files from the run's
// shared renders.
func captureRenders(cfg *config.Config, renders *targetRenders, targets []string) ([]targetCapture, error) {
	cfg = cfg.WithAdditionalTargets(targets...)
	var out []targetCapture
	for _, t := range targets {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		render := renders.capture(adapter, cfg)
		if render.err != nil {
			return nil, adapters.TargetError(t, render.err)
		}
		out = append(out, targetCapture{target: t, files: render.files})
	}
	return out, nil
}

// planSkillLinks groups the captured skill folders (`<root>/<name>/SKILL.md`
// plus every sibling file) by skill name, fingerprints each folder's
// rendered bytes, and plans one canonical + N links for every group of
// byte-identical folders. Divergent folders keep real copies. The
// `.agents/skills` tree is preferred as canonical because several tools
// scan it natively; otherwise the first-emitted folder wins. A folder
// that could hold a path matching unmanaged is left out entirely: as a
// link it would send the user's writes into another target's canonical
// copy, and as a canonical it would expose the user's file through links.
func planSkillLinks(captures []targetCapture, unmanaged []string) []skillLink {
	type folder struct {
		path  string
		order int
		files map[string]string
	}
	folders := map[string]*folder{}
	order := 0
	for _, tc := range captures {
		roots := skillFolderRoots(tc.files)
		for _, f := range tc.files {
			for _, r := range roots {
				if !filealias.LexicallyUnder(f.Path, r) || config.MatchUnmanagedDir(unmanaged, r) {
					continue
				}
				fo := folders[r]
				if fo == nil {
					fo = &folder{path: r, order: order, files: map[string]string{}}
					order++
					folders[r] = fo
				}
				if rel, err := filepath.Rel(r, f.Path); err == nil {
					fo.files[rel] = f.Content
				}
				break // roots are non-nested, so at most one matches
			}
		}
	}

	byName := map[string][]*folder{}
	for _, fo := range folders {
		byName[filepath.Base(fo.path)] = append(byName[filepath.Base(fo.path)], fo)
	}

	agentsSkillsRoot := filepath.Join(".agents", "skills")
	var links []skillLink
	for _, group := range byName {
		if len(group) < 2 {
			continue
		}
		byPrint := map[string][]*folder{}
		for _, fo := range group {
			fp := folderFingerprint(fo.files)
			byPrint[fp] = append(byPrint[fp], fo)
		}
		for _, identical := range byPrint {
			if len(identical) < 2 {
				continue
			}
			canonical := identical[0]
			for _, fo := range identical[1:] {
				if filepath.Dir(fo.path) == agentsSkillsRoot ||
					(filepath.Dir(canonical.path) != agentsSkillsRoot && fo.order < canonical.order) {
					canonical = fo
				}
			}
			for _, fo := range identical {
				if fo != canonical {
					links = append(links, skillLink{path: fo.path, canonical: canonical.path, outputs: slices.Collect(maps.Keys(fo.files))})
				}
			}
		}
	}
	sort.Slice(links, func(i, j int) bool { return links[i].path < links[j].path })
	return links
}

// skillFolderRoots returns every captured folder that holds a SKILL.md,
// excluding folders nested inside another skill folder (a bundled asset
// that happens to be named SKILL.md must not be linked independently).
func skillFolderRoots(files []adapters.CapturedFile) []string {
	set := map[string]bool{}
	for _, f := range files {
		if filepath.Base(f.Path) == "SKILL.md" {
			set[filepath.Dir(f.Path)] = true
		}
	}
	var roots []string
	for r := range set {
		nested := false
		for other := range set {
			if other != r && filealias.LexicallyUnder(r, other) {
				nested = true
				break
			}
		}
		if !nested {
			roots = append(roots, r)
		}
	}
	slices.Sort(roots)
	return roots
}

// folderFingerprint hashes the rel-path -> content map so byte-identical
// folders compare equal regardless of capture order.
func folderFingerprint(files map[string]string) string {
	rels := slices.Sorted(maps.Keys(files))
	h := sha256.New()
	for _, rel := range rels {
		h.Write([]byte(rel))
		h.Write([]byte{0})
		h.Write([]byte(files[rel]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// reconcile removes managed symlinks recorded in the prior ledger that
// no longer match the current plan, so adapters write real trees instead
// of pushing divergent bytes through a stale link into the canonical
// copy. Runs before emission on every real sync, feature on or off.
//
// On partial runs (some configured targets not emitted) an unplanned
// link survives unless this run would write different bytes through it:
// tearing it down without re-emitting the owner would leave that target
// with no skills at all.
//
// A link at a folder that could hold a user-owned file (sync.unmanaged)
// is replaced by a real copy of the bytes it resolves to, on every run.
// Removing it instead would let the canonical target overwrite a file
// the user edited through the link. The copy keeps that file in place;
// emission then regenerates the siblings. A failed copy aborts the sync
// rather than risk the user's file.
//
// Removals go through a transaction on a session of their own. It is
// returned even with an error, and is nil under dryRun, so a sync that
// fails later can put the links back once the trees written in their
// place are rolled back.
func (st *sharedSkillsState) reconcile(prior []string, previous ledger.SyncStateFile, dryRun bool, notes *adapters.Notes) (*adapters.Session, error) {
	if dryRun {
		return nil, nil
	}
	sess := newProjectSessionWithAccess(st.files, notes)
	sess.SetProjectRoot(".")
	sess.StartTransaction()
	keep := map[string]string{}
	for _, l := range st.links {
		keep[l.path] = l.canonical
	}
	pruned := map[string]bool{}
	for _, p := range prior {
		switch st.reconcileAction(p, previous, keep) {
		case linkMaterialize:
			if err := materializeLink(p, st.files); err != nil {
				return sess, fmt.Errorf("shared-skills: %w", err)
			}
		case linkRemove:
			if ok, err := sess.RemoveLink(p, false); err == nil && ok {
				pruneAncestorDirsWithWriter(p, pruned, st.files.Writer)
			}
		}
	}
	return sess, nil
}

// linkAction is what reconcile does with one prior output.
type linkAction int

const (
	linkKeep linkAction = iota
	// linkMaterialize replaces the link with a copy of its files.
	linkMaterialize
	// linkRemove removes the link, so the target writes its own files.
	linkRemove
)

// reconcileAction decides, without writing, what reconcile does with the
// prior output p, given the links this run keeps.
func (st *sharedSkillsState) reconcileAction(p string, previous ledger.SyncStateFile, keep map[string]string) linkAction {
	// Recorded file values cannot become shared skill-folder links.
	if previous.OutputSums[p] != "" || len(previous.Merged[p].Keys) > 0 {
		return linkKeep
	}
	fi, err := os.Lstat(p)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return linkKeep
	}
	// Native file links belong to their adapters, not shared skill folders.
	if target, err := os.Stat(p); err == nil && !target.IsDir() {
		return linkKeep
	}
	if config.MatchUnmanagedDir(st.unmanaged, p) {
		return linkMaterialize
	}
	if canonical, ok := keep[p]; ok {
		rel, relErr := filepath.Rel(filepath.Dir(p), canonical)
		if cur, readErr := os.Readlink(p); relErr == nil && readErr == nil && cur == rel {
			return linkKeep
		}
	} else if !st.coversAll && !st.capturedDiffersUnder(p) {
		return linkKeep
	}
	return linkRemove
}

// planLinkChanges lists, without writing, the link changes a real sync
// makes: what reconcile does before emission and the links apply makes
// after it, each decided by the same checks. Apply's byte check is left
// to the write, as a dry run leaves it, since the files are not written.
// A folder held tells it holds a hand edit, which the sync saves beside it,
// so the folder stays and gets no link.
func (st *sharedSkillsState) planLinkChanges(prior []string, previous ledger.SyncStateFile, held func(folder string) bool) []string {
	keep := map[string]string{}
	for _, l := range st.links {
		keep[l.path] = l.canonical
	}
	var lines []string
	for _, p := range prior {
		switch st.reconcileAction(p, previous, keep) {
		case linkMaterialize:
			lines = append(lines, fmt.Sprintf("replace the link %s with a copy of the files it holds", p))
		case linkRemove:
			lines = append(lines, fmt.Sprintf("replace the link %s with its own files", p))
		}
	}
	// Where a link cannot be made, apply keeps the copies.
	if !skillLinksWork() {
		return lines
	}
	for _, l := range st.links {
		if rel, pending, err := st.pendingLink(l, false); err == nil && pending && !held(l.path) && st.swapCanWork(l.path) {
			lines = append(lines, fmt.Sprintf("link %s to %s", l.path, rel))
		}
	}
	return lines
}

// pendingLinkFolders lists the skill folders a real sync would turn into
// links, so a plan leaves out the files it would otherwise write in them.
// held is as for planLinkChanges.
func (st *sharedSkillsState) pendingLinkFolders(held func(folder string) bool) []string {
	if !skillLinksWork() {
		return nil
	}
	var folders []string
	for _, l := range st.links {
		if _, pending, err := st.pendingLink(l, false); err == nil && pending && !held(l.path) && st.swapCanWork(l.path) {
			folders = append(folders, l.path)
		}
	}
	return folders
}

// swapCanWork reports whether apply could swap the folder at path for a
// link without writing anything: its link check passes, nothing of the
// user's sits at the temporary link name, and the folders the swap
// creates entries in can take them.
func (st *sharedSkillsState) swapCanWork(path string) bool {
	if st.files.CheckProjectLinks(".", path, "write", false) != nil {
		return false
	}
	if fi, err := os.Lstat(path + ".agnostic-link"); err == nil && fi.Mode()&os.ModeSymlink == 0 {
		return false
	}
	parent := filepath.Dir(path)
	if _, err := os.Stat(parent); err == nil && !canCreateIn(parent) {
		return false
	}
	if _, err := os.Lstat(path); err == nil && !canCreateIn(filepath.Dir(parent)) {
		return false
	}
	return true
}

// linkSkillFolder makes the link apply swaps in for a skill folder. On a
// system without symlink rights, such as Windows without the privilege,
// it fails and apply keeps the copies.
var linkSkillFolder = os.Symlink

// skillLinksWork reports whether linkSkillFolder can make a link, by
// making one in a fresh temporary folder and removing it, so a plan
// learns what apply would find without writing in the project.
func skillLinksWork() bool {
	dir, err := os.MkdirTemp("", "agnostic-ai-link-probe-")
	if err != nil {
		return false
	}
	defer func() { _ = os.RemoveAll(dir) }() // fresh MkdirTemp dir, holds only the probe
	return linkSkillFolder("target", filepath.Join(dir, "link")) == nil
}

// pendingLink reports whether apply makes the link l, and the relative
// target it gets. checkBytes also requires the folder's files to hold
// the rendered bytes, which only holds once emission wrote them.
func (st *sharedSkillsState) pendingLink(l skillLink, checkBytes bool) (rel string, pending bool, err error) {
	rel, err = filepath.Rel(filepath.Dir(l.path), l.canonical)
	if err != nil {
		return "", false, err
	}
	if cur, err := os.Readlink(l.path); err == nil && cur == rel {
		return rel, false, nil
	}
	// A file this run does not render (hand-authored, or edited since)
	// keeps the folder a real copy. Dry-run wrote nothing, so it can
	// only check which paths the run renders, not their bytes.
	return rel, st.folderIsRendered(l.path, checkBytes), nil
}

// materializeLink replaces the symlink at p with a real directory holding
// a copy of every regular file it resolves to. The copy is built in a
// fresh temporary sibling and swapped in only when complete, so a failed
// copy leaves the link untouched.
func materializeLink(p string, files projectfs.Access) error {
	if err := files.CheckProjectLinks(".", p, "write", false); err != nil {
		return err
	}
	if err := errors.Join(files.Writer.CheckGuarded(p, false), files.Writer.CheckGuarded(filepath.Dir(p), true)); err != nil {
		return err
	}
	src, err := filepath.EvalSymlinks(p)
	if err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	tmp, err := os.MkdirTemp(filepath.Dir(p), filepath.Base(p)+".agnostic-copy-")
	if err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	if err := copyRegularTree(src, tmp, files); err != nil {
		_ = os.RemoveAll(tmp) // fresh MkdirTemp dir, holds only the partial copy
		return err
	}
	if err := os.Remove(p); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("%s: %w", p, err)
	}
	if err := os.Rename(tmp, p); err != nil {
		return fmt.Errorf("%s: link removed, copy left at %s: %w", p, tmp, err)
	}
	return nil
}

// copyRegularTree copies every regular file under src into dst, keeping
// relative paths and permission bits. dst must exist.
func copyRegularTree(src, dst string, files projectfs.Access) error {
	if err := os.Chmod(dst, 0o755); err != nil {
		return fmt.Errorf("%s: %w", dst, err)
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := projectfs.ReadWholeWithAccess(path, files)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", filepath.Dir(out), err)
		}
		if err := os.WriteFile(out, data, info.Mode().Perm()); err != nil {
			return fmt.Errorf("write %s: %w", out, err)
		}
		return nil
	})
}

// capturedDiffersUnder reports whether this run's rendered bytes for any
// file under the linked folder p differ from what is on disk (read
// through the link). A difference means an upcoming write would clobber
// the canonical copy, so the caller must unlink first.
func (st *sharedSkillsState) capturedDiffersUnder(p string) bool {
	for path, contents := range st.captured {
		if !filealias.LexicallyUnder(path, p) {
			continue
		}
		disk, err := os.ReadFile(path)
		if err != nil {
			return true
		}
		for c := range contents {
			if string(disk) != c {
				return true
			}
		}
	}
	return false
}

// apply swaps each planned folder for its symlink after emission wrote
// the real trees. The link is created at a temporary name first so a
// filesystem without symlink support (e.g. Windows without the
// privilege) degrades to real copies without ever losing the tree.
// A folder holding any file this run did not render keeps its real copy,
// untouched. Each swap goes through sess, so a transaction there puts
// the folder back before the target sessions undo what they wrote in it.
// Returns the links now in place.
func (st *sharedSkillsState) apply(sess *adapters.Session, dryRun bool, out runOutput, warnings io.Writer) []skillLink {
	files := sess.ProjectFileAccess()
	var applied []skillLink
	warned := false
	warn := func(err error) {
		if !warned {
			_, _ = fmt.Fprintf(warnings, "! shared-skills: %v; keeping per-target copies\n", err)
			warned = true
		}
	}
	created := 0
	for _, l := range st.links {
		rel, pending, err := st.pendingLink(l, !dryRun)
		if err != nil {
			warn(err)
			continue
		}
		if !pending {
			if cur, err := os.Readlink(l.path); err == nil && cur == rel {
				applied = append(applied, l)
			}
			continue
		}
		if dryRun {
			out.Summaryf("  would link %s -> %s\n", l.path, rel)
			continue
		}
		if err := files.CheckProjectLinks(".", l.path, "write", false); err != nil {
			warn(err)
			continue
		}
		tmp := l.path + ".agnostic-link"
		if err := files.Writer.CheckGuarded(tmp, false); err != nil {
			warn(err)
			continue
		}
		if fi, err := os.Lstat(tmp); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			// Leftover from an interrupted swap; anything else at this
			// name is user-owned and makes os.Symlink fail below.
			_ = os.Remove(tmp)
		}
		if err := linkSkillFolder(rel, tmp); err != nil {
			warn(err)
			continue
		}
		if err := sess.ReplaceFolderWithLink(l.path, func() error { return swapInLink(l.path, tmp, files.Writer, warnings) }); err != nil {
			_ = os.Remove(tmp)
			warn(err)
			continue
		}
		l.changed = true
		applied = append(applied, l)
		created++
	}
	if !dryRun && created > 0 {
		out.Summaryf("  linked %d shared skill folder%s\n", created, english.Plural(created))
	}
	return applied
}

// errNotRendered stops a walk at the first file this sync does not render.
var errNotRendered = errors.New("file not rendered by this sync")

// folderIsRendered reports whether every entry under dir is a regular file
// this sync renders at that path, holding the rendered bytes when
// checkBytes is set. A missing dir holds nothing foreign.
func (st *sharedSkillsState) folderIsRendered(dir string, checkBytes bool) bool {
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return true
	}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rendered, ok := st.captured[p]
		if !ok || !d.Type().IsRegular() {
			return errNotRendered
		}
		if !checkBytes {
			return nil
		}
		data, err := projectfs.ReadWholeWithAccess(p, st.files)
		if err != nil || !rendered[string(data)] {
			return errNotRendered
		}
		return nil
	})
	return err == nil
}

// swapInLink replaces the folder at path with the symlink at tmp. The
// folder first moves aside in one rename, outside the skills root, so a
// failure at any step puts it back whole instead of half removed.
func swapInLink(path, tmp string, writer atomicfile.Writer, warnings io.Writer) error {
	if err := errors.Join(writer.CheckGuarded(path, false), writer.CheckGuarded(filepath.Dir(filepath.Dir(path)), true)); err != nil {
		return err
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return os.Rename(tmp, path)
	}
	asideDir, err := os.MkdirTemp(filepath.Dir(filepath.Dir(path)), ".agnostic-skill-")
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	aside := filepath.Join(asideDir, filepath.Base(path))
	if err := os.Rename(path, aside); err != nil {
		_ = os.Remove(asideDir)
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		if backErr := os.Rename(aside, path); backErr != nil {
			return fmt.Errorf("%s: %w; the folder is at %s", path, err, aside)
		}
		_ = os.Remove(asideDir)
		return fmt.Errorf("%s: %w", path, err)
	}
	// asideDir is the fresh MkdirTemp directory above, holding only the
	// moved folder, whose files folderIsRendered proved this sync wrote.
	if err := os.RemoveAll(asideDir); err != nil {
		_, _ = fmt.Fprintf(warnings, "! shared-skills: linked %s but could not remove its old copy at %s: %v\n", path, asideDir, err)
	}
	return nil
}

// adjustLedgerForLinks rewrites the sync ledger after the link swap:
// per-file entries under a linked folder disappear (the files now live
// only in the canonical tree, which keeps its own entries) and the link
// path itself is recorded so a later sync can sweep it when the skill
// or the opt-in goes away.
func adjustLedgerForLinks(session []string, applied []skillLink) []string {
	if len(applied) == 0 {
		return session
	}
	out := make([]string, 0, len(session))
	for _, p := range session {
		under := false
		for _, l := range applied {
			if filealias.LexicallyUnder(p, l.path) {
				under = true
				break
			}
		}
		if !under {
			out = append(out, p)
		}
	}
	for _, l := range applied {
		out = append(out, l.path)
	}
	return out
}
