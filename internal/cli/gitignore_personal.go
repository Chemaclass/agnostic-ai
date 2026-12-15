package cli

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitexclude"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	personalExcludeStart = "# >>> agnostic-ai (personal) "
	personalExcludeEnd   = "# <<< agnostic-ai (personal) "
	personalExcludeNote  = "# Outputs only " + config.LocalOverrideFileName + " or " + defaultProjectUser + "/ adds, and backups the managed block does not list. Run `agnostic-ai sync` to refresh."
)

// personalSplitBlock is splitManagedBlock with the team's built-ins read
// from the shared config when agnostic-ai.local.yaml exists.
func personalSplitBlock(root string, cfg *config.Config, renders *targetRenders, targets, recorded []string, noLedger bool, warnings ...io.Writer) (block, personal []string, err error) {
	return splitBlockWith(root, cfg, renders, targets, recorded, noLedger, previousPersonal, warnings...)
}

// plannedSplitBlock is personalSplitBlock for a plan: it reads the
// previous personal outputs without the exclude lock, whose lock file a
// plan must not leave.
func plannedSplitBlock(root string, cfg *config.Config, renders *targetRenders, targets, recorded []string, noLedger bool) (block, personal []string, err error) {
	return splitBlockWith(root, cfg, renders, targets, recorded, noLedger, peekPreviousPersonal)
}

func splitBlockWith(root string, cfg *config.Config, renders *targetRenders, targets, recorded []string, noLedger bool, previous func(root string, files projectfs.Access) ([]string, error), warnings ...io.Writer) (block, personal []string, err error) {
	files := renders.sess.ProjectFileAccess()
	team := cfg.Builtins
	if projectfs.FileExists(filepath.Join(root, config.LocalOverrideFileName)) {
		if team, err = config.TeamBuiltinsWithAccess(root, files); err != nil {
			return nil, nil, err
		}
	}
	prev, err := previous(root, files)
	if err != nil {
		return nil, nil, err
	}
	return splitManagedBlock(root, cfg, renders, team, prev, targets, recorded, noLedger, warnings...)
}

// peekPreviousPersonal is previousPersonal without the lock.
func peekPreviousPersonal(root string, files projectfs.Access) ([]string, error) {
	ex, ok := personalExcludeFileWithAccess(root, files)
	if !ok {
		return nil, nil
	}
	data, err := os.ReadFile(ex.state)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	prev := personalPatternsOf(string(data), personalExcludeKeyWithAccess(root, files), ex.prefix)
	return slices.DeleteFunc(prev, func(p string) bool { return strings.HasSuffix(p, backupSuffix) }), nil
}

// previousPersonal returns the outputs the project's block in
// info/exclude lists. A file it cannot read fails the sync, which would
// otherwise move those outputs into the committed block.
func previousPersonal(root string, files projectfs.Access) ([]string, error) {
	return previousPersonalLockedWithAccess(root, nil, files)
}

func previousPersonalLocked(root string, guard *gitexclude.Guard) ([]string, error) {
	return previousPersonalLockedWithAccess(root, guard, projectfs.Access{})
}

func previousPersonalLockedWithAccess(root string, guard *gitexclude.Guard, files projectfs.Access) ([]string, error) {
	ex, ok := personalExcludeFileWithAccess(root, files)
	if !ok {
		return nil, nil
	}
	var prev []string
	edit := func(content string) string {
		prev = personalPatternsOf(content, personalExcludeKeyWithAccess(root, files), ex.prefix)
		return content
	}
	var err error
	switch {
	case adapters.SkipsWriteOutside(ex.state):
		// The update only reads; the check fails where its lock would.
		err = gitexclude.CheckUpdate(ex.state, edit)
	case guard.Covers(ex.state):
		err = guard.Update(ex.state, edit)
	default:
		err = gitexclude.UpdateWithWriter(ex.state, edit, files.Writer)
	}
	// Backups are listed again from the ledger; only outputs carry over.
	prev = slices.DeleteFunc(prev, func(p string) bool { return strings.HasSuffix(p, backupSuffix) })
	return prev, err
}

// splitManagedBlock returns the managed block a sync with the team's
// built-ins writes, and the outputs only the personal built-ins add that
// the block leaves unignored. Outputs the personal config turns off stay
// in the block, so agnostic-ai.local.yaml never changes a committed file.
// A recorded path the last sync excluded as personal (prev) stays
// personal while the team does not write it, as an edited output
// --keep-edits leaves behind does.
func splitManagedBlock(root string, cfg *config.Config, renders *targetRenders, team, prev, targets, recorded []string, noLedger bool, warnings ...io.Writer) (block, personal []string, err error) {
	same := sameBuiltins(team, cfg.Builtins) && len(renders.b.LocalEntries(config.GitignoreCommitKinds())) == 0
	if same && len(prev) == 0 {
		block, err := syncManagedBlock(root, cfg, renders, targets, recorded, noLedger)
		return block, nil, err
	}
	teamCfg, teamRenders := cfg, renders
	if !same {
		copied := *cfg
		teamCfg = &copied
		teamCfg.Builtins = slices.Clone(team)
		var warningWriter io.Writer = os.Stderr
		if len(warnings) > 0 {
			warningWriter = warnings[0]
		}
		layers, err := resolveLayersWithBuiltins(root, teamCfg, renders.builtins, warningWriter)
		if err != nil {
			return nil, nil, err
		}
		layers = slices.DeleteFunc(layers, func(l spec.Layer) bool { return l.Name == layerNameProjectUser })
		files := renders.sess.ProjectFileAccess()
		teamBundle, err := spec.LoadLayeredWithAccess(layers, files)
		if err != nil {
			return nil, nil, err
		}
		im := importer.Importer{Files: files}
		teamBundle.ResolveMCPCommandCandidates(im.ImportProjectFilesRoot(root))
		teamBundle.ApplyModelTiers(teamCfg.Models)
		teamRenders = newTargetRendersWithAccess(teamCfg, teamBundle, adapters.DiscardNotes, files)
	}
	mine := ignoreCandidates(cfg, renders)
	theirs := mine
	if !same {
		theirs = ignoreCandidates(teamCfg, teamRenders)
	}
	only := map[string]bool{}
	for e := range mine {
		if !theirs[e] {
			only[e] = true
		}
	}
	for _, e := range recorded {
		if n := normalizeGitignorePath(e); slices.Contains(prev, n) && !theirs[n] {
			only[n] = true
		}
	}
	var entries []string
	for _, e := range recorded {
		if !only[normalizeGitignorePath(e)] {
			entries = append(entries, e)
		}
	}
	for e := range theirs {
		if !mine[e] {
			entries = append(entries, e)
		}
	}
	block, err = syncManagedBlock(root, teamCfg, teamRenders, targets, entries, noLedger)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range withBackups(slices.Collect(maps.Keys(only)), nil) {
		if !blockCovers(block, e) {
			personal = append(personal, e)
		}
	}
	slices.Sort(personal)
	return block, slices.Compact(personal), nil
}

// withLeftoverBackups adds to personal each backup sync keeps whose output
// the block no longer lists, such as a backup of a file a dropped target
// wrote. Backups belong to the checkout that made them, so they go to its
// info/exclude, never to the committed block.
func withLeftoverBackups(personal, block []string, backups map[string]string) []string {
	out := slices.Clone(personal)
	for b := range backups {
		if e := normalizeGitignorePath(b); !blockCovers(block, e) && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	slices.Sort(out)
	return out
}

func sameBuiltins(a, b []string) bool {
	return slices.Equal(slices.Compact(slices.Sorted(slices.Values(a))), slices.Compact(slices.Sorted(slices.Values(b))))
}

// ignoreCandidates returns the root-anchored paths a sync of every
// configured target writes or asks to ignore.
func ignoreCandidates(cfg *config.Config, renders *targetRenders) map[string]bool {
	var paths []string
	for _, p := range append(renderedOutputs(cfg, renders, cfg.Targets), gitignoreHintsForTargets(cfg, cfg.Targets)...) {
		if !filepath.IsAbs(p) && !cfg.IsUnmanaged(p) {
			paths = append(paths, p)
		}
	}
	out := map[string]bool{}
	for _, p := range normalizeAndSort(dropTrackedEntries(paths)) {
		out[p] = true
	}
	return out
}

// blockCovers reports whether a line of the managed block ignores entry.
func blockCovers(block []string, entry string) bool {
	for _, line := range block {
		if line == entry || strings.HasSuffix(line, "/") && strings.HasPrefix(entry, line) {
			return true
		}
	}
	return false
}

// gitExclude is the repository's info/exclude, in the common Git
// directory, and the project's path inside its work tree, which anchors
// the patterns. A linked worktree shares the file with every checkout.
type gitExclude struct {
	path, prefix string
	linked       bool
	// state holds the personal set sync last classified: info/exclude in
	// the main checkout, and a file in a linked worktree's own Git dir,
	// which its untracked personal outputs never reach.
	state string
}

// personalExcludeFile returns the info/exclude for the project at root;
// ok is false outside a work tree.
func personalExcludeFile(root string) (gitExclude, bool) {
	return personalExcludeFileWithAccess(root, projectfs.Access{})
}

func personalExcludeFileWithAccess(root string, files projectfs.Access) (gitExclude, bool) {
	layout, err := files.Git.LayoutAt(root)
	return personalExcludeLayout(layout, err)
}

func personalExcludeLayout(layout gitquery.Layout, err error) (gitExclude, bool) {
	if err != nil || !layout.HasToplevel || layout.CommonDir == "" {
		return gitExclude{}, false
	}
	ex := gitExclude{
		path:   filepath.Join(layout.CommonDir, "info", "exclude"),
		prefix: filepath.ToSlash(layout.Prefix),
		linked: filepath.Clean(layout.GitDir) != filepath.Clean(layout.CommonDir),
	}
	ex.state = ex.path
	if ex.linked {
		ex.state = filepath.Join(layout.GitDir, "agnostic-ai-personal")
	}
	return ex, true
}

// personalExcludeKey names the project a personal block belongs to, so
// projects sharing one info/exclude keep their own.
func personalExcludeKey(root string) string {
	return personalExcludeKeyWithAccess(root, projectfs.Access{})
}

func personalExcludeKeyWithAccess(root string, files projectfs.Access) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	// A sync in a preview copy keeps the project's block.
	if original, ok := files.PreviewPath(abs); ok {
		abs = original
	}
	return filepath.ToSlash(canonicalDir(abs))
}

// personalSpan is one complete personal block: its begin marker, the
// note, and the end marker of the same key, with no begin marker between.
// Anything else, even a line that looks like a marker, is the user's.
type personalSpan struct {
	key        string
	start, end int
}

func personalSpans(lines []string) []personalSpan {
	var spans []personalSpan
	for i := 0; i < len(lines); i++ {
		key, ok := personalBeginKey(lines[i])
		if !ok || i+1 >= len(lines) || lines[i+1] != personalExcludeNote {
			continue
		}
		for j := i + 2; j < len(lines); j++ {
			if _, nested := personalBeginKey(lines[j]); nested {
				break
			}
			if lines[j] == personalExcludeEnd+key+" <<<" {
				spans = append(spans, personalSpan{key, i, j})
				i = j
				break
			}
		}
	}
	return spans
}

func personalBeginKey(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, personalExcludeStart)
	if !ok {
		return "", false
	}
	key, ok := strings.CutSuffix(rest, " >>>")
	return key, ok && key != ""
}

// excludeLines splits content into lines without their line endings and
// returns the ending the file uses.
func excludeLines(content string) (lines []string, newline string) {
	newline = lineEnding([]byte(content))
	text := strings.TrimSuffix(strings.TrimSuffix(content, "\n"), "\r")
	if text == "" {
		return nil, newline
	}
	lines = strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines, newline
}

// personalBlockLines renders the block for key, nil when there are no
// patterns.
func personalBlockLines(key, prefix string, patterns []string) []string {
	if len(patterns) == 0 {
		return nil
	}
	block := []string{personalExcludeStart + key + " >>>", personalExcludeNote}
	for _, p := range patterns {
		block = append(block, "/"+strings.TrimPrefix(prefix+strings.TrimPrefix(p, "/"), "/"))
	}
	return append(block, personalExcludeEnd+key+" <<<")
}

// withPersonalExcludes returns info/exclude content whose block for key
// lists patterns, or holds no block for key when patterns is empty.
func withPersonalExcludes(content, key, prefix string, patterns []string) string {
	return withPersonalBlock(content, key, personalBlockLines(key, prefix, patterns))
}

// withPersonalBlock returns content with key's block set to block, in
// place, or removed when block is nil. Blocks of projects that no longer
// exist go too. Every other line stays as the file holds it.
func withPersonalBlock(content, key string, block []string) string {
	lines, newline := excludeLines(content)
	spans := personalSpans(lines)
	var out []string
	placed, changed := false, false
	for i := 0; i < len(lines); i++ {
		span := slices.IndexFunc(spans, func(s personalSpan) bool { return s.start == i })
		if span < 0 {
			out = append(out, lines[i])
			continue
		}
		s := spans[span]
		switch {
		case s.key == key:
			if !placed {
				out = append(out, block...)
				placed = true
			}
			changed = true
		case projectGone(s.key):
			changed = true
		default:
			out = append(out, lines[s.start:s.end+1]...)
		}
		i = s.end
	}
	if !placed && len(block) > 0 {
		out = append(out, block...)
		changed = true
	}
	if !changed {
		return content
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, newline) + newline
}

// personalBlockOf returns the lines of key's block in content, nil when
// it has none.
func personalBlockOf(content, key string) []string {
	lines, _ := excludeLines(content)
	for _, s := range personalSpans(lines) {
		if s.key == key {
			return slices.Clone(lines[s.start : s.end+1])
		}
	}
	return nil
}

// personalPatternsOf returns the root-anchored outputs key's block lists.
func personalPatternsOf(content, key, prefix string) []string {
	block := personalBlockOf(content, key)
	if len(block) < 3 {
		return nil
	}
	var out []string
	for _, line := range block[2 : len(block)-1] {
		if rest, ok := strings.CutPrefix(line, "/"+prefix); ok {
			out = append(out, "/"+rest)
		}
	}
	return out
}

func projectGone(dir string) bool {
	dir = filepath.FromSlash(dir)
	if !filepath.IsAbs(dir) {
		return false
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

// lockProjectGitExclude takes the info/exclude lock of the repository
// holding root; outside a work tree there is none to take.
func lockProjectGitExclude(root string) (*gitexclude.Guard, error) {
	ex, ok := personalExcludeFile(root)
	if !ok {
		return nil, nil
	}
	return gitexclude.Acquire(ex.path)
}

// writePersonalExcludes updates the project's block in info/exclude.
// Outside a work tree there is nothing to ignore. A linked worktree's
// patterns would hide those paths in every checkout, so its personal
// outputs stay untracked, sync says so, and the set goes to its state.
func writePersonalExcludes(root string, patterns []string) error {
	return writePersonalExcludesWithAccess(root, patterns, projectfs.Access{})
}

func writePersonalExcludesWithAccess(root string, patterns []string, files projectfs.Access, outputs ...runOutput) error {
	ex, ok := personalExcludeFileWithAccess(root, files)
	if !ok {
		return nil
	}
	key := personalExcludeKeyWithAccess(root, files)
	write := func(path string, patterns []string) error {
		edit := func(content string) string {
			return withPersonalExcludes(content, key, ex.prefix, patterns)
		}
		if adapters.SkipsWriteOutside(path) {
			if err := gitexclude.CheckUpdate(path, edit); err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if edit(string(data)) != string(data) {
				adapters.NoteSkippedWrite(adapters.SkippedWrite{Path: path})
			}
			return nil
		}
		return gitexclude.UpdateWithWriter(path, edit, files.Writer)
	}
	if !ex.linked {
		return write(ex.path, patterns)
	}
	var names []string
	for _, p := range patterns {
		// A backup is this checkout's own file, not a personal output.
		if !strings.HasSuffix(p, backupSuffix) {
			names = append(names, strings.TrimPrefix(p, "/"))
		}
	}
	if len(names) > 0 {
		out := selectOutput(outputs)
		out.Summaryf("%s untracked in this linked worktree: %s. Its info/exclude is shared with every checkout, so sync ignores personal outputs only in the main checkout.\n", out.Bang(), strings.Join(names, ", "))
	}
	if err := write(ex.state, patterns); err != nil {
		return err
	}
	return write(ex.path, nil)
}

// priorPersonalExcludes saves the project's blocks so a failed sync puts
// back those blocks alone, keeping what other projects wrote meanwhile.
func priorPersonalExcludes(root string, files projectfs.Access) []priorFile {
	ex, ok := personalExcludeFileWithAccess(root, files)
	if !ok || adapters.SkipsWriteOutside(ex.path) || adapters.SkipsWriteOutside(ex.state) {
		return nil
	}
	key := personalExcludeKeyWithAccess(root, files)
	var out []priorFile
	for _, path := range slices.Compact([]string{ex.path, ex.state}) {
		var saved []string
		err := gitexclude.UpdateWithWriter(path, func(content string) string {
			saved = personalBlockOf(content, key)
			return content
		}, files.Writer)
		if err != nil {
			continue
		}
		out = append(out, priorFile{path: path, restore: func() error {
			return gitexclude.UpdateWithWriter(path, func(content string) string { return withPersonalBlock(content, key, saved) }, files.Writer)
		}})
	}
	return out
}
