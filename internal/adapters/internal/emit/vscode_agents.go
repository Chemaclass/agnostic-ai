package emit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
// spelling is that file when each directory holding a component that
// differs in case folds case, as that directory shows on disk now.
func IsVSCodeCopilotInstructions(p string) bool {
	return sameVSCodeCopilotPath(p, dirFoldsCase)
}

// sameVSCodeCopilotPath compares p with the native path. A component
// that differs only in case matches when foldsCase says the directory
// holding it, spelled as p spells it, ignores case.
func sameVSCodeCopilotPath(p string, foldsCase func(dir string) bool) bool {
	sep := string(filepath.Separator)
	got := strings.Split(filepath.Clean(p), sep)
	want := strings.Split(filepath.FromSlash(VSCodeCopilotInstructions), sep)
	if len(got) != len(want) || !strings.EqualFold(strings.Join(got, sep), strings.Join(want, sep)) {
		return false
	}
	for i := range got {
		if got[i] != want[i] && !foldsCase(filepath.Join(append([]string{"."}, got[:i]...)...)) {
			return false
		}
	}
	return true
}

// dirFoldsCase reports whether dir ignores case, read from disk without
// writing: it stats one of dir's entries under a case-swapped name and
// compares the two with os.SameFile. A missing or empty directory, or one
// whose entries hold no letters, proves nothing and reports false.
func dirFoldsCase(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		swapped := swapCase(e.Name())
		if swapped == e.Name() {
			continue
		}
		orig, errOrig := os.Stat(filepath.Join(dir, e.Name()))
		alt, errAlt := os.Stat(filepath.Join(dir, swapped))
		return errOrig == nil && errAlt == nil && os.SameFile(orig, alt)
	}
	return false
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
