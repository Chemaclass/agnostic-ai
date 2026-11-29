package junie

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var agentIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Junie lowercases names and replaces whitespace with hyphens before
// checking its identifier rule. Keep the authored name in the file.
func validateAgentNames(agents []spec.Entry) error {
	owners := make(map[string]spec.Entry, len(agents))
	files := make(map[string]string, len(agents))
	for _, agent := range agents {
		if err := spec.ValidateName(spec.KindAgent, agent.Name); err != nil {
			return &emit.Refusal{Path: agent.Path, Err: err}
		}
		filename := strings.ToLower(agent.Name) + ".md"
		if prior, ok := files[filename]; ok {
			return &emit.Refusal{Path: agent.Path, Err: fmt.Errorf("junie agent filename %q also belongs to %s", filename, prior)}
		}
		files[filename] = agent.Path
		name := strings.TrimSuffix(agent.Name, ".agent")
		if raw, present := emit.ResolveMeta(agent.Meta, target)["name"]; present {
			var ok bool
			name, ok = raw.(string)
			if !ok {
				return &emit.Refusal{Path: agent.Path, Err: fmt.Errorf("junie agent %q: name must be a string", agent.Name)}
			}
		}
		id := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return '-'
			}
			return unicode.ToLower(r)
		}, name)
		if !agentIDPattern.MatchString(id) {
			return &emit.Refusal{Path: agent.Path, Err: fmt.Errorf("junie agent %q: name must match [a-z0-9][a-z0-9_-]* after normalization", name)}
		}
		if prior, ok := owners[id]; ok {
			return &emit.Refusal{Path: agent.Path, Err: fmt.Errorf("junie agents %q and %q (%s) both use the native name %q", agent.Name, prior.Name, prior.Path, id)}
		}
		owners[id] = agent
	}
	return nil
}
