package emit

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type VariablePaths struct {
	SkillsDir               string
	AgentsDir               string
	CommandsDir             string
	RulesDir                string
	MCPFile                 string
	Relative                map[string]string
	RulesUseInstructionsDir bool
	MCPUsesConfFile         bool
}

func SpecVariablePathsFor(target string) *VariablePaths {
	return declarationsFor(target).VariablePaths
}

// VarsFor resolves the spec variable paths declared by the target adapter.
func VarsFor(cfg *config.Config, target string) map[string]string {
	return SpecVariablePathsFor(target).Resolve(cfg, target)
}

func (p *VariablePaths) Resolve(cfg *config.Config, target string) map[string]string {
	if p == nil {
		return nil
	}
	var out map[string]string
	for _, field := range [...]struct{ name, path string }{
		{VarSkillsDir, p.SkillsDir},
		{VarAgentsDir, p.AgentsDir},
		{VarCommandsDir, p.CommandsDir},
		{VarRulesDir, p.RulesDir},
		{VarMCPFile, p.MCPFile},
	} {
		name, fallback := field.name, field.path
		if fallback == "" {
			continue
		}
		if out == nil {
			out = make(map[string]string)
		}
		if subpath, ok := p.Relative[name]; ok {
			fallback = OutputSubDir(cfg, target, subpath, fallback)
		}
		switch name {
		case VarSkillsDir:
			out[name] = OutputSkillsDir(cfg, target, fallback)
		case VarAgentsDir:
			out[name] = OutputAgentsDir(cfg, target, fallback)
		case VarCommandsDir:
			out[name] = OutputCommandsDir(cfg, target, fallback)
		case VarRulesDir:
			if p.RulesUseInstructionsDir {
				out[name] = OutputInstructionsDir(cfg, target, fallback)
				break
			}
			out[name] = OutputRulesDir(cfg, target, fallback)
		case VarMCPFile:
			if p.MCPUsesConfFile {
				fallback = OutputConfFile(cfg, target, fallback)
			}
			out[name] = OutputMCPFile(cfg, target, fallback)
		}
	}
	return out
}

// EntryPointReaders returns, sorted, target and every configured target
// that reads the same entry-point file. Mirrors the reader grouping in
// internal/cli/entrypoint.go.
func EntryPointReaders(cfg *config.Config, target string) []string {
	readers := []string{target}
	path := EntryPointPath(cfg, target)
	if cfg == nil || path == "" {
		return readers
	}
	path = filepath.Clean(path)
	for _, t := range cfg.Targets {
		if !slices.Contains(readers, t) && filepath.Clean(EntryPointPath(cfg, t)) == path && !LegacyRulesFileOwnsEntryPoint(cfg, t) {
			readers = append(readers, t)
		}
	}
	slices.Sort(readers)
	return readers
}

// EntryPointVars resolves the variable table for the entry point
// target reads.
func EntryPointVars(cfg *config.Config, target string) (vals map[string]string, contested []string) {
	return SharedVars(cfg, EntryPointReaders(cfg, target))
}

// ScopeDocumentReaders returns, sorted, target and every configured
// target that reads the scope document doc (AGENTS.md, GEMINI.md) in a
// nested directory. Mirrors the readers CheckScopeReaders checks.
func ScopeDocumentReaders(cfg *config.Config, target, doc string) []string {
	readers := []string{target}
	if cfg == nil {
		return readers
	}
	for _, t := range cfg.Targets {
		if readsScopeDocument(cfg, t, doc) && !slices.Contains(readers, t) {
			readers = append(readers, t)
		}
	}
	slices.Sort(readers)
	return readers
}

// SharedVars resolves the variable table for a file several readers
// load. Every reader sees one text, so a variable expands only when
// each reader resolves it to the same path. contested lists, sorted,
// the variables some reader resolves that the readers do not agree on.
func SharedVars(cfg *config.Config, readers []string) (vals map[string]string, contested []string) {
	if cfg == nil {
		cfg = &config.Config{}
	}
	tables := make([]map[string]string, len(readers))
	names := map[string]bool{}
	for i, t := range readers {
		tables[i] = VarsFor(cfg, t)
		for name, v := range tables[i] {
			if v != "" {
				names[name] = true
			}
		}
	}
	vals = map[string]string{}
	for name := range names {
		v := tables[0][name]
		agreed := true
		for _, table := range tables[1:] {
			agreed = agreed && table[name] == v
		}
		if agreed {
			vals[name] = v
		} else {
			contested = append(contested, name)
		}
	}
	slices.Sort(contested)
	return vals, contested
}

// NoteSharedVars notes the variables in bodies that path keeps verbatim
// because its readers do not resolve them to one path. bodies are the
// unexpanded bodies of the specs of kind that land in path.
func (notes *Notes) SharedVars(path string, readers []string, kind spec.Kind, bodies []string, vals map[string]string, contested []string) {
	if !notes.Records() || len(contested) == 0 {
		return
	}
	used := map[string]bool{}
	count := 0
	for _, body := range bodies {
		hit := false
		_, missing := ExpandVars(body, vals)
		for _, name := range missing {
			if slices.Contains(contested, name) {
				used[name] = true
				hit = true
			}
		}
		if hit {
			count++
		}
	}
	if count == 0 {
		return
	}
	tokens := make([]string, 0, len(used))
	for _, name := range contested {
		if used[name] {
			tokens = append(tokens, "{{$"+name+"}}")
		}
	}
	verb, pronoun := "keeps", "it"
	if count > 1 {
		verb = "keep"
	}
	if len(tokens) > 1 {
		pronoun = "them"
	}
	notes.Project(fmt.Sprintf("%s: %d %s %s %s verbatim, because the tools that read the file (%s) do not resolve %s to one path",
		filepath.ToSlash(path), count, pluralizeKind(kind, count), verb, strings.Join(tokens, ", "), strings.Join(readers, ", "), pronoun))
}

func NoteSharedVars(path string, readers []string, kind spec.Kind, bodies []string, vals map[string]string, contested []string) {
	(*Notes)(nil).SharedVars(path, readers, kind, bodies, vals, contested)
}
