package approvals

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/permrule"
)

// protectedRule asks for a call that names a path the project's settings
// specs protect, or a folder that holds one. A shell command, or a tool
// the gate does not read, may read or write any path it names, so any
// such path asks. Read and search tools only read, so they never do.
func (g *gate) protectedRule(r Request) string {
	if len(g.protected) == 0 {
		return ""
	}
	switch editField := permrule.EditField(r.Call); {
	case shellCalls[r.Call]:
		return g.shellRule(r.Input)
	case editField != "":
		file, _ := r.Input[editField].(string)
		return g.targetRule(file)
	case patchCalls[r.Call]:
		ops, _ := patchOps(r.Input)
		for _, op := range ops {
			for _, file := range []string{op.Path, op.MoveTo} {
				if file == "" {
					continue
				}
				if rule := g.targetRule(file); rule != "" {
					return rule
				}
			}
		}
		return ""
	case readCalls[r.Call]:
		return ""
	}
	// A command another tool runs is read as a shell command, so "rm -rf ."
	// still names the project folder.
	for _, key := range []string{"command", "cmd", "script"} {
		switch value := r.Input[key].(type) {
		case string, []any:
			if rule := g.shellRule(map[string]any{"command": value}); rule != "" {
				return rule
			}
		}
	}
	texts := inputPaths(r.Input)
	if len(texts) > maxInputPaths {
		return RuleInput
	}
	for _, text := range texts {
		for _, form := range pathForms(fileLink(text.text)) {
			abs, ok := g.path(form, g.cwd)
			if !ok {
				continue
			}
			// A word of prose such as "a / b" or "the repo at ." names no
			// folder to act on, so only a whole value counts as a folder
			// above a protected path.
			if text.whole && g.guards(abs) || !text.whole && g.covers(abs) {
				return RuleProtectedPath
			}
		}
	}
	return ""
}

// maxInputPaths caps the words of a tool input the gate checks as paths;
// a larger input asks.
const maxInputPaths = 20000

// targetRule asks for an edit of a protected path, or of a path the gate
// cannot read.
func (g *gate) targetRule(p string) string {
	abs, ok := g.path(p, g.cwd)
	if !ok {
		return RuleInput
	}
	if g.guards(abs) {
		return RuleProtectedPath
	}
	return ""
}

// inputPaths are the strings of a tool input that may name a path, at
// any depth: each string with no line break, and each word of every
// string with its quotes and brackets trimmed.
func inputPaths(input map[string]any) []inputPath {
	var out []inputPath
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case string:
			if v != "" && !strings.ContainsAny(v, "\n\r") {
				out = append(out, inputPath{text: v, whole: true})
			}
			for _, word := range strings.Fields(v) {
				word = strings.Trim(word, "'\"`()[]{}<>,;")
				if trimmed := strings.TrimRight(word, ".:!?"); strings.Trim(trimmed, ".") != "" {
					word = trimmed
				}
				if word != "" && word != v {
					out = append(out, inputPath{text: word})
				}
			}
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(input)
	return out
}

// fileLink is text without a file:// or file://localhost prefix, as a
// path. Any other text is returned as it is.
func fileLink(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.HasPrefix(lower, "file://localhost/"):
		return text[len("file://localhost"):]
	case strings.HasPrefix(lower, "file://"):
		return text[len("file://"):]
	}
	return text
}

// inputPath is a string of a tool input that may name a path; whole is
// set when it is a full value rather than a word inside one.
type inputPath struct {
	text  string
	whole bool
}

// covers reports whether abs, as written or with links resolved, is a
// protected path, sits under one, or is a folder a protected path starts
// with, inside the project.
func (g *gate) covers(abs string) bool {
	paths := []string{abs}
	if g.policy.Resolve != nil {
		if real := filepath.Clean(g.policy.Resolve(abs)); real != abs {
			paths = append(paths, real)
		}
	}
	for _, p := range paths {
		for _, root := range g.roots {
			if p == root || !underFold(p, root) {
				continue
			}
			rel, err := filepath.Rel(strings.ToLower(root), strings.ToLower(p))
			if err == nil && g.protectedRel(filepath.ToSlash(rel)) {
				return true
			}
		}
	}
	return false
}

// guards reports whether abs is a protected path, sits under one, or is
// a folder that holds one: the project root, a folder above it, or a
// folder a protected path starts with. Each is read as written and with
// links resolved, and with case ignored, as macOS and Windows disks
// ignore it.
func (g *gate) guards(abs string) bool {
	paths := []string{abs}
	if g.policy.Resolve != nil {
		if real := filepath.Clean(g.policy.Resolve(abs)); real != abs {
			paths = append(paths, real)
		}
	}
	for _, p := range paths {
		for _, root := range g.roots {
			if underFold(root, p) {
				return true
			}
			if !underFold(p, root) {
				continue
			}
			rel, err := filepath.Rel(strings.ToLower(root), strings.ToLower(p))
			if err != nil {
				continue
			}
			if g.protectedRel(filepath.ToSlash(rel)) {
				return true
			}
		}
	}
	return false
}

// protectedRel reports a project-relative path that a protected path
// covers, or that a protected path starts with.
func (g *gate) protectedRel(rel string) bool {
	candidates := []string{rel}
	for dir := rel; strings.Contains(dir, "/"); {
		dir = dir[:strings.LastIndex(dir, "/")]
		candidates = append(candidates, dir)
	}
	// The patterns are compiled once per request, unlike
	// spec.ProtectGroup.Match, since a tool input may name thousands of
	// paths.
	for _, re := range g.protected {
		if slices.ContainsFunc(candidates, re.MatchString) {
			return true
		}
	}
	prefix := rel + "/"
	for _, group := range g.policy.Protected {
		for _, p := range group.Paths {
			if strings.HasPrefix(strings.ToLower(p), prefix) {
				return true
			}
		}
	}
	return false
}

// underFold is under with case ignored.
func underFold(p, dir string) bool {
	return under(strings.ToLower(p), strings.ToLower(dir))
}

// ResolveLinks returns p with the symbolic links of its longest
// existing prefix resolved; the rest, which does not exist yet, is kept
// as written. A dangling link is followed to where it points. It is the
// Resolve a hook passes in a Policy.
func ResolveLinks(p string) string {
	return resolveLinks(filepath.Clean(p), 0)
}

// maxLinkHops bounds a chain of dangling links; past it the path is
// read as the file system root, which holds every project.
const maxLinkHops = 40

func resolveLinks(p string, hops int) string {
	if hops > maxLinkHops {
		return string(filepath.Separator)
	}
	var rest []string
	for dir := p; ; {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(append([]string{real}, rest...)...)
		}
		if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(dir)
			if err != nil {
				return string(filepath.Separator)
			}
			if !filepath.IsAbs(target) {
				// The target is relative to where the link really is,
				// which a linked folder above it can move.
				parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
				if err != nil {
					return string(filepath.Separator)
				}
				target = filepath.Join(parent, target)
			}
			return resolveLinks(filepath.Join(append([]string{target}, rest...)...), hops+1)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
		dir = parent
	}
}

// pathForms are the parts of a shell word that may name a path: the
// word, its value after the first =, each part between : or , and, for
// a short option, the value glued to it, as in -ofile.
func pathForms(text string) []string {
	forms := []string{text}
	add := func(form string) {
		if form != "" && form != text {
			forms = append(forms, form)
		}
	}
	if _, value, ok := strings.Cut(text, "="); ok {
		add(value)
	}
	if strings.ContainsAny(text, ":,") {
		for part := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ':' || r == ',' || r == '=' }) {
			add(part)
		}
	}
	if len(text) > 2 && text[0] == '-' && text[1] != '-' {
		add(text[2:])
	}
	return forms
}

// runsText reports a word that a shell runs as a command, as in bash -c
// or eval, when it holds more than one word.
func runsText(text string) bool {
	return strings.ContainsFunc(text, unicode.IsSpace) || strings.ContainsAny(text, ";&|<>")
}
