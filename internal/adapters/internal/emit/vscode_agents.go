package emit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// CopilotInstructionsFile is the native file VS Code reads automatically.
const CopilotInstructionsFile = ".github/copilot-instructions.md"

// VSCodeSettingsFile is VS Code's workspace settings file.
const VSCodeSettingsFile = ".vscode/settings.json"

// VSCodeAgentsMdKey turns VS Code's reading of the root AGENTS.md on or
// off. It defaults to true, has no scope restriction (so a workspace may
// set it), and also gates the nested AGENTS.md files of
// chat.useNestedAgentsMdFiles (microsoft/vscode chat.shared.contribution.ts
// and the Copilot extension's agentInstructionsLocator.ts).
const VSCodeAgentsMdKey = "chat.useAgentsMdFile"

// CopilotSharesRootAgents reports whether Copilot's own instructions
// file and a synced root AGENTS.md both exist. They carry the same
// body, and VS Code chat reads both.
func CopilotSharesRootAgents(cfg *config.Config) bool {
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

// IsCopilotInstructionsFile reports whether path names the file VS Code reads.
func IsCopilotInstructionsFile(path string) bool {
	return IsNativeInstructionsFile(path, CopilotInstructionsFile)
}

// IsNativeInstructionsFile compares a planned path with the name VS Code opens.
func IsNativeInstructionsFile(path, native string) bool {
	projectPath := config.ProjectPathKey(".", path)
	native = filepath.FromSlash(native)
	if projectPath == native {
		return true
	}
	if !strings.EqualFold(projectPath, native) {
		return false
	}
	var aliases filealias.Cache
	match, _ := aliases.Match(projectPath, nil, []string{native})
	if match != "" {
		return true
	}
	_, pathErr := os.Lstat(projectPath)
	_, nativeErr := os.Lstat(native)
	return os.IsNotExist(pathErr) && os.IsNotExist(nativeErr) && filealias.CaseInsensitive(filepath.Dir(native))
}

// SyncSetsVSCodeAgentsMd reports whether sync turns VS Code's AGENTS.md
// reading off when Copilot's native instructions share the root AGENTS.md
// body and the key is unset or still holds the false an earlier sync wrote.
func (s *Session) SyncSetsVSCodeAgentsMd(cfg *config.Config) bool {
	if !CopilotSharesRootAgents(cfg) ||
		!IsCopilotInstructionsFile(EntryPointPath(cfg, "copilot")) ||
		cfg.IsUnmanaged(VSCodeSettingsFile) {
		return false
	}
	raw, found := vscodeAgentsMdValue()
	return !found || unchangedSince(s.prior().MergedKeys(VSCodeSettingsFile), []string{VSCodeAgentsMdKey}, raw)
}

// VSCodeReadsRootAgents reports whether VS Code chat still loads the
// root AGENTS.md next to Copilot's instructions file after sync.
func (s *Session) VSCodeReadsRootAgents(cfg *config.Config) bool {
	raw, found := vscodeAgentsMdValue()
	if !cfg.IsUnmanaged(VSCodeSettingsFile) && (!found || unchangedSince(s.prior().MergedKeys(VSCodeSettingsFile), []string{VSCodeAgentsMdKey}, raw)) {
		return !CopilotSharesRootAgents(cfg) || !IsCopilotInstructionsFile(EntryPointPath(cfg, "copilot"))
	}
	return !found || !bytes.Equal(bytes.TrimSpace(raw), []byte("false"))
}

// VSCodeReadsRootAgentsNow is VSCodeReadsRootAgents for a sync that
// leaves the settings file alone, such as one without Copilot: the key's
// current value decides, and an absent key is VS Code's default, on.
func VSCodeReadsRootAgentsNow(cfg *config.Config) bool {
	if !CopilotSharesRootAgents(cfg) {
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
