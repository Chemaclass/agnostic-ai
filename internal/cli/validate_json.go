package cli

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// validateFinding is one --json record of `validate`. It carries the
// fields of a lint finding, so one reader parses both commands, plus
// the spec field the issue is about when validate knows it.
type validateFinding struct {
	// Code is the lint code that reports the same problem, or "".
	Code     string       `json:"code"`
	Severity lintSeverity `json:"severity"`
	Path     string       `json:"path"`
	Field    string       `json:"field,omitempty"`
	Message  string       `json:"message"`
}

// validateJSONOutput is the --json schema of `validate`, the lint
// --json header with validate's findings.
type validateJSONOutput struct {
	Version  string            `json:"version"`
	Command  string            `json:"command"`
	Findings []validateFinding `json:"findings"`
}

// checkValidateJSONFlags refuses --fix beside --json: cobra prints the
// --fix deprecation notice on stdout, which would break the document.
func checkValidateJSONFlags(cmd *cobra.Command, asJSON bool) error {
	if asJSON && cmd.Flags().Changed("fix") {
		return errs.Coded(errs.CodeFlagConflict, "--json cannot be combined with --fix")
	}
	return nil
}

// printValidateJSON prints notes as warn findings, then issues as
// error findings, the order the text output prints them in. Paths use
// `/` on every OS.
func printValidateJSON(cmd *cobra.Command, notes, issues []validationIssue) error {
	findings := make([]validateFinding, 0, len(notes)+len(issues))
	add := func(list []validationIssue, severity lintSeverity) {
		for _, i := range list {
			code := i.Code
			if code == "" {
				code = i.jsonCode
			}
			findings = append(findings, validateFinding{
				Code:     code,
				Severity: severity,
				Path:     filepath.ToSlash(i.Path),
				Field:    i.Field,
				Message:  i.Message,
			})
		}
	}
	add(notes, lintWarn)
	add(issues, lintError)
	return writeIndentedJSON(cmd, validateJSONOutput{Version: "1", Command: "validate", Findings: findings})
}
