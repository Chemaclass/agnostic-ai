package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// cursorSkillsDirs lists every project skill path cursor.com/docs/skills'
// own "Skill directories" table marks project-level, in precedence order.
// `.cursor/skills/` is what the adapter emits, so it comes first;
// `.agents/skills/` is the shared cross-tool tree codex, amp, crush, and
// goose also write. Cursor discovers both at the repository root and in
// nested project subdirectories.
var cursorSkillsDirs = []string{
	filepath.Join(".cursor", "skills"),
	filepath.Join(".agents", "skills"),
}

// importFromCursor reads existing Cursor config (.cursor/rules/*.mdc,
// the legacy root .cursorrules, .cursor/mcp.json, .cursor/agents/*.md, .cursor/skills/<name>/ and .agents/skills/<name>/
// folders, .cursor/commands/*.md, root and nested .cursor/BUGBOT.md, a
// hand-authored .cursorignore, .cursor/worktrees.json and
// .cursor/environment.json) under root and writes specs into the configured
// source directories.
func importFromCursor(root string, src config.Sources) error {
	return importer{}.importFromCursor(root, src)
}

func (im importer) importFromCursor(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.MCPs); err != nil {
		return err
	}
	// The legacy file goes first, so a rule of the same name in
	// `.cursor/rules/`, which sync writes, wins.
	legacy, err := im.importCursorLegacyRules(root, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	rules, err := im.importCursorRules(root, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	if legacy > 0 && projectfs.FileExists(filepath.Join(root, ".cursor", "rules", cursorLegacyRuleName+".mdc")) {
		legacy = 0
	}
	rules += legacy
	mcps, err := im.importCursorMCP(root, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	agents, err := im.importFlatMarkdownFilesAt(filepath.Join(root, ".cursor", "agents"), im.importSourcePath(root, src.Agents), cursorAgentFields, func(data []byte, dst string) ([]byte, error) {
		data, err := im.importPortableAgentKey(data, dst, "cursor", "is_background", "background", true)
		if err != nil {
			return nil, err
		}
		return im.importScopedTargetKeys(data, dst, "cursor", scopedKeysOwned("cursor", dst)...)
	})
	if err != nil {
		return err
	}
	skills, err := im.importCursorSkills(root, im.importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	commands, err := im.importFlatMarkdownFiles(filepath.Join(root, ".cursor", "commands"), im.importSourcePath(root, src.Commands), cursorCommandFields)
	if err != nil {
		return err
	}
	reviews, err := im.importCursorReviews(root, src)
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "cursor", src)
	if err != nil {
		return err
	}
	worktrees, err := im.importCursorWorktrees(root, src)
	if err != nil {
		return err
	}
	cloud, err := im.importCursorEnvironment(root, src)
	if err != nil {
		return err
	}
	environments := worktrees + cloud
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindReview: reviews, spec.KindIgnore: ignores, spec.KindEnvironment: environments}, "")
	return nil
}

// importCursorSkills copies root and nested `<dir>/<name>/` directory
// trees into the matching canonical source scope, for every project
// skill directory in cursorSkillsDirs.
func (im importer) importCursorSkills(root, dstDir string) (int, error) {
	return im.importScopedSkillFoldersTransformed(root, cursorSkillsDirs, dstDir, &cursorSkillFields, nil, im.cursorWorkspaceCopies(root, dstDir))
}

type flatWorkspaceCopy struct {
	source string
	sum    string
	owner  string
}

func (copy flatWorkspaceCopy) unchanged(native string, files projectfs.Access) (bool, error) {
	im := importer{files: files}
	info, err := os.Lstat(native)
	if err != nil || !info.Mode().IsRegular() {
		return false, nil
	}
	if fileSum(native) != copy.sum {
		return false, fmt.Errorf("%s is an edited workspace copy; bring its edits into %s before importing", native, copy.source)
	}
	if err := im.checkFlatSkillAssets(filepath.Dir(native), copy.source); err != nil {
		return false, err
	}
	return true, nil
}

// A workspace copy with the same recorded bytes as its root skill is
// already imported through the root. A distinct scoped spec takes precedence.
func (im importer) cursorWorkspaceCopies(root, dstDir string) map[string]flatWorkspaceCopy {
	outputs := readStateFileWithAccess(root, im.files).OutputSums
	if len(outputs) == 0 {
		return nil
	}
	copies := map[string]flatWorkspaceCopy{}
	realRoot := realPath(root)
	for name, source := range im.flatSkillPaths(dstDir, "") {
		data, err := im.readRegular(source)
		if err != nil {
			continue
		}
		skill, err := spec.ParseMarkdownBytes(spec.KindSkill, data)
		if err != nil {
			continue
		}
		workspaces, _ := skill.Meta["workspaces"].([]any)
		native := filepath.Join(cursorSkillsDirs[0], name, "SKILL.md")
		sum := ledgerSum(outputs, native)
		if len(workspaces) == 0 || sum == "" {
			continue
		}
		nativePath := filepath.Join(root, native)
		info, err := os.Lstat(nativePath)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		owner := realPath(filepath.Dir(nativePath))
		if _, inside := filealias.PathBelow(realRoot, owner); !inside {
			continue
		}
		for _, raw := range workspaces {
			folder, _ := raw.(string)
			scope := filepath.Clean(filepath.FromSlash(strings.Trim(filepath.ToSlash(folder), "/")))
			if scope == "." || !filepath.IsLocal(scope) {
				continue
			}
			copyPath := filepath.Join(scope, native)
			if ledgerSum(outputs, copyPath) != sum {
				continue
			}
			target := filepath.Join(dstDir, scope)
			if im.flatSkillPaths(target, filepath.ToSlash(scope))[name] != "" || projectfs.FileExists(filepath.Join(target, name, "SKILL.md")) {
				continue
			}
			copies[filepath.Join(root, filepath.Dir(copyPath))] = flatWorkspaceCopy{source: source, sum: sum, owner: owner}
		}
	}
	return copies
}

// ledgerSum is the recorded sum of path, which the ledger keeps in the
// separator the writer used.
func ledgerSum(sums map[string]string, path string) string {
	if sum, ok := sums[path]; ok {
		return sum
	}
	return sums[filepath.ToSlash(path)]
}

// importFlatMarkdownFiles copies every top-level `*.md` in src into
// dstDir, stripping the agnostic-ai provenance header when present and
// keeping the frontmatter keys only the existing spec declares. Covers a flat per-file surface with no scope
// nesting: Cursor's `.cursor/agents/*.md` (subagents) and
// `.cursor/commands/*.md`, and Cline's `.cline/agents/*.md`
// (target-audit 2026-08-01, #534).
func (im importer) importFlatMarkdownFiles(src, dstDir string, fields specFields) (int, error) {
	return im.importFlatMarkdownFilesWith(src, dstDir, fields, nil)
}

func (im importer) importFlatMarkdownFilesWith(src, dstDir string, fields specFields, transform func([]byte) ([]byte, error)) (int, error) {
	var at func([]byte, string) ([]byte, error)
	if transform != nil {
		at = func(data []byte, _ string) ([]byte, error) { return transform(data) }
	}
	return im.importFlatMarkdownFilesAt(src, dstDir, fields, at)
}

// importFlatMarkdownFilesAt is importFlatMarkdownFilesWith with a
// transform that also gets the spec path it writes, to read the spec
// already there.
func (im importer) importFlatMarkdownFilesAt(src, dstDir string, fields specFields, transform func([]byte, string) ([]byte, error)) (int, error) {
	entries, err := os.ReadDir(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		srcPath := filepath.Join(src, e.Name())
		data, err := im.readRegular(srcPath)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", srcPath, err)
		}
		importReadingNative(srcPath)
		out := header.Strip(string(data))
		dstPath := filepath.Join(dstDir, e.Name())
		if transform != nil {
			transformed, err := transform([]byte(out), dstPath)
			if err != nil {
				return count, fmt.Errorf("transform %s: %w", srcPath, err)
			}
			out = string(transformed)
		}
		if err := im.importWriteSpecMarkdown(dstPath, []byte(out), 0o644, fields); err != nil {
			return count, fmt.Errorf("write %s: %w", dstPath, err)
		}
		count++
	}
	return count, nil
}

// importCursorRules translates each .cursor/rules/**/*.mdc into a matching
// <dstDir>/**/<name>.md, walking the tree so nested rule directories
// (which Cursor reads recursively) are preserved. Frontmatter keys
// (description, globs, alwaysApply, plus any custom keys) pass through
// verbatim; a name field derived from the filename is injected when missing.
func (im importer) importCursorRules(root, dstDir string) (int, error) {
	src := filepath.Join(root, ".cursor", "rules")
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, fmt.Errorf("%s: %w", src, err)
	}

	count := 0
	walkErr := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if path != src && leftOutOfImport(d.Name(), d.IsDir()) {
			return skipLeftOut(d.IsDir())
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".mdc") {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		importReadingNative(path)
		name := strings.TrimSuffix(d.Name(), ".mdc")
		folderScoped := filepath.Dir(rel) != "." && projectfs.DirExists(filepath.Join(root, filepath.Dir(rel)))
		translated, err := translateCursorRule(name, data, folderScoped)
		if err != nil {
			return fmt.Errorf("translate %s: %w", rel, err)
		}
		dst := filepath.Join(dstDir, strings.TrimSuffix(rel, ".mdc")+".md")
		if err := im.importMkdirAll(filepath.Dir(dst)); err != nil {
			return fmt.Errorf("%s: %w", filepath.Dir(dst), err)
		}
		if err := im.importWriteMarkdownCarrying(dst, translated, 0o644, importCarrying(cursorRuleKeys)); err != nil {
			return fmt.Errorf("write %s: %w", dst, err)
		}
		count++
		return nil
	})
	if walkErr != nil {
		return count, walkErr
	}
	return count, nil
}

// cursorMCPFile is the project MCP file Cursor reads and sync replaces
// whole.
var cursorMCPFile = filepath.Join(".cursor", "mcp.json")

// importCursorMCP writes one spec per `mcpServers` entry in
// `.cursor/mcp.json`, read as JSONC as Cursor does. No-op when the file
// is absent.
func (im importer) importCursorMCP(root, dstDir string) (int, error) {
	servers, err := im.readJSONCMapAt(filepath.Join(root, cursorMCPFile), "mcpServers")
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	return im.writeMCPYAMLs("cursor", servers, dstDir)
}

// cursorLegacyRulesFile is the root rules file Cursor still reads ahead
// of `.cursor/rules/`. Sync never writes it.
const cursorLegacyRulesFile = ".cursorrules"

// cursorLegacyRuleName names the rule import writes from it.
const cursorLegacyRuleName = "cursorrules"

// importCursorLegacyRules reads a root `.cursorrules` into an always-on
// rule named after the file. No-op when the file is absent.
func (im importer) importCursorLegacyRules(root, dstDir string) (int, error) {
	path := filepath.Join(root, cursorLegacyRulesFile)
	data, err := im.readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", path, err)
	}
	importReadingNative(path)
	name := cursorLegacyRuleName
	translated, err := translateCursorRule(name, append([]byte("---\nalwaysApply: true\n---\n"), data...), false)
	if err != nil {
		return 0, fmt.Errorf("translate %s: %w", cursorLegacyRulesFile, err)
	}
	dst := filepath.Join(dstDir, name+".md")
	if err := im.importWriteMarkdownCarrying(dst, translated, 0o644, importCarrying(cursorRuleKeys)); err != nil {
		return 0, fmt.Errorf("write %s: %w", dst, err)
	}
	return 1, nil
}

// cursorRuleKeys are the frontmatter keys a `.mdc` rule carries.
var cursorRuleKeys = []string{"name", "description", "globs", "alwaysApply"}

// translateCursorRule rewrites a .mdc file as an agnostic rule. Frontmatter
// is parsed, a name field is injected if absent, and the result is
// re-marshaled. Body is preserved verbatim except for the agnostic-ai
// provenance header, which is stripped when present so it does not
// roundtrip back into the source spec.
func translateCursorRule(name string, data []byte, folderScoped bool) ([]byte, error) {
	data = []byte(header.Strip(string(data)))
	meta, body := splitMdcFrontmatter(data)
	if _, ok := meta["name"]; !ok {
		meta["name"] = name
	}
	normalizeCursorRuleMeta(meta, folderScoped)

	var fm bytes.Buffer
	enc := yaml.NewEncoder(&fm)
	enc.SetIndent(2)
	if err := enc.Encode(meta); err != nil {
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close encoder: %w", err)
	}

	var out bytes.Buffer
	out.WriteString("---\n")
	out.Write(fm.Bytes())
	out.WriteString("---\n\n")
	out.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		out.WriteString("\n")
	}
	return out.Bytes(), nil
}

// normalizeCursorRuleMeta strips values that carry no scoping intent so
// a generated rule round-trips to the same source a hand-authored rule
// would produce (#429). A catch-all `globs` (hand-authored, or left over
// from a sync predating #536, when the adapter itself used to fill an
// empty globs with `**/*`) is dropped, as is an empty `description`;
// carrying either back makes import->sync non-idempotent on the source.
// Nil-valued keys are dropped too.
// Cursor reads a rule with neither `alwaysApply` nor globs as not always
// on, while a spec without either syncs as always on, so the import
// writes `alwaysApply: false` (#2643). A rule scoped to a directory, by
// `scope` or a folder that names one, loads only there already; the flag
// would switch it off in tools such as CodeBuddy.
func normalizeCursorRuleMeta(meta map[string]any, folderScoped bool) {
	scoped := folderScoped
	// A `scope` key replaces the folder's, and an empty one scopes nothing.
	if v, explicit := meta["scope"]; explicit {
		s, _ := v.(string)
		scoped = strings.Trim(filepath.ToSlash(s), "/") != ""
	}
	loadsOnDemand := meta["alwaysApply"] == nil && strings.TrimSpace(spec.JoinGlobs(meta["globs"])) == "" && !scoped
	if g, ok := meta["globs"]; ok && spec.IsCatchAllGlobs(spec.JoinGlobs(g)) && spec.ValidGlobs(g) {
		delete(meta, "globs")
	}
	for k, v := range meta {
		if v == nil {
			delete(meta, k)
		}
	}
	if loadsOnDemand {
		meta["alwaysApply"] = false
	}
}

// splitMdcFrontmatter mirrors spec.splitFrontmatter for the import path.
// Returns an empty map (never nil) when no valid frontmatter is present so
// callers can always inject keys.
func splitMdcFrontmatter(data []byte) (map[string]any, string) {
	const delim = "---"
	empty := map[string]any{}

	if !bytes.HasPrefix(data, []byte(delim)) {
		return empty, string(data)
	}
	rest := data[len(delim):]
	before, after, ok := bytes.Cut(rest, []byte("\n"+delim))
	if !ok {
		return empty, string(data)
	}
	yamlPart := before
	body := bytes.TrimLeft(after, "\n")

	var meta map[string]any
	if err := yaml.Unmarshal(quoteLooseScalars(yamlPart, looseScalarOptions{}), &meta); err != nil {
		return empty, string(data)
	}
	if meta == nil {
		meta = empty
	}
	return meta, string(body)
}

// repairLooseFrontmatter returns a Markdown file whose frontmatter YAML
// refuses with the offending one-line values quoted, and any other file
// unchanged. A tool that reads its frontmatter by its own rules accepts
// `description: Use when: asked`; copied as written, that line made a
// spec no later command could load.
func repairLooseFrontmatter(data []byte) []byte {
	const delim = "---"
	if !bytes.HasPrefix(data, []byte(delim+"\n")) && !bytes.HasPrefix(data, []byte(delim+"\r\n")) {
		return data
	}
	front, after, ok := bytes.Cut(data[len(delim):], []byte("\n"+delim))
	if !ok {
		return data
	}
	repaired := repairLooseYAML(front, looseScalarOptions{})
	if bytes.Equal(repaired, front) {
		return data
	}
	return slices.Concat([]byte(delim), repaired, []byte("\n"+delim), after)
}

func repairLooseYAML(front []byte, options looseScalarOptions) []byte {
	var meta map[string]any
	if yaml.Unmarshal(front, &meta) == nil {
		return front
	}
	repaired := quoteLooseScalars(front, options)
	if yaml.Unmarshal(repaired, &meta) != nil {
		return front
	}
	return repaired
}

type looseScalarOptions struct {
	style                yaml.Style
	allowIndentedComment bool
	preserveLineEnding   bool
}

// looseScalarLine matches a top-level `key: value` line.
var looseScalarLine = regexp.MustCompile(`^([A-Za-z_][\w-]*):[ \t]+(\S.*)$`)

// quoteLooseScalars quotes the one-line values of frontmatter that YAML
// refuses or reads as something else, and returns the rest unchanged.
// Tools write these by rules of their own: Cursor saves
// `globs: *.ts, *.tsx`, and a description may hold `: ` or start with
// `@`. Without it one such line cost the rule all of its frontmatter.
func quoteLooseScalars(front []byte, options looseScalarOptions) []byte {
	lines := strings.Split(string(front), "\n")
	changed := false
	for i, line := range lines {
		text := strings.TrimRight(line, " \t\r")
		m := looseScalarLine.FindStringSubmatch(text)
		if m == nil || strings.ContainsAny(m[2][:1], `"'|>`) {
			continue
		}
		if i+1 < len(lines) {
			next := lines[i+1]
			trimmed := strings.TrimSpace(next)
			if strings.TrimLeft(next, " \t") != next && trimmed != "" &&
				(!options.allowIndentedComment || !strings.HasPrefix(trimmed, "#")) {
				continue // the value runs on to the next line
			}
		}
		var one map[string]any
		err := yaml.Unmarshal([]byte(text), &one)
		value, read := one[m[1]]
		_, isText := value.(string)
		_, isList := value.([]any)
		loose := err != nil || !read || m[1] == "globs" && (!isText && !isList || strings.HasPrefix(m[2], "!"))
		if !loose {
			continue
		}
		quoted := textedit.EncodeYAMLScalarStyled(m[2], options.style)
		if strings.Contains(quoted, "\n") {
			continue
		}
		lines[i] = m[1] + ": " + quoted
		if options.preserveLineEnding && strings.HasSuffix(line, "\r") {
			lines[i] += "\r"
		}
		changed = true
	}
	if !changed {
		return front
	}
	return []byte(strings.Join(lines, "\n"))
}
