package cli

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// reportMCPCommandResolution scans every loaded MCP spec and reports
// whether the configured `command:` resolves on PATH. Stdio servers
// fail at IDE-launch time when the binary is missing; surfacing the
// gap during `doctor` saves the user a confusing round-trip.
//
// HTTP/SSE servers (no command, only url) are skipped. The check is
// advisory: missing binaries do not flip doctor's exit code, since
// they reflect environment state, not spec state. Only servers a target
// in targets (default: the configured ones) starts are checked. It
// returns how many commands are missing, for the next step.
func reportMCPCommandResolution(cmd *cobra.Command, cfg *config.Config, b spec.Bundle, targets []string) int {
	results := collectMCPCommands(cfg, b, targets)
	if len(results) == 0 {
		return 0
	}
	section := newDoctorSection(cmd, "MCP command resolution:")
	missing := 0
	for _, r := range results {
		if r.Found {
			section.passf("  ✓ %s (%s) → %s\n", term.Printable(r.Name), term.Printable(r.Command), term.Printable(r.Path))
			continue
		}
		missing++
		section.findingf("  ✗ %s (%s) not found on PATH. %s\n", term.Printable(r.Name), term.Printable(r.Command), term.PrintableLines(installHint(r.Command)))
	}
	return missing
}

// mcpCommandCheck is one stdio MCP server and where its command resolves
// on PATH, as doctor prints it and doctor --json lists it.
type mcpCommandCheck struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
}

// collectMCPCommands is the check reportMCPCommandResolution prints.
func collectMCPCommands(cfg *config.Config, b spec.Bundle, targets []string) []mcpCommandCheck {
	if len(targets) == 0 {
		targets = cfg.Targets
	}
	results := []mcpCommandCheck{}
	for _, e := range b.MCPs {
		command, _ := e.Meta["command"].(string)
		if command == "" {
			// HTTP/SSE server (url-only); nothing to resolve.
			continue
		}
		// A server no checked target starts needs no command here.
		if len(targets) > 0 && !slices.ContainsFunc(targets, e.EmitsTo) {
			continue
		}
		resolved, err := exec.LookPath(command)
		if err != nil {
			resolved = ""
		}
		results = append(results, mcpCommandCheck{Name: e.Name, Command: command, Found: err == nil, Path: resolved})
	}
	return results
}

// installHint returns a short, well-known install suggestion for the
// MCP command names users hit most often. Anything else gets a
// generic message — no need to maintain an exhaustive table.
func installHint(command string) string {
	switch command {
	case "npx":
		return "Install Node.js (https://nodejs.org or `brew install node`)."
	case "uvx", "uv":
		return "Install uv (`brew install uv` or `curl -LsSf https://astral.sh/uv/install.sh | sh`)."
	case "python", "python3":
		return "Install Python 3 (https://python.org or `brew install python`)."
	case "docker":
		return "Install Docker (https://www.docker.com/products/docker-desktop)."
	}
	return fmt.Sprintf("Install or expose %q on PATH.", command)
}

// reportMCPUnsetEnvRefs lists each `${NAME}` an MCP server reads that
// is unset in this shell, for each target in targets (default: the
// configured ones) the server emits to. Disabled servers count too:
// several targets cannot write `disabled` and start the server anyway.
// Most tools pass the unexpanded text or an empty value to the server,
// and Factory fails the connection. A reference with a default is
// skipped. The tool may run with a different environment than this
// shell, so the check is advisory and prints names, never values. It
// returns how many servers read an unset variable, for the next step.
func reportMCPUnsetEnvRefs(cmd *cobra.Command, cfg *config.Config, b spec.Bundle, targets []string) int {
	results := collectMCPEnvRefs(cfg, b, targets)
	if len(results) == 0 {
		return 0
	}
	section := newDoctorSection(cmd, "MCP environment references:")
	unset := 0
	for _, r := range results {
		if len(r.Unset) == 0 {
			section.passf("  ✓ %s\n", term.Printable(r.Name))
			continue
		}
		unset++
		section.findingf("  ✗ %s reads %s, unset in this shell. Export it before starting the tool.\n", term.Printable(r.Name), term.Printable(strings.Join(r.Unset, ", ")))
	}
	return unset
}

// mcpEnvCheck is one MCP server that reads `${NAME}` references and the
// names unset in this shell. It never holds a value.
type mcpEnvCheck struct {
	Name  string   `json:"name"`
	Unset []string `json:"unset"`
}

// collectMCPEnvRefs is the check reportMCPUnsetEnvRefs prints: one item
// per server that reads a variable, with an empty Unset when all are set.
func collectMCPEnvRefs(cfg *config.Config, b spec.Bundle, targets []string) []mcpEnvCheck {
	if len(targets) == 0 {
		targets = cfg.Targets
	}
	var results []mcpEnvCheck
	for _, e := range b.MCPs {
		var names []string
		for _, target := range targets {
			if e.EmitsTo(target) {
				names = append(names, mcpEnvRefNames(e.Meta, target)...)
			}
		}
		slices.Sort(names)
		names = slices.Compact(names)
		if len(names) == 0 {
			continue
		}
		var unset []string
		for _, name := range names {
			if _, ok := os.LookupEnv(name); !ok {
				unset = append(unset, name)
			}
		}
		results = append(results, mcpEnvCheck{Name: e.Name, Unset: unset})
	}
	return results
}

// mcpEnvRefNames returns the variables a server reads through `${NAME}`
// without a default, in its top-level fields and in its `x-<target>`
// block. Both count: whether an override replaces a top-level field
// differs by adapter, and a missed variable costs more than an extra
// one. Editor variables such as `${workspaceFolder}` are filled in by
// the tool only in `url` and `args`, and `args` counts only for a stdio
// server.
func mcpEnvRefNames(meta map[string]any, target string) []string {
	var names []string
	add := func(value any, launch bool) {
		s, ok := value.(string)
		if !ok {
			return
		}
		for _, t := range spec.EnvRefTokens(s) {
			if t.Known() && !t.HasDefault && (!launch || !t.EditorVariable()) {
				names = append(names, t.Name)
			}
		}
	}
	blocks := []map[string]any{meta}
	if override, ok := meta["x-"+target].(map[string]any); ok {
		blocks = append(blocks, override)
	}
	stdio := false
	for _, block := range blocks {
		if command, _ := block["command"].(string); command != "" {
			stdio = true
		}
	}
	for _, block := range blocks {
		credentials := []any{block["env"], block["headers"]}
		if options, ok := block["requestOptions"].(map[string]any); ok {
			credentials = append(credentials, options["headers"])
		}
		for _, c := range credentials {
			values, _ := c.(map[string]any)
			for _, v := range values {
				add(v, false)
			}
		}
		add(block["url"], true)
		if stdio {
			args, _ := block["args"].([]any)
			for _, v := range args {
				add(v, true)
			}
		}
	}
	return names
}
