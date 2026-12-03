package adapters

import "github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"

type specVariablePathDeclarer interface {
	SpecVariablePaths() *emit.VariablePaths
}

func init() { emit.SpecVariablePathsFor = specVariablePathsFor }

func specVariablePathsFor(target string) *emit.VariablePaths {
	adapter, ok := registry[target].(specVariablePathDeclarer)
	if !ok {
		return nil
	}
	return adapter.SpecVariablePaths()
}
