package emit

import (
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/mdlink"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// PropagateSkillAssets mirrors the sibling files of a folder-based skill
// (`<skills-src>/<name>/SKILL.md`) into the emitted skill folder, applying
// skip to exclude entries the adapter re-renders itself (SKILL.md, plus any
// adapter-specific extras such as codex-only assets).
//
// Flat-file skills (`<skills-src>/<name>.md`, the default `agnostic-ai new
// skill` scaffold) share one source directory, so a naive copy would mirror
// every other skill's body into each skill's folder (#387). Detection keys
// on the SKILL.md basename, matching the loader's folder-skill rule, and
// propagation is suppressed for flat-file skills.
//
// No-op when the source path is unknown (empty Path, e.g. in-memory specs
// from the WASM playground) so adapters stay safe for non-disk callers.
//
// In the tree Codex scans, a bundled agents/openai.yaml that Codex needs
// merged (see OpenAIYAML) is written merged instead of verbatim, so
// every target sharing that folder writes the same bytes as the codex
// adapter. Every other tree gets the verbatim copy.
func (s *Session) PropagateSkillAssets(sk spec.Entry, dstDir string, skip func(rel string) bool, dryRun bool) error {
	if !FolderBasedSkill(sk) {
		return nil
	}
	if (skip != nil && skip(OpenAIYAMLRel)) || !s.codexScansSkillFolder(dstDir) || !bundlesOpenAIYAML(sk) {
		return s.copySkillFiles(sk, dstDir, skip, dryRun)
	}
	merged, err := s.OpenAIYAML(sk)
	if err != nil {
		return err
	}
	if merged == "" {
		return s.copySkillFiles(sk, dstDir, skip, dryRun)
	}
	skipBundled := func(rel string) bool { return rel == OpenAIYAMLRel || (skip != nil && skip(rel)) }
	if err := s.copySkillFiles(sk, dstDir, skipBundled, dryRun); err != nil {
		return err
	}
	return s.WriteFile(filepath.Join(dstDir, filepath.FromSlash(OpenAIYAMLRel)), WithHeader(merged, FormatYAML), dryRun)
}

// SkipSKILLMd is the common sibling-asset skip predicate: it excludes the
// re-rendered SKILL.md and copies everything else verbatim. Adapters that
// need extra exclusions (e.g. codex-only assets) pass their own predicate.
func SkipSKILLMd(rel string) bool { return rel == "SKILL.md" }

// RelinkBundledAssets rewrites the relative links in a skill body that
// point at a file the skill bundles, so they resolve from fromDir (where
// a flattened copy of the body lands) into folder (the native skill
// folder that carries the same assets). Links to anything the skill
// does not bundle stay as written, and so does the whole body for a
// flat-file skill or when no relative path joins the two directories.
func RelinkBundledAssets(sk spec.Entry, body, fromDir, folder string) string {
	if !FolderBasedSkill(sk) {
		return body
	}
	prefix, err := filepath.Rel(fromDir, folder)
	if err != nil {
		return body
	}
	root := sk.SkillAssetDir()
	return mdlink.RewriteLocal(body, func(l mdlink.Link) (string, bool) {
		rel := filepath.Clean(filepath.FromSlash(l.Dest))
		if !filealias.RelativePathBelow(rel) {
			return "", false
		}
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			return "", false
		}
		return path.Join(filepath.ToSlash(prefix), l.Raw), true
	})
}

// FolderBasedSkill reports whether the skill has a folder of sibling
// assets (`<name>/SKILL.md`, or a local override inheriting the shared
// folder) rather than living as a flat file (`<name>.md`). Flat-file
// skills share the parent skills directory and have no per-skill assets
// to propagate.
func FolderBasedSkill(s spec.Entry) bool {
	return s.SkillAssetDir() != ""
}

// copySkillFiles is CopyTree over the files the load listed for sk, so a
// skill emitted to every target walks its folder once per run. A skill
// built without a listing walks its folder.
func (s *Session) copySkillFiles(sk spec.Entry, dstDir string, skip func(rel string) bool, dryRun bool) error {
	if sk.Assets == nil {
		return s.CopyTree(sk.SkillAssetDir(), dstDir, skip, dryRun)
	}
	src := sk.SkillAssetDir()
	for _, f := range *sk.Assets {
		if skip != nil && skip(f.Rel) {
			continue
		}
		path := filepath.Join(src, filepath.FromSlash(f.Rel))
		// The file may have changed since the load listed it. Copy it only
		// while it is still a regular file, with its current mode, as
		// CopyTree would.
		info, err := os.Lstat(path)
		if IsAbsent(err) || err == nil && (!info.Mode().IsRegular() || projectfs.ReadsAsLink(path)) {
			continue
		}
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		data, err := projectfs.ReadRegularFile(path, 0)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if err := s.writeFileWithMode(filepath.Join(dstDir, filepath.FromSlash(f.Rel)), string(data), info.Mode().Perm(), true, dryRun); err != nil {
			return err
		}
	}
	return nil
}
