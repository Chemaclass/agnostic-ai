package textedit

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// YAMLDocument parses data into a document whose root is a mapping and
// returns that mapping; an empty file becomes an empty mapping.
func YAMLDocument(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parse: %w", err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("the file is not a YAML mapping")
	}
	return doc.Content[0], nil
}

func EncodeYAML(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func YAMLNodeOffset(data []byte, node *yaml.Node) (int, error) {
	line, column := 1, 1
	offset := 0
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		offset = 3
	}
	for i, r := range string(data[offset:]) {
		if line == node.Line && column == node.Column {
			return offset + i, nil
		}
		if r == '\n' {
			line++
			column = 1
		} else {
			column++
		}
	}
	return 0, errors.New("the value is not where the parser put it")
}

func YAMLScalarSpan(data []byte, node *yaml.Node) (int, int, error) {
	if node.Kind != yaml.ScalarNode || node.Anchor != "" {
		return 0, 0, errors.New("the value is not a plain scalar")
	}
	start, err := YAMLNodeOffset(data, node)
	if err != nil {
		return 0, 0, err
	}
	line := string(data[start:])
	if at := strings.IndexByte(line, '\n'); at >= 0 {
		line = line[:at]
	}
	end, ok := ScalarEnd([]rune(line), 0, node)
	if !ok {
		return 0, 0, errors.New("the value is not a one-line scalar")
	}
	return start, start + len(string([]rune(line)[:end])), nil
}

func SpliceEditYAML(data []byte, start, end int, text string) []byte {
	out := append([]byte(nil), data[:start]...)
	out = append(out, text...)
	out = append(out, data[end:]...)
	return out
}

func YAMLCollectionEnd(data []byte, node *yaml.Node) (int, error) {
	start, err := YAMLNodeOffset(data, node)
	if err != nil {
		return 0, err
	}
	if node.Style&yaml.FlowStyle != 0 {
		var quote byte
		depth := 0
		comment := false
		for i := start; i < len(data); i++ {
			c := data[i]
			if comment {
				if c == '\n' {
					comment = false
				}
				continue
			}
			if quote != 0 {
				if quote == '"' && c == '\\' {
					i++
					continue
				}
				if c == quote {
					if quote == '\'' && i+1 < len(data) && data[i+1] == '\'' {
						i++
						continue
					}
					quote = 0
				}
				continue
			}
			switch c {
			case '\'', '"':
				quote = c
			case '#':
				comment = true
			case '[', '{':
				depth++
			case ']', '}':
				depth--
				if depth == 0 {
					return i + 1, nil
				}
			}
		}
		return 0, errors.New("the collection is not closed")
	}
	last := node
	for len(last.Content) > 0 {
		last = last.Content[len(last.Content)-1]
	}
	if last.Kind == yaml.ScalarNode {
		if last.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			start, err := YAMLNodeOffset(data, last)
			if err != nil {
				return 0, err
			}
			lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
			indent := 0
			for lineStart+indent < len(data) && data[lineStart+indent] == ' ' {
				indent++
			}
			at := start
			for at < len(data) && data[at] != '\n' {
				at++
			}
			if at < len(data) {
				at++
			}
			for at < len(data) {
				end := at
				for end < len(data) && data[end] != '\n' {
					end++
				}
				line := strings.TrimSuffix(string(data[at:end]), "\r")
				spaces := len(line) - len(strings.TrimLeft(line, " "))
				if strings.TrimSpace(line) != "" && spaces <= indent {
					break
				}
				at = end
				if at < len(data) {
					at++
				}
			}
			return at, nil
		}
		_, end, err := YAMLScalarSpan(data, last)
		if err == nil {
			return end, nil
		}
	}
	return 0, errors.New("the collection has no editable end")
}

func EditYAMLPair(data []byte, mapping *yaml.Node, key string, value any) ([]byte, error) {
	if mapping.Kind != yaml.MappingNode || mapping.Anchor != "" {
		return nil, errors.New("the field is not in a plain mapping")
	}
	var fragment yaml.Node
	if err := fragment.Encode(map[string]any{key: value}); err != nil {
		return nil, err
	}
	raw, err := EncodeYAML(&fragment)
	if err != nil {
		return nil, err
	}
	if mapping.Style&yaml.FlowStyle != 0 {
		end, err := YAMLCollectionEnd(data, mapping)
		if err != nil {
			return nil, err
		}
		val, err := yaml.Marshal(value)
		if err != nil {
			return nil, err
		}
		var node yaml.Node
		if err := yaml.Unmarshal(val, &node); err != nil {
			return nil, err
		}
		node.Content[0].Style |= yaml.FlowStyle
		val, err = yaml.Marshal(node.Content[0])
		if err != nil {
			return nil, err
		}
		text := strconv.Quote(key) + ": " + strings.TrimSpace(string(val))
		if len(mapping.Content) > 0 {
			lastEnd, err := YAMLCollectionEnd(data, mapping.Content[len(mapping.Content)-1])
			if err != nil {
				return nil, err
			}
			if YAMLEditComma(data[lastEnd:end-1]) >= 0 {
				text += ","
				if data[end-2] == ',' {
					text = " " + text
				}
			} else {
				text = ", " + text
			}
		}
		return SpliceEditYAML(data, end-1, end-1, text), nil
	}
	indent := 0
	at := len(data)
	if len(mapping.Content) > 0 {
		indent = mapping.Content[0].Column - 1
		last := mapping.Content[len(mapping.Content)-1]
		end, err := YAMLCollectionEnd(data, last)

		if err != nil {
			return nil, err
		}
		at = end
		if at == 0 || data[at-1] != '\n' {
			for at < len(data) && data[at] != '\n' {
				at++
			}
			if at < len(data) {
				at++
			}
		}
	}
	newline := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		newline = "\r\n"
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.Repeat(" ", indent) + line
	}
	text := strings.Join(lines, newline) + newline
	if at > 0 && data[at-1] != '\n' {
		text = newline + text
	}
	return SpliceEditYAML(data, at, at, text), nil
}

func YAMLEditComma(data []byte) int {
	comment := false
	for i, c := range data {
		if c == '\n' {
			comment = false
			continue
		}
		if comment {
			continue
		}
		if c == '#' {
			comment = true
			continue
		}
		if c == ',' {
			return i
		}
	}
	return -1
}

// RemoveMappingKey removes key from mapping.
func RemoveMappingKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}
