package adapters

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// AgentEmitter writes only native agent definitions to the supplied directory.
// Project migrations and other configuration writes stay in Adapter.Emit.
type AgentEmitter interface {
	EmitAgents(sess *Session, agents []spec.Entry, dir string, dryRun bool) error
}

// agentCoverage is implemented by an AgentEmitter to name the agent
// fields its files hold, so user-level sync notes the others as project
// sync does.
type agentCoverage interface {
	AgentCoverage() emit.Capabilities
}

// userAgentCoverage is c for user-level agents. Project sync turns an
// agent's mcpServers names into inline servers before the agent file is
// written; user-level sync does not, so a target that takes only inline
// servers writes none.
func userAgentCoverage(a Adapter, c emit.Capabilities) emit.Capabilities {
	inliner, ok := a.(agentMCPInliner)
	if !ok || inliner.AgentMCPForm().Names {
		return c
	}
	c.AgentFields = slices.DeleteFunc(slices.Clone(c.AgentFields), func(field string) bool { return field == "mcpServers" })
	c.AgentFieldReasons = maps.Clone(c.AgentFieldReasons)
	if c.AgentFieldReasons == nil {
		c.AgentFieldReasons = map[string]string{}
	}
	c.AgentFieldReasons["mcpServers"] = fmt.Sprintf("sync --scope user writes no inline agent server; set x-%s.%s", c.Target, inliner.AgentMCPForm().Key)
	return c
}

// RenderAgents plans native agent files without touching project configuration
// or disk. It applies the same target selection and body fences as project sync,
// in a user-tier session.
func RenderAgents(target string, agents []spec.Entry, dir string, collectors ...*Notes) ([]CapturedFile, error) {
	notes := emit.FirstNotes(collectors)
	b := (spec.Bundle{Agents: agents}).For(target)
	// Nothing to place: a misconfigured root must not fail unrelated surfaces.
	if len(b.Agents) == 0 {
		return nil, nil
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("%s agents: native directory %q must be absolute; check the tool's configuration root environment variable", target, dir)
	}
	a, err := Resolve(target)
	if err != nil {
		return nil, err
	}
	emitter, ok := a.(AgentEmitter)
	if !ok {
		return nil, fmt.Errorf("%s: native agent emission is unsupported", target)
	}
	if coverage, ok := a.(agentCoverage); ok {
		notes.NoteDroppedAgentFields(userAgentCoverage(a, coverage.AgentCoverage()), b.Agents)
	} else {
		notes.NoteDroppedAgentReadonly(target, b.Agents)
	}
	sess := NewSession(notes)
	sess.SetUserTier()
	sess.StartCapture()
	if err := emitter.EmitAgents(sess, b.Agents, dir, false); err != nil {
		return nil, fmt.Errorf("%s agents: %w", target, err)
	}
	return sess.StopCapture(), nil
}

type agentWideningReporter interface {
	ReportAgentWidening(agents []spec.Entry, mode string, collectors ...*emit.Notes) error
}

// ReportAgentWidening prints, or fails on under mode error, each agent
// capability target grants more widely than written, for user-level
// sync. Project sync reports from the adapter's own Emit.
func ReportAgentWidening(target string, agents []spec.Entry, mode string, collectors ...*Notes) error {
	a, err := Resolve(target)
	if err != nil {
		return nil
	}
	reporter, ok := a.(agentWideningReporter)
	if !ok {
		return nil
	}
	if err := reporter.ReportAgentWidening((spec.Bundle{Agents: agents}).For(target).Agents, mode, collectors...); err != nil {
		return TargetError(target, err)
	}
	return nil
}

// AgentEffortSettings is implemented by a target that keeps per-agent
// effort in its user settings file rather than in the agent file.
type AgentEffortSettings interface {
	AgentEffortLevels(agents []spec.Entry) map[string]string
}

// AgentEffortLevels returns the per-agent effort a target keeps in its
// user settings, keyed by agent name, after target selection. It is nil
// for a target without such a setting.
func AgentEffortLevels(target string, agents []spec.Entry) (map[string]string, error) {
	a, err := Resolve(target)
	if err != nil {
		return nil, err
	}
	settings, ok := a.(AgentEffortSettings)
	if !ok {
		return nil, nil
	}
	return settings.AgentEffortLevels((spec.Bundle{Agents: agents}).For(target).Agents), nil
}
