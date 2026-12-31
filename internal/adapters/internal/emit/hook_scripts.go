// Package emit hook_scripts materializes hook script bodies stored
// under `.agnostic-ai/scripts/` into the target's `.<target>/hooks/`
// directory at emit time. Pairing this with `RewriteHookPath` lets a
// project keep `.<tool>/` gitignored: a fresh checkout reconstructs the
// per-tool hooks dir from the tracked scripts stash on every `sync`.
//
// Lookup precedence for a hook command of the form
// `.<source-tool>/hooks/<basename>`:
//
//  1. `.agnostic-ai/scripts/<target>/<basename>`       — explicit
//     target-specific variant (e.g. codex needs more privileges than
//     claude on the same script).
//  2. `.agnostic-ai/scripts/<source-tool>/<basename>`  — the body
//     captured at the spec's origin.
//  3. `.agnostic-ai/scripts/<basename>`                — unified
//     variant shared across every target.
//
// When no candidate is on disk the helper is a no-op: hand-authored
// hook commands (`gofmt`, `bash -c '…'`, absolute paths) carry no body
// to ship.
package emit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// agnosticScriptsDir is the project-relative root for stashed hook
// script bodies. Lives under the managed `.agnostic-ai/` tree so
// gitignoring per-tool hook directories does not lose the bodies.
const agnosticScriptsDir = ".agnostic-ai/scripts"

type HookScript struct {
	Path string
	Body []byte
	Mode fs.FileMode
}

func NeutralHookScripts(command, target, sourceDir, outputDir string, literal ...bool) ([]HookScript, error) {
	return (*Session)(nil).NeutralHookScripts(command, target, sourceDir, outputDir, literal...)
}

func (s *Session) NeutralHookScripts(command, target, sourceDir, outputDir string, literal ...bool) ([]HookScript, error) {
	var scripts []HookScript
	for _, ref := range neutralHookReferences(command, len(literal) > 0 && literal[0]) {
		name := ref.name
		if !fs.ValidPath(name) || strings.Contains(name, "\\") {
			return nil, fmt.Errorf("%s/%s: shared hook script path must stay inside the scripts directory", sourceDir, name)
		}
		body, mode, ok, err := s.findHookScriptBodyIn(sourceDir, name, target, "", true)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%s/%s: shared hook script not found", sourceDir, name)
		}
		scripts = append(scripts, HookScript{Path: filepath.Join(outputDir, filepath.FromSlash(name)), Body: body, Mode: mode})
	}
	return scripts, nil
}

func NeutralHookScriptsFor(hook spec.Entry, command, target, sourceDir, outputDir string, literal ...bool) ([]HookScript, error) {
	return (*Session)(nil).NeutralHookScriptsFor(hook, command, target, sourceDir, outputDir, literal...)
}

func (s *Session) NeutralHookScriptsFor(hook spec.Entry, command, target, sourceDir, outputDir string, literal ...bool) ([]HookScript, error) {
	if hook.HookAssetDir(command, target) == "" {
		return s.NeutralHookScripts(command, target, sourceDir, outputDir, literal...)
	}
	sourceDir = hook.HookAssetDir(command, target)
	scripts, err := s.NeutralHookScripts(command, target, sourceDir, outputDir, literal...)
	if err != nil {
		return nil, err
	}
	// Builtin assets are read-only in the cache; hooks must execute the copy.
	for i := range scripts {
		scripts[i].Mode = executablePerm
	}
	return scripts, nil
}

func (s *Session) MaterializeNeutralHookScripts(hooks []spec.Entry, target, outputDir string, dryRun bool) error {
	if wrapper, ok := PortableHookWrapperScript(hooks, target, outputDir); ok {
		if err := s.writeFileWithMode(wrapper.Path, string(wrapper.Body), wrapper.Mode, true, dryRun); err != nil {
			return err
		}
	}
	form := HookPathsFor(target).CommandForm
	for _, hook := range hooks {
		if event, _ := hook.Meta["event"].(string); event == "" {
			continue
		}
		kind, _ := hook.Meta["type"].(string)
		if form.CommandsOnly && kind != "" && kind != "command" {
			continue
		}
		if form.SkipPrompt && kind == "prompt" {
			continue
		}
		commands, literal := form.sourceCommands(hook, target)
		type sourceCommand struct {
			value   string
			literal bool
		}
		var references []sourceCommand
		for _, command := range commands {
			references = append(references, sourceCommand{command, literal})
		}
		if form.Windows != "" {
			if windows, _ := hook.Meta["commandWindows"].(string); windows != "" {
				windowsLiteral := form.Windows == HookWindowsLiteralWithArgs && literal
				references = append(references, sourceCommand{windows, windowsLiteral})
			}
		}
		for _, command := range references {
			scripts, err := s.NeutralHookScriptsFor(hook, command.value, target, agnosticScriptsDir, outputDir, command.literal)
			if err != nil {
				path := hook.Path
				if path == "" {
					path = hook.Name
				}
				return fmt.Errorf("%s: %w", path, err)
			}
			for _, script := range scripts {
				if err := s.writeFileWithMode(script.Path, string(script.Body), script.Mode, true, dryRun); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// MaterializeHookScripts writes every script a target's hooks reference:
// shared scripts from `.agnostic-ai/scripts/` first, then each command's
// stashed sibling-tool body, in hook order. The lookup keys off the
// spec's original command so a script imported from one tool still
// materializes for another. Free-form shell commands have no stashed
// body and are skipped.
func (s *Session) MaterializeHookScripts(hooks []spec.Entry, target string, dryRun bool) error {
	if err := s.MaterializeNeutralHookScripts(hooks, target, HookScriptsDir(target), dryRun); err != nil {
		return err
	}
	for _, h := range hooks {
		commands, _ := HookSourceCommands(h, target)
		for _, raw := range commands {
			raw = RewriteNeutralHookPath(raw, ".")
			sourceTool, _ := SourceToolFromHookCommand(raw)
			rewritten := s.RewriteHookPath(raw, target, h.Meta)
			if err := s.MaterializeHookScript(rewritten, target, sourceTool, dryRun); err != nil {
				return err
			}
		}
	}
	return nil
}

type neutralHookReference struct {
	start, end int
	rootStart  int
	quote      byte
	name       string
}

func neutralHookReferences(command string, literal bool) []neutralHookReference {
	return hookPathReferences(command, agnosticScriptsDir+"/", literal)
}

func hookPathReferences(command, prefix string, literal bool) []neutralHookReference {
	var refs []neutralHookReference
	for from := 0; from < len(command); {
		index := indexHookSegment(command[from:], prefix)
		if index < 0 {
			break
		}
		start := from + index
		rootStart, valid := neutralHookRoot(command, start)
		if !valid {
			from = start + len(prefix)
			continue
		}
		quote := hookShellQuote(command[:start])
		end, name := neutralHookFilename(command[start+len(prefix):], quote, literal)
		end += start + len(prefix)
		refs = append(refs, neutralHookReference{start: start, end: end, rootStart: rootStart, quote: quote, name: name})
		from = end
	}
	return refs
}

func neutralHookRoot(command string, start int) (int, bool) {
	if start == 0 || command[start-1] != '/' {
		return start, true
	}
	before := command[:start]
	for _, root := range []string{".", gitHookRoot, gitHookRootOrFolder} {
		if rootAt, ok := hookRootAtEnd(before, root+"/"); ok {
			return rootAt, true
		}
	}
	for variable := range hookProjectRootVariables {
		if rootAt, ok := hookRootAtEnd(before, "$"+variable+"/"); ok {
			return rootAt, true
		}
		if rootAt, ok := hookRootAtEnd(before, "${"+variable+"}/"); ok {
			return rootAt, true
		}
	}
	return start, false
}

func hookShellQuote(command string) byte {
	var quote byte
	for i := 0; i < len(command); i++ {
		if command[i] == '\\' && quote != '\'' {
			i++
			continue
		}
		if command[i] == quote {
			quote = 0
		} else if quote == 0 && (command[i] == '\'' || command[i] == '"') {
			quote = command[i]
		}
	}
	return quote
}

func neutralHookFilename(path string, quote byte, literal bool) (int, string) {
	if literal {
		return len(path), path
	}
	var name strings.Builder
	for i := 0; i < len(path); i++ {
		ch := path[i]
		if quote == 0 && strings.ContainsRune(" \t\r\n;|&()<>", rune(ch)) {
			return i, name.String()
		}
		if ch == '\\' && quote != '\'' && i+1 < len(path) {
			next := path[i+1]
			if quote == 0 || strings.ContainsRune("$`\"\\\n", rune(next)) {
				i++
				if next != '\n' {
					name.WriteByte(next)
				}
				continue
			}
		}
		if ch == quote {
			quote = 0
		} else if quote == 0 && (ch == '\'' || ch == '"') {
			quote = ch
		} else {
			name.WriteByte(ch)
		}
	}
	return len(path), name.String()
}

// HookSourceCommands returns each command a hook runs for target, before
// the path rewrite, so the script lookup still sees the tool that owns
// the stash. The second value reports whether the commands are literal
// argv paths rather than shell text.
func HookSourceCommands(hook spec.Entry, target string) ([]string, bool) {
	return HookPathsFor(target).CommandForm.sourceCommands(hook, target)
}

func (form HookCommandForm) sourceCommands(hook spec.Entry, target string) ([]string, bool) {
	meta := DiscardNotes.ResolveMeta(hook.Meta, target)
	literal := len(StringSlice(meta["args"])) > 0
	if form.HandlerListKey != "" {
		if handlers, exists := form.nativeHandlers(hook, target); exists {
			var commands []string
			for _, handler := range handlers {
				commands = append(commands, handler["command"].(string))
			}
			return commands, false
		}
		return HookCommands(meta["command"]), literal
	}
	if form.ActionKey != "" {
		native, _ := hook.Meta[XPrefix+target].(map[string]any)
		if action, exists := native[form.ActionKey]; exists {
			if fields, ok := action.(map[string]any); ok && fields["type"] == "command" {
				return HookCommands(fields["command"]), false
			}
			return nil, false
		}
	}
	return HookCommands(hook.Meta["command"]), literal
}

func (form HookCommandForm) nativeHandlers(hook spec.Entry, target string) ([]map[string]any, bool) {
	if form.HandlerListKey == "" {
		return nil, false
	}
	native, _ := hook.Meta[XPrefix+target].(map[string]any)
	if raw, exists := native[form.HandlerListKey]; exists {
		return HookCommandEntries(raw), true
	}
	return nil, false
}

// MaterializeHookScript copies the script body that backs cmd into the
// target's hooks directory when a stashed copy exists. Returns nil and
// writes nothing when cmd is not a sibling-tool hook path or no body is
// stashed; surfaces every other read/write error so callers can fail
// loudly on permission problems.
//
// The write goes through the session like every other output, so a
// script listed under sync.unmanaged is skipped and reported, and the
// write honors capture, dry-run, backup, transaction rollback, and
// detailed recording (which puts the script in the sync ledger) (#789).
// The body is copied byte for byte with the stash's permission bits.
//
// `cmd` is the rewritten command path (post-RewriteHookPath), pointing
// at `.<target>/hooks/<basename>`. `sourceTool` carries the spec
// origin so the lookup falls back to that tool's stashed body when no
// target-specific variant exists.
func (s *Session) MaterializeHookScript(cmd, target, sourceTool string, dryRun bool) error {
	basename, ok := hookBasename(cmd, target)
	if !ok {
		return nil
	}
	body, mode, ok, err := s.findHookScriptBody(basename, target, sourceTool)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return s.writeFileWithMode("."+target+"/hooks/"+basename, string(body), mode, true, dryRun)
}

func (s *Session) MaterializedHookScriptBody(cmd, target, sourceTool string) ([]byte, bool, error) {
	basename, ok := hookBasename(cmd, target)
	if !ok || s.IsUnmanaged("."+target+"/hooks/"+basename) {
		return nil, false, nil
	}
	body, _, found, err := s.findHookScriptBody(basename, target, sourceTool)
	return body, found, err
}

func (s *Session) MaterializedHookScriptBodies(cmd, target, sourceTool string, metadata ...map[string]any) ([][]byte, error) {
	meta := hookRootMeta(target, metadata)
	literal := len(StringSlice(meta["args"])) > 0
	scripts, err := s.NeutralHookScripts(cmd, target, agnosticScriptsDir, HookScriptsDir(target), literal)
	if err != nil {
		return nil, err
	}
	var bodies [][]byte
	for _, script := range scripts {
		if !s.IsUnmanaged(script.Path) {
			bodies = append(bodies, script.Body)
		}
	}
	cmd = RewriteNeutralHookPath(cmd, ".", literal)
	body, found, err := s.MaterializedHookScriptBody(s.RewriteHookPath(cmd, target, metadata...), target, sourceTool)
	if err != nil {
		return nil, err
	}
	if found {
		bodies = append(bodies, body)
	}
	return bodies, nil
}

// SourceToolFromHookCommand extracts the `.<tool>/hooks/` segment from
// cmd. Recognizes bare paths (`.codex/hooks/x.sh`) and shell-expansion
// wrappers (`"$(git rev-parse --show-toplevel)/.codex/hooks/x.sh"`) so
// the spec origin survives the round-trip through hooks.json. Returns
// ("", false) when cmd contains no recognized sibling-tool segment.
func SourceToolFromHookCommand(cmd string) (string, bool) {
	for _, prefix := range hookSiblingPrefixes {
		if hasHookSegment(cmd, prefix) {
			// strip leading "." and trailing "/hooks/" to recover tool name
			return prefix[1 : len(prefix)-len("/hooks/")], true
		}
	}
	return "", false
}

// hookBasename returns the script filename trailing a `.<target>/hooks/`
// segment in cmd. Scans the whole command so a shell-expansion wrapped
// path (the form codex hooks.json uses) still yields a basename. The
// basename ends at the first `/`, quote, whitespace, shell operator, or
// end of string so what follows the path does not bleed into the
// filename.
func hookBasename(cmd, target string) (string, bool) {
	segment := "." + target + "/hooks/"
	idx := indexHookSegment(cmd, segment)
	if idx < 0 {
		return "", false
	}
	rest := cmd[idx+len(segment):]
	end := len(rest)
	for i, r := range rest {
		if strings.ContainsRune("/\"' \t\n;|&()<>", r) {
			end = i
			break
		}
	}
	basename := rest[:end]
	if basename == "" {
		return "", false
	}
	return basename, true
}

// hasHookSegment reports whether cmd contains the sibling-tool hooks
// prefix at a path boundary — either at the start of cmd or preceded by
// a character that cannot be part of a directory name (`/`, `"`, `'`).
func hasHookSegment(cmd, segment string) bool {
	return indexHookSegment(cmd, segment) >= 0
}

// indexHookSegment finds a segment at the start or after whitespace, a slash, or a quote.
// The boundary check stops
// false positives when, say, a hook command embeds a literal string
// that happens to contain `.codex/hooks/` mid-token.
func indexHookSegment(cmd, segment string) int {
	from := 0
	for from <= len(cmd)-len(segment) {
		i := strings.Index(cmd[from:], segment)
		if i < 0 {
			return -1
		}
		abs := from + i
		if abs == 0 {
			return abs
		}
		switch cmd[abs-1] {
		case '/', '"', '\'', ' ', '\t', '\n', ';', '|', '&', '(', ')':
			return abs
		}
		from = abs + 1
	}
	return -1
}

// findHookScriptBody walks the agnostic scripts stash in lookup order
// and returns the first non-empty body found. The boolean reports
// whether anything was loaded; the error channel surfaces real I/O
// failures while a plain "no script stashed" is communicated via the
// (nil, 0, false, nil) return.
func (s *Session) findHookScriptBody(basename, target, sourceTool string) ([]byte, os.FileMode, bool, error) {
	return s.findHookScriptBodyIn(agnosticScriptsDir, basename, target, sourceTool)
}

func (s *Session) findHookScriptBodyIn(dir, basename, target, sourceTool string, confined ...bool) ([]byte, os.FileMode, bool, error) {
	candidates := []string{
		filepath.Join(dir, target, basename),
	}
	if sourceTool != "" && sourceTool != target {
		candidates = append(candidates, filepath.Join(dir, sourceTool, basename))
	}
	candidates = append(candidates, filepath.Join(dir, basename))

	// A cloned repository can commit a script, or the scripts folder, as
	// a link to the user's own files, and a hook command names any file
	// below it. So a project script must resolve inside the project or
	// the spec folder, where a spec folder that is itself a link counts
	// at its target. Another scripts folder, such as a built-in's or the
	// user configuration's, holds its own files wherever it is.
	roots := []string{dir}
	if dir == agnosticScriptsDir {
		roots = []string{".", config.SourceBaseDir}
	}
	files := s.ProjectFileAccess()
	for _, path := range candidates {
		candidate := path
		if len(confined) > 0 && confined[0] {
			// A preview copy holds a plain file where a link leads into
			// a folder it leaves out, so the project's script is asked
			// first, as the real run asks it.
			if original, ok := files.PreviewOriginal(path); ok {
				if originalDir, ok := files.PreviewOriginal(dir); ok {
					_, err := confinedHookScript(path, original, originalDir)
					if _, refused := errors.AsType[*projectfs.LinkRefusal](err); refused {
						return nil, 0, false, err
					}
				}
			}
			resolved, err := confinedHookScript(path, path, dir)
			if IsAbsent(err) {
				continue
			}
			if err != nil {
				return nil, 0, false, err
			}
			path = resolved
		}
		body, mode, ok, err := s.readHookCandidate(path, candidate, roots)
		if err != nil {
			return nil, 0, false, err
		}
		if ok {
			return body, mode, true, nil
		}
	}
	return nil, 0, false, nil
}

// confinedHookScript returns where the script at file, named path,
// resolves, and refuses one that resolves outside the scripts folder
// dir. A missing script is an error IsAbsent reports.
func confinedHookScript(path, file, dir string) (string, error) {
	resolved, err := canonicalHookPath(file)
	if IsAbsent(err) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	root, err := canonicalHookPath(dir)
	if err != nil {
		return "", fmt.Errorf("%s: %w", dir, err)
	}
	relative, err := filepath.Rel(root, resolved)
	if err != nil || !fs.ValidPath(filepath.ToSlash(relative)) {
		return "", projectfs.RefuseRead(path, "refusing to read %s: the shared hook script resolves outside the scripts directory, to %s; replace it with a copy of the file", path, resolved)
	}
	return resolved, nil
}

func canonicalHookPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

// readHookCandidate reads the script at path, written as named in the
// scripts folder, and returns (body, mode, true) when the file exists.
// Returns (nil, 0, false, nil) when path is absent so the caller can try
// the next candidate without special-casing fs.ErrNotExist in every
// loop. A script that resolves outside roots is a link refusal.
func readHookCandidate(path, named string, roots []string) ([]byte, os.FileMode, bool, error) {
	return (*Session)(nil).readHookCandidate(path, named, roots)
}

func (s *Session) readHookCandidate(path, named string, roots []string) ([]byte, os.FileMode, bool, error) {
	info, err := os.Stat(path)
	if IsAbsent(err) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("stat %s: %w", path, err)
	}
	if projectfs.IsPipeOrDevice(info.Mode()) {
		return nil, 0, false, fmt.Errorf("read %s: %w", path, projectfs.ErrNotRegularFile)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, false, nil
	}
	body, err := s.ProjectFileAccess().ReadLinkedFile(named, roots...)
	if _, refused := errors.AsType[*projectfs.LinkRefusal](err); refused {
		return nil, 0, false, err
	}
	if projectfs.NamesFile(err) {
		return nil, 0, false, err
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("read %s: %w", path, err)
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o755
	}
	return body, mode, true, nil
}

// NeutralHookScriptNames returns the files under .agnostic-ai/scripts/
// that command runs, as slash paths relative to that folder.
func NeutralHookScriptNames(command string, literal bool) []string {
	var names []string
	for _, ref := range neutralHookReferences(command, literal) {
		names = append(names, ref.name)
	}
	return names
}

// WriteHooksJSON writes doc, a target's rendered hooks, as indented JSON to
// target's hooks file (outputs.<target>.hooks-file, else defaultFile), along
// with the scripts the neutral hooks in hooks run.
func (s *Session) WriteHooksJSON(cfg *config.Config, target, defaultFile string, hooks []spec.Entry, doc any, dryRun bool) error {
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	path := OutputHooksFile(cfg, target, defaultFile)
	if err := s.MaterializeNeutralHookScripts(hooks, target, HookScriptsDir(target), dryRun); err != nil {
		return err
	}
	return s.WriteFile(path, string(body)+"\n", dryRun)
}
