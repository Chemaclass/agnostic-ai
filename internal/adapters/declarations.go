package adapters

import (
	"maps"
	"slices"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

func init() { emit.TargetDeclarations = sync.OnceValue(buildDeclarationTable) }

func buildDeclarationTable() *emit.DeclarationTable {
	keepers := sync.OnceValue(probeSkillFieldKeepers)
	table := &emit.DeclarationTable{
		Targets: make(map[string]*emit.Declarations, len(registry)),
		SkillFieldKeepers: func(field string) []string {
			return keepers()[field]
		},
	}
	roots := map[string]struct{}{}
	for target, adapter := range registry {
		decl := builtInDeclarations(adapter)
		table.Targets[target] = decl
		if root := decl.HookPaths.ProjectRootVariable; root != "" {
			roots[root] = struct{}{}
		}
	}
	table.HookRoots = slices.Sorted(maps.Keys(roots))
	return table
}

func builtInDeclarations(adapter Adapter) *emit.Declarations {
	d := &emit.Declarations{Builtin: true}
	if a, ok := adapter.(scopeCapabilityDeclarer); ok {
		d.Scope = a.ScopeCapabilities()
	}
	if a, ok := adapter.(hookPathDeclarer); ok {
		d.HookPaths = a.HookPaths()
	}
	if a, ok := adapter.(entryPointRuleInliner); ok {
		d.InlineRules = a.InlinesRulesIntoEntryPoint()
	}
	if a, ok := adapter.(fileImportReader); ok {
		d.FileImports = a.SupportsFileImports()
	}
	if a, ok := adapter.(entryPointPathDeclarer); ok {
		d.DefaultEntryPointPath = a.DefaultEntryPointPath()
	}
	if a, ok := adapter.(rulesFileWriter); ok {
		d.WritesRulesFile = a.WritesRulesFile()
	}
	if a, ok := adapter.(pathRuleEntryPointDeclarer); ok {
		d.PathRuleEntryPoint = a.PathRuleEntryPoint()
	}
	if a, ok := adapter.(referenceFormDeclarer); ok {
		d.ReferenceForms = a.ReferenceForms()
	}
	if a, ok := adapter.(hookHandlerKeyDeclarer); ok {
		d.NativeHookHandlerKeys = a.NativeHookHandlerKeys()
	}
	if a, ok := adapter.(mcpCommandListAccepter); ok {
		d.MCPCommandList = a.AcceptsMCPCommandList()
	}
	if a, ok := adapter.(mcpTransportDeclarer); ok {
		d.MCPTransports = a.MCPTransports()
	}
	if a, ok := adapter.(claudeSyntaxDeclarer); ok {
		d.ClaudeSyntax = a.ClaudeSyntaxSupport()
	}
	if a, ok := adapter.(specVariablePathDeclarer); ok {
		d.VariablePaths = a.SpecVariablePaths()
	}
	if a, ok := adapter.(entryPointRuleReader); ok {
		d.LoadsEntryPointRules = a.LoadsEntryPointRules
	}
	if a, ok := adapter.(entryPointRuleImporter); ok {
		d.RulesImportDir = a.RulesImportDir
	}
	return d
}
