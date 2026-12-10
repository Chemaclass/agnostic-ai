package cli

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// checkImportNativeLinksWithAccess refuses an import when a native file an
// importer reads is a link sync would refuse in a spec (see
// projectfs.CheckLinkedRead): one leading outside the project, into a Git
// folder, or to a file Git ignores. The import copies the file into the
// specs, and the next sync ships it to every tool. A cloned repository
// can commit such a link. The importers read their files in many places,
// so the links are checked once, before any of them runs, under the
// input paths of every importer (see importNativeInputs) at any depth, as
// the hierarchical importers read them. A folder link is followed, and the
// links below it are checked (see checkImportNativeLink). Every refused
// link is named, so one run lists all to replace. A preview checks the
// project, not its copy, which holds an outside file as a plain one, and
// names each link as the run in the copy reads it.
func checkImportNativeLinksWithAccess(root string, cfg *config.Config, access projectfs.Access) error {
	im := importer{files: access}
	project := im.importProjectFilesRoot(root)
	inputs := importNativeInputs(cfg)
	roots := []string{project}
	tree := importTreeFor(project)
	walkedInside := map[string]bool{}
	var refusals []error
	err := filepath.WalkDir(project, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == project {
				return err
			}
			return nil // the importer reports a folder it cannot read
		}
		native, err := filepath.Rel(project, p)
		if err != nil || native == "." {
			return err
		}
		rel := filepath.ToSlash(native)
		if d.IsDir() {
			if importNativeWalkSkips(tree, inputs, rel, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 || !onImportInputPath(rel, inputs) {
			return nil
		}
		refusals = append(refusals, checkImportNativeLink(filepath.Join(root, native), p, roots, map[string]bool{}, new(int), walkedInside, access))
		return nil
	})
	refusals = append(refusals, checkImportOutputFolderLinks(root, project, cfg, inputs, access)...)
	return errors.Join(append(refusals, err)...)
}

// checkImportOutputFolderLinks refuses, as refuseTrackedOutsideLink does,
// a folder link the importers reach through an outputs setting, such as
// `outputs.copilot.skills-dir` or the folder above
// `outputs.antigravity.rules-file`: a link along the setting's path, or,
// for a folder setting, below it. A file link below a folder setting, or
// a file setting that is itself a link, gets the rule a file link in a
// tool's own folder gets (see projectfs.CheckLinkedReadAs): it may not lead
// outside the project and the folders linked along its path, into a Git
// folder, or to a file Git ignores. The walk inside the repository has
// no entry limit: the repository fills the folder, and could hide a link
// behind many files.
// The walk above checks only the tools' own paths; folder links there
// keep the rules they had.
func checkImportOutputFolderLinks(root, project string, cfg *config.Config, inputs []string, access projectfs.Access) []error {
	var refusals []error
	seen := map[string]bool{}
	check := func(rel string) {
		if seen[rel] || onImportInputPath(rel, inputs) {
			return
		}
		seen[rel] = true
		p := filepath.Join(project, filepath.FromSlash(rel))
		if info, err := os.Lstat(p); err != nil || info.Mode()&fs.ModeSymlink == 0 {
			return
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			return
		}
		if err := refuseTrackedOutsideLink(project, filepath.Join(root, filepath.FromSlash(rel)), p, real, access); err != nil {
			refusals = append(refusals, err)
		}
	}
	seenFiles := map[string]bool{}
	// checkFile gives the link or special file at rel the rule a file
	// link in a tool's own folder gets: it may lead into roots only.
	checkFile := func(rel string, roots []string) {
		if seenFiles[rel] || onImportInputPath(rel, inputs) {
			return
		}
		p := filepath.Join(project, filepath.FromSlash(rel))
		if info, err := os.Lstat(p); err != nil || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			return
		}
		seenFiles[rel] = true
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return
		}
		if err := access.CheckLinkedReadAs(filepath.Join(root, filepath.FromSlash(rel)), p, roots...); err != nil {
			refusals = append(refusals, err)
		}
	}
	walkedStarts := map[string]bool{}
	walkedDirs := map[string]bool{}
	// walk checks the folder links below the folder rel, and follows a
	// folder link that stays inside the repository, as the importers read
	// through it. With files set, rel is a folder an importer reads, so
	// the file links below it are checked too, against roots and the
	// folder itself, as the walk of a tool's own folder does; such a
	// folder outside the repository is walked up to markerWalkLimit
	// entries. Without files, a folder outside the repository is not
	// walked.
	var walk func(rel string, files bool, roots []string)
	walk = func(rel string, files bool, roots []string) {
		real, err := filepath.EvalSymlinks(filepath.Join(project, filepath.FromSlash(rel)))
		if err != nil {
			return
		}
		inside := insideRepository(project, real, access)
		if !inside && !files {
			return
		}
		if !slices.ContainsFunc(roots, func(r string) bool {
			resolved, err := filepath.EvalSymlinks(r)
			return err == nil && filealias.PathWithin(resolved, real)
		}) {
			roots = append(slices.Clip(roots), real)
		}
		key := foldImportPath(real + "\x00" + strconv.FormatBool(files) + "\x00" + strings.Join(roots, "\x00"))
		if walkedDirs[key] {
			return
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			return
		}
		walkedDirs[key] = true
		walked := 0
		_ = filepath.WalkDir(real, func(entry string, d fs.DirEntry, err error) error {
			if err != nil || entry == real {
				return nil
			}
			if !inside {
				if walked++; walked > markerWalkLimit {
					return fs.SkipAll
				}
			}
			if d.IsDir() && (d.Name() == ".git" || isPackagesDir(d.Name())) {
				return fs.SkipDir
			}
			if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				if below, err := filepath.Rel(real, entry); err == nil {
					link := path.Join(rel, filepath.ToSlash(below))
					if files {
						checkFile(link, roots)
					}
					check(link)
					walk(link, files, roots)
				}
			}
			return nil
		})
	}
	start := func(dir string, files bool) {
		key := foldImportPath(dir) + "\x00" + strconv.FormatBool(files)
		if walkedStarts[key] {
			return
		}
		walkedStarts[key] = true
		parts := strings.Split(dir, "/")
		for i := range parts {
			check(strings.Join(parts[:i+1], "/"))
		}
		walk(dir, files, []string{project})
	}
	for _, tool := range importSourceNames {
		folders, files := importOutputPaths(cfg, tool)
		for _, dir := range folders {
			start(dir, true)
		}
		for _, file := range files {
			checkFile(file, []string{project})
			if dir := path.Dir(file); dir != "." {
				start(dir, false)
			}
		}
	}
	return refusals
}

// importNativeExtraInputs are paths importers read that toolInputPaths
// leaves out, such as the shared `.agents` folder and Copilot's prompt
// and agent folders.
var importNativeExtraInputs = []string{
	".agents", "AGENTS.md", ".cursorrules", ".windsurfrules",
	".github/prompts", ".github/agents", ".github/chatmodes", ".github/skills", ".github/hooks",
}

// importNativeInputs returns, in slash form, the input paths of every
// importer, not only the one that runs: an importer also reads the
// folders of other tools, as Cline reads `.claude/skills`, and a link in
// a tool folder that leads where sync refuses one has no place in a
// project that imports.
func importNativeInputs(cfg *config.Config) []string {
	inputs := slices.Clone(importNativeExtraInputs)
	for _, tool := range importSourceNames {
		for _, p := range toolInputPaths(cfg, tool) {
			if p = filepath.ToSlash(p); !slices.Contains(inputs, p) {
				inputs = append(inputs, p)
			}
		}
	}
	return inputs
}

// importOutputPaths returns, in slash form, the relative folders and
// files the outputs settings of tool name, which importers read in place
// of the tool's own paths, such as `outputs.copilot.skills-dir`.
func importOutputPaths(cfg *config.Config, tool string) (folders, files []string) {
	if cfg == nil {
		return nil, nil
	}
	o := cfg.Outputs[tool]
	keep := func(list []string, p string) []string {
		if p == "" || filepath.IsAbs(p) {
			return list
		}
		return append(list, path.Clean(filepath.ToSlash(p)))
	}
	for _, dir := range []string{o.Dir, o.RulesDir, o.AgentsDir, o.SkillsDir, o.InstructionsDir, o.CommandsDir, o.ChatmodesDir, o.WorkflowsDir, o.AssistantsDir, o.HooksDir, o.MCPDir} {
		folders = keep(folders, dir)
	}
	for _, file := range []string{o.File, o.RulesFile, o.ReviewFile, o.EnvironmentFile, o.SetupFile, o.IgnoreFile, o.MCPFile, o.CLIMCPFile, o.RootMCPFile, o.Agents, o.TasksFile, o.ConfFile, o.ExecPoliciesFile, o.HooksFile} {
		files = keep(files, file)
	}
	return folders, files
}

// importNativeWalkSkips reports whether the walk of checkImportNativeLinks
// leaves out the folder rel. An input folder, and each folder on the way
// to one, stays even when Git ignores it, as the importers read it. Below
// an input folder, only what the importers skip there is left out: nested
// repositories, installed packages, and a tool's runtime folders.
// Anywhere else, the walk leaves out what importTree does.
func importNativeWalkSkips(tree importTree, inputs []string, rel, name string) bool {
	if name == ".git" {
		return true
	}
	if leadsToImportInput(rel, inputs) {
		return false
	}
	if !underImportInput(rel, inputs) {
		return tree.skipsDir(rel)
	}
	return isPackagesDir(name) || tree.isRepo(rel) || slices.ContainsFunc(importSourceNames, func(tool string) bool { return importRuntimeDir(tool, rel) })
}

// checkImportNativeLink checks the native link at p, named name. A link to a file
// must lead into one of roots. A folder link is the tool folder the user
// chose, as a linked source folder is to sync, so its target joins roots
// and the links below it are checked through it, naming the path the
// importer reads. The walk below it leaves out nested repositories and
// installed packages, and outside the repository stops after
// markerWalkLimit entries, so a link to a large tree such as the home
// folder ends. seen holds the folders
// already walked, so a loop of links ends, walked counts the entries, and
// walkedInside holds the walks inside the repository the whole check made.
func checkImportNativeLink(name, p string, roots []string, seen map[string]bool, walked *int, walkedInside map[string]bool, access projectfs.Access) error {
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return access.CheckLinkedReadAs(name, p, roots...)
	}
	// The folder itself may lead anywhere outside the project, but not
	// into a Git folder, nor to a folder Git ignores unless Git ignores
	// the link too, as for a file.
	real, err := filepath.EvalSymlinks(p)
	if err != nil || seen[real] {
		return nil
	}
	if err := refuseTrackedOutsideLink(roots[0], name, p, real, access); err != nil {
		return err
	}
	if err := access.CheckLinkedReadAs(name, p, append(slices.Clip(roots), real)...); err != nil {
		return err
	}
	seen[real] = true
	roots = append(slices.Clip(roots), real)
	// The repository fills a folder inside it, and could hide a link
	// behind many files, so only a walk outside it has a limit.
	limited := !insideRepository(roots[0], real, access)
	if !limited {
		// Without a limit, each link to the same folder would walk it
		// again; one walk with the same roots finds the same links. A
		// root inside the repository adds nothing to the project root.
		parts := []string{real}
		for _, r := range roots[1 : len(roots)-1] {
			if !insideRepository(roots[0], r, access) {
				parts = append(parts, r)
			}
		}
		key := strings.Join(parts, "\x00")
		if walkedInside[key] {
			return nil
		}
		walkedInside[key] = true
	}
	var refusals []error
	_ = filepath.WalkDir(real, func(entry string, d fs.DirEntry, err error) error {
		if err != nil || entry == real {
			return nil
		}
		if limited {
			if *walked++; *walked > markerWalkLimit {
				return fs.SkipAll
			}
		}
		if d.IsDir() {
			if _, repo := os.Lstat(filepath.Join(entry, ".git")); d.Name() == ".git" || isPackagesDir(d.Name()) || repo == nil {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			return nil
		}
		rel, err := filepath.Rel(real, entry)
		if err != nil {
			return err
		}
		refusals = append(refusals, checkImportNativeLink(filepath.Join(name, rel), filepath.Join(p, rel), roots, seen, walked, walkedInside, access))
		return nil
	})
	return errors.Join(refusals...)
}

// insideRepository reports whether real, a resolved path that may be
// relative, lies in the Git repository of the project at project.
func insideRepository(project, real string, access projectfs.Access) bool {
	top, found, err := access.Git.RepositoryTop(project)
	if err != nil || !found {
		return false
	}
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return false
	}
	abs, err := filealias.RealAbs(real)
	if err != nil {
		return false
	}
	_, inside := filealias.PathBelow(realTop, abs)
	return inside
}

// refuseTrackedOutsideLink refuses the folder link at link, named name,
// that leads to real outside the Git repository of the project at
// project, when the repository tracks the link and the user-level config
// does not list where it leads: a cloned repository could commit `.claude`
// as a link to the user's own folder, and the import would copy its
// files into specs the repository shares. A link the user made and never
// committed still imports, as a named import follows the tool folder
// the user chose. Git is asked only about a link that leads outside the
// repository, and only when the link itself lies inside it: a link
// below a folder linked out is the user's, not the repository's.
func refuseTrackedOutsideLink(project, name, link, real string, access projectfs.Access) error {
	if access.CheckInsideRepository(project, link) == nil {
		return nil
	}
	gitFailed := func(err error) error {
		return projectfs.RefuseRead(name, "refusing to read %s: it leads to %s, outside the project, and Git could not say whether the repository tracks the link; fix this Git error, then run the command again: %v", name, real, err)
	}
	top, _, err := access.Git.RepositoryTop(project)
	if err != nil {
		return gitFailed(err)
	}
	abs, err := filepath.Abs(link)
	if err != nil {
		return gitFailed(err)
	}
	if target, err := filepath.EvalSymlinks(abs); err == nil {
		real = target
	}
	at, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return gitFailed(err)
	}
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return gitFailed(err)
	}
	if _, inside := filealias.PathBelow(realTop, at); !inside {
		return nil
	}
	// A repository nested in the project, such as a dotfiles clone,
	// tracks its own links, not the project's, unless the project
	// commits it as a submodule, whose content the project chooses.
	for dir := at; ; {
		layout, err := access.Git.LayoutAt(dir)
		if err != nil {
			return gitFailed(err)
		}
		owner, err := filepath.EvalSymlinks(layout.Toplevel)
		if err != nil || !layout.HasToplevel {
			return nil
		}
		if owner == realTop {
			break
		}
		if _, inside := filealias.PathBelow(realTop, owner); !inside {
			return nil
		}
		submodule, err := access.Git.TrackedOnDisk(owner)
		if err != nil {
			return gitFailed(err)
		}
		if !submodule {
			return nil
		}
		dir = filepath.Dir(owner)
	}
	tracked, err := access.Git.TrackedOnDisk(filepath.Join(at, filepath.Base(link)))
	if err != nil {
		return gitFailed(err)
	}
	if !tracked {
		return nil
	}
	return projectfs.RefuseRead(name, "refusing to read %s: the repository commits it as a link to %s, outside the Git repository at %s; if you trust %s, list it under %s in %s%s", name, real, top, real, projectfs.OutsideFoldersKey, projectfs.UserOutsideFoldersFile(), projectfs.UserOutsideFoldersNote())
}

// checkImportEntryReadWithAccess refuses to read the native file at path, as
// checkImportNativeLinksWithAccess does, for an entry file an importer reads by a
// name its tool's input paths may not list, such as the AGENTS.md Claude
// Code falls back to. The folder holding the file counts at its target,
// so a file in a tool folder linked from elsewhere still reads. In a
// preview the check runs on the file in the project first, under the
// name the run gives it (see projectfs.Access.WithPreviewCopies).
func checkImportEntryReadWithAccess(root, file string, access projectfs.Access) error {
	roots := []string{root}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(file)); err == nil {
		roots = append(roots, dir)
	}
	return access.CheckLinkedRead(file, roots...)
}

// underImportInput reports whether rel, a slash path from the project,
// is one of inputs or lies below one, at any depth.
func underImportInput(rel string, inputs []string) bool {
	rel = foldImportPath(rel)
	for _, in := range inputs {
		in = foldImportPath(in)
		if rel == in || strings.HasPrefix(rel, in+"/") || strings.HasSuffix(rel, "/"+in) || strings.Contains(rel, "/"+in+"/") {
			return true
		}
	}
	return false
}

// foldImportPath folds the case of p where the file system usually
// ignores it, so `.Claude` there counts as `.claude`.
func foldImportPath(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

// leadsToImportInput reports whether rel is an input folder, or a folder
// on the way to one, such as `.github` for `.github/prompts`.
func leadsToImportInput(rel string, inputs []string) bool {
	return slices.ContainsFunc(inputs, func(in string) bool { return onNativePath(foldImportPath(rel), foldImportPath(in)) })
}

// onImportInputPath reports whether rel is an input path, lies below one,
// or leads to one, so a link there, such as a linked `.github` folder
// holding Copilot's prompts, is checked.
func onImportInputPath(rel string, inputs []string) bool {
	return underImportInput(rel, inputs) || leadsToImportInput(rel, inputs)
}
