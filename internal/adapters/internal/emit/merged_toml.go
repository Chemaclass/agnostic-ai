package emit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
)

type TOMLValue struct {
	Path      []string
	Value     any
	MergeList bool
}

func (s *Session) MergeTOMLFile(path string, values []TOMLValue, dryRun bool) error {
	values = slices.DeleteFunc(slices.Clone(values), func(value TOMLValue) bool { return value.MergeList && len(tomlList(value.Value)) == 0 })
	if len(values) == 0 {
		return nil
	}
	s.WatchPlannedFile(path)
	data, err := os.ReadFile(path)
	if err != nil && !IsAbsent(err) {
		return fmt.Errorf("%s: %w", path, err)
	}
	absent := IsAbsent(err)
	doc, err := parseTOMLMap(path, data)
	if err != nil {
		return err
	}
	var released [][]string
	prior := priorMergedKeys(path)
	for _, key := range prior {
		releaseTOMLKey(doc, key, false)
		released = append(released, key.Path)
	}
	var keys []MergedKey
	for _, value := range values {
		if len(value.Path) == 0 {
			return fmt.Errorf("%s: empty TOML setting path", path)
		}
		key := MergedKey{Path: slices.Clone(value.Path)}
		if value.MergeList {
			current, _ := tomlMapValue(doc, value.Path)
			list := tomlList(current)
			claimed := PriorClaimedItems(path, value.Path)
			present := make(map[string]bool, len(list))
			for _, item := range list {
				present[canonicalValueSum(item, "")] = true
			}
			for _, item := range tomlList(value.Value) {
				sum := canonicalValueSum(item, "")
				// A rule the user wrote first stays theirs, so it outlives
				// the spec that repeats it.
				if present[sum] && !slices.Contains(claimed, sum) {
					continue
				}
				if !present[sum] {
					list = append(list, item)
					present[sum] = true
				}
				if !slices.Contains(key.Items, sum) {
					key.Items = append(key.Items, sum)
				}
			}
			setTOMLMapValue(doc, value.Path, list)
			if key.Items == nil {
				continue
			}
		} else {
			setTOMLMapValue(doc, value.Path, value.Value)
			key.Sum = canonicalValueSum(value.Value, "")
		}
		if at := slices.IndexFunc(keys, func(prior MergedKey) bool { return slices.Equal(prior.Path, key.Path) }); at >= 0 && key.Items != nil && keys[at].Items != nil {
			for _, sum := range key.Items {
				if !slices.Contains(keys[at].Items, sum) {
					keys[at].Items = append(keys[at].Items, sum)
				}
			}
		} else {
			keys = append(keys, key)
		}
	}
	body, stamped := splitTOMLProvenance(data)
	provenance := absent || stamped
	if PriorMergedRecorded != nil && PriorMergedRecorded(path) {
		// Earlier versions also stamped files the user created.
		provenance = absent || PriorMergedCreated != nil && PriorMergedCreated(path)
	}
	content, err := renderTOMLMap(path, doc, provenance)
	if err != nil {
		return err
	}
	if err := s.writeMerged(path, content, keys, released, dryRun); err != nil {
		return err
	}
	s.warnDroppedTOMLComments(path, body, content, dryRun)
	return nil
}

func splitTOMLProvenance(data []byte) (body string, stamped bool) {
	text := string(data)
	first, rest, _ := strings.Cut(text, "\n")
	if strings.TrimSuffix(first, "\r") == strings.TrimSuffix(header.Line(header.FormatTOML), "\n") {
		return rest, true
	}
	return text, false
}

func (s *Session) warnDroppedTOMLComments(path, before, content string, dryRun bool) {
	if dryRun || s.IsCapturing() || !hasTOMLComment(before) {
		return
	}
	// An unmanaged path or kept edit can return successfully without a write.
	if after, err := os.ReadFile(path); err == nil && string(after) == content {
		s.Notes().warnDroppedComments(path)
	}
}

func hasTOMLComment(text string) bool {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '#':
			return true
		case '\'', '"':
			i = endTOMLString(text, i)
		}
	}
	return false
}

// TOML allows one or two literal quotes at the end of a triple-quoted string.
func endTOMLString(text string, i int) int {
	quote := text[i]
	triple := func(at int) bool { return at+2 < len(text) && text[at+1] == quote && text[at+2] == quote }
	multiline := triple(i)
	if multiline {
		i += 2
	}
	for i++; i < len(text); i++ {
		if quote == '"' && text[i] == '\\' {
			i++
			continue
		}
		if text[i] != quote {
			continue
		}
		if !multiline {
			return i
		}
		if triple(i) {
			for i+1 < len(text) && text[i+1] == quote {
				i++
			}
			return i
		}
	}
	return i
}

func parseTOMLMap(path string, data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	keepTOMLWallClock(doc)
	return doc, nil
}

// keepTOMLWallClock makes each local date, time and datetime under
// value encode as it was written. The decoder reads one into a zone at
// this machine's offset, and the encoder writes it from its UTC reading,
// so away from UTC `2024-01-02` came back as `2024-01-01` and moved
// again on every sync. Each is replaced by the instant whose UTC reading
// is that wall clock, in the same zone, which says what kind it is.
func keepTOMLWallClock(value any) any {
	switch v := value.(type) {
	case time.Time:
		switch v.Location().String() {
		case "date-local", "datetime-local", "time-local":
			year, month, day := v.Date()
			hour, minute, second := v.Clock()
			return time.Date(year, month, day, hour, minute, second, v.Nanosecond(), time.UTC).In(v.Location())
		}
	case map[string]any:
		for key, item := range v {
			v[key] = keepTOMLWallClock(item)
		}
	case []map[string]any:
		for _, item := range v {
			keepTOMLWallClock(item)
		}
	case []any:
		for i, item := range v {
			v[i] = keepTOMLWallClock(item)
		}
	}
	return value
}
func renderTOMLMap(path string, doc map[string]any, provenance bool) (string, error) {
	var out bytes.Buffer
	if err := toml.NewEncoder(&out).Encode(doc); err != nil {
		return "", fmt.Errorf("render %s: %w", path, err)
	}
	if provenance {
		return WithHeader(out.String(), FormatTOML), nil
	}
	return out.String(), nil
}
func tomlList(value any) []any {
	switch list := value.(type) {
	case []string:
		items := make([]any, len(list))
		for i, value := range list {
			items[i] = value
		}
		return items
	case []map[string]any:
		items := make([]any, len(list))
		for i, value := range list {
			items[i] = value
		}
		return items
	case []any:
		return slices.Clone(list)
	default:
		return nil
	}
}
func tomlMapValue(doc map[string]any, path []string) (any, bool) {
	var current any = doc
	for _, key := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok := object[key]
		if !ok {
			return nil, false
		}
		current = value
	}
	return current, true
}
func setTOMLMapValue(doc map[string]any, path []string, value any) {
	if len(path) == 1 {
		doc[path[0]] = value
		return
	}
	child, _ := doc[path[0]].(map[string]any)
	if child == nil {
		child = map[string]any{}
		doc[path[0]] = child
	}
	setTOMLMapValue(child, path[1:], value)
}
func deleteTOMLMapValue(doc map[string]any, path []string) {
	if len(path) == 1 {
		delete(doc, path[0])
		return
	}
	child, _ := doc[path[0]].(map[string]any)
	if child == nil {
		return
	}
	deleteTOMLMapValue(child, path[1:])
	if len(child) == 0 {
		delete(doc, path[0])
	}
}
func releaseTOMLKey(doc map[string]any, key MergedKey, force bool) bool {
	value, found := tomlMapValue(doc, key.Path)
	if !found {
		return false
	}
	if key.Items != nil {
		list := tomlList(value)
		pending := slices.Clone(key.Items)
		changed := false
		for i, l := range slices.Backward(list) {
			sum := canonicalValueSum(l, "")
			if at := slices.Index(pending, sum); at >= 0 {
				pending = slices.Delete(pending, at, at+1)
				list = slices.Delete(list, i, i+1)
				changed = true
			}
		}
		if changed {
			if len(list) == 0 {
				deleteTOMLMapValue(doc, key.Path)
			} else {
				setTOMLMapValue(doc, key.Path, list)
			}
		}
		return changed
	}
	if !force && key.Sum != "" && canonicalValueSum(value, "") != key.Sum {
		return false
	}
	deleteTOMLMapValue(doc, key.Path)
	return true
}
func (s *Session) ReleaseMergedTOML(path string, keys []MergedKey, created, force, dryRun bool) (MergedRelease, []MergedKey, error) {
	if s.skipUnmanaged(path) {
		return MergedKept, nil, nil
	}
	data, err := os.ReadFile(path)
	if IsAbsent(err) {
		return MergedUnchanged, nil, nil
	}
	if err != nil {
		return MergedKept, nil, fmt.Errorf("%s: %w", path, err)
	}
	doc, err := parseTOMLMap(path, data)
	if err != nil {
		return MergedKept, nil, nil
	}
	var edited []MergedKey
	changed := false
	for _, key := range keys {
		value, found := tomlMapValue(doc, key.Path)
		if !found {
			continue
		}
		if key.Items == nil && !force && key.Sum != "" && canonicalValueSum(value, "") != key.Sum {
			edited = append(edited, key)
			continue
		}
		changed = releaseTOMLKey(doc, key, force) || changed
	}
	if len(doc) == 0 && len(edited) == 0 && created {
		if _, err := s.remove(path, "", data, force, dryRun); err != nil {
			return MergedKept, nil, err
		}
		return MergedRemoved, nil, nil
	}
	body, stamped := splitTOMLProvenance(data)
	if changed || stamped {
		content, err := renderTOMLMap(path, doc, false)
		if err != nil {
			return MergedKept, nil, err
		}
		if err := s.WriteFile(path, content, dryRun); err != nil {
			return MergedKept, nil, err
		}
		s.warnDroppedTOMLComments(path, body, content, dryRun)
		changed = true
	}
	if len(edited) > 0 {
		return MergedEdited, edited, nil
	}
	if changed {
		return MergedStripped, nil, nil
	}
	return MergedUnchanged, nil, nil
}
func isTOMLPath(path string) bool { return strings.EqualFold(filepath.Ext(path), ".toml") }
