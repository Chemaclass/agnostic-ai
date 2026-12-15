package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/openhands"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (p *userPlan) planOpenhandsSDKHooks(path string, target userHookTarget, entries []spec.Entry) error {
	const name = "openhands"
	old, next := p.old, &p.next
	previous, containers := old.Hooks[name], old.HookContainers[name]
	if moved := old.HookPaths[name]; moved != "" && moved != path {
		if aliasedUserFile(moved, path) {
			path = moved
		} else {
			merge, err := mergeUserHooks(moved, name, target, nil, previous, map[string][]any{}, containers, false, p.warn)
			if err := p.placeOpenhandsSDKHooks(moved, merge, err); err != nil {
				return err
			}
			previous, containers = nil, nil
		}
	}
	merge, err := mergeUserHooks(path, name, target, entries, previous, next.Hooks[name], containers, false, p.warn)
	if err := p.placeOpenhandsSDKHooks(path, merge, err); err != nil {
		return err
	}
	delete(next.HookPaths, name)
	delete(next.HookContainers, name)
	if len(next.Hooks[name]) > 0 || len(merge.created) > 0 {
		next.HookPaths[name] = path
	}
	if len(merge.created) > 0 {
		if next.HookContainers == nil {
			next.HookContainers = map[string][]string{}
		}
		next.HookContainers[name] = merge.created
	}
	return nil
}

func (p *userPlan) placeOpenhandsSDKHooks(path string, merge userHooksMerge, err error) error {
	unchanged := errors.Is(err, errUserFileUnchanged)
	if err != nil && !unchanged {
		return err
	}
	if !unchanged && merge.data == nil {
		p.next.Files = removePaths(p.next.Files, []string{path})
		if merge.read != nil && !merge.read.absent {
			p.guardRemoval(path, merge.read)
		}
		return nil
	}
	if slices.Contains(merge.created, "<file>") || slices.Contains(p.old.Created, path) {
		p.next.Files = append(p.next.Files, path)
		p.next.Created = append(p.next.Created, path)
	}
	if unchanged {
		return nil
	}
	placed, err := p.place(path, merge.data, 0o600)
	if placed {
		p.writes[p.seen[path]].planned = merge.read
	}
	return err
}

func openhandsSDKUserRoot(home string, getenv func(string) string) string {
	root := getenv("OH_PERSISTENCE_DIR")
	switch {
	case root == "":
		root = filepath.Join(home, ".openhands")
	case root == "~":
		root = home
	case strings.HasPrefix(root, "~/"):
		root = filepath.Join(home, root[2:])
	}
	if filepath.IsAbs(root) {
		return config.ResolveSourceExisting(filepath.Clean(root))
	}
	return root
}

var openhandsUserHookSnakeCase = map[string]string{
	"PreToolUse": "pre_tool_use", "PostToolUse": "post_tool_use",
	"UserPromptSubmit": "user_prompt_submit", "Stop": "stop",
	"SessionStart": "session_start", "SessionEnd": "session_end",
}

func openhandsUserHookSkipReason(entry spec.Entry, event string) string {
	if _, model, _ := openhands.ModelHookFromMeta(entry.Meta); model {
		return "openhands: user sync writes command hooks. Write SDK model hooks in the project or manage them in the native user file"
	}
	if _, known := openhandsUserHookSnakeCase[importer.PascalHookEvent(event)]; !known {
		return fmt.Sprintf("openhands: user sync skips hook event %q, which the SDK does not read", event)
	}
	return ""
}

func (p *userPlan) openhandsUserHooks(hooks []spec.Entry) []spec.Entry {
	return slices.DeleteFunc(slices.Clone(hooks), func(entry spec.Entry) bool {
		event, _ := entry.Meta["event"].(string)
		if event == "" {
			return true
		}
		reason := openhandsUserHookSkipReason(entry, event)
		if reason != "" {
			p.notes.NoteTargetText("openhands", spec.KindHook, 1, reason)
		}
		return reason != ""
	})
}

func (f *userHooksFile) plannedOpenhandsUserHooks(entry spec.Entry, event string, fromSpec bool) ([]plannedUserHook, error) {
	canonical := importer.PascalHookEvent(event)
	snake := openhandsUserHookSnakeCase[canonical]
	_, hasSnake := f.hooks[snake]
	_, hasCanonical := f.hooks[canonical]
	// Stop has distinct native and PascalCase keys, like the longer names.
	if hasSnake && hasCanonical {
		return nil, fmt.Errorf("%s: OpenHands hook events %q and %q are aliases. Keep one spelling", f.path, snake, canonical)
	}
	key := canonical
	if hasSnake || f.flat && !hasCanonical {
		key = snake
	}
	groups, err := openhands.UserHookGroups(entry, filepath.ToSlash(f.target.scriptsDir))
	if err != nil {
		return nil, fmt.Errorf("render %s hooks: %w", f.path, err)
	}
	var planned []plannedUserHook
	for _, item := range groups[event] {
		f.target.show(fromSpec, entry, item)
		planned = append(planned, plannedUserHook{event: key, item: item, plain: item, spec: fromSpec})
	}
	return planned, nil
}
