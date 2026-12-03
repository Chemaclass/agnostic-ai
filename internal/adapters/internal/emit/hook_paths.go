package emit

import "slices"

type HookPaths struct {
	ScriptsDir          string
	ProjectRootVariable string
}

var declaredHookPaths = map[string]HookPaths{}

// Hook commands from existing specs can refer to these roots regardless of the emitting adapter.
var hookSourceRootVariables = []string{
	claudeProjectDir,
	"CODEBUDDY_PROJECT_DIR",
	"FACTORY_PROJECT_DIR",
	"GEMINI_PROJECT_DIR",
	"QODER_PROJECT_DIR",
	"QWEN_PROJECT_DIR",
}

// DeclareHookPaths also makes an adapter's paths available when it is used directly.
func DeclareHookPaths(target string, paths HookPaths) HookPaths {
	declaredHookPaths[target] = paths
	return paths
}

var HookPathsFor = func(target string) HookPaths { return declaredHookPaths[target] }
var AdapterHookRoots = func(yield func(string) bool) {
	for _, paths := range declaredHookPaths {
		if !yield(paths.ProjectRootVariable) {
			return
		}
	}
}

func hookProjectRootVariables(yield func(string) bool) {
	for _, variable := range hookSourceRootVariables {
		if !yield(variable) {
			return
		}
	}
	AdapterHookRoots(func(variable string) bool {
		return variable == "" || slices.Contains(hookSourceRootVariables, variable) || yield(variable)
	})
}

func HookScriptsDir(target string) string {
	if dir := HookPathsFor(target).ScriptsDir; dir != "" {
		return dir
	}
	return "." + target + "/hooks"
}
