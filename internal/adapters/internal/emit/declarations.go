package emit

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

type DeclarationTable struct {
	Targets           map[string]*Declarations `json:"targets"`
	HookRoots         []string                 `json:"hookRoots,omitempty"`
	SkillFields       map[string][]string      `json:"skillFields,omitempty"`
	SkillFieldKeepers func(string) []string    `json:"-"`
}

type Declarations struct {
	Scope                 ScopeCapabilities   `json:"scope,omitzero"`
	HookPaths             HookPaths           `json:"hookPaths,omitzero"`
	InlineRules           bool                `json:"inlineRules,omitempty"`
	FileImports           bool                `json:"fileImports,omitempty"`
	DefaultEntryPointPath string              `json:"defaultEntryPointPath,omitempty"`
	WritesRulesFile       bool                `json:"writesRulesFile,omitempty"`
	Builtin               bool                `json:"builtin,omitempty"`
	PathRuleEntryPoint    string              `json:"pathRuleEntryPoint,omitempty"`
	ReferenceForms        map[string]string   `json:"referenceForms,omitempty"`
	NativeHookHandlerKeys []string            `json:"nativeHookHandlerKeys,omitempty"`
	MCPCommandList        bool                `json:"mcpCommandList,omitempty"`
	MCPTransports         MCPTransports       `json:"mcpTransports,omitzero"`
	ClaudeSyntax          ClaudeSyntaxSupport `json:"claudeSyntax,omitzero"`
	VariablePaths         *VariablePaths      `json:"variablePaths,omitempty"`
	// Methods that depend on the caller's config are absent from the standalone snapshot.
	LoadsEntryPointRules func(*config.Config) bool   `json:"-"`
	RulesImportDir       func(*config.Config) string `json:"-"`
}

//go:embed target_declarations.txt
var declarationsSnapshot []byte

var standaloneDeclarations = sync.OnceValue(func() *DeclarationTable {
	var table DeclarationTable
	if err := json.Unmarshal(declarationsSnapshot, &table); err != nil {
		panic(fmt.Errorf("parse target_declarations.txt: %w", err))
	}
	return &table
})

func StandaloneDeclarations() *DeclarationTable { return standaloneDeclarations() }

// The adapters package installs its registry lookup once when it is linked.
var TargetDeclarations = StandaloneDeclarations

var noDeclarations Declarations

func declarationsFor(target string) *Declarations {
	if declaration := TargetDeclarations().Targets[target]; declaration != nil {
		return declaration
	}
	return &noDeclarations
}
