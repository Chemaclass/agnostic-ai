package textedit

import (
	"bytes"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// FrontmatterNode keeps the native importers' opening delimiter requirement.
func FrontmatterNode(data []byte) (*yaml.Node, string, bool) {
	if !bytes.HasPrefix(data, []byte("---")) {
		return nil, "", false
	}
	return SpecFrontmatterNode(data)
}

func SpecFrontmatterNode(data []byte) (*yaml.Node, string, bool) {
	frontmatter, _, closing, ok := spec.SplitRawFrontmatter(data)
	if !ok {
		return nil, "", false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(frontmatter, &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, "", false
	}
	return doc.Content[0], string(closing), true
}

// ClaudeFrontmatter returns the text after the opening `---` line, the
// offset where the frontmatter ends in it, and the parsed frontmatter.
// The map is nil when doc has no frontmatter that parses.
func ClaudeFrontmatter(doc string) (string, int, map[string]any) {
	rest, ok := strings.CutPrefix(doc, "---\n")
	if !ok {
		return "", 0, nil
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", 0, nil
	}
	var meta map[string]any
	if err := yaml.Unmarshal([]byte(rest[:end]), &meta); err != nil {
		return "", 0, nil
	}
	return rest, end, meta
}

// SplitMdcFrontmatter mirrors spec.splitFrontmatter for the import path.
// Returns an empty map (never nil) when no valid frontmatter is present so
// callers can always inject keys.
func SplitMdcFrontmatter(data []byte) (map[string]any, string) {
	const delim = "---"
	empty := map[string]any{}

	if !bytes.HasPrefix(data, []byte(delim)) {
		return empty, string(data)
	}
	rest := data[len(delim):]
	before, after, ok := bytes.Cut(rest, []byte("\n"+delim))
	if !ok {
		return empty, string(data)
	}
	yamlPart := before
	body := bytes.TrimLeft(after, "\n")

	var meta map[string]any
	if err := yaml.Unmarshal(QuoteLooseScalars(yamlPart, LooseScalarOptions{}), &meta); err != nil {
		return empty, string(data)
	}
	if meta == nil {
		meta = empty
	}
	return meta, string(body)
}

type LooseScalarOptions struct {
	Style                yaml.Style
	AllowIndentedComment bool
	PreserveLineEnding   bool
}

// looseScalarLine matches a top-level `key: value` line.
var looseScalarLine = regexp.MustCompile(`^([A-Za-z_][\w-]*):[ \t]+(\S.*)$`)

// QuoteLooseScalars quotes the one-line values of frontmatter that YAML
// refuses or reads as something else, and returns the rest unchanged.
// Tools write these by rules of their own: Cursor saves
// `globs: *.ts, *.tsx`, and a description may hold `: ` or start with
// `@`. Without it one such line cost the rule all of its frontmatter.
func QuoteLooseScalars(front []byte, options LooseScalarOptions) []byte {
	lines := strings.Split(string(front), "\n")
	changed := false
	for i, line := range lines {
		text := strings.TrimRight(line, " \t\r")
		m := looseScalarLine.FindStringSubmatch(text)
		if m == nil || strings.ContainsAny(m[2][:1], `"'|>`) {
			continue
		}
		if i+1 < len(lines) {
			next := lines[i+1]
			trimmed := strings.TrimSpace(next)
			if strings.TrimLeft(next, " \t") != next && trimmed != "" &&
				(!options.AllowIndentedComment || !strings.HasPrefix(trimmed, "#")) {
				continue // the value runs on to the next line
			}
		}
		var one map[string]any
		err := yaml.Unmarshal([]byte(text), &one)
		value, read := one[m[1]]
		_, isText := value.(string)
		_, isList := value.([]any)
		loose := err != nil || !read || m[1] == "globs" && (!isText && !isList || strings.HasPrefix(m[2], "!"))
		if !loose {
			continue
		}
		quoted := EncodeYAMLScalarStyled(m[2], options.Style)
		if strings.Contains(quoted, "\n") {
			continue
		}
		lines[i] = m[1] + ": " + quoted
		if options.PreserveLineEnding && strings.HasSuffix(line, "\r") {
			lines[i] += "\r"
		}
		changed = true
	}
	if !changed {
		return front
	}
	return []byte(strings.Join(lines, "\n"))
}
