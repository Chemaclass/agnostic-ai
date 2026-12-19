package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/crush"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type crushHookEntry struct {
	Name    string       `json:"name"`
	Matcher string       `json:"matcher"`
	Command string       `json:"command"`
	Timeout int          `json:"timeout"`
	OnError crushOnError `json:"on_error,omitempty"`
}

// crushOnError reads any JSON value without failing the import; a value
// that is not a string keeps its raw text behind a NUL byte.
type crushOnError string

func (v *crushOnError) UnmarshalJSON(raw []byte) error {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = "\x00" + string(raw)
	}
	*v = crushOnError(text)
	return nil
}

func (im Importer) importCrushHooks(root, dstDir string) (int, error) {
	src := filepath.Join(root, CrushMCPFile)
	doc, found, err := readNativeJSONWithImporter[struct {
		Hooks map[string][]crushHookEntry `json:"hooks"`
	}](im, src, false)
	if err != nil || !found {
		return 0, err
	}

	names := map[string]int{}
	for rawEvent, hooks := range doc.Hooks {
		event := crush.CanonicalHookEvent(rawEvent)
		if event == "" {
			continue
		}
		for _, h := range hooks {
			if h.Matcher != "" && !crush.HookAcceptsMatcher(event) {
				return 0, fmt.Errorf("parse %s: %s does not accept a matcher; remove matcher or use a tool event", src, event)
			}
			if name := strings.TrimSpace(h.Name); name != "" && h.Command != "" {
				names[name]++
			}
		}
	}
	count := 0
	for _, rawEvent := range sortedHookEvents(doc.Hooks) {
		event := crush.CanonicalHookEvent(rawEvent)
		if event == "" {
			continue
		}
		for _, h := range doc.Hooks[rawEvent] {
			h.Command = adapters.StripHookTargetExport(h.Command, "crush")
			if h.Command == "" {
				continue
			}
			h.Name = strings.TrimSpace(h.Name)
			if h.OnError != "" && event == "PreToolUse" && h.OnError != "allow" && h.OnError != "deny" {
				label := h.Name
				if label == "" {
					label = h.Command
				}
				im.output().Summaryf("  ! skipped on_error %s on crush hook %q: Crush reads allow or deny\n", strings.TrimPrefix(string(h.OnError), "\x00"), label)
			}
			if event != "PreToolUse" || h.OnError != "allow" && h.OnError != "deny" {
				h.OnError = ""
			}
			name := h.Name
			fileName := HookSpecName(event, h.Matcher, []string{h.Command})
			safeName := spec.ValidateName(spec.KindHook, name) == nil
			if !im.matchingCrushHook(filepath.Join(dstDir, fileName+".yaml"), event, h) {
				nameAvailable := false
				local := im.GuardScope().Local
				personalName := local != nil && local.names[spec.KindHook][name]
				if safeName && !personalName {
					_, err := os.Stat(filepath.Join(dstDir, name+".yaml"))
					nameAvailable = errors.Is(err, fs.ErrNotExist)
				}
				if safeName && !personalName && (names[name] == 1 && nameAvailable || im.matchingCrushHook(filepath.Join(dstDir, name+".yaml"), event, h)) {
					fileName = name
				} else if _, err := os.Stat(filepath.Join(dstDir, fileName+".yaml")); err == nil {
					identity, err := json.Marshal(h)
					if err != nil {
						return count, fmt.Errorf("encode crush hook identity: %w", err)
					}
					fileName = HookSpecName(event, h.Matcher, []string{string(identity)})
				}
			}
			path := filepath.Join(dstDir, fileName+".yaml")
			if _, err := os.Stat(path); err == nil {
				if !im.matchingCrushHook(path, event, h) {
					return count, fmt.Errorf("%s: native hook identity conflicts with an existing spec; rename the native hook", path)
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return count, fmt.Errorf("%s: %w", path, err)
			}
			docMap := map[string]any{
				"event":   event,
				"command": h.Command,
				"target":  "crush",
			}
			if name == "" {
				docMap["x-crush"] = map[string]any{"name": ""}
			} else {
				docMap["name"] = name
				if fileName != name && (safeName || names[name] > 1) {
					docMap["name"] = fileName
					docMap["x-crush"] = map[string]any{"name": name}
				}
			}
			if h.Matcher != "" {
				docMap["matcher"] = h.Matcher
			}
			if h.Timeout != 0 {
				docMap["timeout"] = h.Timeout
			}
			if h.OnError != "" {
				native, _ := docMap["x-crush"].(map[string]any)
				if native == nil {
					native = map[string]any{}
				}
				native["on_error"] = string(h.OnError)
				docMap["x-crush"] = native
			}
			if err := im.WriteHookSpecFile(dstDir, fileName, docMap); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

func (im Importer) matchingCrushHook(path, event string, hook crushHookEntry) bool {
	raw, err := im.readRegular(path)
	if err != nil {
		return false
	}
	entry, err := spec.ParseYAMLBytes(spec.KindHook, raw)
	if err != nil || !entry.EmitsTo("crush") {
		return false
	}
	native, reason := entry.NativeHook("crush")
	if reason != "" {
		return false
	}
	declared := writtenHookKeys(adapters.DiscardNotes.TargetHook("crush", native).Meta)
	for _, prior := range renderedCrushHooks(native)[event] {
		if prior.Name == strings.TrimSpace(hook.Name) && prior.Timeout == hook.Timeout &&
			prior.Matcher == hook.Matcher && prior.OnError == hook.OnError && (adapters.StripHookTargetExport(prior.Command, "crush") == hook.Command ||
			slices.Contains(declared, hookCommandKey(hook.Command))) {
			return true
		}
	}
	return false
}

func crushHookOwnershipKeys(native spec.Entry, keys []string) []string {
	for _, hooks := range renderedCrushHooks(native) {
		if len(hooks) == 0 {
			continue
		}
		identity := fmt.Sprintf("crush\x00%q\x00%d\x00", hooks[0].Name, hooks[0].Timeout)
		owned := make([]string, len(keys))
		for i, key := range keys {
			owned[i] = identity + key
		}
		return owned
	}
	return nil
}

func renderedCrushHooks(native spec.Entry) map[string][]crushHookEntry {
	notes := adapters.DiscardNotes
	body, err := crush.HookDoc(adapters.DiscardNotes.TargetHook("crush", native), notes)
	if err != nil {
		return nil
	}
	var doc struct {
		Hooks map[string][]crushHookEntry `json:"hooks"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	return doc.Hooks
}
