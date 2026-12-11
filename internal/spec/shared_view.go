package spec

import (
	"slices"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// LocalLayerName is the layer the git-ignored `.agnostic-ai/local/`
// folder of a project loads as.
const LocalLayerName = "local"

const (
	BuiltinLayerName = "builtin"
	ProjectLayerName = "project"
)

type sharedOnlyKinds struct {
	once    sync.Once
	compute func() map[string][]string
	kinds   map[string][]string
}

// WithSharedOnlyKinds copies the bundle with a lazy lookup for kinds
// that reach committed files. A nil compute clears the lookup.
func (b Bundle) WithSharedOnlyKinds(compute func() map[string][]string) Bundle {
	b.sharedOnly = nil
	if compute != nil {
		b.sharedOnly = &sharedOnlyKinds{compute: compute}
	}
	return b
}

// WithSharedOnlyKindsFrom gives a derived bundle the loaded bundle's
// lookup, so both share one computation.
func (b Bundle) WithSharedOnlyKindsFrom(source Bundle) Bundle {
	b.sharedOnly = source.sharedOnly
	return b
}

// SharedOnlyKinds returns the kinds whose specs reach target's committed
// files. Targets absent from the lookup use their plain commit kinds.
func (b Bundle) SharedOnlyKinds(gitignore config.Gitignore, target string) []string {
	if s := b.sharedOnly; s != nil {
		s.once.Do(func() { s.kinds = s.compute() })
		if kinds, ok := s.kinds[target]; ok {
			return kinds
		}
	}
	return gitignore.CommitKinds(target)
}

// WithoutLocal returns b with the entries of each gitignore.commit kind
// in kinds as the shared layers define them: a local layer entry gives
// way to the spec it extends, and one that extends none drops out. A
// committed output then never carries personal text. tiers resolve the
// model of a spec it brings back, as the loader resolved the rest.
func (b Bundle) WithoutLocal(kinds []string, tiers map[string]config.ModelTier) Bundle {
	for _, kind := range kinds {
		if kind == "mcps" && b.sharedMCPs != nil {
			b.MCPs = b.sharedMCPs
			continue
		}
		if entries := b.commitKindEntries(kind); entries != nil {
			*entries = sharedEntries(*entries, tiers)
		}
	}
	return b
}

// LocalEntries returns the local layer entries of the gitignore.commit
// kinds in kinds.
func (b Bundle) LocalEntries(kinds []string) []Entry {
	b.MCPs = b.AuthoredMCPs()
	var out []Entry
	for _, kind := range kinds {
		entries := b.commitKindEntries(kind)
		if entries == nil {
			continue
		}
		for _, e := range *entries {
			if e.Layer == LocalLayerName {
				out = append(out, e)
			}
		}
	}
	return out
}

func (b *Bundle) commitKindEntries(kind string) *[]Entry {
	switch kind {
	case config.GitignoreInstructions:
		return &b.Rules
	case "agents":
		return &b.Agents
	case "skills":
		return &b.Skills
	case "commands":
		return &b.Commands
	case "hooks":
		return &b.Hooks
	case "mcps":
		return &b.MCPs
	case "settings":
		return &b.Settings
	case "reviews":
		return &b.Reviews
	case "environments":
		return &b.Environments
	case "ignores":
		return &b.Ignores
	}
	return nil
}

func sharedEntries(entries []Entry, tiers map[string]config.ModelTier) []Entry {
	if !slices.ContainsFunc(entries, func(e Entry) bool { return e.Layer == LocalLayerName }) {
		return entries
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Layer != LocalLayerName {
			out = append(out, e)
			continue
		}
		if e.Base == nil {
			continue
		}
		base := *e.Base
		if slices.Contains([]Kind{KindAgent, KindSkill, KindCommand, KindSettings}, base.Kind) {
			base.applyModelTier(tiers)
		}
		out = append(out, base)
	}
	return out
}
