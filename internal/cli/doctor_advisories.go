package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// unmanagedRecord is one config file on disk that no spec generates, as
// doctor --json lists it. Duplicate, when set, says the file repeats one
// sync writes and how to fix it. Reason, when set, says why a file that
// import cannot adopt stays unmanaged, and what to do about it.
type unmanagedRecord struct {
	Path      string `json:"path"`
	Target    string `json:"target"`
	Duplicate string `json:"duplicate,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// doctorAdvisories are the checks text mode prints that never fail
// doctor: machine state, and config no spec generates.
type doctorAdvisories struct {
	mcpCommands []mcpCommandCheck
	// mcpUnsetEnv holds only the servers that read an unset variable.
	mcpUnsetEnv []mcpEnvCheck
	unmanaged   []unmanagedRecord
	// unmanagedErrs are the reasons the unmanaged config scan did not
	// finish.
	unmanagedErrs []error
}

// collectDoctorAdvisories runs the checks behind the "MCP command
// resolution", "MCP environment references" and "Unmanaged config"
// sections, with the same filters, for doctor --json.
func collectDoctorAdvisories(cfg *config.Config, b spec.Bundle, targets []string) doctorAdvisories {
	out := doctorAdvisories{
		mcpCommands: collectMCPCommands(cfg, b, targets),
		mcpUnsetEnv: []mcpEnvCheck{},
		unmanaged:   []unmanagedRecord{},
	}
	for i := range out.mcpCommands {
		out.mcpCommands[i].Path = filepath.ToSlash(out.mcpCommands[i].Path)
	}
	for _, check := range collectMCPEnvRefs(cfg, b, targets) {
		if len(check.Unset) > 0 {
			out.mcpUnsetEnv = append(out.mcpUnsetEnv, check)
		}
	}
	found, err := scanUnmanagedConfig(".", cfg)
	if err != nil {
		for _, reason := range strings.Split(err.Error(), "\n") {
			out.unmanagedErrs = append(out.unmanagedErrs, fmt.Errorf("unmanaged config: could not check: %s", reason))
		}
	}
	// Text mode prints a file sync leaves out whether or not
	// sync.unmanaged lists it, so --json lists it too, after the rest.
	found, leftOut := withoutLeftOutClaudeAgents(found, b, cfg)
	for _, f := range append(found, leftOut...) {
		if f.Reason != "" || !cfg.IsUnmanaged(f.Path) {
			out.unmanaged = append(out.unmanaged, unmanagedRecord{Path: filepath.ToSlash(f.Path), Target: f.Target, Duplicate: f.Duplicate, Reason: f.Reason})
		}
	}
	return out
}
