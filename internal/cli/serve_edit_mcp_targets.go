package cli

import (
	"io"
	"reflect"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func mcpPreviewTargets(cfg *config.Config, userLevel bool, data []byte) ([]string, error) {
	entry, err := spec.ParseYAMLBytes(spec.KindMCP, data)
	if err != nil {
		return nil, err
	}
	targets := []string{}
	for _, target := range cfg.Targets {
		if !slices.Contains(adapters.Names(), target) {
			continue
		}
		notes := adapters.NewNotes(io.Discard)
		var reaches bool
		if userLevel {
			g, ok := userTargets[target]
			if !ok || g.mcp.path == "" || g.mcp.retired != "" || g.rootError(target) != nil || unsupportedUserTarget("--scope user", target) != nil {
				continue
			}
			entries := []spec.Entry{entry}
			switch g.mcp.format {
			case "toml-array":
				records, err := adapters.UserMCPArrayRecords(target, entries, notes)
				reaches = err == nil && slices.ContainsFunc(records, func(r map[string]any) bool { return r["name"] == entry.Name })
			case "toml":
				tables, ok := adapters.UserMCPServerTables(target, entries, notes)
				_, reaches = tables[entry.Name]
				reaches = reaches && ok
			default:
				servers, ok, err := adapters.CheckedUserMCPServers(target, entries, notes)
				_, reaches = servers[entry.Name]
				reaches = reaches && ok && err == nil
			}
		} else {
			if _, ok := projectKindSupport(cfg)[spec.KindMCP][target]; !ok {
				continue
			}
			adapter, err := adapters.Resolve(target)
			if err != nil {
				continue
			}
			render := func(bundle spec.Bundle) ([]adapters.CapturedFile, error) {
				sess := adapters.NewSession(notes)
				sess.StartWritesOnlyCapture()
				err := emitAdapter(sess, adapter, bundle, cfg, false)
				return sess.StopCapture(), err
			}
			before, err := render(spec.Bundle{})
			if err != nil {
				continue
			}
			after, err := render(spec.Bundle{MCPs: []spec.Entry{entry}})
			reaches = err == nil && !notes.OmittedEntry(target, spec.KindMCP, entry.Name) && !reflect.DeepEqual(before, after)
		}
		if reaches {
			targets = append(targets, target)
		}
	}
	return targets, nil
}
