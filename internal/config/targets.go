package config

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	terminal "github.com/chemaclass/agnostic-ai/internal/term"
)

// PersistTargets rewrites the `targets:` block in the project's base
// config file (preferring agnostic-ai.yaml, falling back to the legacy
// agnostic.config.yaml). Comments, header lines (e.g.
// `yaml-language-server:`), and every other key are preserved. The
// list is rendered with two-space indentation matching the format
// written by `init`. The block is found through the parsed YAML, so any
// list indentation, flow style and CRLF line endings work. The rewrite is
// parsed back before writing; when it does not hold exactly the requested
// list the file is left untouched. The local-override file is never
// touched.
//
// When the file has no `targets:` key, the block is appended at the
// end. When `targets` is empty, the block is rewritten as an empty list
// (no items); callers should validate non-empty selections upstream.
func PersistTargets(root string, targets []string) error {
	return PersistTargetsWithAccess(root, targets, projectfs.Access{})
}

// PersistTargetsWithAccess reads config through the given access before updating targets.
func PersistTargetsWithAccess(root string, targets []string, files projectfs.Access) error {
	path, _, err := ResolveConfigPath(root)
	if err != nil {
		return err
	}
	data, err := ReadConfigFileWithAccess(root, path, files)
	if err != nil {
		return err
	}
	out, err := rewriteTargetsBlock(data, targets)
	if err != nil {
		names := make([]string, len(targets))
		for i, t := range targets {
			names[i] = terminal.Printable(t)
		}
		return fmt.Errorf("%s: cannot update targets automatically (%w); set targets to [%s] by hand",
			path, err, strings.Join(names, ", "))
	}
	if bytes.Equal(data, out) {
		return nil
	}
	return atomicfile.Write(path, out, 0o644)
}

func rewriteTargetsBlock(data []byte, targets []string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	content := string(data)
	if strings.ContainsAny(strings.ReplaceAll(content, "\r\n", ""), "\r\u0085\u2028\u2029") {
		return nil, errors.New("config uses line breaks other than LF and CRLF")
	}
	newline := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		newline = "\r\n"
	}
	var out string
	key, value, err := findTargetsNode(&doc)
	if err != nil {
		return nil, err
	}
	if key == nil {
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += newline
		}
		out = content + newline + renderTargetsBlock(targets, newline)
	} else {
		lines := strings.Split(content, "\n")
		start := key.Line - 1
		end, err := targetsBlockEnd(lines, key, value)
		if err != nil {
			return nil, err
		}
		if start < 0 || start >= end || end > len(lines) {
			return nil, errors.New("targets block is outside the file")
		}
		if start == 0 && strings.HasPrefix(content, "\ufeff") {
			return nil, errors.New("targets shares its line with a byte order mark")
		}
		if strings.HasSuffix(lines[start], "\r") {
			newline = "\r\n"
		} else {
			newline = "\n"
		}
		block := strings.Split(strings.TrimSuffix(renderTargetsBlock(targets, "\n"), "\n"), "\n")
		cr := strings.TrimSuffix(newline, "\n")
		for i := range block {
			if i < len(block)-1 || end < len(lines) {
				block[i] += cr
			}
		}
		merged := append(slices.Clone(lines[:start]), block...)
		merged = append(merged, lines[end:]...)
		out = strings.Join(merged, "\n")
	}
	if err := checkRewrite(data, []byte(out), targets); err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func checkRewrite(before, after []byte, targets []string) error {
	var checked struct {
		Targets []string `yaml:"targets"`
	}
	if err := yaml.Unmarshal(after, &checked); err != nil {
		return fmt.Errorf("parse rewritten config: %w", err)
	}
	if !slices.Equal(checked.Targets, targets) && (len(checked.Targets) > 0 || len(targets) > 0) {
		return errors.New("rewritten config does not hold the requested targets")
	}
	var was, now map[string]any
	if err := yaml.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	if err := yaml.Unmarshal(after, &now); err != nil {
		return fmt.Errorf("parse rewritten config: %w", err)
	}
	delete(was, "targets")
	delete(now, "targets")
	if (len(was) > 0 || len(now) > 0) && !reflect.DeepEqual(was, now) {
		return errors.New("rewritten config changed other keys")
	}
	return nil
}

func findTargetsNode(doc *yaml.Node) (key, value *yaml.Node, err error) {
	if len(doc.Content) == 0 {
		return nil, nil, nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" && root.Value == "" {
		return nil, nil, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, nil, errors.New("config must be a mapping")
	}
	if root.Style&yaml.FlowStyle != 0 {
		return nil, nil, errors.New("config is written in flow style")
	}
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Tag == "!!merge" {
			return nil, nil, errors.New("config has merged root keys")
		}
		if root.Content[i].Value == "targets" {
			if key != nil {
				return nil, nil, errors.New("config has duplicate targets keys")
			}
			key, value = root.Content[i], root.Content[i+1]
		}
	}
	if key != nil && key.Column != 1 {
		return nil, nil, errors.New("targets key is not at the start of its line")
	}
	if key != nil && (value.Anchor != "" || value.Kind == yaml.AliasNode ||
		(value.Kind != yaml.SequenceNode && value.Tag != "!!null")) {
		return nil, nil, errors.New("targets is not a plain list")
	}
	return key, value, nil
}

// targetsBlockEnd returns the index one past the last line of the targets
// entry, so comments after the final item stay with the text that follows.
func targetsBlockEnd(lines []string, key, value *yaml.Node) (int, error) {
	last := key.Line
	if value.Kind == yaml.SequenceNode {
		for _, item := range value.Content {
			if item.Kind != yaml.ScalarNode {
				return 0, errors.New("targets holds a non-text item")
			}
			last = max(last, item.Line)
		}
		if value.Style&yaml.FlowStyle != 0 {
			last = max(last, value.Line)
			for last <= len(lines) && !strings.Contains(withoutComment(lines[last-1]), "]") {
				last++
			}
			if last > len(lines) {
				return 0, errors.New("targets list is not closed")
			}
		}
	}
	return last, nil
}

func withoutComment(line string) string {
	for i, r := range line {
		if r == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return line[:i]
		}
	}
	return line
}

func renderTargetsBlock(targets []string, newline string) string {
	if len(targets) == 0 {
		return "targets: []" + newline
	}
	var sb strings.Builder
	sb.WriteString("targets:")
	for _, t := range targets {
		sb.WriteString(newline + "  - ")
		sb.WriteString(t)
	}
	sb.WriteString(newline)
	return sb.String()
}
