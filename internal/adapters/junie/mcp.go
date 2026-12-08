package junie

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func prepareMCPs(mcps []spec.Entry, notes *emit.Notes) ([]spec.Entry, error) {
	mcps = notes.StripMCPDisabled(target, mcps, mcpDisabledNoOpReason)
	mcps = notes.StripMCPDescription(target, mcps, mcpDescriptionNoOpReason)
	noteMCPTimeoutsAboveLimit(mcps, notes)
	return mcps, checkMCPOAuth(mcps, notes)
}

func (Adapter) CheckedUserMCPServers(mcps []spec.Entry, collectors ...*emit.Notes) (map[string]any, error) {
	notes := emit.FirstNotes(collectors)
	mcps = notes.DropMCPDisabled(target, mcps, "omitted from the Junie user file because Junie starts each server listed there enabled")
	mcps, err := prepareMCPs(mcps, notes)
	if err != nil {
		return nil, err
	}
	return notes.BuildMCPServersMap(mcps, emit.MCPSchemaServersMap, emit.WithJunieMCPTimeout(), emit.WithJunieMCPOAuth()), nil
}
