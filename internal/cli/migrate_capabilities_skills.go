package cli

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

var capabilitiesSkillToolsMigration = specMigration{ID: "capabilities-skill-tools", Group: "capabilities", Release: "0.79.0", Summary: "rewrite skill allowed-tools with neutral capability names", Plan: planCapabilitiesSkillTools}

func planCapabilitiesSkillTools(s migrationScope) ([]migrationChange, []migrationSkip, error) {
	b, layers, err := s.loadSpecs()
	if err != nil {
		return nil, nil, err
	}
	extended, err := s.extendedSpecNames(layers, func(lb spec.Bundle) []spec.Entry { return lb.Skills })
	if err != nil {
		return nil, nil, err
	}
	roots, packs := s.specRoots()
	var changes []migrationChange
	var skips []migrationSkip
	for _, a := range b.Skills {
		raw, hasTools := a.Meta["allowed-tools"]
		if !hasTools {
			continue
		}
		skip := func(reason string) { skips = append(skips, migrationSkip{Path: a.Path, Reason: reason}) }
		if pack, ok := strings.CutPrefix(a.Layer, layerNamePackPrefix); ok {
			skips = append(skips, packSkip(a.Path, pack))
			continue
		}
		if extended[a.Name] {
			skips = append(skips, migrationSkip{Path: a.Path, Reason: "a local/ spec extends this skill; rewrite both files by hand", Actionable: true})
			continue
		}
		list, ok := raw.([]any)
		// A comma-separated string is the form Claude Code skills use,
		// and the loader reads it as the same list.
		text, scalar := raw.(string)
		if scalar {
			for _, item := range spec.SplitToolList(text) {
				list = append(list, item)
			}
		} else if !ok {
			skip("allowed-tools: is not a list")
			continue
		}
		items := map[int]string{}
		var kept []string
		tools := make([]string, len(list))
		for i, v := range list {
			name, _ := v.(string)
			tools[i] = name
			if c, ok := spec.NeutralCapability(name); ok {
				items[i] = c
			} else {
				kept = append(kept, name)
			}
		}
		if len(items) == 0 && (scalar || !hasWebPair(list)) {
			if slices.ContainsFunc(tools, isNeutralCapability) {
				continue
			}
			skip("keeps allowed-tools: as written: no entry has a capability of its own")
			continue
		}
		if outside, ok := s.outsideSpecRoots(migrationChange{Path: a.Path}, roots, packs); ok {
			skips = append(skips, outside)
			continue
		}
		can := slices.Clone(tools)
		for i, c := range items {
			can[i] = c
		}
		// A list that already mixes neutral and native names, such as
		// `read, Bash`, is compared by the tools each side stands for.
		want, problem := spec.CapabilityTools(tools)
		if problem != "" {
			want = tools
		}
		if got, problem := spec.CapabilityTools(can); problem != "" || !slices.Equal(got, want) {
			skip("allowed-tools: would not stand for the same tools")
			continue
		}
		body, err := os.ReadFile(a.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", a.Path, err)
		}
		after, err := textedit.RewriteFrontmatter(string(body), func(front string) (string, error) {
			// The new value was built from the skill as loaded, string
			// or list. A file edited since then, such as with a tool
			// taken out, must not get that older list written back.
			var now map[string]any
			if err := yaml.Unmarshal([]byte(front), &now); err != nil {
				return "", err
			}
			if !reflect.DeepEqual(now["allowed-tools"], raw) {
				return "", errors.New("allowed-tools: changed since the skill was loaded; run migrate again")
			}
			if scalar {
				return textedit.RewriteTopLevelYAMLKeys(front, []textedit.YAMLKeyRewrite{{Key: "allowed-tools", NewKey: "allowed-tools", Value: strings.Join(can, ", ")}})
			}
			rewritten, err := textedit.RewriteTopLevelYAMLSequence(front, textedit.YAMLSequenceRewrite{Key: "allowed-tools", NewKey: "allowed-tools", Items: items})
			if err != nil {
				return "", err
			}
			return collapseWebPairs(rewritten, []string{"allowed-tools"})
		})
		if err != nil {
			skip("cannot rewrite in place: " + err.Error())
			continue
		}
		changes = append(changes, migrationChange{Path: a.Path, Before: string(body), After: after})
		if !scalar {
			kept = withoutAdjacentWebPair(kept)
		}
		for _, reason := range aliasReasons(kept) {
			skip(reason)
		}
	}
	return changes, skips, nil
}

// isNeutralCapability reports a neutral name, such as shell or
// read(src/**), which a skill keeps under allowed-tools: once migrated.
func isNeutralCapability(name string) bool {
	tools, problem := spec.CapabilityTools([]string{name})
	return problem == "" && !slices.Equal(tools, []string{name})
}
