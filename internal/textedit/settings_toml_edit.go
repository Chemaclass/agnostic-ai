package textedit

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

// TOMLRootKey is where one root-table key sits: its first and last line,
// and a trailing comment on a one-line value.
type TOMLRootKey struct {
	Start, End int
	comment    string
}

// EditTOMLRoot sets and removes keys of the root table line by line, so
// comments, tables, and formatting elsewhere stay byte for byte. A set
// key replaces its line, keeping a trailing comment; a new key goes
// after the last root key, or at the top when there is none, which is
// always before the first table header.
func EditTOMLRoot(path string, data []byte, order []string, set map[string]any, remove []string) ([]byte, error) {
	// Each line keeps its own "\r", so mixed line endings survive; new
	// lines follow the first line's ending. A BOM stays in front.
	text, bom := strings.CutPrefix(string(data), "\xef\xbb\xbf")
	cr := ""
	if first, _, _ := strings.Cut(text, "\n"); strings.HasSuffix(first, "\r") {
		cr = "\r"
	}
	trailing := strings.HasSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	keys, lastKey, err := ScanTOMLRoot(lines)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	values := map[string]string{}
	for _, key := range order {
		text, err := TOMLValueText(set[key])
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, key, err)
		}
		values[key] = text
	}
	replaced := map[int][]string{}
	dropped := map[int]bool{}
	var added []string
	for _, key := range order {
		loc, ok := keys[key]
		if !ok {
			added = append(added, tomlKey(key)+" = "+values[key]+cr)
			continue
		}
		start := lines[loc.Start]
		indent := start[:len(start)-len(strings.TrimLeft(start, " \t"))]
		next := indent + tomlKey(key) + " = " + values[key]
		if loc.comment != "" {
			next += " " + loc.comment
		}
		if strings.HasSuffix(start, "\r") {
			next += "\r"
		}
		replaced[loc.Start] = []string{next}
		for i := loc.Start + 1; i <= loc.End; i++ {
			dropped[i] = true
		}
	}
	for _, key := range remove {
		loc, ok := keys[key]
		if !ok {
			continue
		}
		for i := loc.Start; i <= loc.End; i++ {
			dropped[i] = true
		}
	}
	// Removing every line up to the last root key also removes the blank
	// line an insert at the top put before the first table.
	if lastKey >= 0 && lastKey+1 < len(lines) && strings.TrimSpace(lines[lastKey+1]) == "" {
		all := true
		for i := 0; i <= lastKey && all; i++ {
			all = dropped[i]
		}
		if all && len(added) == 0 {
			dropped[lastKey+1] = true
		}
	}
	insertAt := 0
	if lastKey >= 0 {
		insertAt = lastKey + 1
	} else if len(added) > 0 && len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
		added = append(added, cr)
	}
	var out []string
	for i := 0; i <= len(lines); i++ {
		if i == insertAt {
			out = append(out, added...)
		}
		if i == len(lines) {
			break
		}
		if next, ok := replaced[i]; ok {
			out = append(out, next...)
			continue
		}
		if !dropped[i] {
			out = append(out, lines[i])
		}
	}
	result := strings.Join(out, "\n")
	if trailing || len(lines) == 0 {
		result += "\n"
	}
	if bom {
		result = "\xef\xbb\xbf" + result
	}
	return []byte(result), nil
}

// ScanTOMLRoot finds the keys of the root table, the lines before the
// first table header, and the last line of the last root key (-1 when
// there is none). It tracks strings, comments, and nested arrays and
// inline tables, so a bracket inside a value is not read as a header.
func ScanTOMLRoot(lines []string) (map[string]TOMLRootKey, int, error) {
	keys := map[string]TOMLRootKey{}
	lastKey := -1
	var multi string // the open multi-line string delimiter, if any
	depth := 0
	current := ""
	for i, raw := range lines {
		rest := raw
		if multi == "" && depth == 0 {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.HasPrefix(trimmed, "[") {
				return keys, lastKey, nil
			}
			before, after, ok := strings.Cut(raw, "=")
			if !ok {
				return nil, -1, fmt.Errorf("line %d: expected a key and value", i+1)
			}
			current = tomlRootKeyName(before)
			keys[current] = TOMLRootKey{Start: i, End: i}
			rest = after
		}
		comment := scanTOMLLine(rest, &multi, &depth)
		loc := keys[current]
		loc.End = i
		if loc.Start == i && multi == "" && depth == 0 {
			loc.comment = comment
		}
		keys[current] = loc
		if multi == "" && depth == 0 {
			lastKey = i
		}
	}
	if multi != "" || depth != 0 {
		return nil, -1, errors.New("unterminated value in the root table")
	}
	return keys, lastKey, nil
}

var bareTOMLKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// tomlKey spells key as a bare key when it can, else as a quoted one.
func tomlKey(key string) string {
	if bareTOMLKey.MatchString(key) {
		return key
	}
	return `"` + adapters.EscapeTOMLBasic(key) + `"`
}

// TOMLValueText spells a scalar, or an array of scalars, as a TOML
// value. A table is refused: the root-table editor writes one line.
func TOMLValueText(v any) (string, error) {
	switch value := v.(type) {
	case string:
		return `"` + adapters.EscapeTOMLBasic(value) + `"`, nil
	case bool:
		return strconv.FormatBool(value), nil
	case int:
		return strconv.Itoa(value), nil
	case int64:
		return strconv.FormatInt(value, 10), nil
	case uint64:
		return strconv.FormatUint(value, 10), nil
	case float64:
		if value == float64(int64(value)) {
			return strconv.FormatInt(int64(value), 10), nil
		}
		return strconv.FormatFloat(value, 'g', -1, 64), nil
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			if _, table := item.(map[string]any); table {
				return "", errors.New("an array of tables is not a root key")
			}
			text, err := TOMLValueText(item)
			if err != nil {
				return "", err
			}
			parts = append(parts, text)
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case []string:
		items := make([]any, len(value))
		for i, item := range value {
			items[i] = item
		}
		return TOMLValueText(items)
	}
	return "", fmt.Errorf("%T is not a TOML scalar or array", v)
}

// scanTOMLLine advances the string and nesting state across one line,
// or the rest of one after a key, and returns a trailing comment.
func scanTOMLLine(rest string, multi *string, depth *int) string {
	for j := 0; j < len(rest); j++ {
		c := rest[j]
		if *multi != "" {
			if strings.HasPrefix(rest[j:], *multi) {
				j += len(*multi) - 1
				*multi = ""
			} else if c == '\\' && *multi == `"""` {
				j++
			}
			continue
		}
		switch {
		case strings.HasPrefix(rest[j:], `"""`), strings.HasPrefix(rest[j:], `'''`):
			*multi = rest[j : j+3]
			j += 2
		case c == '"':
			for j++; j < len(rest) && rest[j] != '"'; j++ {
				if rest[j] == '\\' {
					j++
				}
			}
		case c == '\'':
			for j++; j < len(rest) && rest[j] != '\''; j++ {
			}
		case c == '[', c == '{':
			*depth++
		case c == ']', c == '}':
			*depth--
		case c == '#':
			return strings.TrimSpace(rest[j:])
		}
	}
	return ""
}

// TOMLHeader is one table header line and the key path it names.
type TOMLHeader struct {
	Array bool
	Line  int
	Key   []string
}

// ScanTOMLHeaders lists every table header, skipping brackets inside
// strings and values.
func ScanTOMLHeaders(lines []string) ([]TOMLHeader, error) {
	var out []TOMLHeader
	var multi string
	depth := 0
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if multi == "" && depth == 0 && strings.HasPrefix(trimmed, "[") {
			var probe map[string]any
			md, err := toml.Decode(trimmed+"\n", &probe)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			if keys := md.Keys(); len(keys) > 0 {
				out = append(out, TOMLHeader{Line: i, Key: keys[len(keys)-1], Array: strings.HasPrefix(trimmed, "[[")})
			}
			continue
		}
		rest := raw
		if multi == "" && depth == 0 {
			if _, after, ok := strings.Cut(raw, "="); ok {
				rest = after
			}
		}
		scanTOMLLine(rest, &multi, &depth)
	}
	return out, nil
}

// EditTOMLTables replaces, appends, and removes whole tables under
// parent, one per name with its subtables, such as [mcp_servers.docs]
// and [mcp_servers.docs.env]. Every other line stays byte for byte. A
// new table goes at the end after a blank line; removing one drops the
// blank line before it too.
func EditTOMLTables(path string, data []byte, parent string, order []string, set map[string]string, remove []string) ([]byte, error) {
	text, bom := strings.CutPrefix(string(data), "\xef\xbb\xbf")
	cr := ""
	if first, _, _ := strings.Cut(text, "\n"); strings.HasSuffix(first, "\r") {
		cr = "\r"
	}
	trailing := text == "" || strings.HasSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	headers, err := ScanTOMLHeaders(lines)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// blocks maps a name to the lines of its tables: each header through
	// its last line of content before the next header.
	blocks := map[string][]int{}
	for h, header := range headers {
		if len(header.Key) < 2 || header.Key[0] != parent {
			continue
		}
		next := len(lines)
		if h+1 < len(headers) {
			next = headers[h+1].Line
		}
		// Of the blank and comment lines before the next header, a
		// comment right under this table's last line is its own; one
		// after a blank line introduces the next table.
		end := next
		for end > header.Line+1 && (strings.TrimSpace(lines[end-1]) == "" || strings.HasPrefix(strings.TrimSpace(lines[end-1]), "#")) {
			end--
		}
		for end < next && strings.HasPrefix(strings.TrimSpace(lines[end]), "#") {
			end++
		}
		for i := header.Line; i < end; i++ {
			blocks[header.Key[1]] = append(blocks[header.Key[1]], i)
		}
	}
	// Blank lines between two tables of one name belong to it.
	for name, at := range blocks {
		for i := at[0]; i < at[len(at)-1]; i++ {
			if !slices.Contains(at, i) && strings.TrimSpace(lines[i]) == "" {
				blocks[name] = append(blocks[name], i)
			}
		}
		slices.Sort(blocks[name])
	}
	blockLines := func(name string) []string {
		out := strings.Split(strings.TrimRight(set[name], "\n"), "\n")
		for i := range out {
			out[i] += cr
		}
		return out
	}
	dropped := map[int]bool{}
	insert := map[int][]string{}
	var appended []string
	for _, name := range remove {
		at := blocks[name]
		for _, i := range at {
			dropped[i] = true
		}
		switch {
		case len(at) == 0:
		case at[0] > 0 && strings.TrimSpace(lines[at[0]-1]) == "":
			dropped[at[0]-1] = true
		case at[len(at)-1]+1 < len(lines) && strings.TrimSpace(lines[at[len(at)-1]+1]) == "":
			// First in the file: the blank line after it separated it.
			dropped[at[len(at)-1]+1] = true
		}
	}
	for _, name := range order {
		at := blocks[name]
		if len(at) == 0 {
			appended = append(appended, cr)
			appended = append(appended, blockLines(name)...)
			continue
		}
		for _, i := range at {
			dropped[i] = true
		}
		insert[at[0]] = blockLines(name)
	}
	var out []string
	for i, line := range lines {
		out = append(out, insert[i]...)
		if !dropped[i] {
			out = append(out, line)
		}
	}
	if len(out) == 0 && len(appended) > 0 {
		appended = appended[1:]
	}
	out = append(out, appended...)
	if len(out) == 0 {
		return nil, nil
	}
	result := strings.Join(out, "\n")
	if trailing || len(appended) > 0 {
		result += "\n"
	}
	if bom {
		result = "\xef\xbb\xbf" + result
	}
	return []byte(result), nil
}

// tomlRootKeyName is the key a root line sets, as TOML reads it. A
// dotted key such as a.b sets a nested table, so it comes back with its
// dots in a form no plain key name matches.
func tomlRootKeyName(raw string) string {
	var probe map[string]any
	md, err := toml.Decode(strings.TrimSpace(raw)+" = 0\n", &probe)
	if err != nil {
		return strings.Trim(strings.TrimSpace(raw), `"'`)
	}
	keys := md.Keys()
	if len(keys) == 0 {
		return ""
	}
	path := keys[len(keys)-1]
	if len(path) > 1 {
		return "\x00" + strings.Join(path, ".")
	}
	return path[0]
}
