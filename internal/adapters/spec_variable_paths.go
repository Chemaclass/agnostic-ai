package adapters

import "github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"

func init() { emit.SpecVariablePathsFor = specVariablePathsFor }

func specVariablePathsFor(target string) *emit.VariablePaths {
	adapter, ok := registry[target].(specVariablePathDeclarer)
	if !ok {
		return nil
	}
	return adapter.SpecVariablePaths()
}
