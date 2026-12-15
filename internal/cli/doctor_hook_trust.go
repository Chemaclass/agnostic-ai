package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
)

func collectCodexHookTrust(cfg *config.Config, targets []string) []codex.HookTrustFinding {
	if len(targets) == 0 {
		targets = cfg.Targets
	}
	if !slices.Contains(targets, "codex") {
		return nil
	}
	project := codex.HooksFilePath(cfg)
	paths := []string{project}
	user, err := codex.UserHooksPath()
	if err != nil {
		// With no project hooks file there is nothing whose trust to check,
		// as on a machine where Codex has not created CODEX_HOME yet.
		if _, statErr := os.Lstat(project); errors.Is(err, os.ErrNotExist) && errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
		return []codex.HookTrustFinding{{Path: project, Status: "unknown", Problem: err.Error()}}
	}
	paths = append(paths, user)
	var findings []codex.HookTrustFinding
	seen := map[string]bool{}
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if err != nil {
			findings = append(findings, codex.HookTrustFinding{Path: path, Status: "unknown", Problem: err.Error()})
			continue
		}
		if seen[absolute] {
			continue
		}
		seen[absolute] = true
		body, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			// A fresh linked worktree has no generated file yet, but Codex
			// still runs the main checkout's; the adapter reads that one.
			mapped := codex.RuntimeHooksPath(path)
			if _, statErr := os.Stat(mapped); path != project || mapped == path || statErr != nil {
				continue
			}
			err = nil
		}
		if err != nil {
			findings = append(findings, codex.HookTrustFinding{Path: path, Status: "unknown", Problem: err.Error()})
			continue
		}
		inactive, err := codex.HookTrustFindings(path, body)
		if err != nil {
			findings = append(findings, codex.HookTrustFinding{Path: path, Status: "unknown", Problem: err.Error()})
			continue
		}
		for _, finding := range inactive {
			if !slices.Contains(findings, finding) {
				findings = append(findings, finding)
			}
		}
	}
	return findings
}

func reportCodexHookTrust(cmd *cobra.Command, findings []codex.HookTrustFinding) {
	if len(findings) == 0 {
		return
	}
	cmd.Println()
	cmd.Println("Codex hook trust:")
	for _, finding := range findings {
		cmd.Printf("  ! %s\n", finding)
	}
}

func codexHookTrustErr(findings []codex.HookTrustFinding) error {
	count := 0
	for _, finding := range findings {
		if finding.Status != "disabled" {
			count++
		}
	}
	if count == 0 {
		return nil
	}
	return fmt.Errorf("%d Codex hook trust finding%s; open /hooks in Codex to review hook status", count, english.Plural(count))
}
