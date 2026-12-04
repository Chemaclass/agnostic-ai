package qwen

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func emitPathRules(sess *emit.Session, rules []spec.Entry, cfg *config.Config, dryRun bool) error {
	dir := emit.OutputRulesDir(cfg, target, defaultRulesDir)
	entry := (Adapter{}).PathRuleEntryPoint()
	for _, r := range rules {
		patterns := emit.PathRulePatterns(cfg, target, entry, r)
		if patterns == nil {
			continue
		}
		meta := map[string]any{"paths": patterns}
		keys := []string{"paths"}
		if description := r.Description(); description != "" {
			meta["description"] = description
			keys = []string{"description", "paths"}
		}
		content := emit.WithHeader(emit.FrontmatterOrdered(meta, keys)+"\n"+r.Body, emit.FormatMarkdown)
		path := filepath.Join(dir, r.Name+".md")
		if err := sess.WriteEntryFile(path, content, dryRun, r); err != nil {
			return err
		}
	}
	return nil
}
