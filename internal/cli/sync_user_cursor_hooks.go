package cli

import (
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// withoutDroppedCursorHooks leaves out of the user hooks file each hook
// on an event Cursor does not have, as project sync does, and reports it
// under the on-unsupported policy. An entry an earlier run wrote for
// such a hook then leaves with the rest of sync's stale entries. keep
// reports that Cursor runs the Claude Code copy of a hook left out, so
// the session target hook stays.
func (p *userPlan) withoutDroppedCursorHooks(hooks []spec.Entry, file string) (kept []spec.Entry, keep bool, err error) {
	shown := "~/" + strings.TrimPrefix(file, userPathHome)
	if err := cursor.ReportDroppedHookEvents(p.onUnsupported, shown, hooks, p.notes); err != nil {
		return nil, false, err
	}
	cfg := &config.Config{Targets: p.configured}
	for _, h := range hooks {
		if cursor.DroppedHookEvent(h) == "" {
			kept = append(kept, h)
			continue
		}
		for _, source := range p.bundle.Hooks {
			if source.Path == h.Path && source.Name == h.Name && adapters.CursorRunsClaudeCopy(cfg, source) {
				keep = true
			}
		}
	}
	return kept, keep, nil
}
