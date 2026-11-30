package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// memoryIndexLineCap matches the cap the shared-memory skill keeps the
// index under, since every session loads the whole index.
const memoryIndexLineCap = 100

const memoryIndexFile = "MEMORY.md"

// memoryStore is one shared memory folder and its index.
type memoryStore struct {
	scope string
	dir   string
}

var defaultMemoryStores = []memoryStore{
	{scope: "project", dir: filepath.Dir(filepath.FromSlash(adapters.ProjectMemoryIndexPath))},
	{scope: "personal", dir: filepath.Dir(filepath.FromSlash(adapters.PersonalMemoryIndexPath))},
}

// memoryCommandRoot returns the project the memory commands work on, as
// a resolved absolute path, or "." when it is the working directory. It
// is the nearest folder, from the working directory up, with a config or
// a memory store. The walk never leaves the checkout: it stops at the
// root Git reports or, when Git reports none, at the nearest folder with
// a .git entry, since a nested checkout is not part of the project
// around it. With nothing found the checkout root is the project, and
// with no checkout the working directory is, as before.
func memoryCommandRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	wd = canonicalDir(wd)
	// gitquery drops GIT_DIR and GIT_WORK_TREE, which a hook inherits and
	// which may name another checkout.
	top := ""
	if out, err := gitquery.Toplevel(wd); err == nil {
		top = canonicalDir(out)
	}
	isUser := userRootMatcher()
	found := ""
	for dir := wd; ; {
		// The user source root is no project, but main worked in it when
		// it was the working directory itself.
		if dir == wd || !isUser(dir) {
			if _, _, missing := config.ResolveConfigPath(dir); missing == nil || memoryStoreIn(dir) {
				found = dir
				break
			}
		}
		if top == "" {
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				top = dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir || top != "" && sameFileOnDisk(dir, top) {
			break
		}
		dir = parent
	}
	if found == "" && top != "" && !isUser(top) {
		found = top
	}
	if found == "" || found == wd {
		return "."
	}
	return found
}

// memoryCommandProject returns memoryCommandRoot as an absolute path,
// for the commands that print or write absolute folders. It keeps their
// error where the working directory is in no project and no checkout.
func memoryCommandProject() (string, error) {
	if memoryProjectRoot("") == "" {
		return "", errors.New("no project found: run this inside a project with an agnostic-ai.yaml or a Git checkout")
	}
	root := memoryCommandRoot()
	if root != "." {
		return root, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("working directory: %w", err)
	}
	return canonicalDir(wd), nil
}

// memoryStoreIn reports whether dir holds a checkout memory folder.
func memoryStoreIn(dir string) bool {
	for _, s := range defaultMemoryStores {
		if info, err := os.Stat(filepath.Join(dir, s.dir)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// memoryStoresFrom returns the stores of the project at root, each
// folder joined to root.
func memoryStoresFrom(root string) ([]memoryStore, error) {
	stores, err := memoryStoresAt(root)
	if err != nil || root == "." {
		return stores, err
	}
	out := slices.Clone(stores)
	for i := range out {
		if !filepath.IsAbs(out[i].dir) {
			out[i].dir = filepath.Join(root, out[i].dir)
		}
	}
	return out, nil
}

// memoryShownPath returns how the memory commands print a path of the
// project at root: from the working directory when that names the same
// file, which a working directory reached through a link may not, and
// in full otherwise. A path outside the project prints as it is.
func memoryShownPath(root string) func(string) string {
	if root == "." {
		return func(path string) string { return path }
	}
	base := root
	if wd, err := os.Getwd(); err == nil {
		if up, err := filepath.Rel(canonicalDir(wd), root); err == nil && sameFileOnDisk(filepath.Join(wd, up), root) {
			base = up
		}
	}
	return func(path string) string {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return path
		}
		return filepath.Join(base, rel)
	}
}

// memoryNoStoreNotice says that neither store folder exists.
func memoryNoStoreNotice(stores []memoryStore, shown func(string) string) string {
	return fmt.Sprintf("No memory store found in %s/ or %s/.", filepath.ToSlash(shown(stores[0].dir)), filepath.ToSlash(shown(stores[1].dir)))
}

// memoryStoresAt returns the stores of the project at root. A project
// with no config has the checkout stores. A config that does not load is
// an error: it may set memory.personal: repo, and the checkout folder
// would be the wrong one to save to.
func memoryStoresAt(root string) ([]memoryStore, error) {
	cfg, err := config.Load(root)
	if err != nil {
		if _, _, missing := config.ResolveConfigPath(root); missing != nil {
			return defaultMemoryStores, nil
		}
		return nil, err
	}
	if !cfg.RepoPersonalMemory() {
		return defaultMemoryStores, nil
	}
	dir, err := adapters.PersonalMemoryDir(cfg, root)
	if err != nil {
		return nil, err
	}
	return []memoryStore{defaultMemoryStores[0], {scope: "personal", dir: dir}}, nil
}

func (s memoryStore) indexPath() string { return filepath.Join(s.dir, memoryIndexFile) }

// memoryTopic is one fact file and its frontmatter.
type memoryTopic struct {
	file, name, description, typ string
}

// memoryEntry is an index line that links a file.
type memoryEntry struct {
	line   int
	text   string
	title  string
	target string
}

// memoryContents is a store as it is on disk.
type memoryContents struct {
	memoryStore
	index   []string
	entries []memoryEntry
	topics  []memoryTopic
}

var memoryIndexEntry = regexp.MustCompile(`^\s*[-*+]\s+\[([^\]]*)\]\(`)
var memoryLinkTitle = regexp.MustCompile(`\s+("(\\.|[^"\\])*"|'(\\.|[^'\\])*'|\([^()]*\))\s*$`)

// loadMemoryStore reads s, or reports false when its folder is missing,
// as the personal store is in CI.
func loadMemoryStore(s memoryStore) (memoryContents, bool, error) {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return memoryContents{}, false, nil
	}
	if err != nil {
		return memoryContents{}, false, fmt.Errorf("%s: %w", s.dir, err)
	}
	c := memoryContents{memoryStore: s}
	for _, f := range files {
		if f.IsDir() || filepath.Ext(f.Name()) != ".md" || f.Name() == memoryIndexFile {
			continue
		}
		text, err := readMemoryFile(filepath.Join(s.dir, f.Name()))
		if err != nil {
			return memoryContents{}, false, err
		}
		c.topics = append(c.topics, parseMemoryTopic(f.Name(), text))
	}
	index, err := readMemoryFile(s.indexPath())
	if errors.Is(err, fs.ErrNotExist) {
		return c, true, nil
	}
	if err != nil {
		return memoryContents{}, false, err
	}
	if index != "" {
		c.index = strings.Split(strings.TrimSuffix(index, "\n"), "\n")
	}
	c.entries = memoryIndexEntries(c.index)
	return c, true, nil
}

// memoryIndexEntries returns the index lines that link a file in the
// store, numbered from 1.
func memoryIndexEntries(index []string) []memoryEntry {
	var out []memoryEntry
	for i, line := range index {
		m := memoryIndexEntry.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		link, ok := memoryLinkDestination(line[m[1]:])
		if !ok {
			continue
		}
		if target, ok := memoryLinkTarget(link); ok {
			out = append(out, memoryEntry{line: i + 1, text: strings.TrimRight(line, " \t"), title: line[m[2]:m[3]], target: target})
		}
	}
	return out
}

func memoryLinkDestination(text string) (string, bool) {
	depth := 0
	var quote byte
	angle := false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch == '\\' && i+1 < len(text) {
			i++
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if angle {
			if ch == '>' {
				angle = false
			}
			continue
		}
		switch ch {
		case '<':
			angle = true
		case '"', '\'':
			if i > 0 && (text[i-1] == ' ' || text[i-1] == '\t') {
				quote = ch
			}
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return text[:i], true
			}
			depth--
		case '\n', '\r':
			return "", false
		}
	}
	return "", false
}

func readMemoryFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n"), nil
}

func parseMemoryTopic(file, text string) memoryTopic {
	t := memoryTopic{file: file}
	_, _, meta := claudeFrontmatter(text)
	t.name, _ = meta["name"].(string)
	t.description, _ = meta["description"].(string)
	if m, ok := meta["metadata"].(map[string]any); ok {
		t.typ, _ = m["type"].(string)
	}
	if t.typ == "" {
		// Claude Code's auto memory writes the type at the top level.
		t.typ, _ = meta["type"].(string)
	}
	return t
}

// memoryLinkTarget returns the store-relative file a link names, or
// false for a URL or an anchor in the index itself.
func memoryLinkTarget(link string) (string, bool) {
	link = strings.TrimSpace(memoryLinkTitle.ReplaceAllString(link, ""))
	if strings.HasPrefix(link, "<") && strings.HasSuffix(link, ">") {
		link = link[1 : len(link)-1]
	}
	if strings.Contains(link, "://") || strings.HasPrefix(link, "#") || strings.HasPrefix(link, "mailto:") {
		return "", false
	}
	link, _, _ = strings.Cut(link, "#")
	if decoded, err := url.PathUnescape(link); err == nil {
		link = decoded
	}
	return filepath.Clean(filepath.FromSlash(link)), true
}

func anyMemoryStore(stores []memoryStore) bool {
	for _, s := range stores {
		if info, err := os.Stat(s.dir); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func (c memoryContents) linked() map[string]bool {
	out := map[string]bool{}
	for _, e := range c.entries {
		out[e.target] = true
	}
	return out
}

// memoryHookName is the built-in hook that runs `hook memory`.
const memoryHookName = "memory-session-start"

// memoryDroppedShown caps the fact files a hook finding lists.
const memoryDroppedShown = 10

// memoryReaders splits the targets that load the memory indexes: hook
// targets get them through `hook memory`, cut at memoryContextLimit;
// whole targets import, list, or read them in full. cfg is the project
// config, set only with the memory built-in on.
type memoryReaders struct {
	hook, whole []string
	cfg         *config.Config
}

// projectMemoryReaders returns how each target of cfg loads memory. With
// the memory built-in off no target loads it.
func projectMemoryReaders(cfg *config.Config, bundle spec.Bundle) memoryReaders {
	var r memoryReaders
	if cfg == nil || !slices.Contains(cfg.Builtins, memoryBuiltin) {
		return r
	}
	r.cfg = cfg
	for _, target := range cfg.Targets {
		if slices.ContainsFunc(bundle.HooksFor(target), func(e spec.Entry) bool {
			return e.Name == memoryHookName || target == "cline" && e.Name == "memory-cline-task-start" || target == "windsurf" && e.Name == "memory-windsurf-session-start" || target == "trae" && e.Name == "memory-trae-session-start"
		}) {
			r.hook = append(r.hook, target)
		} else {
			r.whole = append(r.whole, target)
		}
	}
	return r
}

// memoryLintReaders returns the readers of the project at root, or none
// when it has no config.
func memoryLintReaders(root string, out runOutput) (memoryReaders, error) {
	if _, _, missing := config.ResolveConfigPath(root); missing != nil {
		return memoryReaders{}, nil
	}
	cfg, bundle, err := loadProject(root, out)
	if err != nil {
		return memoryReaders{}, err
	}
	return projectMemoryReaders(cfg, bundle), nil
}

// lintMemory checks the stores of the project in the working directory.
func lintMemory(readers memoryReaders) ([]lintFinding, error) {
	return lintMemoryAt(readers, ".")
}

// lintMemoryAt checks the stores of the project at root.
func lintMemoryAt(readers memoryReaders, root string) ([]lintFinding, error) {
	stores, err := memoryStoresFrom(root)
	if err != nil {
		return nil, err
	}
	var (
		out    []lintFinding
		loaded []memoryContents
	)
	for _, s := range stores {
		c, ok, err := loadMemoryStore(s)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c.lint()...)
			loaded = append(loaded, c)
		}
	}
	out = append(out, lintMissingProjectIndex(readers, stores)...)
	size, err := lintMemorySize(readers, loaded, root)
	if err != nil {
		return nil, err
	}
	dark, err := lintMemoryDarkStores(readers, root)
	if err != nil {
		return nil, err
	}
	return append(append(out, size...), dark...), nil
}

// memoryIndexByPath names the targets whose generated files name the
// project index by path, so a missing file loads nothing there: Claude
// Code imports it, Kiro and Antigravity include it, OpenCode and Kilo
// Code list it. A hook or the memory rule skips a missing index.
var memoryIndexByPath = []string{"claude", "kiro", "antigravity", "opencode", "kilo"}

// lintMissingProjectIndex warns when the memory built-in is on, a target
// names the project index by path, and the file is missing (LINT067).
// Personal memory is left out: it is missing in CI and on a fresh clone
// by design.
func lintMissingProjectIndex(readers memoryReaders, stores []memoryStore) []lintFinding {
	if readers.cfg == nil {
		return nil
	}
	var byPath []string
	for _, target := range memoryIndexByPath {
		if slices.Contains(readers.cfg.Targets, target) {
			byPath = append(byPath, target)
		}
	}
	if len(byPath) == 0 {
		return nil
	}
	for _, s := range stores {
		if s.scope != "project" {
			continue
		}
		if _, err := os.Stat(s.indexPath()); !errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return []lintFinding{{
			Code:     "LINT067",
			Severity: lintWarn,
			Path:     s.indexPath(),
			Message:  "the memory built-in is on and the files sync writes for " + strings.Join(byPath, ", ") + " load this index, but it is missing, so they load nothing; run `agnostic-ai memory index` to create it, then commit it",
		}}
	}
	return nil
}

// lintMemorySize warns when the indexes pass memoryContextLimit
// (LINT039). With a hook target it names, on each index, the facts the
// hook cuts; otherwise every reader loads them whole, so it warns on size.
// loaded holds the stores of the project at root.
func lintMemorySize(readers memoryReaders, loaded []memoryContents, root string) ([]lintFinding, error) {
	if len(readers.hook)+len(readers.whole) == 0 {
		return nil, nil
	}
	indexes, scopes, err := memoryHookIndexes(root)
	if err != nil {
		return nil, err
	}
	var (
		files []memoryIndex
		of    []memoryContents
	)
	for _, index := range indexes {
		// The hook names an index in the project from root, as the
		// stores do once memoryStoresFrom joins them.
		path := index.path
		if root != "." && !filepath.IsAbs(filepath.FromSlash(path)) {
			path = filepath.ToSlash(filepath.Join(root, filepath.FromSlash(path)))
		}
		for _, c := range loaded {
			if filepath.ToSlash(c.indexPath()) == path {
				files, of = append(files, index), append(of, c)
			}
		}
	}
	if len(readers.hook) == 0 {
		return lintMemoryWholeSize(readers.whole, files, of), nil
	}
	context := memoryContext(indexes, scopes)
	var out []lintFinding
	for i, c := range of {
		dropped := c.droppedFrom(context, files[i])
		if len(dropped) == 0 {
			continue
		}
		list := strings.Join(dropped[:min(len(dropped), memoryDroppedShown)], ", ")
		if more := len(dropped) - memoryDroppedShown; more > 0 {
			list += fmt.Sprintf(", and %d more", more)
		}
		out = append(out, lintFinding{
			Code:     "LINT039",
			Severity: lintWarn,
			Path:     c.indexPath(),
			Message: fmt.Sprintf("the session-start hook keeps the first %d bytes of the memory indexes, so these %s facts never load on %s: %s; merge or shorten facts",
				memoryContextLimit, c.scope, strings.Join(readers.hook, ", "), list),
		})
	}
	return out, nil
}

// lintMemoryWholeSize warns on the largest index when the indexes
// together pass memoryContextLimit.
func lintMemoryWholeSize(whole []string, files []memoryIndex, of []memoryContents) []lintFinding {
	total, largest := 0, -1
	for i, index := range files {
		total += len(index.text)
		if largest < 0 || len(index.text) > len(files[largest].text) {
			largest = i
		}
	}
	if total <= memoryContextLimit {
		return nil
	}
	return []lintFinding{{
		Code:     "LINT039",
		Severity: lintWarn,
		Path:     of[largest].indexPath(),
		Message: fmt.Sprintf("the memory indexes are %d bytes, over %d, and %s load them in full every session; merge or shorten facts",
			total, memoryContextLimit, strings.Join(whole, ", ")),
	}}
}

// droppedFrom returns, once each, the files of the facts whose every
// index line context, the hook output, cuts. A line cut partway still
// shows its link, so it counts as kept. It compares the index as the hook
// prints it, hidden characters left out.
func (c memoryContents) droppedFrom(context string, index memoryIndex) []string {
	lines := strings.Split(index.body(), "\n")
	kept := 0
	if at := strings.Index(context, index.header()); at >= 0 {
		shown := strings.Split(context[at+len(index.header()):], "\n")
		for kept < len(lines) && kept < len(shown) {
			if shown[kept] == lines[kept] {
				kept++
				continue
			}
			if shown[kept] != "" && strings.HasPrefix(lines[kept], shown[kept]) && memoryIndexEntry.MatchString(shown[kept]) {
				kept++
			}
			break
		}
	}
	keptFiles := map[string]bool{}
	for _, e := range c.entries {
		if e.line <= kept {
			keptFiles[e.target] = true
		}
	}
	var dropped []string
	for _, e := range c.entries {
		if !keptFiles[e.target] {
			keptFiles[e.target] = true
			dropped = append(dropped, filepath.ToSlash(e.target))
		}
	}
	return dropped
}

func (c memoryContents) lint() []lintFinding {
	var out []lintFinding
	index := c.indexPath()
	if len(c.index) > memoryIndexLineCap {
		out = append(out, lintFinding{
			Code:     "LINT039",
			Severity: lintWarn,
			Path:     index,
			Message:  fmt.Sprintf("the %s memory index has %d lines, over the %d every session should load; merge or drop facts", c.scope, len(c.index), memoryIndexLineCap),
		})
	}
	for _, e := range c.entries {
		if _, err := os.Stat(filepath.Join(c.dir, e.target)); err != nil {
			out = append(out, lintFinding{
				Code:     "LINT040",
				Severity: lintError,
				Path:     index,
				Message:  fmt.Sprintf("line %d links %s, which does not exist; restore the file or run `agnostic-ai memory index`", e.line, filepath.ToSlash(e.target)),
			})
		}
	}
	linked := c.linked()
	for _, t := range c.topics {
		if !linked[t.file] {
			out = append(out, lintFinding{
				Code:     "LINT041",
				Severity: lintWarn,
				Path:     filepath.Join(c.dir, t.file),
				Message:  "no line in " + memoryIndexFile + " links this fact, so tools never load it; run `agnostic-ai memory index`",
			})
		}
	}
	files := []string{index}
	for _, t := range c.topics {
		files = append(files, filepath.Join(c.dir, t.file))
	}
	for _, path := range files {
		out = append(out, lintMemorySecrets(path)...)
		out = append(out, lintMemoryHidden(path, c.hiddenSeverity())...)
	}
	return out
}

// memorySecretIn reports a credential by its shape alone: a token by its
// prefix, a URL password or credential parameter, or a Bearer token.
// The name checks import also runs on MCP values read prose such as
// `KEY=value` as a secret.
func memorySecretIn(line string) bool {
	text := preview.DetectorText(line)
	if preview.TokenIn(text) || memoryBearerIn(text) {
		return true
	}
	for _, word := range strings.Fields(text) {
		if strings.Contains(word, "://") && preview.URLCredentialIn(word) {
			return true
		}
	}
	return false
}

// memoryBearerIn finds a `Bearer` token with a digit and 16 or more
// characters, so prose such as "bearer authentication." does not count.
func memoryBearerIn(text string) bool {
	for _, token := range preview.BearerTokens(text) {
		token = strings.TrimRight(token, ".,;:!?)`")
		if len(token) >= 16 && strings.ContainsAny(token, "0123456789") && !strings.Contains(token, preview.RefSentinel) {
			return true
		}
	}
	return false
}

// lintMemorySecrets flags each line that holds a credential. The finding
// names the line, never the value, since lint output lands in CI logs.
func lintMemorySecrets(path string) []lintFinding {
	text, err := readMemoryFile(path)
	if err != nil {
		return nil
	}
	var out []lintFinding
	for i, line := range strings.Split(text, "\n") {
		if memorySecretIn(line) {
			out = append(out, lintFinding{
				Code:     "LINT042",
				Severity: lintError,
				Path:     path,
				Message:  fmt.Sprintf("line %d looks like a secret; every tool reads memory as plain text, so remove it and keep the secret out of the repository", i+1),
			})
		}
	}
	return out
}

// rebuildIndex returns the index without conflict markers, dead links,
// or repeated links, then a line for each fact no line links, by file
// name. Every other line stays: personal memory has no Git copy.
func (c memoryContents) rebuildIndex() string {
	entryAt := map[int]memoryEntry{}
	for _, e := range c.entries {
		entryAt[e.line] = e
	}
	var lines []string
	seen := map[string]bool{}
	for i, line := range c.index {
		if e, ok := entryAt[i+1]; ok {
			outside := filepath.IsAbs(e.target) || e.target == ".." || strings.HasPrefix(e.target, ".."+string(filepath.Separator))
			if outside {
				lines = append(lines, e.text)
				continue
			}
			_, err := os.Stat(filepath.Join(c.dir, e.target))
			if !errors.Is(err, fs.ErrNotExist) && !seen[e.target] {
				seen[e.target] = true
				lines = append(lines, e.text)
			}
			continue
		}
		if !memoryConflictMarker(line) {
			lines = append(lines, line)
		}
	}
	for _, t := range c.topics {
		if seen[t.file] {
			continue
		}
		lines = append(lines, t.indexLine())
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func memoryConflictMarker(line string) bool {
	for _, marker := range []string{"<<<<<<<", "|||||||", "=======", ">>>>>>>"} {
		if line == marker || strings.HasPrefix(line, marker+" ") {
			return true
		}
	}
	return false
}

func (t memoryTopic) title() string {
	if t.name != "" {
		return t.name
	}
	return strings.TrimSuffix(t.file, ".md")
}

// indexLine is the index line a fact gets from its frontmatter:
// `- [name](file.md): description`.
func (t memoryTopic) indexLine() string {
	line := "- [" + t.title() + "](" + url.PathEscape(t.file) + ")"
	if d := strings.TrimSpace(t.description); d != "" {
		line += ": " + d
	}
	return line
}

func newMemoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "Check, list, rebuild, and import the shared memory.",
		Long: "Works on the shared memory stores of the project the working directory is in: project memory in " +
			filepath.ToSlash(defaultMemoryStores[0].dir) + "/ and personal memory in " + filepath.ToSlash(defaultMemoryStores[1].dir) +
			"/, or in the repository store with memory.personal: repo. A store whose folder is missing is skipped. " +
			"Every subcommand finds the project from any folder below its root.",
	}
	cmd.AddCommand(newMemoryLintCmd(), newMemoryIndexCmd(), newMemoryListCmd(), newMemoryPathCmd(), newMemoryImportCmd())
	return rejectUnknownSubcommands(cmd)
}

func newMemoryLintCmd() *cobra.Command {
	var strict, asJSON bool
	cmd := &cobra.Command{
		Use:   "lint",
		Short: "Run only the memory lint checks.",
		Long: "Reports an index over 100 lines, or indexes over 6,000 bytes together, naming the facts the session-start hook drops (LINT039), an index line whose file is missing (LINT040), " +
			"a fact no index line links (LINT041), a line that looks like a secret (LINT042), a store whose facts no longer load (LINT043), a line with hidden characters (LINT044), and, with the memory built-in on, a missing project index (LINT067). " +
			"`lint` and `doctor` report the same findings. Exit code 1 on error findings, or on " +
			"warnings with --strict. --json prints the findings in the `lint --json` format.",
		Example: `  agnostic-ai memory lint
  agnostic-ai memory lint --json | jq -r '.findings[].code'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root := memoryCommandRoot()
			readers, err := memoryLintReaders(root, outputFor(cmd))
			if err != nil {
				return err
			}
			findings, err := lintMemoryAt(readers, root)
			if err != nil {
				return err
			}
			shown := memoryShownPath(root)
			for i := range findings {
				findings[i].Path = shown(findings[i].Path)
			}
			if asJSON {
				return printLintJSON(cmd, "memory lint", findings, strict)
			}
			// No store leaves only LINT067 to report, after the notice.
			if stores, err := memoryStoresFrom(root); err != nil || !anyMemoryStore(stores) {
				if err != nil {
					stores = defaultMemoryStores
				}
				cmd.Println(memoryNoStoreNotice(stores, shown))
				if len(findings) == 0 {
					return nil
				}
			} else if len(findings) == 0 {
				cmd.Println("ok, no memory findings")
				return nil
			}
			printLintFindings(cmd, findings)
			return lintExitErr(findings, strict)
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "Treat warnings as errors.")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print findings as JSON on stdout.")
	return cmd
}

func newMemoryIndexCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "index",
		Short: "Rebuild each MEMORY.md from its fact files.",
		Long: "Rewrites each store's MEMORY.md without merge conflict markers, links to missing " +
			"files, or repeated links. Every other line keeps its text and order. A fact without " +
			"a line gets `- [name](file.md): description` from its frontmatter. With the memory " +
			"built-in on, it creates a missing project index, empty when there are no facts.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root := memoryCommandRoot()
			stores, err := memoryStoresFrom(root)
			if err != nil {
				return err
			}
			readers, err := memoryLintReaders(root, outputFor(cmd))
			if err != nil {
				return err
			}
			shown := memoryShownPath(root)
			// status prints one routine line per index, which --quiet drops.
			status := func(index, state string) {
				if outputFor(cmd).verbosity != levelQuiet {
					cmd.Printf("%s: %s\n", filepath.ToSlash(shown(index)), state)
				}
			}
			found := false
			for _, s := range stores {
				c, ok, err := loadMemoryStore(s)
				if err != nil {
					return err
				}
				if created, err := createProjectIndex(s, c, ok, readers); err != nil {
					return err
				} else if created {
					found = true
					status(s.indexPath(), fmt.Sprintf("created, %d fact%s", len(c.topics), plural(len(c.topics))))
					continue
				}
				if !ok {
					continue
				}
				found = true
				index := c.rebuildIndex()
				current := ""
				if len(c.index) > 0 {
					current = strings.Join(c.index, "\n") + "\n"
				}
				if index == current {
					status(c.indexPath(), "up to date")
					continue
				}
				if err := os.WriteFile(c.indexPath(), []byte(index), 0o644); err != nil {
					return fmt.Errorf("%s: %w", c.indexPath(), err)
				}
				status(c.indexPath(), fmt.Sprintf("rebuilt, %d fact%s", len(c.topics), plural(len(c.topics))))
			}
			if !found && outputFor(cmd).verbosity != levelQuiet {
				cmd.Println(memoryNoStoreNotice(stores, shown))
			}
			return nil
		},
	}
}

// createProjectIndex writes the project index when the memory built-in
// is on and the file is missing, so Claude Code's import of it and the
// tools that list it find a file. It reports whether it wrote one.
func createProjectIndex(s memoryStore, c memoryContents, loaded bool, readers memoryReaders) (bool, error) {
	if s.scope != "project" || readers.cfg == nil {
		return false, nil
	}
	if _, err := os.Stat(s.indexPath()); !errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if !loaded {
		c = memoryContents{memoryStore: s}
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return false, fmt.Errorf("%s: %w", s.dir, err)
	}
	if err := os.WriteFile(s.indexPath(), []byte(c.rebuildIndex()), 0o644); err != nil {
		return false, fmt.Errorf("%s: %w", s.indexPath(), err)
	}
	return true, nil
}

func newMemoryListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List each fact's scope, type, and title.",
		Long: "Prints one line per fact file, project memory first, in index order. The title is " +
			"the index line's link text, or the fact's name when no line links it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root := memoryCommandRoot()
			stores, err := memoryStoresFrom(root)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			found, rows := false, 0
			for _, s := range stores {
				c, ok, err := loadMemoryStore(s)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				found = true
				for _, f := range c.facts() {
					rows++
					typ := f.typ
					if typ == "" {
						typ = "-"
					}
					_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", c.scope, typ, f.name)
				}
			}
			if rows == 0 && outputFor(cmd).verbosity != levelQuiet {
				notice := "No facts."
				if !found {
					notice = memoryNoStoreNotice(stores, memoryShownPath(root))
				}
				_, _ = fmt.Fprintln(w, notice)
			}
			return w.Flush()
		},
	}
}

// facts returns the topics in index order, then the unlinked ones, each
// named by its index title when it has one.
func (c memoryContents) facts() []memoryTopic {
	byFile := map[string]memoryTopic{}
	for _, t := range c.topics {
		byFile[t.file] = t
	}
	var out []memoryTopic
	for _, e := range c.entries {
		t, ok := byFile[e.target]
		if !ok {
			continue
		}
		delete(byFile, e.target)
		t.name = e.title
		out = append(out, t)
	}
	for _, t := range c.topics {
		if _, ok := byFile[t.file]; ok {
			t.name = t.title()
			out = append(out, t)
		}
	}
	return out
}

func newMemoryPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print each memory folder's absolute path.",
		Long: "Prints one line per store, project memory first: its scope, then its absolute folder. " +
			"It finds the project from the working directory or any folder below it, and prints a folder " +
			"that does not exist yet. With memory.personal: repo, every worktree of the repository gets " +
			"the same personal folder. Tools with no session-start hook run this to find where to save.",
		Example: "  agnostic-ai memory path",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := memoryCommandProject()
			if err != nil {
				return err
			}
			stores, err := memoryStoresAt(root)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, store := range stores {
				dir := store.dir
				if !filepath.IsAbs(dir) {
					dir = filepath.Join(root, dir)
				}
				_, _ = fmt.Fprintf(w, "%s\t%s\n", store.scope, filepath.ToSlash(dir))
			}
			return w.Flush()
		},
	}
}
