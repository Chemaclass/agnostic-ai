package textedit

import (
	"bytes"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// YAMLFrontmatterLine renders a `key: value` frontmatter line whose value
// is YAML-safe. The value is encoded through yaml.v3 so scalars carrying a
// `: ` mapping indicator, quotes, leading/trailing whitespace, or other
// indicator characters come out quoted (or as a block scalar) instead of as
// a bare scalar that the tool's own parser would reject (#413).
//
// The returned line ends in a newline. Plain values that need no quoting
// pass through unchanged, so simple slugs stay readable.
func YAMLFrontmatterLine(key, value string) string {
	return key + ": " + EncodeYAMLScalar(value) + "\n"
}

// EncodeYAMLScalar returns value as a YAML scalar, quoting or block-folding
// only when the raw form would be ambiguous. The yaml encoder decides the
// representation; we strip the document's trailing newline so the caller can
// place it after a `key: ` prefix. Encoding a plain string never fails, so
// the error is intentionally discarded.
func EncodeYAMLScalar(value string) string {
	return EncodeYAMLScalarStyled(value, 0)
}

func EncodeYAMLScalarStyled(value string, style yaml.Style) string {
	scalar := any(value)
	if style != 0 {
		scalar = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: style}
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	_ = enc.Encode(scalar)
	_ = enc.Close()
	return strings.TrimRight(b.String(), "\n")
}

func YAMLInlineRuleGlobs(globs []string) string {
	joined := strings.Join(globs, ", ")
	if slices.Equal(spec.GlobList(joined), globs) {
		return YAMLFrontmatterLine("globs", joined)
	}
	data, _ := yaml.Marshal(map[string][]string{"globs": globs})
	return string(data)
}
