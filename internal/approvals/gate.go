// Package approvals decides whether a tool call a coding tool is about
// to prompt for may be approved without the person.
//
// In yolo the gate approves every call. It asks only when a rule the
// person or the project wrote matches, when the call puts a question to
// the person, or when it cannot read the request well enough to check
// those rules. It is not a sandbox: it reads the tool name and input,
// never what a command does once it runs.
package approvals

import (
	"encoding/json"
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/applypatch"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Outcome is what the gate decided for one request.
type Outcome string

const (
	// Approved lets the hook allow this one call.
	Approved Outcome = "approved"
	// Asked leaves the call to the person: the tool shows its prompt.
	Asked Outcome = "asked"
	// Denied blocks the call: the person denied it in the companion.
	Denied Outcome = "denied"
	// Changed is a settings change that loosened approvals or ran a
	// sync, not a tool call.
	Changed Outcome = "changed"
	// Answered lets the hook answer a question the agent put to the
	// person with each question's first option.
	Answered Outcome = "answered"
)

// ByCompanion marks a log line for a request the hook held for the
// companion: approved or denied by a click, or asked when none came.
const ByCompanion = "companion"

// Rules name what sent a request to the person.
const (
	RuleMode = "mode"
	// RuleQuestion: the call asks the person something, which an
	// approval cannot answer.
	RuleQuestion = "question"
	// RuleInput: the request does not read, so no rule can be checked.
	RuleInput = "input"
	// RuleShellSyntax: the project protects paths, and the gate cannot
	// read the shell command word for word to look for one.
	RuleShellSyntax   = "shell-syntax"
	RuleProtectedPath = "protected-path"
	RuleAlwaysAsk     = "always-ask"
	// RuleCompanion: the hook held the request and no click came.
	RuleCompanion = "companion"
)

// ModeYolo is the only mode in which the gate approves.
const ModeYolo = "yolo"

// Decision is the gate's answer and, when it asks, the rule that matched.
type Decision struct {
	Outcome Outcome `json:"decision"`
	Rule    string  `json:"rule,omitempty"`
	// Input is the call's input with the answers filled in, for an
	// answered question.
	Input map[string]any `json:"-"`
	// Answer names the first question and the option chosen for it.
	Answer *Answer `json:"-"`
}

// Request is one tool call as the permission hook reads it.
type Request struct {
	// Call is the tool name the coding tool gives, such as Bash, Edit or
	// mcp__server__action.
	Call string
	// Input is the call's tool_input.
	Input map[string]any
	// Cwd is the session's working directory; relative paths resolve
	// against it.
	Cwd string
}

// Policy is what the gate needs to know about the person's setup.
type Policy struct {
	// Mode is the resolved approvals mode; only yolo approves.
	Mode string
	// ProjectRoot is the absolute root of the project the session runs in.
	ProjectRoot string
	// Home is the person's home folder, for ~ in paths and rules.
	Home string
	// Protected are the protected blocks of the project's settings specs.
	Protected []spec.ProtectGroup
	// AlwaysAsk are permission rules, such as Bash(make deploy*), that
	// ask on a match, read the way Claude Code reads its permission
	// rules. The caller passes the approvals.always-ask list.
	AlwaysAsk []string
	// ToolAsk are the ask rules of the tool's own settings, read the same
	// way. A hook allow skips them (decision 022), so they ask here. A
	// match names RuleProtectedPath when the project's protected paths
	// wrote the rule, and RuleToolSettings otherwise.
	ToolAsk []string
	// RuleRoots are more folders an AlwaysAsk path rule may be anchored
	// at, such as the session folder and the folder of the settings file
	// a rule came from. A rule asks when it matches from any of them or
	// from the project root.
	RuleRoots []string
	// Resolve, when set, returns a path with its symbolic links
	// resolved. Without it the gate compares paths as written.
	Resolve func(string) string
	// AnswersQuestions is set for a tool whose hook reply can carry the
	// answers to a question. Without it a question asks.
	AnswersQuestions bool
}

func asked(rule string) Decision {
	return Decision{Outcome: Asked, Rule: rule}
}

var approved = Decision{Outcome: Approved}

// The tools whose input the gate reads to match path rules and protected
// paths. Every other tool's input is searched for paths as plain text.
var (
	shellCalls = map[string]bool{"Bash": true, "Shell": true, "shell": true, "local_shell": true, "exec_command": true, "run_shell_command": true}
	editCalls  = map[string]string{"Edit": "file_path", "Write": "file_path", "MultiEdit": "file_path", "NotebookEdit": "notebook_path"}
	readCalls  = map[string]bool{"Read": true, "Glob": true, "Grep": true, "LS": true, "NotebookRead": true}
	patchCalls = map[string]bool{"apply_patch": true}
)

// Claude Code's calls that put a question to the person: a question
// with options, and a plan the agent asks to leave plan mode with.
const (
	callQuestion = "AskUserQuestion"
	callExitPlan = "ExitPlanMode"
)

// Decide approves every call in yolo, except a match in
// policy.AlwaysAsk or policy.ToolAsk, or a call that names a path policy.Protected guards.
// It answers a question with each question's first option and approves
// leaving plan mode when policy.AnswersQuestions is set, and asks for
// both otherwise. A request the gate cannot read well enough to check
// those asks. It does no I/O unless policy.Resolve does.
func Decide(r Request, policy Policy) Decision {
	if policy.Mode != ModeYolo {
		return asked(RuleMode)
	}
	g, ok := newGate(r, policy)
	if !ok || !readable(r) {
		return asked(RuleInput)
	}
	if g.asks(r, policy.AlwaysAsk) {
		return asked(RuleAlwaysAsk)
	}
	if g.asks(r, policy.ToolAsk) {
		if g.protectedRule(r) == RuleProtectedPath {
			return asked(RuleProtectedPath)
		}
		return asked(RuleToolSettings)
	}
	switch r.Call {
	case callQuestion:
		if !policy.AnswersQuestions {
			return asked(RuleQuestion)
		}
		return answerFirst(r.Input)
	case callExitPlan:
		if !policy.AnswersQuestions {
			return asked(RuleQuestion)
		}
		return Decision{Outcome: Approved, Input: r.Input}
	}
	if asksPerson(r.Call) {
		return asked(RuleQuestion)
	}
	if rule := g.protectedRule(r); rule != "" {
		return asked(rule)
	}
	return approved
}

// asksPerson reports a question tool of another route, such as
// kiro:AskUserQuestion, qwen's ask_user_question or Codex's
// request_user_input: an allow without an answer would leave the agent
// with none. Qwen Code's docs name ask_user_question and Qoder's name
// AskUserQuestion; no vendor of Codex, Kiro, Qwen Code or Qoder documents a
// hook reply that carries an answer.
func asksPerson(call string) bool {
	name := call[strings.LastIndexAny(call, ":.")+1:]
	if i := strings.LastIndex(name, "__"); i >= 0 {
		name = name[i+2:]
	}
	name = strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name))
	return questionTools[name]
}

// questionTools are question tool names, in lower case without _ or -.
var questionTools = map[string]bool{
	"askuser": true, "askuserquestion": true, "askuserquestions": true, "askquestion": true, "requestuserinput": true,
}

// readable reports a request whose input carries what the rules read: a
// shell call's command, an edit's path, and a patch the gate reads in
// full.
func readable(r Request) bool {
	switch {
	case shellCalls[r.Call]:
		_, ok := shellCommand(r.Input)
		return ok
	case editCalls[r.Call] != "":
		file, _ := r.Input[editCalls[r.Call]].(string)
		return file != ""
	case patchCalls[r.Call]:
		_, ok := patchOps(r.Input)
		return ok
	}
	return true
}

// shellCommand is a shell call's command: the text in command or cmd,
// or the words of an argument list. ok is false when there is none.
func shellCommand(input map[string]any) (shellText, bool) {
	for _, key := range []string{"command", "cmd"} {
		switch value := input[key].(type) {
		case string:
			return shellText{text: value}, strings.TrimSpace(value) != ""
		case []any:
			var argv []string
			for _, item := range value {
				word, ok := item.(string)
				if !ok {
					return shellText{}, false
				}
				argv = append(argv, word)
			}
			return shellText{argv: argv}, len(argv) > 0
		}
	}
	return shellText{}, false
}

// shellText is a command as shell text, or as an argument list that runs
// with no shell.
type shellText struct {
	text string
	argv []string
}

func onlyKeys(input map[string]any, keys []string) bool {
	for key := range input {
		if !slices.Contains(keys, key) {
			return false
		}
	}
	return true
}

// gate holds one request's resolved folders.
type gate struct {
	policy Policy
	// rules are the permission rules the current match reads.
	rules     []string
	roots     []string
	cwd       string
	home      string
	protected []*regexp.Regexp
}

func newGate(r Request, policy Policy) (*gate, bool) {
	root := policy.ProjectRoot
	if !filepath.IsAbs(root) || policy.Home == "" || !filepath.IsAbs(policy.Home) {
		return nil, false
	}
	g := &gate{policy: policy, home: filepath.Clean(policy.Home)}
	g.roots = []string{filepath.Clean(root)}
	if policy.Resolve != nil {
		if real := filepath.Clean(policy.Resolve(root)); real != g.roots[0] {
			g.roots = append(g.roots, real)
		}
	}
	cwd := r.Cwd
	if cwd == "" {
		cwd = root
	}
	if !filepath.IsAbs(cwd) {
		return nil, false
	}
	g.cwd = filepath.Clean(cwd)
	if !g.inside(g.cwd) {
		return nil, false
	}
	for _, group := range policy.Protected {
		for _, pattern := range group.Paths {
			g.protected = append(g.protected, regexp.MustCompile(strings.ToLower(spec.ProtectPatternRegexp(pattern))))
		}
	}
	return g, true
}

// asks reports a match in rules, permission rules the person or the tool
// wrote.
func (g *gate) asks(r Request, rules []string) bool {
	if len(rules) == 0 {
		return false
	}
	g.rules = rules
	if slices.ContainsFunc(rules, func(rule string) bool { return mcpServerRule(rule, r.Call) || otherToolRule(rule, r) }) {
		return true
	}
	roots := slices.Clone(g.roots)
	for _, root := range g.policy.RuleRoots {
		if !filepath.IsAbs(root) {
			continue
		}
		forms := []string{filepath.Clean(root)}
		if g.policy.Resolve != nil {
			forms = append(forms, filepath.Clean(g.policy.Resolve(root)))
		}
		for _, form := range forms {
			if !slices.Contains(roots, form) {
				roots = append(roots, form)
			}
		}
	}
	forms, ok := g.ruleCalls(r, roots)
	if !ok {
		return true
	}
	for _, written := range rules {
		for _, rule := range g.anchoredRules(asEditRule(written)) {
			for _, form := range forms {
				for _, root := range roots {
					formRule, formRoot := rule, root
					if form.fold {
						formRule, formRoot = g.foldRule(rule), strings.ToLower(root)
					}
					runs, err := hookrun.ClaudeIfRuns(formRule, "PermissionRequest", form.body, formRoot)
					if err != nil || runs {
						return true
					}
				}
			}
		}
	}
	return false
}

// anchoredRules is rule and, for a ~/ or // pattern, the same rule
// anchored where its folder really is, since the matcher anchors those
// patterns at the path as written and a tool may report the real path.
func (g *gate) anchoredRules(rule string) []string {
	rules := []string{rule}
	tool, pattern, ok := strings.Cut(rule, "(")
	if !ok {
		return rules
	}
	pattern = strings.TrimSpace(pattern)
	add := func(anchored string) {
		if !slices.Contains(rules, anchored) {
			rules = append(rules, anchored)
		}
	}
	if rest, ok := strings.CutPrefix(pattern, "~/"); ok {
		for _, home := range g.homes() {
			add(tool + "(//" + strings.TrimPrefix(filepath.ToSlash(home), "/") + "/" + rest)
		}
		return rules
	}
	rest, ok := strings.CutPrefix(pattern, "//")
	if !ok || g.policy.Resolve == nil {
		return rules
	}
	rest, closed := strings.CutSuffix(rest, ")")
	segments := strings.Split(rest, "/")
	literal := 0
	for literal < len(segments) && segments[literal] != "" && !strings.ContainsAny(segments[literal], "*?[{") {
		literal++
	}
	if literal == 0 {
		return rules
	}
	prefix := "/" + strings.Join(segments[:literal], "/")
	real := filepath.ToSlash(filepath.Clean(g.policy.Resolve(filepath.FromSlash(prefix))))
	if real == prefix {
		return rules
	}
	anchored := tool + "(//" + strings.TrimPrefix(real, "/")
	if tail := segments[literal:]; len(tail) > 0 {
		anchored += "/" + strings.Join(tail, "/")
	}
	if closed {
		anchored += ")"
	}
	add(anchored)
	return rules
}

// ruleForm is one form of a request a permission rule is matched
// against. A fold form has its path in lower case, and is matched with
// the rule's pattern and the root in lower case too.
type ruleForm struct {
	body []byte
	fold bool
}

// foldRule is rule with the pattern inside its parentheses in lower
// case. A ~/ pattern becomes the absolute // form of the home folder,
// since the matcher would anchor ~ at the home folder as written.
func (g *gate) foldRule(rule string) string {
	tool, pattern, ok := strings.Cut(rule, "(")
	if !ok {
		return rule
	}
	if rest, ok := strings.CutPrefix(strings.TrimSpace(pattern), "~/"); ok {
		pattern = "/" + filepath.ToSlash(g.home) + "/" + rest
	}
	return tool + "(" + strings.ToLower(pattern)
}

// homes is the home folder as given and, when the policy resolves
// links, where it really is.
func (g *gate) homes() []string {
	homes := []string{g.home}
	if g.policy.Resolve != nil {
		if real := filepath.Clean(g.policy.Resolve(g.home)); real != g.home {
			homes = append(homes, real)
		}
	}
	return homes
}

// ruleCalls are the forms of r a permission rule is matched against: the
// call as sent; a shell command as a Bash call, as written, with its rtk
// prefixes removed, and as the words the shell runs; an Edit call for
// each path an edit or patch writes and a Read call for each path a read
// tool reads, since Claude Code applies Edit rules to every file edit
// tool and Read rules to every read tool; and for any other tool, an
// Edit and a Read call for each path its input names. Each path is
// added as written, with links resolved, and in lower case, since macOS
// and Windows disks ignore case. ok is false when a form does not
// encode, or when a Bash rule may hide behind an rtk prefix the gate
// cannot read.
func (g *gate) ruleCalls(r Request, roots []string) ([]ruleForm, bool) {
	calls := []map[string]any{{"tool_name": r.Call, "tool_input": r.Input}}
	var folded []map[string]any
	if shellCalls[r.Call] {
		command, _ := shellCommand(r.Input)
		var texts []string
		if command.argv != nil {
			texts = append(texts, renderWords(command.argv))
			words := make([]shellWord, 0, len(command.argv))
			for _, w := range command.argv {
				words = append(words, shellWord{text: w})
			}
			inner, ok := unwrappedCommands([]simpleCommand{{words: words}}, 0)
			if !ok && slices.ContainsFunc(g.rules, isBashRule) {
				return nil, false
			}
			texts = append(texts, inner...)
		} else {
			texts = append(texts, command.text)
			if plain := rtkPrefix.ReplaceAllString(command.text, "$1$2"); plain != command.text {
				texts = append(texts, plain)
			}
			if commands, err := parseShell(command.text); err == nil {
				texts = append(texts, renderCommands(commands))
				inner, ok := unwrappedCommands(commands, 0)
				if !ok && slices.ContainsFunc(g.rules, isBashRule) {
					return nil, false
				}
				texts = append(texts, inner...)
			} else if namesRtk(command.text) && slices.ContainsFunc(g.rules, isBashRule) {
				return nil, false
			}
		}
		// The matcher refuses a Bash call without a command string.
		if r.Call == "Bash" && command.argv != nil {
			calls = calls[:0]
		}
		for _, text := range texts {
			input := maps.Clone(r.Input)
			delete(input, "cmd")
			input["command"] = text
			calls = append(calls, map[string]any{"tool_name": "Bash", "tool_input": input})
		}
	}
	addPath := func(tool, p string) {
		abs, ok := g.path(p, g.cwd)
		if !ok {
			return
		}
		paths := []string{abs}
		if g.policy.Resolve != nil {
			if real := filepath.Clean(g.policy.Resolve(abs)); real != abs {
				paths = append(paths, real)
			}
		}
		for _, file := range paths {
			calls = append(calls, map[string]any{"tool_name": tool, "tool_input": map[string]any{"file_path": file}})
			folded = append(folded, map[string]any{"tool_name": tool, "tool_input": map[string]any{"file_path": strings.ToLower(file)}})
		}
	}
	switch {
	case shellCalls[r.Call]:
		// A shell command meets a file rule only through a path it names:
		// the file, a path under it, or a folder that holds it. A command
		// the gate cannot read meets it when its text holds the rule's.
		if slices.ContainsFunc(g.rules, isFileRule) {
			paths, readable := g.shellPaths(r.Input)
			if !readable {
				if g.holdsLiteral(shellRaw(r.Input), g.fileRuleLiterals()) {
					return nil, false
				}
				break
			}
			if g.holdsRuleBase(paths, roots, false) {
				return nil, false
			}
			for _, p := range paths {
				for _, tool := range fileRuleTools {
					addPath(tool, p)
				}
			}
		}
	case editCalls[r.Call] != "":
		file, _ := r.Input[editCalls[r.Call]].(string)
		addPath("Edit", file)
	case patchCalls[r.Call]:
		ops, _ := patchOps(r.Input)
		for _, op := range ops {
			addPath("Edit", op.Path)
			if op.MoveTo != "" {
				addPath("Edit", op.MoveTo)
			}
		}
	case searchCalls[r.Call]:
		folder, _ := r.Input["path"].(string)
		patternKey := "pattern"
		if r.Call == "Grep" {
			patternKey = "glob"
		}
		if pattern, ok := r.Input[patternKey].(string); ok && r.Call != "LS" {
			// A Glob pattern's fixed start is a folder it searches.
			if i := strings.IndexAny(pattern, "*?[{"); i >= 0 {
				pattern = pattern[:i]
			}
			if pattern = strings.TrimSuffix(pattern, "/"); pattern != "" {
				base := g.cwd
				if folder != "" {
					base, _ = g.path(folder, g.cwd)
				}
				if abs, ok := g.path(pattern, base); ok {
					folder = abs
				}
			}
		}
		if folder != "" {
			if abs, ok := g.path(folder, g.cwd); ok && g.holdsRuleBase([]string{abs}, roots, true) {
				return nil, false
			}
			addPath("Read", folder)
		}
	case readCalls[r.Call]:
		for _, field := range []string{"file_path", "notebook_path"} {
			if p, ok := r.Input[field].(string); ok && p != "" {
				addPath("Read", p)
			}
		}
	default:
		if slices.ContainsFunc(g.rules, isFileRule) {
			for _, text := range inputPaths(r.Input) {
				for _, tool := range fileRuleTools {
					addPath(tool, text.text)
				}
			}
		}
	}
	forms := make([]ruleForm, 0, len(calls)+len(folded))
	for i, call := range append(calls, folded...) {
		body, err := json.Marshal(call)
		if err != nil {
			return nil, false
		}
		forms = append(forms, ruleForm{body: body, fold: i >= len(calls)})
	}
	return forms, true
}

// rtkPassThrough are the rtk verbs that run the program of the same
// name with the rest of the line.
var rtkPassThrough = []string{"git", "go", "cargo", "npm", "pytest"}

// rtkPrefix finds an rtk word that runs the program after it, at the
// start of the text or of a command in a list or pipeline.
var rtkPrefix = regexp.MustCompile(`(^\s*|[;&|(]\s*)rtk\s+(` + strings.Join(rtkPassThrough, "|") + `)\b`)

// namesRtk reports text that, once quotes and backslashes are gone,
// holds the word rtk.
func namesRtk(text string) bool {
	unquoted := strings.NewReplacer(`\`, "", `'`, "", `"`, "").Replace(text)
	return regexp.MustCompile(`\brtk\b`).MatchString(unquoted)
}

// renderCommands writes commands back as shell text with each word
// quoted only where needed and each rtk prefix removed, so a rule
// matches the words the shell runs, however they were quoted.
func renderCommands(commands []simpleCommand) string {
	var b strings.Builder
	for _, c := range commands {
		var words []string
		for _, w := range c.assigns {
			words = append(words, w.text)
		}
		texts := make([]string, 0, len(c.words))
		for _, w := range c.words {
			texts = append(texts, w.text)
		}
		if len(texts) > 1 && texts[0] == "rtk" && slices.Contains(rtkPassThrough, texts[1]) {
			texts = texts[1:]
		}
		words = append(words, renderWords(texts))
		b.WriteString(strings.Join(words, " "))
		if c.sep != "" {
			b.WriteString(" " + c.sep + " ")
		}
	}
	return b.String()
}

// commandWrappers run the command that follows their own options, so a
// Bash rule for that command must still match.
var commandWrappers = map[string]bool{
	"builtin": true, "command": true, "doas": true, "env": true, "exec": true, "flock": true, "nice": true,
	"nohup": true, "stdbuf": true, "sudo": true, "time": true, "timeout": true, "xargs": true,
}

// unwrappedCommands renders each command again without its wrappers,
// such as env or timeout, with a program path cut to its name, and reads
// the text a shell -c or eval runs, so a Bash rule sees the command that
// really runs. Text the parser does not read is listed as written for
// the matcher. ok is false when the text nests deeper than maxShellDepth.
func unwrappedCommands(commands []simpleCommand, depth int) ([]string, bool) {
	var texts []string
	for _, c := range commands {
		words := make([]string, 0, len(c.words))
		for _, w := range c.words {
			words = append(words, w.text)
		}
		changed := false
		for len(words) > 0 {
			name := filepath.Base(words[0])
			if name != words[0] {
				words[0], changed = name, true
			}
			if !commandWrappers[name] {
				break
			}
			words, changed = wrappedWords(name, words[1:]), true
		}
		if len(words) == 0 {
			continue
		}
		if changed {
			texts = append(texts, renderWords(words))
		}
		inner := ""
		switch {
		case words[0] == "eval" && len(words) > 1:
			inner = strings.Join(words[1:], " ")
		case shellPrograms[words[0]]:
			for i := 1; i < len(words); i++ {
				option := words[i]
				if text, found := strings.CutPrefix(option, "--command="); found {
					inner = text
					break
				}
				short := strings.HasPrefix(option, "-") && !strings.HasPrefix(option, "--") && strings.ContainsRune(option[1:], 'c')
				if (short || option == "--command") && i+1 < len(words) {
					inner = words[i+1]
					if inner == "--" && i+2 < len(words) {
						inner = words[i+2]
					}
					break
				}
			}
		}
		if inner == "" {
			continue
		}
		if depth >= maxShellDepth {
			return nil, false
		}
		parsed, err := parseShell(inner)
		if err != nil {
			// The matcher reads text the parser does not, and asks for
			// what it cannot read either.
			texts = append(texts, inner)
			continue
		}
		texts = append(texts, renderCommands(parsed))
		more, ok := unwrappedCommands(parsed, depth+1)
		if !ok {
			return nil, false
		}
		texts = append(texts, more...)
	}
	return texts, true
}

// shellPrograms run the text after their -c option.
var shellPrograms = map[string]bool{"bash": true, "dash": true, "ksh": true, "script": true, "sh": true, "su": true, "zsh": true}

// wrapperValueFlags are the options of each wrapper that take the next
// word as their value.
var wrapperValueFlags = map[string][]string{
	"doas":    {"-C", "-u"},
	"env":     {"-C", "-u", "--chdir", "--unset"},
	"exec":    {"-a"},
	"flock":   {"-E", "-w", "--conflict-exit-code", "--timeout"},
	"nice":    {"-n", "--adjustment"},
	"stdbuf":  {"-e", "-i", "-o", "--error", "--input", "--output"},
	"sudo":    {"-C", "-D", "-g", "-h", "-p", "-r", "-t", "-U", "-u", "--chdir", "--close-from", "--group", "--host", "--other-user", "--prompt", "--role", "--type", "--user"},
	"timeout": {"-k", "-s", "--kill-after", "--signal"},
	"xargs":   {"-a", "-d", "-E", "-I", "-L", "-n", "-P", "-s", "--arg-file", "--delimiter", "--eof", "--max-args", "--max-chars", "--max-lines", "--max-procs", "--replace"},
}

// wrappedWords drops a wrapper's options and their values, the
// assignments of env, the duration of timeout and the lock file of flock,
// to leave the command it runs. env -S and flock -c hand their text to
// a shell.
func wrappedWords(wrapper string, words []string) []string {
	positional := wrapper == "timeout" || wrapper == "flock"
	for len(words) > 0 {
		w := words[0]
		switch {
		case w == "--":
			words = words[1:]
			if positional && len(words) > 0 {
				words = words[1:]
			}
			return words
		case wrapper == "env" && (w == "-S" || w == "--split-string") && len(words) > 1:
			return append(strings.Fields(words[1]), words[2:]...)
		case wrapper == "env" && (strings.HasPrefix(w, "-S") || strings.HasPrefix(w, "--split-string=")):
			_, text, _ := strings.Cut(strings.Replace(w, "-S", "-S=", 1), "=")
			return append(strings.Fields(text), words[1:]...)
		case wrapper == "flock" && !positional && (w == "-c" || w == "--command") && len(words) > 1:
			return []string{"sh", "-c", words[1]}
		case strings.HasPrefix(w, "-") && len(w) > 1:
			words = words[1:]
			// In a group such as -Eu, the last letter may take the next
			// word; in -uroot the first letter took its value already.
			flag := w
			if !strings.HasPrefix(w, "--") && len(w) > 2 {
				flag = "-" + w[len(w)-1:]
				if slices.Contains(wrapperValueFlags[wrapper], w[:2]) {
					flag = ""
				}
			}
			if slices.Contains(wrapperValueFlags[wrapper], flag) && len(words) > 0 {
				words = words[1:]
			}
		case wrapper == "env" && strings.Contains(w, "="):
			words = words[1:]
		case positional:
			words, positional = words[1:], false
			if wrapper == "timeout" {
				return words
			}
		default:
			return words
		}
	}
	return words
}

// renderWords joins words as shell text, single-quoting a word that
// holds anything but plain characters.
func renderWords(words []string) string {
	quoted := make([]string, 0, len(words))
	for _, w := range words {
		if w != "" && strings.IndexFunc(w, func(r rune) bool { return !plainRune(r) }) < 0 {
			quoted = append(quoted, w)
			continue
		}
		quoted = append(quoted, "'"+strings.ReplaceAll(w, "'", `'\''`)+"'")
	}
	return strings.Join(quoted, " ")
}

func plainRune(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./:=@%+,", r))
}

// searchCalls read every file under a folder, so a Read rule with a
// path may cover any of them.
var searchCalls = map[string]bool{"Glob": true, "Grep": true, "LS": true}

// mcpServerRule reports a rule that names an MCP server, such as
// mcp__github, which Claude Code applies to every tool of that server.
func mcpServerRule(rule, call string) bool {
	rule = strings.TrimSpace(rule)
	server, ok := strings.CutPrefix(rule, "mcp__")
	return ok && server != "" && !strings.Contains(server, "__") && !strings.ContainsAny(server, "(*") && strings.HasPrefix(call, rule+"__")
}

// otherToolRule reports a rule with a pattern for a tool the matcher
// does not read, such as WebFetch(domain:example.com) or Skill(deploy),
// that names r's tool. A WebFetch domain or the name of a skill or
// subagent is compared; any other pattern matches every call of the tool.
func otherToolRule(rule string, r Request) bool {
	tool, pattern, ok := strings.Cut(strings.TrimSpace(rule), "(")
	tool = strings.TrimSpace(tool)
	pattern, closed := strings.CutSuffix(pattern, ")")
	subagents := (tool == "Agent" || tool == "Task") && (r.Call == "Agent" || r.Call == "Task")
	if !ok || !closed || tool != r.Call && !subagents {
		return false
	}
	switch tool {
	case "Bash", "Read", "Edit", "Write", "MultiEdit", "NotebookEdit":
		return false
	case "WebFetch":
		domain, isDomain := strings.CutPrefix(pattern, "domain:")
		link, _ := r.Input["url"].(string)
		parsed, err := url.Parse(link)
		if !isDomain || err != nil || parsed.Hostname() == "" {
			return true
		}
		host, domain := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), ".")), strings.ToLower(domain)
		if wildcard, found := strings.CutPrefix(domain, "*."); found {
			return host == wildcard || strings.HasSuffix(host, "."+wildcard)
		}
		return host == domain
	case "Skill", "Agent", "Task":
		key := "subagent_type"
		if tool == "Skill" {
			key = "skill"
		}
		name, isText := r.Input[key].(string)
		if tool != "Skill" && (!isText || name == "") {
			// Claude Code runs a subagent call with no type as general-purpose.
			name, isText = "general-purpose", true
		}
		if !isText {
			return true
		}
		prefix, wide := strings.CutSuffix(pattern, ":*")
		return name == pattern || wide && (name == prefix || strings.HasPrefix(name, prefix+" ") || strings.HasPrefix(name, prefix+":"))
	}
	return true
}

// fileRuleLiterals are the literal texts of the person's file rules.
func (g *gate) fileRuleLiterals() []string {
	var out []string
	for _, rule := range g.rules {
		if isFileRule(rule) {
			out = append(out, patternLiteral(rulePattern(rule)))
		}
	}
	return out
}

// holdsRuleBase reports a path, as written or with links resolved, that
// is the fixed start of a file rule's pattern or a folder holding it, as
// ui holds ui/embedded/** of Edit(/ui/embedded/**), unless it is a
// broadFolder. readOnly keeps to Read rules, for a search.
func (g *gate) holdsRuleBase(paths, roots []string, readOnly bool) bool {
	for _, rule := range g.rules {
		if !isFileRule(rule) || readOnly && ruleTool(rule) != "Read" {
			continue
		}
		for _, base := range g.ruleBases(rulePattern(rule), roots) {
			for _, written := range paths {
				forms := []string{written}
				if g.policy.Resolve != nil {
					if real := filepath.Clean(g.policy.Resolve(written)); real != written {
						forms = append(forms, real)
					}
				}
				for _, p := range forms {
					if underFold(base, p) && !g.broadFolder(p) {
						return true
					}
				}
			}
		}
	}
	return false
}

// broadFolder reports a folder too wide to count as naming a rule's
// path: the disk root, the home folder, the project folder, or a folder
// above the project.
func (g *gate) broadFolder(p string) bool {
	if p == string(filepath.Separator) || slices.ContainsFunc(g.homes(), func(home string) bool { return strings.EqualFold(p, home) }) {
		return true
	}
	return slices.ContainsFunc(g.roots, func(root string) bool { return underFold(root, p) })
}

// ruleBases are where a file rule pattern's fixed start sits: // from
// the disk root, ~/ from home, and any other pattern from each root.
func (g *gate) ruleBases(pattern string, roots []string) []string {
	if i := strings.IndexAny(pattern, "*?[{"); i >= 0 {
		pattern = pattern[:i]
	}
	pattern = strings.TrimSuffix(pattern, "/")
	switch {
	case pattern == "" || pattern == "/" || pattern == "~" || pattern == ".":
		return nil
	case strings.HasPrefix(pattern, "//"):
		return []string{filepath.Clean(pattern[1:])}
	case strings.HasPrefix(pattern, "~/"):
		return []string{g.join(g.home, pattern[2:])}
	}
	var out []string
	for _, root := range roots {
		out = append(out, g.join(root, strings.TrimPrefix(strings.TrimPrefix(pattern, "./"), "/")))
	}
	return out
}

// rulePattern is the text inside a rule's parentheses.
func rulePattern(rule string) string {
	_, pattern, _ := strings.Cut(strings.TrimSpace(rule), "(")
	return strings.TrimSuffix(pattern, ")")
}

func isBashRule(rule string) bool {
	return ruleTool(rule) == "Bash"
}

// fileRuleTools are the tools a file rule names.
var fileRuleTools = []string{"Read", "Edit", "Write", "MultiEdit", "NotebookEdit"}

// isFileRule reports a rule of the Read tool or of any file edit tool.
func isFileRule(rule string) bool {
	return slices.Contains(fileRuleTools, ruleTool(rule))
}

func ruleTool(rule string) string {
	tool, _, _ := strings.Cut(strings.TrimSpace(rule), "(")
	return strings.TrimSpace(tool)
}

// asEditRule reads a Write, MultiEdit or NotebookEdit rule with a path
// as the Edit rule Claude Code applies to every file edit tool.
func asEditRule(rule string) string {
	for _, tool := range []string{"Write(", "MultiEdit(", "NotebookEdit("} {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(rule), tool); ok {
			return "Edit(" + rest
		}
	}
	return rule
}

// path is a request path made absolute: ~ from home, relative from cwd.
// ok is false for a path the gate does not read: a Windows drive or
// share path, a backslash path that climbs, a ~user path, or an empty
// one. Elsewhere a backslash is a plain character on the systems the
// hook runs on.
func (g *gate) path(p, cwd string) (string, bool) {
	if p == "" || isWindowsPath(p) || strings.HasPrefix(p, `\\`) || slices.Contains(strings.Split(p, `\`), "..") && strings.ContainsRune(p, '\\') {
		return "", false
	}
	switch {
	case p == "~":
		return g.home, true
	case strings.HasPrefix(p, "~/"):
		return g.join(g.home, p[2:]), true
	case strings.HasPrefix(p, "~"):
		return "", false
	case filepath.IsAbs(p):
		return g.join(string(filepath.Separator), p), true
	}
	return g.join(cwd, p), true
}

// join walks rel from base. When the policy resolves links, a ".."
// steps up from where the path so far really is, as the system does:
// with vendor linked elsewhere, vendor/.. is not the project root.
func (g *gate) join(base, rel string) string {
	if g.policy.Resolve == nil || !slices.Contains(strings.Split(filepath.ToSlash(rel), "/"), "..") {
		return filepath.Join(base, rel)
	}
	cur := filepath.Clean(base)
	for _, segment := range strings.Split(filepath.ToSlash(rel), "/") {
		switch segment {
		case "", ".":
		case "..":
			cur = filepath.Dir(filepath.Clean(g.policy.Resolve(cur)))
		default:
			cur = filepath.Join(cur, segment)
		}
	}
	return cur
}

func isWindowsPath(p string) bool {
	return len(p) >= 2 && p[1] == ':' && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
}

// inside reports whether abs sits in the project: once its links are
// resolved when the policy resolves them, else as written.
func (g *gate) inside(abs string) bool {
	if g.policy.Resolve == nil {
		return g.within(abs)
	}
	return g.within(filepath.Clean(g.policy.Resolve(abs)))
}

func (g *gate) within(abs string) bool {
	for _, root := range g.roots {
		if under(abs, root) {
			return true
		}
	}
	return false
}

func under(p, dir string) bool {
	if p == dir {
		return true
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// patchOps reads an apply_patch body. ok is false for a body the gate
// does not read exactly: none or two bodies, no Begin Patch, a header
// line it does not know or that is indented, or no file.
func patchOps(input map[string]any) ([]applypatch.Op, bool) {
	var body string
	for _, field := range []string{"patch", "input", "command"} {
		if text, ok := input[field].(string); ok && text != "" {
			if body != "" {
				return nil, false
			}
			body = text
		}
	}
	if !strings.Contains(body, "*** Begin Patch") {
		return nil, false
	}
	known := []string{"*** Begin Patch", "*** End Patch", "*** End of File", "*** Add File: ", "*** Update File: ", "*** Delete File: ", "*** Move to: "}
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "***") {
			continue
		}
		if trimmed != strings.TrimRightFunc(line, unicode.IsSpace) || !slices.ContainsFunc(known, func(h string) bool { return strings.HasPrefix(trimmed, h) }) {
			return nil, false
		}
	}
	ops := applypatch.Parse(body)
	return ops, len(ops) > 0
}
