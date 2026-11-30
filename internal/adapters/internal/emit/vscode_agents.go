package emit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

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
	return CopilotBesideRootAgents(cfg) && IsVSCodeCopilotInstructions(EntryPointPath(cfg, "copilot"))
}

// IsVSCodeCopilotInstructions reports whether sync writes p at the file
// VS Code chat loads. It cleans p as the writer does: a backslash
// separates on Windows and is part of the name elsewhere. A case-only
// spelling is that file when the project's volume folds case.
func IsVSCodeCopilotInstructions(p string) bool {
	if sameVSCodeCopilotPath(p, false) {
		return true
	}
	return sameVSCodeCopilotPath(p, true) && projectFoldsCase()
}

// sameVSCodeCopilotPath compares p with the native path, ignoring case
// when foldsCase is set.
func sameVSCodeCopilotPath(p string, foldsCase bool) bool {
	clean, native := filepath.Clean(p), filepath.FromSlash(VSCodeCopilotInstructions)
	return clean == native || foldsCase && strings.EqualFold(clean, native)
}

// projectFoldsCase reports whether the volume holding the working
// directory, the project root, ignores case. It stats the directory under
// a case-swapped spelling of its nearest path component with letters and
// compares the two with os.SameFile, so it writes nothing. A path with no
// letters falls back to the platform default: macOS and Windows fold case.
func projectFoldsCase() bool {
	dir, err := os.Getwd()
	if err != nil {
		return runtime.GOOS == "darwin" || runtime.GOOS == "windows"
	}
	for d := dir; ; d = filepath.Dir(d) {
		base := filepath.Base(d)
		swapped := swapCase(base)
		if swapped != base {
			rest := strings.TrimPrefix(dir, d)
			orig, errOrig := os.Stat(dir)
			alt, errAlt := os.Stat(filepath.Join(filepath.Dir(d), swapped) + rest)
			return errOrig == nil && errAlt == nil && os.SameFile(orig, alt)
		}
		if filepath.Dir(d) == d {
			return runtime.GOOS == "darwin" || runtime.GOOS == "windows"
		}
	}
}

func swapCase(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsUpper(r) {
			return unicode.ToLower(r)
		}
		return unicode.ToUpper(r)
	}, s)
}

// CopilotBesideRootAgents reports whether Copilot is selected next to
// another target that syncs the root AGENTS.md, wherever Copilot's own
// file goes.
func CopilotBesideRootAgents(cfg *config.Config) bool {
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
	return !found || syncOwnsVSCodeAgentsMd(raw)
}

// VSCodeAgentsMdOnAfter reports whether VS Code chat reads the root
// AGENTS.md after a sync. Only a sync that runs Copilot touches the key:
// it sets false while Copilot shares the root AGENTS.md, and otherwise
// releases the false an earlier sync wrote. A value the user wrote, or
// one a sync without Copilot leaves, decides as it stands, and an absent
// key is VS Code's default, on.
func VSCodeAgentsMdOnAfter(cfg *config.Config, copilotRuns bool) bool {
	raw, found := vscodeAgentsMdValue()
	if copilotRuns && !cfg.IsUnmanaged(VSCodeSettingsFile) && (!found || syncOwnsVSCodeAgentsMd(raw)) {
		return !CopilotSharesRootAgents(cfg)
	}
	return !found || !bytes.Equal(bytes.TrimSpace(raw), []byte("false"))
}

// syncOwnsVSCodeAgentsMd reports whether raw is still the value the last
// sync recorded for the key, the record sync uses to release it.
func syncOwnsVSCodeAgentsMd(raw json.RawMessage) bool {
	return unchangedSince(priorMergedKeys(VSCodeSettingsFile), []string{VSCodeAgentsMdKey}, raw)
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
