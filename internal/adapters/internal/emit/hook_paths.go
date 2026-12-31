package emit

import "slices"

type HookPaths struct {
	ScriptsDir          string
	ProjectRootVariable string
	// GitProjectRoot says the variable names the session folder, so a
	// project hook takes the Git root and falls back to it outside Git.
	GitProjectRoot bool            `json:"gitProjectRoot,omitempty"`
	CommandForm    HookCommandForm `json:"commandForm,omitzero"`
}

type HookCommandForm struct {
	CommandsOnly   bool               `json:"commandsOnly,omitempty"`
	SkipPrompt     bool               `json:"skipPrompt,omitempty"`
	Windows        HookWindowsCommand `json:"windows,omitempty"`
	HandlerListKey string             `json:"handlerListKey,omitempty"`
	ActionKey      string             `json:"actionKey,omitempty"`
}

type HookWindowsCommand string

const (
	HookWindowsShell           HookWindowsCommand = "shell"
	HookWindowsLiteralWithArgs HookWindowsCommand = "literal-with-args"
)

// Hook commands from existing specs can refer to these roots regardless of the emitting adapter.
var hookSourceRootVariables = []string{
	claudeProjectDir,
	"CODEBUDDY_PROJECT_DIR",
	"FACTORY_PROJECT_DIR",
	"GEMINI_PROJECT_DIR",
	"QODER_PROJECT_DIR",
	"QWEN_PROJECT_DIR",
}

func HookPathsFor(target string) HookPaths {
	return declarationsFor(target).HookPaths
}

func hookProjectRootVariables(yield func(string) bool) {
	for _, variable := range hookSourceRootVariables {
		if !yield(variable) {
			return
		}
	}
	for _, variable := range TargetDeclarations().HookRoots {
		if variable != "" && !slices.Contains(hookSourceRootVariables, variable) && !yield(variable) {
			return
		}
	}
}

func HookScriptsDir(target string) string {
	if dir := HookPathsFor(target).ScriptsDir; dir != "" {
		return dir
	}
	return "." + target + "/hooks"
}
