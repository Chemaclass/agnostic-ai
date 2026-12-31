package emit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const claudeProjectDir = "CLAUDE_PROJECT_DIR"
const gitHookRoot = "$(git rev-parse --show-toplevel)"

// gitHookRootOrFolder falls back to the folder the hook runs in when Git is
// not installed or refuses the repository.
const gitHookRootOrFolder = "$(git rev-parse --show-toplevel 2>/dev/null || pwd)"

// orHookFolder adds that fallback to a Git root. Droid mostly starts in the
// project, so the path from the Git root to the project stays out of it.
func orHookFolder(root string) string {
	project, ok := strings.CutPrefix(root, gitHookRoot)
	switch {
	case !ok:
		return root
	case project == "":
		return gitHookRootOrFolder
	}
	return `$(root=$(git rev-parse --show-toplevel 2>/dev/null) && printf %s "$root` + project + `" || pwd)`
}

type hookRootReference struct {
	start, end int
	quoted     bool
}

func hookRootReferences(command string) ([]hookRootReference, string) {
	var references []hookRootReference
	var quote byte
	for i := 0; i < len(command); i++ {
		char := command[i]
		if quote == '\'' {
			if char == '\'' {
				quote = 0
			}
			continue
		}
		if char == '\\' {
			i++
			continue
		}
		if char == '\'' && quote == 0 {
			quote = char
			continue
		}
		if char == '"' {
			if quote == 0 {
				quote = char
			} else {
				quote = 0
			}
			continue
		}
		if strings.HasPrefix(command[i:], "%"+claudeProjectDir+"%") {
			return references, "cmd root syntax cannot be translated"
		}
		if char != '$' {
			continue
		}
		rest := command[i:]
		if hookRootVariablePrefix(rest, "${#"+claudeProjectDir) || hookRootVariablePrefix(rest, "${!"+claudeProjectDir) || hookRootVariablePrefix(rest, "$env:"+claudeProjectDir) || strings.HasPrefix(rest, "${env:"+claudeProjectDir+"}") {
			return references, "length, indirect, or PowerShell root syntax cannot be translated"
		}
		var length int
		switch {
		case strings.HasPrefix(rest, "${"+claudeProjectDir):
			end := len("${" + claudeProjectDir)
			if len(rest) > end && rootVariableRune(rest[end]) {
				continue
			}
			if len(rest) <= end || rest[end] != '}' {
				return references, "parameter operators on CLAUDE_PROJECT_DIR cannot be translated"
			}
			length = end + 1
		case strings.HasPrefix(rest, "$"+claudeProjectDir):
			length = len("$" + claudeProjectDir)
			if len(rest) > length && rootVariableRune(rest[length]) {
				continue
			}
		default:
			continue
		}
		references = append(references, hookRootReference{i, i + length, quote == '"'})
		i += length - 1
	}
	if len(references) > 0 && (quote != 0 || strings.Contains(command, "$(") || strings.Contains(command, "`") || strings.Contains(command, "<<")) {
		return references, "nested shell substitutions or here-documents cannot be translated"
	}
	return references, ""
}

func hookRootVariablePrefix(command, prefix string) bool {
	return strings.HasPrefix(command, prefix) && (len(command) == len(prefix) || !rootVariableRune(command[len(prefix)]))
}

func rootVariableRune(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_'
}

// posixRootEscape and powershellRootEscape keep a project path literal
// inside a double-quoted string of the shell that runs the hook.
var (
	posixRootEscape      = strings.NewReplacer("\\", "\\\\", "$", "\\$", "`", "\\`", "\"", "\\\"")
	powershellRootEscape = strings.NewReplacer("`", "``", "$", "`$", "\"", "`\"")
)

func projectHookRoot() string {
	return (*Session)(nil).projectHookRoot()
}

func (s *Session) projectHookRoot() string {
	return s.projectHookRootEscaped(posixRootEscape)
}

func (s *Session) projectHookRootEscaped(escape *strings.Replacer) string {
	project, err := s.ProjectAbs(".")
	if err != nil {
		return ""
	}
	for root := project; ; root = filepath.Dir(root) {
		if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
			prefix, err := filepath.Rel(root, project)
			if err != nil {
				return ""
			}
			if prefix == "." {
				return gitHookRoot
			}
			return gitHookRoot + "/" + escape.Replace(filepath.ToSlash(prefix))
		}
		if filepath.Dir(root) == root {
			return ""
		}
	}
}

// ProjectHookPrefix returns the project's path below its Git worktree
// root, escaped for a POSIX double-quoted string, or "" when the project
// is that root or sits outside Git. A command that finds a project file
// from `git rev-parse --show-toplevel` adds it, so a project below the
// Git root still finds the file.
func (s *Session) ProjectHookPrefix() string {
	return strings.TrimPrefix(strings.TrimPrefix(s.projectHookRoot(), gitHookRoot), "/")
}

// RewriteHookProjectRoot translates shell-form root references; args are literal argv.
func RewriteHookProjectRoot(command, target, root string, args []string) string {
	return rewriteHookProjectRoot(command, target, func() string { return root }, args)
}

// rewriteHookProjectRoot asks for the root only when the command needs
// it: finding it reads the working folder and walks up to `.git`.
func rewriteHookProjectRoot(command, target string, projectRoot func() string, args []string) string {
	paths := HookPathsFor(target)
	nativeRoot := paths.ProjectRootVariable
	if nativeRoot == claudeProjectDir || len(args) > 0 {
		return command
	}
	references, reason := hookRootReferences(command)
	if reason != "" || len(references) == 0 {
		return command
	}
	root := ""
	if nativeRoot == "" || paths.GitProjectRoot {
		root = projectRoot()
	}
	if paths.GitProjectRoot {
		root = orHookFolder(root)
	}
	if root == "" && nativeRoot != "" {
		root = "${" + nativeRoot + "}"
	}
	if root == "" {
		return command
	}
	var out strings.Builder
	previous := 0
	for _, ref := range references {
		out.WriteString(command[previous:ref.start])
		if ref.quoted {
			out.WriteString(root)
		} else {
			out.WriteString("\"" + root + "\"")
		}
		previous = ref.end
	}
	out.WriteString(command[previous:])
	return out.String()
}

// ReportHookProjectRoot names references the target cannot safely expand.
func (notes *Notes) ReportHookProjectRoot(target string, hooks []spec.Entry, mode string, userLevel bool) error {
	return notes.reportHookProjectRoot(target, hooks, mode, userLevel, projectHookRoot)
}

func (notes *Notes) reportHookProjectRoot(target string, hooks []spec.Entry, mode string, userLevel bool, projectRoot func() string) error {
	if mode == OnUnsupportedSilent || target == "claude" {
		return nil
	}
	paths := HookPathsFor(target)
	nativeRoot := paths.ProjectRootVariable
	root := sync.OnceValue(projectRoot)
	if userLevel {
		root = func() string { return gitHookRoot }
	}
	for _, hook := range hooks {
		metadata := []map[string]any{DiscardNotes.ResolveMeta(hook.Meta, target)}
		if !userLevel {
			if handlers, exists := paths.CommandForm.nativeHandlers(hook, target); exists {
				metadata = handlers
			}
		}
		for _, meta := range metadata {
			if windows, _ := meta["commandWindows"].(string); windows != "" {
				refs, reason := hookRootReferences(windows)
				translated := func() bool { return target == "codex" && !userLevel && reason == "" && root() != "" }
				if (len(refs) > 0 || reason != "") && !translated() {
					if err := notes.reportHookRoot(target, hook, mode, "commandWindows", "Windows root references require a target-specific project root"); err != nil {
						return err
					}
				}
			}
			args := StringSlice(meta["args"])
			commands := HookCommands(meta["command"])
			if target == "qwen" && len(args) > 0 && !hook.WrapsCommand(target) && bracedRootOnly(append(slices.Clone(commands), args...)) {
				continue
			}
			for _, arg := range args {
				refs, reason := hookRootReferences(arg)
				if len(refs) > 0 || reason != "" {
					commands = append(commands, "$"+claudeProjectDir)
					break
				}
			}
			for _, command := range commands {
				references, reason := hookRootReferences(command)
				if len(references) == 0 && reason == "" {
					continue
				}
				switch {
				case len(args) > 0:
					reason = "exec-form root placeholders are not expanded by this target"
				case nativeRoot == claudeProjectDir:
					continue
				case reason != "":
				case !hookPOSIXShell(meta):
					reason = "a POSIX shell is required to translate the root reference"
				case nativeRoot == "" && root() == "":
					reason = "the project has no Git worktree root to resolve at runtime"
				default:
					continue
				}
				if err := notes.reportHookRoot(target, hook, mode, "command", reason); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// bracedRootOnly reports that every root reference is ${CLAUDE_PROJECT_DIR},
// which Qwen Code's exec form replaces in command and args as plain text.
func bracedRootOnly(values []string) bool {
	return !slices.ContainsFunc(values, func(value string) bool {
		return strings.Contains(strings.ReplaceAll(value, "${"+claudeProjectDir+"}", ""), claudeProjectDir)
	})
}

func hookPOSIXShell(meta map[string]any) bool {
	shell, _ := meta["shell"].(string)
	return shell == "" || shell == "bash" || shell == "sh" || shell == "zsh"
}

func (notes *Notes) reportHookRoot(target string, hook spec.Entry, mode, field, reason string) error {
	location := hook.Path
	if location == "" {
		location = hook.Name
	}
	message := fmt.Sprintf("%s: %s hook %q uses %s in %s; %s; use a target-specific command or target: claude", location, target, hook.Name, claudeProjectDir, field, reason)
	if mode == OnUnsupportedError {
		return fmt.Errorf("%s", message)
	}
	notes.FieldNoOp(target, spec.KindHook, claudeProjectDir, 1, message)
	return nil
}

func hookRootMeta(target string, metadata []map[string]any) map[string]any {
	if len(metadata) == 0 {
		return nil
	}
	return DiscardNotes.ResolveMeta(metadata[0], target)
}

func RewriteHookRoot(command, target string, metadata ...map[string]any) string {
	return (*Session)(nil).RewriteHookRoot(command, target, metadata...)
}

func (s *Session) RewriteHookRoot(command, target string, metadata ...map[string]any) string {
	meta := hookRootMeta(target, metadata)
	if !hookPOSIXShell(meta) {
		return command
	}
	return rewriteHookProjectRoot(command, target, s.projectHookRoot, StringSlice(meta["args"]))
}

// RewriteWindowsHookRoot translates root references in Codex's
// commandWindows, which PowerShell runs. `$(...)` is a subexpression there
// too, so the root resolves as in the POSIX command.
func (s *Session) RewriteWindowsHookRoot(command, target string) string {
	return rewriteHookProjectRoot(command, target, func() string { return s.projectHookRootEscaped(powershellRootEscape) }, nil)
}

func RewriteUserHookRoot(command, target string, metadata ...map[string]any) string {
	meta := hookRootMeta(target, metadata)
	if !hookPOSIXShell(meta) {
		return command
	}
	root := gitHookRoot
	if HookPathsFor(target).GitProjectRoot {
		// A user-level hook also runs outside Git.
		root = ""
	}
	return RewriteHookProjectRoot(command, target, root, StringSlice(meta["args"]))
}
