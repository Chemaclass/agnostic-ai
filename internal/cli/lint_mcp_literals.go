package cli

import (
	"fmt"
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// mcpUnmarked is an `env` or `headers` value that is neither a
// reference nor marked `!literal`.
type mcpUnmarked struct {
	field, key, value string
}

// mcpUnmarkedLiterals lists e's `env` and `headers` string values that
// are neither references nor marked `!literal`, by field and then key.
// An empty value holds nothing, and a number or boolean is no secret, so
// neither counts.
func mcpUnmarkedLiterals(e spec.Entry) []mcpUnmarked {
	var out []mcpUnmarked
	for _, field := range importer.McpSecretFields {
		values, _ := e.Meta[field].(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(values)) {
			value, ok := values[key].(string)
			if !ok || value == "" || e.MarkedLiteral(field, key) || importer.McpReferenceValue(field, value) {
				continue
			}
			out = append(out, mcpUnmarked{field: field, key: key, value: value})
		}
	}
	return out
}

// mcpLiteralIssues reports each MCP `env` and `headers` value that is
// neither a reference nor marked `!literal`. The message names the
// server, field, and key, never the value, since it lands in CI logs.
func mcpLiteralIssues(mcps []spec.Entry) []validationIssue {
	var out []validationIssue
	for _, e := range mcps {
		for _, l := range mcpUnmarkedLiterals(e) {
			out = append(out, validationIssue{
				Path:  e.Path,
				Field: l.field,
				Message: fmt.Sprintf("MCP server %q: %s %s is a literal value; write a ${NAME} reference, or mark a plain setting `!literal`. `agnostic-ai migrate --only secrets` does both",
					e.Name, l.field, l.key),
			})
		}
	}
	return out
}

// lintMCPLiterals reports mcpLiteralIssues as LINT035 errors.
func lintMCPLiterals(mcps []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, issue := range mcpLiteralIssues(mcps) {
		out = append(out, lintFinding{Code: "LINT035", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	return out
}

// lintAgentFileCredentials reports, as LINT035 errors, the credentials
// sync refuses to write into an agent file for a target in targets.
func lintAgentFileCredentials(b spec.Bundle, targets []string) []lintFinding {
	inlined := agentFileMCPs(b, targets)
	var out []lintFinding
	for _, issue := range append(mcpLiteralIssues(packSpecs(inlined)), agentFileCredentialIssues(inlined)...) {
		out = append(out, lintFinding{Code: "LINT035", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	return out
}

// agentFileCredentialIssues reports mcpCredentialFields as errors for
// the servers sync writes into an agent file, which is committed with
// every copy of the agent. The message names the server and field,
// never the value.
func agentFileCredentialIssues(mcps []spec.Entry) []validationIssue {
	var out []validationIssue
	for _, e := range mcps {
		fields := mcpCredentialFields(e)
		for _, field := range fields {
			out = append(out, validationIssue{Path: e.Path, Field: field,
				Message: fmt.Sprintf("MCP server %q: %s holds a credential, and sync would write it into an agent file; use a ${NAME} reference with no default", e.Name, field)})
		}
	}
	return out
}
