package adapters

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

type declarationBenchmarkRecord struct {
	scope emit.ScopeCapabilities
	hooks emit.HookPaths
}

var (
	benchmarkScopeResult emit.ScopeCapabilities
	benchmarkHookResult  emit.HookPaths
	benchmarkTableResult map[string]*declarationBenchmarkRecord
	benchmarkLiveTable   *emit.DeclarationTable
)

func BenchmarkDeclarationLookup(b *testing.B) {
	const scopeTarget, hookTarget = "codex", "gemini"
	table := benchmarkDeclarationTable()
	scopeRecord, hookRecord := table[scopeTarget], table[hookTarget]
	if got := emit.ScopeCapabilitiesFor(scopeTarget); got != scopeRecord.scope || got == (emit.ScopeCapabilities{}) {
		b.Fatalf("%s scope declaration = %+v, want %+v", scopeTarget, got, scopeRecord.scope)
	}
	if got := emit.HookPathsFor(hookTarget); got != hookRecord.hooks || got == (emit.HookPaths{}) {
		b.Fatalf("%s hook paths = %+v, want %+v", hookTarget, got, hookRecord.hooks)
	}

	b.Run("scope/codex/accessor", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.ScopeCapabilities
		for b.Loop() {
			result = emit.ScopeCapabilitiesFor(scopeTarget)
		}
		benchmarkScopeResult = result
	})
	b.Run("scope/codex/registry-assertion", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.ScopeCapabilities
		for b.Loop() {
			result = benchmarkScopeDeclaration(registry[scopeTarget])
		}
		benchmarkScopeResult = result
	})
	b.Run("scope/codex/cached-record", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.ScopeCapabilities
		for b.Loop() {
			result = table[scopeTarget].scope
		}
		benchmarkScopeResult = result
	})
	b.Run("scope/codex/direct", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.ScopeCapabilities
		for b.Loop() {
			result = scopeRecord.scope
		}
		benchmarkScopeResult = result
	})
	b.Run("hook-paths/gemini/accessor", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.HookPaths
		for b.Loop() {
			result = emit.HookPathsFor(hookTarget)
		}
		benchmarkHookResult = result
	})
	b.Run("hook-paths/gemini/registry-assertion", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.HookPaths
		for b.Loop() {
			result = benchmarkHookPathsDeclaration(registry[hookTarget])
		}
		benchmarkHookResult = result
	})
	b.Run("hook-paths/gemini/cached-record", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.HookPaths
		for b.Loop() {
			result = table[hookTarget].hooks
		}
		benchmarkHookResult = result
	})
	b.Run("hook-paths/gemini/direct", func(b *testing.B) {
		b.ReportAllocs()
		var result emit.HookPaths
		for b.Loop() {
			result = hookRecord.hooks
		}
		benchmarkHookResult = result
	})
}

func BenchmarkDeclarationTableConstruction(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchmarkTableResult = benchmarkDeclarationTable()
	}
}

func BenchmarkDeclarationTableBuild(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchmarkLiveTable = buildDeclarationTable()
	}
}

func benchmarkDeclarationTable() map[string]*declarationBenchmarkRecord {
	table := make(map[string]*declarationBenchmarkRecord, len(registry))
	for target, adapter := range registry {
		table[target] = &declarationBenchmarkRecord{
			scope: benchmarkScopeDeclaration(adapter),
			hooks: benchmarkHookPathsDeclaration(adapter),
		}
	}
	return table
}

func benchmarkScopeDeclaration(adapter Adapter) emit.ScopeCapabilities {
	if declaration, ok := adapter.(scopeCapabilityDeclarer); ok {
		return declaration.ScopeCapabilities()
	}
	return emit.ScopeCapabilities{}
}

func benchmarkHookPathsDeclaration(adapter Adapter) emit.HookPaths {
	if declaration, ok := adapter.(hookPathDeclarer); ok {
		return declaration.HookPaths()
	}
	return emit.HookPaths{}
}
