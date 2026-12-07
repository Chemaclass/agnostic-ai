package cli

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/gemini"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// lintGeminiAgentNames flags an agent whose name Gemini CLI's agent loader
// skips (LINT073, warn).
func lintGeminiAgentNames(targets []string, b spec.Bundle) []lintFinding {
	if !slices.Contains(targets, "gemini") {
		return nil
	}
	var out []lintFinding
	for _, e := range b.For("gemini").Agents {
		if gemini.AgentNameLoads(e.Name) {
			continue
		}
		out = append(out, lintFinding{
			Code: "LINT073", Severity: lintWarn, Path: e.Path,
			Message: fmt.Sprintf("agent name %q is not one Gemini CLI loads (lowercase letters, numbers, hyphens and underscores, not starting with `_`), so the agent does not appear there; rename it", e.Name),
		})
	}
	return out
}
