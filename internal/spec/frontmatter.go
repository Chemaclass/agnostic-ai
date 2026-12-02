package spec

import (
	"bytes"
	"regexp"
	"strings"
)

const frontmatterDelimiter = "---"

type frontmatterParts struct {
	source   []byte // after the BOM and any blank lines before an opener
	yaml     []byte
	body     []byte
	closing  []byte
	unclosed bool
}

// SplitRawFrontmatter returns slices of the original file. YAML starts after
// the opener and ends before the line break that introduces the closing
// delimiter. The closing slice starts at that delimiter, and the body starts
// after its three hyphens and any following line breaks. With no complete
// header, body is the original file.
func SplitRawFrontmatter(data []byte) (yamlPart, body, closing []byte, ok bool) {
	parts := scanFrontmatter(data)
	if parts.closing == nil {
		return nil, data, nil, false
	}
	return parts.yaml, parts.body, parts.closing, true
}

func scanFrontmatter(data []byte) frontmatterParts {
	source := bytes.TrimPrefix(data, []byte("\U0000FEFF"))
	parts := frontmatterParts{source: source}
	leading := bytes.TrimLeft(source, "\r\n")
	rest, opened := bytes.CutPrefix(leading, []byte(frontmatterDelimiter))
	if !opened {
		return parts
	}
	parts.source = leading
	end := bytes.Index(rest, []byte("\n"+frontmatterDelimiter))
	if end < 0 {
		opener, _, _ := bytes.Cut(leading, []byte("\n"))
		parts.unclosed = string(bytes.TrimRight(opener, " \t\r")) == frontmatterDelimiter
		return parts
	}
	parts.yaml = bytes.TrimSuffix(rest[:end], []byte("\r"))
	parts.closing = rest[end+1:]
	parts.body = parts.closing[len(frontmatterDelimiter):]
	for {
		switch {
		case bytes.HasPrefix(parts.body, []byte("\r\n")):
			parts.body = parts.body[2:]
		case bytes.HasPrefix(parts.body, []byte("\n")):
			parts.body = parts.body[1:]
		default:
			return parts
		}
	}
}

// SplitFrontmatter returns the keys of a file's leading YAML block in
// file order, their values, and the body after the block. A file
// without a complete block is all body.
func SplitFrontmatter(data []byte) ([]string, map[string]any, string, error) {
	front, body, err := splitFrontmatter(data)
	if err != nil {
		return nil, nil, "", err
	}
	return front.keys, front.meta, body, nil
}

func splitFrontmatter(data []byte) (decodedMapping, string, error) {
	front, body, err := scanFrontmatter(data).decode()
	return front, string(normalizeLineEndings(body)), err
}

func (parts frontmatterParts) decode() (decodedMapping, []byte, error) {
	empty := decodedMapping{meta: map[string]any{}, unclosed: parts.unclosed}
	if parts.closing == nil {
		return empty, parts.source, nil
	}
	yamlPart := normalizeLineEndings(parts.yaml)
	front, err := decodeYAMLOrdered(yamlPart)
	if err != nil {
		return decodedMapping{}, nil, err
	}
	if front.bodyOnly || len(front.meta) == 0 && hasMarkdownHeading(yamlPart) {
		empty.bodyOnly = true
		return empty, parts.source, nil
	}
	return front, parts.body, nil
}

// A Markdown heading between dividers is also a valid YAML comment.
var markdownHeadingRe = regexp.MustCompile(`^#{1,6}[ \t]+\S`)
var commentedKeyRe = regexp.MustCompile(`^#\s*[\w-]+\s*:`)

func hasMarkdownHeading(block []byte) bool {
	for line := range strings.SplitSeq(string(block), "\n") {
		if markdownHeadingRe.MatchString(line) && !commentedKeyRe.MatchString(line) {
			return true
		}
	}
	return false
}
