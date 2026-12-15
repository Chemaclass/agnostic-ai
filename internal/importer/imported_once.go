package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// importedOnceFile is a config file a tool reads that sync never
// writes, so import leaves it in place. dest, with %s for the name, is
// the file sync writes from its spec under outputs dir out, which the
// tool loads as well, and tool names that tool. A file whose dest is
// empty has no such copy.
type importedOnceFile struct{ Glob, Target, Kind, suffix, dest, out, Tool string }

// UnmanagedImportedOnce lists the imported-once files. One stays
// unmanaged until the spec import writes from it exists, then while it
// duplicates the file sync wrote from that spec.
var UnmanagedImportedOnce = []importedOnceFile{
	{cursorLegacyRulesFile, "cursor", "rules", "", "", "", ""},
	{".github/prompts/*" + copilotPromptSuffix, "copilot", "commands", copilotPromptSuffix, ".github/skills/%s/SKILL.md", "skills", "Copilot"},
	{".opencode/agent/*.md", "opencode", "agents", ".md", ".opencode/agents/%s.md", "agents", "OpenCode"},
	{".opencode/command/*.md", "opencode", "commands", ".md", ".opencode/commands/%s.md", "commands", "OpenCode"},
}

// NameOf returns the spec name of the imported-once file at path.
func (f importedOnceFile) NameOf(path string) string {
	return strings.TrimPrefix(strings.TrimSuffix(filepath.Base(path), f.suffix), ".")
}

// destFor returns the file sync writes from the spec named name, for an
// enabled target with the default output folder. A `group:name` command
// lands as `group-name`.
func (f importedOnceFile) destFor(cfg *config.Config, name string) (string, bool) {
	if f.dest == "" || cfg == nil || !slices.Contains(cfg.Targets, f.Target) {
		return "", false
	}
	o := cfg.Outputs[f.Target]
	if map[string]string{"agents": o.AgentsDir, "commands": o.CommandsDir, "skills": o.SkillsDir}[f.out] != "" {
		return "", false
	}
	return fmt.Sprintf(f.dest, strings.ReplaceAll(name, ":", "-")), true
}

// Duplicate returns the generated file under root that repeats the
// imported-once file at path.
func (f importedOnceFile) Duplicate(root string, cfg *config.Config, path string) (string, bool) {
	dest, ok := f.destFor(cfg, f.NameOf(path))
	if !ok {
		return "", false
	}
	data, err := projectfs.ReadWhole(filepath.Join(root, filepath.FromSlash(dest)))
	return dest, err == nil && header.Has(string(data))
}

// noteImportedOnceDuplicates names each imported-once file of target
// whose spec sync writes for it, to delete after the next sync: the tool
// loads both, and a later spec edit reaches only the copy. Import never
// removes a file it did not write.
func noteImportedOnceDuplicates(root, target string, cfg *config.Config, out ImportRunOutput) {
	for _, c := range UnmanagedImportedOnce {
		if c.Target != target {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(c.Glob)))
		for _, m := range matches {
			name := c.NameOf(m)
			dest, ok := c.destFor(cfg, name)
			if !ok || !c.specEmits(root, cfg, name) {
				continue
			}
			if data, err := projectfs.ReadWhole(m); err != nil || header.Has(string(data)) {
				continue
			}
			rel, err := filepath.Rel(root, m)
			if err != nil {
				rel = m
			}
			out.Summaryf("  ! delete %s after the next sync: sync writes it to %s, and %s loads both\n", filepath.ToSlash(rel), dest, c.Tool)
		}
	}
}

// specEmits reports whether the spec named name reaches the target of f,
// and as the file dest names: Copilot gets a command as a skill only
// when it writes commands as skills.
func (f importedOnceFile) specEmits(root string, cfg *config.Config, name string) bool {
	kind := map[string]spec.Kind{"agents": spec.KindAgent, "commands": spec.KindCommand}[f.Kind]
	data, err := projectfs.ReadWhole(filepath.Join(UnmanagedSourceDir(root, cfg, f.Kind), name+".md"))
	if err != nil {
		return false
	}
	e, err := spec.ParseMarkdownBytes(kind, data)
	if err != nil || !e.EmitsTo(f.Target) {
		return false
	}
	return f.out != "skills" || adapters.WritesCommandsAsSkills(cfg, f.Target)
}

// UnmanagedSourceDir is the spec folder of kind under root.
func UnmanagedSourceDir(root string, cfg *config.Config, kind string) string {
	dirs := map[string]string{"rules": cfg.Sources.Rules, "commands": cfg.Sources.Commands, "agents": cfg.Sources.Agents, "mcps": cfg.Sources.MCPs}
	dir := dirs[kind]
	if dir == "" {
		dir = config.SourceBaseDir + "/" + kind
	}
	return config.ResolveSourcePath(root, dir)
}
