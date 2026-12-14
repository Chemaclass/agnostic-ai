package projectfs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

// Access holds a run's project path checks and writer.
// A zero Access uses the current project and ordinary file operations.
type Access struct {
	Git          *gitquery.Query
	Writer       atomicfile.Writer
	preview      *previewMapping
	previewPaths *previewPathScope
	render       renderPaths
	dataStream   *dataStreamCheck
}

// lstat is os.Lstat, swapped in tests to report a Windows junction.
var lstat = os.Lstat

// readlink is os.Readlink, swapped in tests to fail as a junction can.
var readlink = os.Readlink

// maxLinkHops matches the limit most systems put on links followed while
// opening one path.
const maxLinkHops = 40

// LinkRefusal is the error for a path whose links lead outside the
// project or into a Git folder. Path is the file a read was refused
// for, as the reader named it, and empty for any other refusal.
type LinkRefusal struct {
	msg  string
	Path string
}

func (e *LinkRefusal) Error() string { return e.msg }

func refuse(format string, args ...any) error {
	return &LinkRefusal{msg: fmt.Sprintf(format, args...)}
}

// RefuseRead is Refuse for a read of path, which the refusal names as
// its Path, for a reader whose own check turns a file away.
func RefuseRead(path, format string, args ...any) error { return refuseRead(path, format, args...) }

// refuseRead is refuse for a read of path.
func refuseRead(path, format string, args ...any) error {
	return &LinkRefusal{msg: fmt.Sprintf(format, args...), Path: path}
}

// Refuse returns a LinkRefusal with the given message, for a caller
// whose own check turns a path away the way a link check does.
func Refuse(format string, args ...any) error { return refuse(format, args...) }

// CheckProjectLinks refuses to verb path, inside the project at root,
// when a link along it leads outside root or into a Git folder: a cloned
// repository can commit such links in its output folders to plant Git
// hooks or edit the user's own tool settings. parentsOnly checks only
// the folders above path, for a removal or an exclusive create, which
// never follow a link at path itself. A path that lies outside root
// before any link is followed is left to UnsafeProjectPathIn.
func CheckProjectLinks(root, path, verb string, parentsOnly bool) error {
	return (Access{}).CheckProjectLinks(root, path, verb, parentsOnly)
}

func (access Access) CheckProjectLinks(root, path, verb string, parentsOnly bool) error {
	return access.checkProjectLinksAs(path, root, path, verb, parentsOnly, false)
}

// CheckBookkeepingPath is CheckProjectLinks for a file sync keeps for
// itself in the spec folder, such as its lock or ledger, which follows a
// linked spec folder so a project sharing its specs still syncs. It
// follows the link only when sync reads specs from that folder (see
// holdsSpecs). The file itself must not be a link, and it never lands in
// a Git folder.
func CheckBookkeepingPath(root, path string) error {
	return (Access{}).CheckBookkeepingPath(root, path)
}

func (access Access) CheckBookkeepingPath(root, path string) error {
	return access.checkProjectLinksAs(path, root, path, "write", false, true)
}

// checkProjectLinksAs is CheckProjectLinks for path, named name in an
// error. In a preview copy the project's file is checked first, since the
// copy holds some links differently (see checkOriginalWrite).
func (access Access) checkProjectLinksAs(name, root, path, verb string, parentsOnly, bookkeeping bool) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, name, err)
	}
	clean, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, name, err)
	}
	rel, inside := filealias.PathBelow(absRoot, clean)
	if !inside || rel == "." {
		return nil
	}
	if original, ok := access.originalOf(clean); ok {
		if err := access.checkOriginalWrite(name, absRoot, original, verb, parentsOnly, bookkeeping); err != nil {
			return err
		}
	}
	realRoot, _, err := resolvePath(absRoot, "")
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, name, err)
	}
	allowed := []string{realRoot}
	if bookkeeping {
		source, err := bookkeepingSource(absRoot, realRoot, clean, rel, name, verb)
		if err != nil {
			return err
		}
		if source != "" {
			allowed = append(allowed, source)
		}
	}
	raw, err := openedPath(path, parentsOnly)
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, name, err)
	}
	real, link, err := resolvePath(raw, realRoot)
	if err != nil {
		return refuse("refusing to %s %s: %v", verb, name, err)
	}
	where := ""
	if !withinAny(allowed, real) {
		where = "outside the project"
	} else if inGitFolder(realRoot, real) {
		where = "inside a Git folder"
	}
	if where == "" {
		return nil
	}
	if link == "" {
		return refuse("refusing to %s %s: it is %s", verb, name, where)
	}
	linkName, _ := filepath.Rel(realRoot, link)
	return refuse("refusing to %s %s: %s is a link, and the path leads to %s, %s", verb, name, linkName, real, where)
}

// CheckLinkedRead refuses to read path when following its links lands
// outside every folder in roots, or inside a Git folder below one of
// them: a cloned repository or a pack can hold a spec file that is a
// link to the user's own files, which sync would copy into its output.
// It also refuses a file that is a link to a file Git ignores, such as
// .env, unless Git ignores the link too (see checkIgnoredTarget).
// Each root is resolved first, so a root that is itself a link counts
// at its target.
func CheckLinkedRead(path string, roots ...string) error {
	return (Access{}).CheckLinkedRead(path, roots...)
}

func (access Access) CheckLinkedRead(path string, roots ...string) error {
	_, err := access.linkedReadTarget(path, roots)
	return err
}

// ReadLinkedFile reads path, at most MaxFileBytes, under CheckLinkedRead's rule, for a file
// read by name instead of found by a walk: the whole path is checked,
// link or not. A missing file is fs.ErrNotExist. The check runs before
// the file is opened, so a pipe is turned away instead of waited on,
// and again once it is open: the opened file must
// be the one the check resolved, so a link swapped in between is refused
// instead of read.
func ReadLinkedFile(path string, roots ...string) ([]byte, error) {
	return (Access{}).ReadLinkedFile(path, roots...)
}

func (access Access) ReadLinkedFile(path string, roots ...string) ([]byte, error) {
	return access.ReadLinkedFileMax(path, MaxFileBytes, roots...)
}

// ReadLinkedFileMax is ReadLinkedFile with a byte limit, as
// ReadRegularFile reads it, and with path in the refusal of a pipe or of
// a file over the limit. See ReadRegularFile for limit.
func ReadLinkedFileMax(path string, limit int64, roots ...string) ([]byte, error) {
	return (Access{}).ReadLinkedFileMax(path, limit, roots...)
}

func (access Access) ReadLinkedFileMax(path string, limit int64, roots ...string) ([]byte, error) {
	real, err := access.linkedReadTarget(path, roots)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(real); err == nil && info.Mode()&irregularMode != 0 {
		return nil, fmt.Errorf("read %s: %w", path, ErrNotRegularFile)
	} else if errors.Is(err, fs.ErrNotExist) && access.previewStandsForIrregular(path) {
		return nil, fmt.Errorf("read %s: %w", path, ErrNotRegularFile)
	}
	file, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if real, err = access.linkedReadTarget(path, roots); err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if checked, err := os.Stat(real); err != nil || !os.SameFile(opened, checked) {
		return nil, refuseRead(path, "refusing to read %s: it changed while it was read; run the command again", path)
	}
	data, err := readOpenFile(file, limit)
	return data, ReadError(path, err)
}

// linkedReadTarget returns where path lands once its links are followed,
// or the refusal CheckLinkedRead documents.
func (access Access) linkedReadTarget(path string, roots []string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	if original, ok := access.originalOf(abs); ok {
		if err := access.checkOriginalRead(path, original, roots); err != nil {
			return "", err
		}
		real, err := access.linkedReadTargetAt(path, abs, roots)
		if _, refused := errors.AsType[*LinkRefusal](err); refused {
			if same, ok := sameFileAsOriginal(abs, original); ok {
				return same, nil
			}
		}
		return real, err
	}
	return access.linkedReadTargetAt(path, abs, roots)
}

// linkedReadTargetAt is linkedReadTarget for path, found at abs.
func (access Access) linkedReadTargetAt(path, abs string, roots []string) (string, error) {
	real, _, err := resolvePath(abs, "")
	if err != nil {
		return "", refuseRead(path, "refusing to read %s: %v", path, err)
	}
	var allowed []string
	for _, root := range roots {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", path, err)
		}
		if !slices.ContainsFunc(allowed, func(a string) bool { return pathWithin(a, absRoot) }) {
			allowed = append(allowed, absRoot)
		}
		realRoot, _, err := resolvePath(absRoot, "")
		if err != nil {
			return "", refuseRead(path, "refusing to read %s: %v", path, err)
		}
		if isWithin(realRoot, real) {
			if inGitFolder(realRoot, real) {
				return "", refuseRead(path, "refusing to read %s: it leads to %s, inside a Git folder", path, real)
			}
			if err := access.checkIgnoredTarget(path, abs, real); err != nil {
				return "", err
			}
			return real, nil
		}
	}
	return "", refuseRead(path, "refusing to read %s: it is a link to %s, outside %s; replace it with a copy of the file", path, real, strings.Join(allowed, ", "))
}

// checkIgnoredTarget refuses path, found at abs, when the file itself
// is a link to real, a file Git ignores, while Git does not ignore the
// link: a cloned repository can commit a link to .env, which the user
// creates later. Both are asked under the names the disk lists (see
// diskSpelling), so a link to `../.ENV`, or to a look-alike letter that
// a disk ignoring case opens as .env, is refused too. A link Git
// ignores, as an untracked one in the personal folder or an installed
// pack, is the user's own. Like the rest of the rule, it covers files,
// not the folders above them. Each path is asked of the innermost
// repository holding it, so a tracked file is never ignored, and outside
// a work tree, or without Git, nothing is. A link Git says it ignores
// is also looked for in the index, since Git on macOS reports a tracked
// link as ignored when the index spells its accents another way (see
// gitquery.TrackedOnDisk). When Git fails inside a work tree, the link
// is refused (see gitquery.IgnoredOrFail). Git runs only when a link is
// followed, once per path in a run, or once per repository for the
// links PrimeLinkedReads was given.
func (access Access) checkIgnoredTarget(path, abs, real string) error {
	real, entry, ok := linkAndTarget(abs, real)
	if !ok {
		return nil
	}
	ignored, err := access.Git.IgnoredOrFail(filepath.Dir(real), real)
	if err != nil {
		return couldNotCheck(path, real, err)
	}
	if !ignored {
		return nil
	}
	if ignored, err = access.Git.IgnoredOrFail(filepath.Dir(entry), entry); err != nil {
		return couldNotCheck(path, entry, err)
	}
	if ignored {
		tracked, err := access.Git.TrackedOnDisk(entry)
		if err != nil {
			return couldNotCheck(path, entry, err)
		}
		ignored = !tracked
	}
	if !ignored {
		return refuseRead(path, "refusing to read %s: it is a link to %s, which Git ignores and may hold secrets; replace it with a copy of the file", path, real)
	}
	return nil
}

// linkAndTarget returns the names checkIgnoredTarget asks Git about for
// abs, which lands at real: the target and the link, as the disk lists
// them. ok is false when abs is no link itself.
func linkAndTarget(abs, real string) (target, link string, ok bool) {
	parent, _, err := resolvePath(filepath.Dir(abs), "")
	if err != nil {
		return "", "", false // the full resolve already followed these links
	}
	// With its folders resolved, the file lands elsewhere only when it is
	// a link itself.
	entry := filepath.Join(parent, filepath.Base(abs))
	if entry == real {
		return "", "", false
	}
	return diskSpelling(real), diskSpelling(entry), true
}

// PrimeLinkedReads asks Git, once per repository, about every file in
// paths that is a link, under the names checkIgnoredTarget asks, so the
// checks that follow read the answers instead of starting one Git
// process per link. A path that is no link costs no Git process.
func PrimeLinkedReads(paths []string) {
	(Access{}).PrimeLinkedReads(paths)
}

func (access Access) PrimeLinkedReads(paths []string) {
	var ask []string
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		all := []string{abs}
		// A file in a preview copy is checked at its original first.
		if original, ok := access.originalOf(abs); ok {
			all = append(all, original)
		}
		for _, abs := range all {
			real, _, err := resolvePath(abs, "")
			if err != nil {
				continue
			}
			if target, link, ok := linkAndTarget(abs, real); ok {
				ask = append(ask, target, link)
			}
		}
	}
	if len(ask) > 0 {
		access.Git.PrimeIgnored(ask)
	}
}

// couldNotCheck refuses path when Git fails to say whether it ignores
// asked, the file itself or the link to it, since an ignored file may
// hold secrets. Git's own error comes last, as it can be long.
func couldNotCheck(path, asked string, err error) error {
	return refuseRead(path, "refusing to read %s: Git could not check whether it ignores %s, and an ignored file may hold secrets; fix this Git error, then run the command again: %v", path, asked, err)
}

// CheckIgnoredInclude refuses path, a file that an `@path` line copies
// into generated files, when Git ignores it: a cloned repository can
// commit a spec naming .env, which the user creates later. No spec is
// exempt, since a cloned repository can point a source folder at an
// ignored one, such as sync's own output. The file is asked once its
// links are followed and under the names the disk lists, so `.ENV` or a
// look-alike letter that a disk ignoring case opens as .env is refused
// too. The innermost repository holding it answers, so a tracked file is
// never ignored, and outside a work tree, or without Git, nothing is.
// When Git fails inside a work tree, the file is refused. Git runs once
// per line's file, and once more when no committed rule ignores it and
// the user has ignore rules of their own.
func CheckIgnoredInclude(path string) error {
	return (Access{}).CheckIgnoredInclude(path)
}

func (access Access) CheckIgnoredInclude(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil // the read that follows reports it
	}
	if original, ok := access.originalOf(abs); ok {
		if err := access.checkOriginalInclude(path, original); err != nil {
			return err
		}
	}
	real, _, err := resolvePath(abs, "")
	if err != nil {
		return nil // the read that follows reports it
	}
	return access.checkIgnoredFile(path, real)
}

// checkIgnoredFile is CheckIgnoredInclude for path, found at real once
// its links are followed.
func (access Access) checkIgnoredFile(path, real string) error {
	real = diskSpelling(real)
	ignored, err := access.Git.IgnoredOrFail(filepath.Dir(real), real)
	if err != nil {
		return couldNotCheck(path, real, err)
	}
	if !ignored {
		return nil
	}
	return refuseRead(path, "refusing to read %s: Git ignores it, and it may hold secrets; name a file Git tracks instead", path)
}

// diskSpelling returns path, whose links are all followed, with each
// name spelled as its folder lists it. A disk that ignores letter case
// opens .ENV as .env, while Git compares names as written, or folds only
// ASCII letters, so it must be asked about the listed name. A name the
// folder does not list as written takes the entry that differs only in
// letter case, else the entry that is the same file. Links never match:
// a committed link beside the file would be asked about instead. A name
// that cannot be matched is kept.
func diskSpelling(path string) string {
	vol := filepath.VolumeName(path)
	cur := vol + string(filepath.Separator)
	for _, part := range splitPath(path[len(vol):]) {
		cur = filepath.Join(cur, listedName(cur, part))
	}
	return cur
}

// listedName returns the entry of dir that part names, as dir lists it.
func listedName(dir, part string) string {
	entries, names, err := listDir(dir, true)
	if err != nil {
		return part
	}
	if _, exact := names[part]; !exact {
		// A name the held listing lacks may have been created since it was
		// read: list the folder again before matching it by case.
		if entries, names, err = listDir(dir, false); err != nil {
			return part
		}
	}
	if _, exact := names[part]; exact {
		return part
	}
	var folded []string
	for _, e := range entries {
		switch {
		case e.Name() == part:
			return part
		case strings.EqualFold(e.Name(), part):
			folded = append(folded, e.Name())
		}
	}
	want, err := os.Lstat(filepath.Join(dir, part))
	if err != nil {
		return part
	}
	same := func(name string) bool {
		info, err := os.Lstat(filepath.Join(dir, name))
		return err == nil && os.SameFile(want, info)
	}
	if i := slices.IndexFunc(folded, same); i >= 0 {
		return folded[i]
	}
	for _, e := range entries {
		if same(e.Name()) {
			return e.Name()
		}
	}
	return part
}

// bookkeepingSource checks a bookkeeping file at clean, rel to the
// project. It returns the real spec folder when a link puts it outside
// realRoot, so the file may land there, and empty otherwise.
func bookkeepingSource(absRoot, realRoot, clean, rel, path, verb string) (string, error) {
	if splitPath(rel)[0] != SourceBaseDir || len(splitPath(rel)) != 2 {
		return "", refuse("refusing to %s %s: not a file directly in %s", verb, path, SourceBaseDir)
	}
	if info, err := os.Lstat(clean); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		target, _ := os.Readlink(clean)
		return "", refuse("refusing to %s %s: it is a link to %s", verb, path, target)
	}
	source, _, err := resolvePath(filepath.Join(absRoot, SourceBaseDir), "")
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", verb, path, err)
	}
	if isWithin(realRoot, source) {
		return "", nil
	}
	if !holdsSpecs(source) {
		return "", refuse("refusing to %s %s: %s is a link to %s, which holds no %s, so it is not a spec folder sync can keep its files in", verb, path, SourceBaseDir, source, specMarker)
	}
	return source, nil
}

// openedPath spells path as the system will open it: an unclean path
// such as `link/../x` goes up from where link points, not from link, so
// it is joined to the working folder without cleaning. parentsOnly
// keeps only the folders above path.
func openedPath(path string, parentsOnly bool) (string, error) {
	raw := path
	if !filepath.IsAbs(raw) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		raw = cwd + string(filepath.Separator) + raw
	}
	if parentsOnly {
		raw = strings.TrimRightFunc(raw, func(r rune) bool { return r == '/' || r == filepath.Separator })
		if i := strings.LastIndexAny(raw, `/`+string(filepath.Separator)); i >= 0 {
			raw = raw[:i+1]
		}
	}
	return raw, nil
}

// resolvePath returns where path lands once every link along it is
// followed, one part at a time as the system does, so `..` after a link
// climbs from the link's target. A link to a target that does not exist
// yet is followed too, since a write would create it. firstLink is the
// first link met under within, spelled from its real parent folder.
func resolvePath(path, within string) (real, firstLink string, err error) {
	vol := filepath.VolumeName(path)
	cur := vol + string(filepath.Separator)
	pending := splitPath(path[len(vol):])
	for hops := 0; len(pending) > 0; {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, part)
		info, err := lstat(next)
		if err != nil || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			cur = next
			continue
		}
		target, isLink, err := linkTarget(next, info)
		if err != nil {
			return "", "", err
		}
		if !isLink {
			cur = next
			continue
		}
		if hops++; hops > maxLinkHops {
			return "", "", errors.New("too many links")
		}
		// The link's folder may spell within another way, as letter
		// case or a macOS firmlink can, so it is compared by identity.
		if firstLink == "" && within != "" && (pathWithin(within, next) || isWithin(within, cur)) {
			firstLink = next
		}
		var rest string
		cur, rest = linkTargetStart(cur, target, runtime.GOOS == "windows")
		pending = append(splitPath(rest), pending...)
	}
	return cur, firstLink, nil
}

// linkTarget reads the link at path, whose entry is info. Since Go 1.23
// a Windows junction reports ModeIrregular, not ModeSymlink, yet the
// system follows it and Readlink reads it. An irregular entry is no link
// only when Readlink says so (ENOENT or EINVAL); any other error leaves
// its target unknown, so the entry is refused rather than followed blind.
func linkTarget(path string, info fs.FileInfo) (target string, isLink bool, err error) {
	target, err = readlink(path)
	if err == nil {
		return target, true, nil
	}
	if info.Mode()&fs.ModeSymlink == 0 && (errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.EINVAL)) {
		return "", false, nil
	}
	return "", false, refuse("cannot read the link at %s: %v", path, err)
}

// IsLink reports whether path is a link, or cannot be told from one:
// an entry whose link data is unreadable counts as a link.
func IsLink(path string) bool {
	info, err := lstat(path)
	if err != nil || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return false
	}
	_, isLink, err := linkTarget(path, info)
	return isLink || err != nil
}

// linkTargetStart returns the folder a link's target is read from, and
// the rest of the target to follow from there. dir is the link's folder.
// On Windows a target with a drive, such as `C:\x` or the drive-relative
// `C:x`, starts at that drive's root, and one starting with a slash but
// no drive, which Git writes for a committed `/x`, starts at the root of
// dir's drive: filepath.IsAbs calls neither absolute.
func linkTargetStart(dir, target string, windows bool) (start, rest string) {
	if !windows {
		if strings.HasPrefix(target, "/") {
			return "/", target
		}
		return dir, target
	}
	if vol := windowsVolume(target); vol != "" {
		return vol + `\`, target[len(vol):]
	}
	if strings.HasPrefix(target, `\`) || strings.HasPrefix(target, "/") {
		return windowsVolume(dir) + `\`, target
	}
	return dir, target
}

// windowsVolume returns the drive (`C:`) or share (`\\host\share`) that
// starts a Windows path, or "" when it has none. It parses the string
// itself so the rule holds, and is tested, on every system.
func windowsVolume(p string) string {
	if len(p) >= 2 && p[1] == ':' && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z') {
		return p[:2]
	}
	isSep := func(b byte) bool { return b == '\\' || b == '/' }
	if len(p) < 3 || !isSep(p[0]) || !isSep(p[1]) || isSep(p[2]) {
		return ""
	}
	end, seps := 2, 0
	for end < len(p) {
		if isSep(p[end]) {
			if seps++; seps == 2 {
				break
			}
		}
		end++
	}
	return p[:end]
}

// specMarker is the shared instructions file every synced spec folder
// holds. Tool folders such as ~/.claude also hold agents/ or skills/, so
// only this file marks a folder as one sync reads specs from.
const specMarker = "AGNOSTIC_AI.md"

// holdsSpecs reports whether dir, a resolved spec folder, holds the spec
// marker. A link to a folder of other files, such as a tool folder or a
// Git folder, does not make sync keep its files there.
func holdsSpecs(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, specMarker))
	return err == nil && info.Mode().IsRegular()
}

func splitPath(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == filepath.Separator })
}

// pathWithin reports whether path is root or lies under it.
func pathWithin(root, path string) bool {
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

// isWithin is pathWithin that also matches when the spelling differs but
// the folders are the same, as letter case or a Windows short name can.
// It compares the nearest existing folder above path, and each one above
// that, with root. A root that does not exist yet, as in a preview of the
// run that creates it, is compared by its nearest existing folder, and
// the names below that must then start path's names below the same one.
func isWithin(root, path string) bool {
	if pathWithin(root, path) {
		return true
	}
	anchor, tail := existingAbove(root)
	if anchor == "" {
		return false
	}
	rootInfo, err := os.Stat(anchor)
	if err != nil {
		return false
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, rootInfo) {
			rest, err := filepath.Rel(dir, path)
			return err == nil && namesStart(tail, rest)
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

// existingAbove returns the nearest existing folder at or above path and
// the names below it, empty when path exists.
func existingAbove(path string) (anchor, tail string) {
	for dir := filepath.Clean(path); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(dir); err == nil {
			rest, err := filepath.Rel(dir, path)
			if err != nil {
				return "", ""
			}
			if rest == "." {
				rest = ""
			}
			return dir, rest
		}
		if filepath.Dir(dir) == dir {
			return "", ""
		}
	}
}

// namesStart reports whether the slash-separated names of prefix start
// those of rest, ignoring letter case where the system does.
func namesStart(prefix, rest string) bool {
	if prefix == "" {
		return true
	}
	if rest == "." {
		rest = ""
	}
	want := strings.Split(filepath.ToSlash(prefix), "/")
	got := strings.Split(filepath.ToSlash(rest), "/")
	if len(got) < len(want) {
		return false
	}
	for i := range want {
		if want[i] == got[i] || (runtime.GOOS != "linux" && strings.EqualFold(want[i], got[i])) {
			continue
		}
		return false
	}
	return true
}

func withinAny(roots []string, path string) bool {
	for _, root := range roots {
		if isWithin(root, path) {
			return true
		}
	}
	return false
}

// InGitFolder is inGitFolder for a caller that resolves path itself.
func InGitFolder(root, path string) bool { return inGitFolder(root, path) }

// inGitFolder reports whether path, already resolved, lies in a folder
// Git treats as .git (see GitDirName), such as a vendored or sibling clone's,
// or in the Git directory of the checkout at root, which a linked
// worktree keeps elsewhere. The folders holding root itself do not
// count.
func inGitFolder(root, path string) bool {
	var git []fs.FileInfo
	if gitDir, common, ok := GitDirs(root); ok {
		for _, dir := range []string{gitDir, common} {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				git = append(git, info)
			}
		}
	}
	rootInfo, _ := os.Stat(root)
	for dir := path; !pathWithin(dir, root); dir = filepath.Dir(dir) {
		info, statErr := os.Stat(dir)
		if statErr == nil && rootInfo != nil && os.SameFile(info, rootInfo) {
			break
		}
		if GitDirName(filepath.Base(dir)) {
			return true
		}
		if statErr == nil {
			for _, folder := range git {
				if os.SameFile(info, folder) {
					return true
				}
			}
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return false
}

// GitDirs returns the Git directory of a checkout whose top folder is
// dir, and the common directory a linked worktree shares with its main
// checkout. Both are the same folder in a main checkout.
func GitDirs(dir string) (gitDir, common string, ok bool) {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return "", "", false
	}
	gitDir = dotGit
	if !info.IsDir() {
		data, err := os.ReadFile(dotGit)
		if err != nil {
			return "", "", false
		}
		ref, found := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
		if !found {
			return "", "", false
		}
		if !filepath.IsAbs(ref) {
			ref = filepath.Join(dir, ref)
		}
		gitDir = ref
	}
	common = gitDir
	if data, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		ref := strings.TrimSpace(string(data))
		if !filepath.IsAbs(ref) {
			ref = filepath.Join(gitDir, ref)
		}
		common = ref
	}
	return gitDir, common, true
}

// dirListings keeps the listing of each folder while an import pass runs,
// so the names of N files in one folder cost one listing of each folder
// above them, not N (see PrimeImportedFiles).
var dirListings struct {
	sync.Mutex
	holders int
	byDir   map[string]dirListing
}

type dirListing struct {
	entries []os.DirEntry
	names   map[string]struct{}
	err     error
}

// listDir lists dir, from the held listings when cached is true and one
// is held. The folder is read outside the lock, so listings run in
// parallel as before.
func listDir(dir string, cached bool) ([]os.DirEntry, map[string]struct{}, error) {
	if cached {
		dirListings.Lock()
		l, ok := dirListings.byDir[dir]
		dirListings.Unlock()
		if ok {
			return l.entries, l.names, l.err
		}
	}
	entries, err := os.ReadDir(dir)
	names := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		names[e.Name()] = struct{}{}
	}
	dirListings.Lock()
	if dirListings.holders > 0 {
		dirListings.byDir[dir] = dirListing{entries, names, err}
	}
	dirListings.Unlock()
	return entries, names, err
}

// holdDirListings keeps listings until the returned function is called.
func holdDirListings() (release func()) {
	dirListings.Lock()
	defer dirListings.Unlock()
	if dirListings.holders == 0 {
		dirListings.byDir = map[string]dirListing{}
	}
	dirListings.holders++
	return func() {
		dirListings.Lock()
		defer dirListings.Unlock()
		if dirListings.holders--; dirListings.holders == 0 {
			dirListings.byDir = nil
		}
	}
}
