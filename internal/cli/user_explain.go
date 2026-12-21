package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// runExplainUser lists where sync --scope user places one user-level spec for
// each target it writes: a whole file, a section of a shared file, or a
// key of a user settings file. A settings key a later spec overrides is
// not this spec's to claim.
func runExplainUser(cmd *cobra.Command, input string, jsonOut bool) error {
	scope, err := loadCheckScopeWithRequirements(true, requirementsFor(cmd), outputFor(cmd))
	if err != nil {
		return err
	}
	given := input
	if !filepath.IsAbs(input) && !strings.HasPrefix(input, "builtin:") {
		if _, statErr := os.Stat(input); statErr != nil {
			input = filepath.Join(scope.source, input)
		}
	}
	entry, err := findSpecEntry(input, scope.bundle)
	if err != nil {
		// The exact lookup read input under the user root, so a file there
		// still wins. A short name is matched as the user typed it.
		entry, err = shortSpecFallback(given, input, scope.bundle.All(), specFileKey, err)
	}
	if err != nil {
		return err
	}
	home, err := userHomeDir(os.Getenv)
	if err != nil {
		return err
	}
	claudeDirs, err := loadUserClaudeDirs(scope.source, home)
	if err != nil {
		return err
	}
	contributions := []contribution{}
	for _, target := range slices.Sorted(slices.Values(scope.targets)) {
		surfaces := []userTarget{userTargets[target]}
		if target == "claude" && len(claudeDirs) > 0 {
			surfaces = nil
			for _, dir := range distinctClaudeDirs(claudeDirs) {
				surfaces = append(surfaces, claudeTargetIn(home, dir))
			}
		}
		for _, g := range surfaces {
			found, err := userContributions(home, scope.source, target, g, entry, scope.bundle)
			if err != nil {
				return err
			}
			contributions = append(contributions, found...)
		}
	}
	if jsonOut {
		return emitExplainJSON(cmd, explainOutput{
			Version:            "1",
			Command:            "explain",
			Spec:               entrySourceRef(entry),
			Contributions:      contributions,
			WouldEmitIfEnabled: []contribution{},
		})
	}
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "%s →\n", term.Printable(entrySourceText(entry))); err != nil {
		return fmt.Errorf("write explain output: %w", err)
	}
	if len(contributions) == 0 {
		_, err := fmt.Fprintln(out, "  (no target sync --scope user writes takes anything from this spec)")
		return err
	}
	for _, c := range contributions {
		if _, err := fmt.Fprintf(out, "  %s\n", formatContribution(c)); err != nil {
			return fmt.Errorf("write explain output: %w", err)
		}
	}
	return nil
}

// userContributions is where one spec lands for target under sync
// --scope user, following the same surfaces buildUserWrites writes.
func userContributions(home, source, target string, g userTarget, entry spec.Entry, b spec.Bundle) ([]contribution, error) {
	notes := adapters.DiscardNotes
	if err := g.rootError(target); err != nil {
		return nil, err
	}
	var out []contribution
	switch entry.Kind {
	case spec.KindAgent:
		if g.agents == "" {
			return nil, nil
		}
		files, err := adapters.RenderAgents(target, []spec.Entry{entry}, g.agentsPath(home), notes)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			out = append(out, contribution{Target: target, Path: f.Path, Mode: "full"})
		}
	case spec.KindSkill:
		if g.skills != "" && entry.EmitsTo(target) {
			path := filepath.Join(g.path(home, g.skills), entry.Name, "SKILL.md")
			out = append(out, contribution{Target: target, Path: path, Mode: "full"})
		}
	case spec.KindRule:
		switch {
		case g.instructions != "":
			out = append(out, contribution{Target: target, Path: g.path(home, g.instructions), Section: entry.Name, Mode: "section"})
		case g.rules != "":
			out = append(out, contribution{Target: target, Path: filepath.Join(g.path(home, g.rules), entry.Name+".md"), Mode: "full"})
		}
	case spec.KindCommand:
		if g.commands == "" {
			return nil, nil
		}
		files, err := adapters.RenderCommands(target, []spec.Entry{entry}, g.path(home, g.commands), "silent", notes)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			out = append(out, contribution{Target: target, Path: f.Path, Mode: "full"})
		}
	case spec.KindHook:
		if g.hooksDir != "" {
			hooks := adapters.TargetHooks(target, (spec.Bundle{Hooks: []spec.Entry{entry}}).HooksFor(target))
			seen := map[string]bool{}
			err := addUserHookFiles(home, source, target, g, hooks, "silent", func(path string, _ []byte, _ fs.FileMode) error {
				if !seen[path] {
					out = append(out, contribution{Target: target, Path: path, Mode: "full"})
					seen[path] = true
				}
				return nil
			}, notes)
			return out, err
		}
		hook, _ := entry.NativeHook(target)
		event, _ := hook.Meta["event"].(string)
		if g.hooksFormat == "antigravity" {
			_, known := hookEventsByTarget[target][event]
			if explicitAntigravityHomeHook(entry) && known && hookRunnable(entry) {
				out = append(out, contribution{Target: target, Path: g.path(home, g.hooks), Section: entry.Name, Mode: "key"})
			}
			return out, nil
		}
		if target == "openhands" && openhandsUserHookSkipReason(hook, event) != "" {
			return out, nil
		}
		if g.hooks != "" && entry.EmitsTo(target) && event != "" && hookRunnable(entry) {
			out = append(out, contribution{Target: target, Path: g.path(home, g.hooks), Section: event, Mode: "section"})
		}
	case spec.KindMCP:
		if g.mcp.path == "" || g.mcp.retired != "" || !entry.EmitsTo(target) {
			return nil, nil
		}
		out = append(out, contribution{Target: target, Path: g.mcpPath(home), Section: g.mcp.key + "." + entry.Name, Mode: "key"})
	case spec.KindSettings:
		if g.settings.path == "" {
			return nil, nil
		}
		for _, s := range userSettingsFor(target, g, b.Settings, notes) {
			if s.source == entry.Path {
				out = append(out, contribution{Target: target, Path: g.path(home, g.settings.path), Section: s.key, Mode: "key"})
			}
		}
		if g.settings.permissionLists {
			rules, err := userPermissionRules(target, []spec.Entry{entry}, "silent", notes)
			if err != nil {
				return nil, err
			}
			for _, list := range spec.PermissionLists {
				if len(rules[list]) > 0 {
					out = append(out, contribution{Target: target, Path: g.path(home, g.settings.path), Section: "permissions." + list, Mode: "key"})
				}
			}
		}
	}
	return out, nil
}
