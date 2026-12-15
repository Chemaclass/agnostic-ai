package importer

import (
	"maps"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// McpSecretFields are the MCP fields whose values are references unless
// the spec marks one `!literal`.
var McpSecretFields = []string{"env", "headers"}

// McpReferenceValue reports whether value is only `${NAME}` or
// `${NAME:-default}` references or only `$${NAME}` text, after `Bearer `
// or, in a header, another one-word scheme such as `token ${GITHUB_TOKEN}`.
func McpReferenceValue(field, value string) bool {
	if field == "headers" {
		value = preview.StripSchemeWord(value)
	}
	return spec.OnlyEnvRefs(value) || spec.OnlyEscapedEnvRefs(value)
}

// McpCredentialSetting reports whether import's detector reads an `env`
// or header value as a credential: a value under a credential name, or
// one that holds a credential by its shape.
func McpCredentialSetting(key, value string) bool {
	return preview.CredentialKey(key) && preview.SecretValue(preview.DetectorText(value), false, preview.WeakCredential) || preview.CredentialDetected(value)
}

// mcpMarkedLiteral is a value import writes as `!literal value`.
type mcpMarkedLiteral string

func (v mcpMarkedLiteral) MarshalYAML() (any, error) {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: spec.LiteralTag, Value: string(v)}, nil
}

// markMCPLiterals returns server with each `env` and `headers` value
// that is neither a reference nor empty marked `!literal`, so the spec
// import writes keeps its plain settings without a lint warning. A value
// under a credential name stays unmarked, so lint asks the user about
// it. The maps in server stay as they are.
func markMCPLiterals(server map[string]any) map[string]any {
	out := maps.Clone(server)
	for _, field := range McpSecretFields {
		values, ok := server[field].(map[string]any)
		if !ok {
			continue
		}
		marked := maps.Clone(values)
		for key, raw := range values {
			if value, ok := raw.(string); ok && value != "" && !preview.CredentialKey(key) && !McpReferenceValue(field, value) {
				marked[key] = mcpMarkedLiteral(value)
			}
		}
		out[field] = marked
	}
	return out
}

// McpCredentialUnder reports whether value under key reads as a
// credential: by its shape, or under a credential name unless it is a
// short placeholder such as `none` under a name that ends in `key`.
func McpCredentialUnder(key, value string) bool {
	if preview.CredentialDetected(value) {
		return true
	}
	strength := preview.NameStrength(key, true)
	return strength != preview.NoCredential && preview.SecretValue(preview.DetectorText(value), true, strength)
}
