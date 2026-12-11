package adapters

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// UserMCPServers renders the MCP specs that emit to target as its user
// `mcpServers` map. ok is false when target has no such renderer.
func UserMCPServers(target string, mcps []spec.Entry, collectors ...*Notes) (map[string]any, bool) {
	servers, ok, err := CheckedUserMCPServers(target, mcps, collectors...)
	return servers, ok && err == nil
}

func CheckedUserMCPServers(target string, mcps []spec.Entry, collectors ...*Notes) (map[string]any, bool, error) {
	a, err := Resolve(target)
	if err != nil {
		return nil, false, err
	}
	notes := emit.FirstNotes(collectors)
	if r, ok := a.(CheckedUserMCPRenderer); ok {
		servers, err := r.CheckedUserMCPServers(userMCPs(a, mcps, notes), notes)
		return servers, true, err
	}
	r, ok := a.(UserMCPRenderer)
	if !ok {
		return nil, false, nil
	}
	return r.UserMCPServers(userMCPs(a, mcps, notes), notes), true, nil
}

// UserMCPServerTables renders the MCP specs that emit to target as TOML
// table text per server name. ok is false when target has no such
// renderer.
func UserMCPServerTables(target string, mcps []spec.Entry, collectors ...*Notes) (map[string]string, bool) {
	a, err := Resolve(target)
	if err != nil {
		return nil, false
	}
	r, ok := a.(UserMCPTableRenderer)
	if !ok {
		return nil, false
	}
	notes := emit.FirstNotes(collectors)
	return r.UserMCPServerTables(userMCPs(a, mcps, notes), notes), true
}

// userMCPs leaves agent-only servers out: a user MCP file is live in
// every session, and sync --scope user writes no server into an agent file.
func userMCPs(a Adapter, mcps []spec.Entry, notes *Notes) []spec.Entry {
	shared, only := spec.SplitAgentOnly((spec.Bundle{MCPs: mcps}).For(a.Name()).MCPs)
	for _, e := range only {
		notes.EntryOmitted(a.Name(), spec.KindMCP, e.Name)
	}
	noteAgentOnlyGap(notes, a.Name(), len(only), "sync --scope user writes no server into an agent file")
	return rewriteMCPRefs(a, emit.RunnableMCPs(notes, a.Name(), shared), notes)
}

// EscapeMCPLiterals writes each `${NAME}` in a native server field
// target never expands as the spec's `$${NAME}` escape. Call it before
// ReadMCPEnvRefs.
func EscapeMCPLiterals(target string, server map[string]any) {
	mcpEnvRefForms(registry[target]).EscapeMCPLiterals(server)
}

// MCPFieldReadsDollarRefs reports whether target expands a plain
// `${NAME}` in an MCP `env`, `headers`, `url`, or `args` value, where
// sync writes a spec's `$${NAME}` escape as that same `${NAME}`.
func MCPFieldReadsDollarRefs(target, field string) bool {
	return mcpEnvRefForms(registry[target]).MCPFieldReadsDollarRefs(field)
}

// ReadMCPEnvRefs rewrites target's own environment reference form in a
// native MCP server's `env`, `headers`, `url`, and `args` values back to
// the spec's `${NAME}`, in place.
func ReadMCPEnvRefs(target string, server map[string]any) {
	mcpEnvRefForms(registry[target]).ReadMCPEnvRefs(server)
}

func UserMCPArrayRecords(target string, mcps []spec.Entry, collectors ...*Notes) ([]map[string]any, error) {
	a, err := Resolve(target)
	if err != nil {
		return nil, err
	}
	r, ok := a.(UserMCPArrayRenderer)
	if !ok {
		return nil, nil
	}
	notes := emit.FirstNotes(collectors)
	return r.UserMCPArrayRecords(userMCPs(a, mcps, notes), notes)
}

func UserHookArrayRecordsForPlatform(target string, hooks []spec.Entry, scriptsDir, platform string, collectors ...*Notes) ([]map[string]any, error) {
	a, err := Resolve(target)
	if err != nil {
		return nil, err
	}
	r, ok := a.(UserHookArrayRenderer)
	if !ok {
		return nil, nil
	}
	selected := TargetHooks(target, (spec.Bundle{Hooks: hooks}).For(target).Hooks)
	if native, ok := a.(userHookPlatformRenderer); ok {
		return native.UserHookRecordsForPlatform(selected, scriptsDir, platform, collectors...)
	}
	return r.UserHookRecords(selected, scriptsDir)
}

func CanonicalUserArrayRecord(target, parent string, record map[string]any) any {
	a, err := Resolve(target)
	if err != nil {
		return record
	}
	if c, ok := a.(userArrayCanonicalizer); ok {
		return c.CanonicalUserArrayRecord(parent, record)
	}
	return record
}

func UserMCPArrayIdentities(target string, records []map[string]any) (map[string]string, error) {
	a, err := Resolve(target)
	if err != nil {
		return nil, err
	}
	validator, ok := a.(userMCPArrayIdentityValidator)
	if !ok {
		return nil, nil
	}
	return validator.UserMCPArrayIdentities(records)
}
