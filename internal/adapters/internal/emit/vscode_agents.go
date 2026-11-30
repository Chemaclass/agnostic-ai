package emit

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// VSCodeSettingsFile is VS Code's workspace settings file.
const VSCodeSettingsFile = ".vscode/settings.json"

// VSCodeAgentsMdKey turns VS Code's reading of the root AGENTS.md on or
// off. It defaults to true, has no scope restriction (so a workspace may
// set it), and also gates the nested AGENTS.md files of
// chat.useNestedAgentsMdFiles (microsoft/vscode chat.shared.contribution.ts
// and the Copilot extension's agentInstructionsLocator.ts).
const VSCodeAgentsMdKey = "chat.useAgentsMdFile"

// VSCodeCopilotInstructions is the Copilot instructions file VS Code
// chat loads. It reads only this path, whatever outputs.copilot.file says.
const VSCodeCopilotInstructions = ".github/copilot-instructions.md"

// CopilotSharesRootAgents reports whether Copilot's own instructions
// file sits where VS Code chat reads it and a synced root AGENTS.md
// exists too. They carry the same body, and VS Code chat reads both.
// With outputs.copilot.file elsewhere VS Code never loads Copilot's
// file, so AGENTS.md is its only instructions file and stays on.
func CopilotSharesRootAgents(cfg *config.Config) bool {
	return copilotBesideRootAgents(cfg) && IsVSCodeCopilotInstructions(EntryPointPath(cfg, "copilot"))
}

// IsVSCodeCopilotInstructions reports whether p names the file VS Code
// chat loads. It compares slash forms, so a Windows spelling matches on
// any OS.
func IsVSCodeCopilotInstructions(p string) bool {
	return path.Clean(strings.ReplaceAll(p, `\`, "/")) == VSCodeCopilotInstructions
}

// copilotBesideRootAgents reports whether Copilot is selected next to
// another target that syncs the root AGENTS.md, wherever Copilot's own
// file goes.
func copilotBesideRootAgents(cfg *config.Config) bool {
	if cfg == nil || !slices.Contains(cfg.Targets, "copilot") || EntryPointPath(cfg, "copilot") == "AGENTS.md" || cfg.IsUnmanaged("AGENTS.md") {
		return false
	}
	for _, t := range cfg.Targets {
		if t != "copilot" && EntryPointPath(cfg, t) == "AGENTS.md" {
			return true
		}
	}
	return false
}

// SyncSetsVSCodeAgentsMd reports whether sync turns VS Code's AGENTS.md
// reading off: Copilot shares the root AGENTS.md, and the key is unset
// or holds the false an earlier sync wrote. A value the user set wins.
func SyncSetsVSCodeAgentsMd(cfg *config.Config) bool {
	if !CopilotSharesRootAgents(cfg) || cfg.IsUnmanaged(VSCodeSettingsFile) {
		return false
	}
	raw, found := vscodeAgentsMdValue()
	return !found || unchangedSince(priorMergedKeys(VSCodeSettingsFile), []string{VSCodeAgentsMdKey}, raw)
}

// VSCodeReadsRootAgents reports whether VS Code chat still loads the
// root AGENTS.md next to Copilot's instructions file after sync.
func VSCodeReadsRootAgents(cfg *config.Config) bool {
	return CopilotSharesRootAgents(cfg) && VSCodeAgentsMdOnAfter(cfg, true)
}

// VSCodeAgentsMdOnAfter reports whether VS Code chat reads the synced
// root AGENTS.md beside Copilot after a sync, whatever file Copilot
// writes, so a caller can pair it with the native file on disk. Only a
// sync that runs Copilot turns the key off; otherwise the key's current
// value decides, and an absent key is VS Code's default, on.
func VSCodeAgentsMdOnAfter(cfg *config.Config, copilotRuns bool) bool {
	if !copilotBesideRootAgents(cfg) || copilotRuns && SyncSetsVSCodeAgentsMd(cfg) {
		return false
	}
	raw, found := vscodeAgentsMdValue()
	return !found || !bytes.Equal(bytes.TrimSpace(raw), []byte("false"))
}

func vscodeAgentsMdValue() (json.RawMessage, bool) {
	data, err := os.ReadFile(VSCodeSettingsFile)
	if err != nil {
		return nil, false
	}
	stripped, _ := StripJSONC(data)
	var doc map[string]json.RawMessage
	if json.Unmarshal(stripped, &doc) != nil {
		return nil, false
	}
	raw, found := doc[VSCodeAgentsMdKey]
	return raw, found
}
