package ellipsis

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	fileKind    = "code_review"
	defaultName = "code-review"
)

var (
	harnessTypes = []string{"claude_code", "codex", "antigravity"}
	// legacyEngines are the session blocks of the earlier review file. The
	// schema no longer lists them, so a spec that sets one stops the file.
	legacyEngines = []string{"claude_code", "codex", "gemini"}
	// settingsKeys are the x-ellipsis keys that map to a block of the
	// file. Ellipsis fails a sync on an unknown field, so any other key
	// stops the file here instead of there.
	settingsKeys = []string{"ellipsis", "pull_requests", "reviewer", "combine", "recheck", "output", "budget", "environment"}
	// headerKeys are the keys of the file's `ellipsis` block.
	headerKeys = []string{"kind", "name", "description", "enabled", "metadata"}
)

// reviewConfig is the x-ellipsis block after validation.
type reviewConfig struct {
	name         string
	header       map[string]any
	pullRequests map[string]any
	reviewer     map[string]any
	combine      map[string]any
	recheck      map[string]any
	output       map[string]any
	budget       map[string]any
}

// readFile validates the `x-ellipsis` block merged across settings specs.
// Every problem is returned, so one sync names all of them. environment
// is the selected environment the reviewer must run in, "" for none.
func readFile(settings []spec.Entry, environment string) (*reviewConfig, []string) {
	x := emit.SettingsCustomKeys(settings, target)
	var problems []string
	for _, key := range sortedKeys(x) {
		if !contains(settingsKeys, key) {
			problems = append(problems, fmt.Sprintf("x-ellipsis.%s is not a key of an Ellipsis review file (use %s)", key, strings.Join(settingsKeys, ", ")))
		}
	}
	file := &reviewConfig{name: defaultName}
	problems = append(problems, file.readHeader(x)...)
	file.pullRequests, problems = optionalBlock(x, "pull_requests", problems)
	file.combine, problems = optionalBlock(x, "combine", problems)
	file.recheck, problems = optionalBlock(x, "recheck", problems)
	for _, block := range []struct {
		key    string
		fields map[string]any
	}{{"combine", file.combine}, {"recheck", file.recheck}} {
		if block.fields != nil {
			problems = append(problems, checkHarness("x-ellipsis."+block.key, block.fields)...)
		}
	}
	file.output, problems = optionalBlock(x, "output", problems)
	file.budget, problems = optionalBlock(x, "budget", problems)
	problems = append(problems, file.readReviewer(x, environment)...)
	if len(problems) > 0 {
		return nil, problems
	}
	return file, nil
}

func (f *reviewConfig) readHeader(x map[string]any) []string {
	raw, held := x["ellipsis"]
	if !held {
		return nil
	}
	block, ok := raw.(map[string]any)
	if !ok {
		return []string{"x-ellipsis.ellipsis must be a mapping"}
	}
	var problems []string
	f.header = map[string]any{}
	for _, key := range sortedKeys(block) {
		if key != "kind" && key != "name" {
			f.header[key] = block[key]
		}
		switch key {
		case "kind":
			if block[key] != fileKind {
				problems = append(problems, "x-ellipsis.ellipsis.kind must be "+fileKind+", the only kind this file holds")
			}
		case "name":
			if name, ok := block[key].(string); ok && name != "" {
				f.name = name
			} else {
				problems = append(problems, "x-ellipsis.ellipsis.name must be a non-empty string")
			}
		case "description":
			if _, ok := block[key].(string); !ok {
				problems = append(problems, "x-ellipsis.ellipsis.description must be a string")
			}
		case "enabled":
			if _, ok := block[key].(bool); !ok {
				problems = append(problems, "x-ellipsis.ellipsis.enabled must be a boolean")
			}
		case "metadata":
			if _, ok := block[key].(map[string]any); !ok {
				problems = append(problems, "x-ellipsis.ellipsis.metadata must be a mapping")
			}
		default:
			problems = append(problems, fmt.Sprintf("x-ellipsis.ellipsis.%s is not an Ellipsis key (use %s)", key, strings.Join(headerKeys, ", ")))
		}
	}
	return problems
}

func optionalBlock(x map[string]any, key string, problems []string) (map[string]any, []string) {
	raw, held := x[key]
	if !held {
		return nil, problems
	}
	block, ok := raw.(map[string]any)
	if !ok {
		return nil, append(problems, fmt.Sprintf("x-ellipsis.%s must be a mapping", key))
	}
	return block, problems
}

// readReviewer checks the one reviewer. Ellipsis requires its name and
// harness, and the prompt belongs to the review specs, so a prompt here
// would leave two sources for one field.
func (f *reviewConfig) readReviewer(x map[string]any, environment string) []string {
	raw, held := x["reviewer"]
	if !held {
		return []string{"x-ellipsis.reviewer is not set: add a settings spec whose x-ellipsis.reviewer names the reviewer and its harness (harness: {type: claude_code, codex, or antigravity, model: ...})"}
	}
	reviewer, ok := raw.(map[string]any)
	if !ok {
		return []string{"x-ellipsis.reviewer must be a mapping"}
	}
	f.reviewer = reviewer
	var problems []string
	if named, ok := reviewer["environment"]; ok && named == nil {
		f.keepBasicSandbox()
	} else if environment != "" {
		problems = append(problems, f.linkEnvironment(environment)...)
	}
	if name, ok := reviewer["name"].(string); !ok || name == "" {
		problems = append(problems, "x-ellipsis.reviewer.name is not set")
	}
	if _, ok := reviewer["prompt"]; ok {
		problems = append(problems, "x-ellipsis.reviewer.prompt is set, but the prompt comes from the review specs; remove it")
	}
	return append(problems, checkHarness("x-ellipsis.reviewer", reviewer)...)
}

// checkHarness validates the harness of a reviewer, combine, or recheck
// block. Keys under it, such as effort, pass through as the vendor
// documents them for each harness type. A block in the earlier shape is
// refused with the new shape named, not converted: its keys moved
// differently per engine, and a guess could write a file Ellipsis rejects.
func checkHarness(path string, block map[string]any) []string {
	var problems []string
	for _, engine := range legacyEngines {
		if _, ok := block[engine]; !ok {
			continue
		}
		hint := engine
		if engine == "gemini" {
			hint = "antigravity"
		}
		problems = append(problems, fmt.Sprintf("%s.%s is the earlier review file shape, which Ellipsis no longer documents: use harness: {type: %s, model: ...} and move any prompt out of it (the reviewer prompt comes from the review specs, a combine or recheck prompt sits beside harness)", path, engine, hint))
	}
	raw, held := block["harness"]
	if !held {
		if len(problems) == 0 {
			problems = append(problems, fmt.Sprintf("%s.harness is not set: add harness: {type: %s, model: ...}", path, strings.Join(harnessTypes, ", ")))
		}
		return problems
	}
	harness, ok := raw.(map[string]any)
	if !ok {
		return append(problems, path+".harness must be a mapping with a type and a model")
	}
	switch kind, _ := harness["type"].(string); {
	case slices.Contains(harnessTypes, kind):
	case kind == "gemini":
		problems = append(problems, path+".harness.type gemini is now antigravity")
	default:
		problems = append(problems, fmt.Sprintf("%s.harness.type must be one of %s", path, strings.Join(harnessTypes, ", ")))
	}
	if model, ok := harness["model"].(string); !ok || model == "" {
		problems = append(problems, path+".harness.model is not set")
	}
	return problems
}

// linkEnvironment points the reviewer at the selected environment. A
// reviewer that names another one is a conflict, not a choice made here.
func (f *reviewConfig) linkEnvironment(environment string) []string {
	if named, ok := f.reviewer["environment"]; ok && named != environment {
		return []string{fmt.Sprintf("x-ellipsis.reviewer.environment is %v, but x-ellipsis.environment.name is %s: keep one, or remove the reviewer key so the review follows the selection", named, environment)}
	}
	linked := maps.Clone(f.reviewer)
	linked["environment"] = environment
	f.reviewer = linked
	return nil
}

// keepBasicSandbox drops a null reviewer environment. Ellipsis runs a
// reviewer without one in its basic sandbox, and import writes the null so
// a selected environment does not take that reviewer over.
func (f *reviewConfig) keepBasicSandbox() {
	kept := maps.Clone(f.reviewer)
	delete(kept, "environment")
	f.reviewer = kept
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}
