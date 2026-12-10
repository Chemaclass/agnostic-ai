package cli

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func parsePackApplyTOML(data []byte) (map[string]any, error) {
	doc := map[string]any{}
	_, err := toml.Decode(string(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))), &doc)
	return doc, err
}

type packApplyTOMLSpan struct{ start, end int }

func packApplyTOMLSpans(text string, entry packApplyMCP) ([]packApplyTOMLSpan, error) {
	body, bom := strings.CutPrefix(text, "\xef\xbb\xbf")
	offset := 0
	if bom {
		offset = len(text) - len(body)
	}
	lines := strings.SplitAfter(body, "\n")
	headers, err := textedit.ScanTOMLHeaders(lines)
	if err != nil {
		return nil, err
	}
	starts := make([]int, 0, len(lines)+1)
	for _, line := range lines {
		starts = append(starts, offset)
		offset += len(line)
	}
	starts = append(starts, offset)
	var spans []packApplyTOMLSpan
	for i, header := range headers {
		if len(header.Key) < 2 || header.Key[0] != entry.container || header.Key[1] != entry.name {
			continue
		}
		if header.Array && len(header.Key) == 2 {
			return nil, fmt.Errorf("MCP server %q is an array of tables", entry.name)
		}
		end := len(lines)
		if i+1 < len(headers) {
			end = headers[i+1].Line
		}
		for end > header.Line+1 {
			tail := strings.TrimSpace(lines[end-1])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				break
			}
			end--
		}
		span := packApplyTOMLSpan{start: starts[header.Line], end: starts[end]}
		if len(spans) > 0 {
			prior := &spans[len(spans)-1]
			if strings.TrimSpace(text[prior.end:span.start]) == "" {
				prior.end = span.end
				continue
			}
		}
		spans = append(spans, span)
	}
	return spans, nil
}

func editPackApplyTOML(data []byte, entry packApplyMCP, present, remove bool) ([]byte, error) {
	text := string(data)
	spans, err := packApplyTOMLSpans(text, entry)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", entry.path, err)
	}
	if present && len(spans) == 0 {
		return nil, fmt.Errorf("%s: MCP server %q is not in its own TOML table", entry.path, entry.name)
	}
	var desired []byte
	var changed string
	nl := fileNewline(text)
	if !remove {
		desired, err = packApplyTOMLFragment(entry)
		if err != nil {
			return nil, err
		}
		table := fileNewlines(text, strings.TrimRight(strings.ReplaceAll(string(entry.table), "\r\n", "\n"), "\r\n"))
		if !present {
			changed = appendPackApplyTOMLTable(text, table, nl, data == nil)
		} else {
			changed = replacePackApplyTOMLSpans(text, spans, table, nl, false)
		}
	} else {
		changed = replacePackApplyTOMLSpans(text, spans, "", nl, true)
	}
	value, found, err := readPackApplyMCP([]byte(changed), entry)
	if err != nil {
		return nil, err
	}
	if remove && found || !remove && (!found || !bytes.Equal(value, desired)) {
		return nil, fmt.Errorf("%s: MCP server %q is partly defined outside its own TOML table", entry.path, entry.name)
	}
	return []byte(changed), nil
}

func packApplyTOMLFragment(entry packApplyMCP) ([]byte, error) {
	doc, err := parsePackApplyTOML(entry.table)
	if err != nil {
		return nil, fmt.Errorf("parse %s rendered server %q: %w", entry.path, entry.name, err)
	}
	servers, _ := doc[entry.container].(map[string]any)
	if len(doc) != 1 || len(servers) != 1 || servers[entry.name] == nil {
		return nil, fmt.Errorf("%s: rendered TOML must contain only MCP server %q", entry.path, entry.name)
	}
	spans, err := packApplyTOMLSpans(string(entry.table), entry)
	if err != nil {
		return nil, fmt.Errorf("parse %s rendered server %q: %w", entry.path, entry.name, err)
	}
	if len(spans) == 0 {
		return nil, fmt.Errorf("%s: rendered MCP server %q is not in its own TOML table", entry.path, entry.name)
	}
	desired, _, err := readPackApplyMCP(entry.table, entry)
	if err != nil {
		return nil, err
	}
	if len(entry.value) != 0 && !bytes.Equal(desired, entry.value) {
		return nil, fmt.Errorf("%s: rendered TOML and recorded value differ for MCP server %q", entry.path, entry.name)
	}
	return desired, nil
}

func appendPackApplyTOMLTable(text, table, nl string, created bool) string {
	body := strings.TrimPrefix(text, "\xef\xbb\xbf")
	if body == "" {
		if created {
			return table + nl
		}
		return text + table
	}
	if strings.HasSuffix(body, "\n") {
		return text + table + nl
	}
	return text + nl + table
}

func replacePackApplyTOMLSpans(text string, spans []packApplyTOMLSpan, table, nl string, remove bool) string {
	var changed strings.Builder
	from := 0
	for i, span := range spans {
		start := span.start
		if remove && span.end == len(text) && !strings.HasSuffix(text, "\n") && start >= from+len(nl) && strings.HasSuffix(text[from:start], nl) {
			start -= len(nl)
		}
		changed.WriteString(text[from:start])
		if !remove && i == 0 {
			changed.WriteString(table)
			if strings.HasSuffix(text[span.start:span.end], "\n") {
				changed.WriteString(nl)
			}
		}
		from = span.end
	}
	changed.WriteString(text[from:])
	return changed.String()
}
