package approvals

import (
	"slices"
	"strings"
)

// shellRule asks for a shell command that names a protected path,
// something under one, or a folder inside the project that holds one, in
// any word, redirection or assignment, read from the session folder and
// from every folder the command may move to. The project folder and the
// folders above it do not count. A command the gate cannot read word for
// word asks only when its text holds the literal text of a protected
// path.
func (g *gate) shellRule(input map[string]any) string {
	paths, ok := g.shellPaths(input)
	if !ok {
		if g.holdsLiteral(shellRaw(input), g.protectedLiterals()) {
			return RuleShellSyntax
		}
		return ""
	}
	if slices.ContainsFunc(paths, g.covers) {
		return RuleProtectedPath
	}
	return ""
}

// shellPaths are the paths a shell call names, made absolute from the
// session folder and from every folder the command may move to. ok is
// false when the gate cannot read the command word for word.
func (g *gate) shellPaths(input map[string]any) ([]string, bool) {
	command, _ := shellCommand(input)
	var commands []simpleCommand
	if command.argv != nil {
		c := simpleCommand{}
		for _, word := range command.argv {
			c.words = append(c.words, shellWord{text: word})
		}
		commands = []simpleCommand{c}
	} else {
		var err error
		if commands, err = parseShell(command.text); err != nil {
			return nil, false
		}
	}
	cwds := []string{g.cwd}
	var named []shellWord
	// Any other field may name a path, and one such as workdir or
	// directory names the folder the command runs in.
	for key, value := range input {
		if key == "command" || key == "cmd" {
			continue
		}
		if text, ok := value.(string); ok && text != "" {
			named = append(named, shellWord{text: text})
			if abs, ok := g.path(text, g.cwd); ok && folderKey(key) {
				cwds = append(cwds, abs)
			}
		}
	}
	words, ok := g.shellWords(commands, 0)
	if !ok {
		return nil, false
	}
	named = append(named, words...)
	for _, w := range named {
		if w.tilde && w.text != "~" && !strings.HasPrefix(w.text, "~/") {
			return nil, false
		}
		if w.cwd {
			if abs, ok := g.path(w.text, g.cwd); ok {
				cwds = append(cwds, abs)
			}
		}
	}
	var paths []string
	for _, w := range named {
		for _, form := range pathForms(w.text) {
			for _, cwd := range cwds {
				if abs, ok := g.shellPath(form, cwd); ok && !slices.Contains(paths, abs) {
					paths = append(paths, abs)
				}
			}
		}
	}
	return paths, true
}

// shellRaw is the text of a shell call and of its other string fields,
// for a command the gate cannot read.
func shellRaw(input map[string]any) string {
	var parts []string
	for _, value := range input {
		switch v := value.(type) {
		case string:
			parts = append(parts, v)
		case []any:
			for _, item := range v {
				if text, ok := item.(string); ok {
					parts = append(parts, text)
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

// holdsLiteral reports raw text that holds one of literals, with case
// ignored, or a glob whose fixed start leads into one, as ui/emb* does
// into ui/embedded, or whose fixed end after a slash sits in one, as
// */embedded does. An empty literal, from a pattern that is all
// wildcards, matches any text.
func (g *gate) holdsLiteral(raw string, literals []string) bool {
	raw = strings.ToLower(raw)
	for _, literal := range literals {
		literal = strings.ToLower(literal)
		if strings.Contains(raw, literal) {
			return true
		}
		for _, word := range strings.Fields(raw) {
			word = strings.TrimPrefix(strings.Trim(word, "'\"`()<>;&|"), "./")
			i, j := strings.IndexAny(word, "*?["), strings.LastIndexAny(word, "*?]")
			if i < 0 {
				continue
			}
			start, end := word[:i], word[j+1:]
			if start != "" && strings.HasPrefix(literal, start) || strings.Contains(end, "/") && len(end) > 1 && strings.Contains(literal, strings.TrimPrefix(end, "/")) {
				return true
			}
		}
	}
	return false
}

// patternLiteral is the longest piece of a path pattern without a
// wildcard, trimmed of slashes and of ~ and . prefixes: ui/embedded for
// /ui/embedded/**.
func patternLiteral(pattern string) string {
	longest := ""
	for piece := range strings.FieldsFuncSeq(pattern, func(r rune) bool { return strings.ContainsRune("*?[]{}", r) }) {
		piece = strings.Trim(strings.TrimPrefix(strings.TrimPrefix(piece, "~"), "./"), "/")
		if len(piece) > len(longest) {
			longest = piece
		}
	}
	return longest
}

// protectedLiterals are the literal texts of the project's protected
// paths.
func (g *gate) protectedLiterals() []string {
	var out []string
	for _, group := range g.policy.Protected {
		for _, pattern := range group.Paths {
			out = append(out, patternLiteral(pattern))
		}
	}
	return out
}

// maxShellDepth bounds how deep shellWords reads text that a word runs.
const maxShellDepth = 4

// shellWords lists every word of commands that may name a path: words,
// assignment values and redirection targets, and the words of text that
// bash -c, eval and the like run. A cd, pushd or folder option marks the
// word after it as a folder later commands run in. ok is false for
// cd - and for unreadable text after -c.
func (g *gate) shellWords(commands []simpleCommand, depth int) ([]shellWord, bool) {
	var out []shellWord
	for _, c := range commands {
		out = append(out, c.assigns...)
		for _, r := range c.redirects {
			if !r.dup {
				out = append(out, r.target)
			}
		}
		if len(c.words) == 0 {
			continue
		}
		name := c.words[0].text
		if name == "cd" || name == "pushd" {
			args := slices.DeleteFunc(slices.Clone(c.words[1:]), func(w shellWord) bool { return strings.HasPrefix(w.text, "-") && w.text != "-" })
			switch {
			case len(args) == 0:
				out = append(out, shellWord{text: "~", tilde: true, cwd: true})
			case args[0].text == "-" || strings.HasPrefix(args[0].text, "+"):
				return nil, false
			default:
				args[0].cwd = true
			}
			out = append(out, args...)
			continue
		}
		runs := name == "eval"
		for i, w := range c.words {
			if i > 0 && folderOption(c.words[i-1].text) {
				w.cwd = true
			}
			out = append(out, w)
			if !runsText(w.text) || i == 0 {
				continue
			}
			if runs || c.words[i-1].text == "-c" || strings.HasSuffix(c.words[i-1].text, "c") && strings.HasPrefix(c.words[i-1].text, "-") && !strings.HasPrefix(c.words[i-1].text, "--") {
				inner, err := parseShell(w.text)
				if err != nil || depth >= maxShellDepth {
					return nil, false
				}
				words, ok := g.shellWords(inner, depth+1)
				if !ok {
					return nil, false
				}
				out = append(out, words...)
				continue
			}
			for _, field := range strings.Fields(w.text) {
				out = append(out, shellWord{text: strings.Trim(field, "'\"`()[]{}<>,;")})
			}
		}
	}
	return out, true
}

// folderKey reports an input field that may name the folder a command
// runs in, such as workdir, cwd, directory or dir_path.
func folderKey(key string) bool {
	key = strings.ToLower(key)
	return strings.Contains(key, "dir") || strings.Contains(key, "cwd") || strings.Contains(key, "folder") || strings.Contains(key, "path")
}

// folderOption reports an option whose value names a folder a program
// works in, such as git -C, make --directory or --work-tree.
func folderOption(option string) bool {
	if option == "-C" {
		return true
	}
	if !strings.HasPrefix(option, "--") || strings.Contains(option, "=") {
		return false
	}
	return strings.Contains(option, "dir") || strings.Contains(option, "cwd") || strings.Contains(option, "tree") || strings.Contains(option, "root") || strings.Contains(option, "prefix")
}

// shellPath is a word read as a path from cwd: ~ and ~/ from home, any
// other word as written. A Windows-looking word is a plain name there.
func (g *gate) shellPath(word, cwd string) (string, bool) {
	switch {
	case word == "":
		return "", false
	case word == "~":
		return g.home, true
	case strings.HasPrefix(word, "~/"):
		return g.join(g.home, word[2:]), true
	case strings.HasPrefix(word, "/"):
		return g.join("/", word), true
	}
	return g.join(cwd, word), true
}
