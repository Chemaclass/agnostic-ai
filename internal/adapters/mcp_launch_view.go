package adapters

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func mcpEnvRefForms(a Adapter) emit.MCPEnvRefForms {
	if provider, ok := a.(mcpEnvRefDeclarer); ok {
		return provider.MCPEnvRefForms()
	}
	return emit.MCPEnvRefForms{}
}

// rewriteMCPRefs writes mcps' references in a's own form, checking only
// the url and args a's MCP writer emits.
func rewriteMCPRefs(a Adapter, mcps []spec.Entry, collectors ...*Notes) []spec.Entry {
	notes := emit.FirstNotes(collectors)
	if rewriter, ok := a.(mcpReferenceRewriter); ok {
		return rewriter.RewriteMCPReferences(mcps, notes)
	}
	var view emit.MCPLaunchView
	if v, ok := a.(mcpLaunchViewer); ok {
		view = v.MCPLaunchView()
	}
	return mcpEnvRefForms(a).RewriteMCPEnvRefs(a.Name(), view, mcps, notes)
}
