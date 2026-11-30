package emit

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func WithoutUnsupportedDelete(n *Notes, b spec.Bundle, target, mode string) (spec.Bundle, error) {
	filter := func(entries []spec.Entry, field string) ([]spec.Entry, error) {
		out := slices.Clone(entries)
		for i, e := range out {
			if e.Kind == spec.KindAgent && target == "kiro" {
				continue
			}
			if nativeCapabilityOverride(e, target, field) {
				continue
			}

			meta := e.Meta
			if field == "permissions" {
				meta, _ = e.Meta[field].(map[string]any)
			}
			keys := []string{field}
			if field == "permissions" {
				keys = []string{"allow", "ask", "deny"}
			}
			for _, key := range keys {
				values := StringSlice(meta[key])
				if scalar, ok := meta[key].(string); ok {
					values = append(values, spec.SplitToolList(scalar)...)
				}
				kept := slices.DeleteFunc(slices.Clone(values), func(value string) bool { return value == "Delete" })
				if len(kept) == len(values) {
					continue
				}
				source := field
				if field == "tools" && e.CapabilityField != "" {
					source = e.CapabilityField
				}
				if field == "permissions" {
					source += "." + key
				}
				message := fmt.Sprintf("%s: %s: %s capability delete has no native tool or rule", target, e.Path, source)
				if mode == OnUnsupportedError || target == "codebuddy" {
					return nil, fmt.Errorf("%s", message)
				}
				if mode != OnUnsupportedSilent {
					n.FieldNoOp(target, e.Kind, source+": delete", 1, "delete has no native tool or rule, so sync leaves it out of the list")
				}
				e.Meta = maps.Clone(e.Meta)
				if field == "permissions" {
					meta = maps.Clone(meta)
					e.Meta[field] = meta
				} else {
					meta = e.Meta
				}
				if _, scalar := meta[key].(string); scalar {
					meta[key] = strings.Join(kept, ", ")
				} else {
					items := make([]any, len(kept))
					for j, value := range kept {
						items[j] = value
					}
					meta[key] = items
				}
			}
			out[i] = e
		}
		return out, nil
	}
	var err error
	b.Agents, err = filter(b.Agents, "tools")
	if err != nil {
		return b, err
	}
	b.Skills, err = filter(b.Skills, "allowed-tools")
	if err != nil {
		return b, err
	}
	b.Settings, err = filter(b.Settings, "permissions")
	return b, err
}

// nativeCapabilityOverride reports whether e's x-<target> block sets the
// native form of field itself, so the portable list is not what target reads.
func nativeCapabilityOverride(e spec.Entry, target, field string) bool {
	custom, _ := e.Meta["x-"+target].(map[string]any)
	if field == "permissions" {
		nativeKey := ""
		switch target {
		case "kilo":
			nativeKey = "permission"
		case "windsurf":
			nativeKey = "permissions"
		}
		_, authoritative := custom[nativeKey].(map[string]any)
		return nativeKey != "" && authoritative
	}
	if target == "kilo" && field == "tools" {
		if _, authoritative := custom["permission"]; authoritative {
			return true
		}
	}
	_, authoritative := custom[field]
	return authoritative
}
