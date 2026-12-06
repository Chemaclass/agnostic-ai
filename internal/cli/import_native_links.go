package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
)

// checkImportNativeLinks refuses an import when a native file an
// importer reads is a link sync would refuse in a spec (see
// config.CheckLinkedRead): one leading outside the project, into a Git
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
func checkImportNativeLinks(root string, cfg *config.Config) error {
	project := importProjectFilesRoot(root)
	inputs := importNativeInputs(cfg)
	roots := []string{project}
	tree := importTreeFor(project)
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
		refusals = append(refusals, checkImportNativeLink(filepath.Join(root, native), p, roots, map[string]bool{}, new(int)))
		return nil
	})
	refusals = append(refusals, checkImportOutputFolderLinks(root, project, cfg, inputs)...)
	return errors.Join(append(refusals, err)...)
}

// checkImportOutputFolderLinks refuses, as refuseTrackedOutsideLink does,
// a folder an outputs setting names, such as
// `outputs.copilot.skills-dir`, that the importers read and reach through
// a tracked link outside the repository. The walk above checks only the
// tools' own paths; other links there keep the rules they had.
func checkImportOutputFolderLinks(root, project string, cfg *config.Config, inputs []string) []error {
	var refusals []error
	seen := map[string]bool{}
	for _, tool := range importSourceNames {
		for _, dir := range importOutputFolders(cfg, tool) {
			parts := strings.Split(filepath.ToSlash(dir), "/")
			for i := range parts {
				rel := strings.Join(parts[:i+1], "/")
				if seen[rel] || onImportInputPath(rel, inputs) {
					continue
				}
				seen[rel] = true
				p := filepath.Join(project, filepath.FromSlash(rel))
				if info, err := os.Lstat(p); err != nil || info.Mode()&fs.ModeSymlink == 0 {
					continue
				}
				real, err := filepath.EvalSymlinks(p)
				if err != nil {
					continue
				}
				if info, err := os.Stat(real); err != nil || !info.IsDir() {
					continue
				}
				if err := refuseTrackedOutsideLink(project, filepath.Join(root, filepath.FromSlash(rel)), p, real); err != nil {
					refusals = append(refusals, err)
				}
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

// importOutputFolders returns the folders the outputs settings of tool
// name, which importers read in place of the tool's own, such as
// `outputs.copilot.skills-dir`.
func importOutputFolders(cfg *config.Config, tool string) []string {
	if cfg == nil {
		return nil
	}
	o := cfg.Outputs[tool]
	var folders []string
	for _, dir := range []string{o.Dir, o.RulesDir, o.AgentsDir, o.SkillsDir, o.InstructionsDir, o.CommandsDir, o.ChatmodesDir, o.WorkflowsDir, o.AssistantsDir, o.HooksDir, o.MCPDir} {
		if dir != "" && !filepath.IsAbs(dir) {
			folders = append(folders, filepath.Clean(dir))
		}
	}
	return folders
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
// installed packages, and stops after markerWalkLimit entries, so a link
// to a large tree such as the home folder ends. seen holds the folders
// already walked, so a loop of links ends, and walked counts the entries.
func checkImportNativeLink(name, p string, roots []string, seen map[string]bool, walked *int) error {
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return config.CheckLinkedReadAs(name, p, roots...)
	}
	// The folder itself may lead anywhere outside the project, but not
	// into a Git folder, nor to a folder Git ignores unless Git ignores
	// the link too, as for a file.
	real, err := filepath.EvalSymlinks(p)
	if err != nil || seen[real] {
		return nil
	}
	if err := refuseTrackedOutsideLink(roots[0], name, p, real); err != nil {
		return err
	}
	if err := config.CheckLinkedReadAs(name, p, append(slices.Clip(roots), real)...); err != nil {
		return err
	}
	seen[real] = true
	roots = append(slices.Clip(roots), real)
	var refusals []error
	_ = filepath.WalkDir(real, func(entry string, d fs.DirEntry, err error) error {
		if err != nil || entry == real {
			return nil
		}
		if *walked++; *walked > markerWalkLimit {
			return fs.SkipAll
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
		refusals = append(refusals, checkImportNativeLink(filepath.Join(name, rel), filepath.Join(p, rel), roots, seen, walked))
		return nil
	})
	return errors.Join(refusals...)
}

// refuseTrackedOutsideLink refuses the folder link at link, named name,
// that leads to real outside the Git repository of the project at
// project, when the repository tracks the link and agnostic-ai.local.yaml
// does not list where it leads: a cloned repository could commit `.claude`
// as a link to the user's own folder, and the import would copy its
// files into specs the repository shares. A link the user made and never
// committed still imports, as a named import follows the tool folder
// the user chose. Git is asked only about a link that leads outside the
// repository, and only when the link itself lies inside it: a link
// below a folder linked out is the user's, not the repository's.
func refuseTrackedOutsideLink(project, name, link, real string) error {
	refusal := config.CheckInsideRepository(project, link)
	if refusal == nil {
		return nil
	}
	top, _, err := gitquery.RepositoryTop(project)
	if err != nil {
		return refusal
	}
	abs, err := filepath.Abs(link)
	if err != nil {
		return refusal
	}
	at, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return refusal
	}
	if target, err := filepath.EvalSymlinks(abs); err == nil {
		real = target
	}
	if realTop, err := filepath.EvalSymlinks(top); err != nil {
		return refusal
	} else if _, inside := pathBelow(realTop, at); !inside {
		return nil
	}
	tracked, err := gitquery.TrackedOnDisk(filepath.Join(at, filepath.Base(link)))
	if err != nil {
		return config.RefuseRead(name, "refusing to read %s: it leads to %s, outside the Git repository at %s, and Git could not say whether the repository tracks the link; fix this Git error, then run the command again: %v", name, real, top, err)
	}
	if !tracked {
		return nil
	}
	return config.RefuseRead(name, "refusing to read %s: the repository commits it as a link to %s, outside the Git repository at %s; if you trust %s, list it under %s in %s", name, real, top, real, config.OutsideFoldersKey, config.LocalOverrideFileName)
}

// checkImportEntryRead refuses to read the native file at path, as
// checkImportNativeLinks does, for an entry file an importer reads by a
// name its tool's input paths may not list, such as the AGENTS.md Claude
// Code falls back to. The folder holding the file counts at its target,
// so a file in a tool folder linked from elsewhere still reads. In a
// preview the check runs on the file in the project first, under the
// name the run gives it (see config.CheckLinksInOriginals).
func checkImportEntryRead(root, file string) error {
	roots := []string{root}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(file)); err == nil {
		roots = append(roots, dir)
	}
	return config.CheckLinkedRead(file, roots...)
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
