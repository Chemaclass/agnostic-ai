package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// renderConfig builds agnostic-ai.yaml for the given targets list, in
// the order provided. A base other than the default writes `sources:`
// with paths nested under it; base="." writes paths at the project
// root. gitignoreEnabled adds `gitignore: { enabled: true }` so `sync`
// writes the managed block listing every adapter-emitted path. version
// pins the schema comment to that release and, for a stable release,
// requires that release or a later one.
func renderConfig(base string, targets []string, gitignoreEnabled bool, version string, memoryEnabled bool) string {
	var sb strings.Builder
	sb.WriteString("# yaml-language-server: $schema=" + schemaURL(version) + "\n")
	sb.WriteString("version: 1\n")
	if release, ok := companionapp.StableReleaseVersion(version); ok {
		sb.WriteString("requires: \"" + config.AdoptRequirement("", release) + "\"\n")
	}
	if memoryEnabled {
		sb.WriteString("builtins: [handoff, memory]\n")
	} else {
		sb.WriteString("builtins: [handoff]\n")
	}
	if !isDefaultBase(base) {
		prefix := ""
		if base != "." {
			prefix = filepath.ToSlash(base) + "/"
		}
		sb.WriteString("\nsources:\n")
		for _, k := range scaffoldKinds {
			fmt.Fprintf(&sb, "  %s: %s\n", k, yamlString(prefix+k))
		}
	}
	sb.WriteString("\ntargets:\n")
	for _, t := range targets {
		fmt.Fprintf(&sb, "  - %s\n", t)
	}
	sb.WriteString("\n" + onUnsupportedScaffold)
	if gitignoreEnabled {
		sb.WriteString("\ngitignore:\n  enabled: true\n")
		// Grok refuses project rules it cannot read from committed files.
		if slices.Contains(targets, "grok") {
			sb.WriteString("  commit: [grok:instructions]\n")
		}
	}
	return sb.String()
}

// yamlString writes s as a one-line YAML string value. A value YAML
// reads back unchanged stays plain, so an ordinary path keeps its bytes.
// Any other is double-quoted: a folder named `team #1` would otherwise
// end at the `#`, which starts a comment. A JSON string is a YAML
// double-quoted string.
func yamlString(s string) string {
	if plain, err := yaml.Marshal(s); err == nil && string(plain) == s+"\n" {
		return s
	}
	var quoted strings.Builder
	enc := json.NewEncoder(&quoted)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return strconv.Quote(s)
	}
	return strings.TrimSuffix(quoted.String(), "\n")
}

// schemaURL is the config schema of the release named by version, or
// the one on main for a build that is not a release.
func schemaURL(version string) string {
	ref := "main"
	if release, err := normalizeReleaseVersion(version); err == nil {
		ref = "v" + release
	}
	return "https://raw.githubusercontent.com/Chemaclass/agnostic-ai/" + ref + "/docs/schemas/config.schema.json"
}

// onUnsupportedScaffold keeps warn, since most targets lack some kind
// and error would fail the first sync of `init --all --demo`, and names
// error so a new project learns the stricter setting.
const onUnsupportedScaffold = "# Set to error to fail sync when a target cannot represent a spec.\non-unsupported: warn\n"

// isDefaultBase reports whether base is the source directory config
// assumes when agnostic-ai.yaml has no `sources:`.
func isDefaultBase(base string) bool {
	return base == "" || filepath.ToSlash(filepath.Clean(base)) == config.SourceBaseDir
}

// scaffoldOptions groups the knobs scaffold uses to materialize a fresh
// project. Bundled in a struct so call sites (the init command and a
// dozen tests) self-document via named fields rather than a positional
// list of bools.
type scaffoldOptions struct {
	output runOutput
	Files  projectfs.Access
	// Root is the project directory that receives agnostic-ai.yaml and
	// the .gitignore lines. Almost always ".".
	Root string
	// Base is the parent directory for the source-folder tree
	// (agents/, skills/, ...). Empty defaults to defaultBaseDir;
	// "." writes the folders at Root.
	Base string
	// Targets is written verbatim to the targets: block. Callers must
	// supply at least one entry.
	Targets []string
	// Preset, when set, seeds idiomatic specs for a stack ("go",
	// "ts-react", "python"). Composes with Demo.
	Preset string
	// Demo seeds example specs: a minimal one per source folder,
	// plus the memory-curator skill.
	Demo bool
	// DryRun prints the planned filesystem changes without touching
	// disk.
	DryRun bool
	// GitignoreEnabled persists gitignore.enabled: true into the
	// rendered config so subsequent `sync` runs maintain the managed
	// .gitignore block.
	GitignoreEnabled bool
	MemoryEnabled    bool
	// ImportFollows says the caller imports existing config right after
	// the scaffold. The summary then leaves the next steps to the import,
	// which prints its own, instead of suggesting the import that is
	// about to run.
	ImportFollows bool
	// Version is the running build's version, which pins the schema URL.
	Version string
}

// scaffoldKinds is the source-folder set a scaffold with a custom base
// declares and creates, in `sources:` order. The default base creates
// only the folders demo or preset specs seed; `new` and `import` create
// the rest on first use.
var scaffoldKinds = []string{"agents", "skills", "rules", "hooks", "mcps", "commands", "settings", "reviews", "environments", "ignore"}

// scaffold creates agnostic-ai.yaml at Root and the source-folder tree
// under Base. See scaffoldOptions for the per-field contract.
func scaffold(opts scaffoldOptions) error {
	if opts.Base == "" {
		opts.Base = defaultBaseDir
	}
	cfgPath := filepath.Join(opts.Root, config.ConfigFileName)
	if !opts.DryRun {
		if err := ensureNoExistingConfig(opts.Root, cfgPath); err != nil {
			return err
		}
	}
	if opts.DryRun {
		return scaffoldDryRun(opts, cfgPath)
	}
	return scaffoldWrite(opts, cfgPath)
}

// ensureNoExistingConfig refuses to overwrite an existing project. The
// legacy filename gets a tailored rename hint.
func ensureNoExistingConfig(root, cfgPath string) error {
	// Lstat, so a config that is a symlink counts even when its target is
	// missing: writing through it would create a file outside the project.
	// Any answer but "not there" stops the init.
	switch _, err := os.Lstat(cfgPath); {
	case err == nil:
		return fmt.Errorf("%s already exists, so this folder is already a project: run `agnostic-ai use <tool>` to add a tool, or `agnostic-ai sync`",
			config.ConfigFileName)
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s: %w", cfgPath, err)
	}
	legacy := filepath.Join(root, config.LegacyConfigFileName)
	switch _, err := os.Lstat(legacy); {
	case err == nil:
		return fmt.Errorf("%s already exists (legacy name; rename to %s)",
			config.LegacyConfigFileName, config.ConfigFileName)
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s: %w", legacy, err)
	}
	return nil
}

// scaffoldDryRun prints the filesystem changes scaffold would make
// without touching disk.
func scaffoldDryRun(opts scaffoldOptions, cfgPath string) error {
	fmt.Printf("create: %s\n", cfgPath)
	gitignore := filepath.Join(opts.Root, gitignoreRel(&config.Config{}))
	existing, updated, err := plannedIgnoreFile(gitignore, func(existing string) string {
		return replaceManagedBlock(stripLooseFixedDuplicates(existing), buildManagedBlock(&config.Config{}, nil, nil))
	})
	switch {
	case err != nil:
		return err
	case !projectfs.FileExists(gitignore):
		fmt.Printf("create: %s\n", gitignore)
	case updated != existing:
		fmt.Printf("update: %s\n", gitignore)
	}
	if opts.MemoryEnabled && opts.GitignoreEnabled {
		if inside, err := gitRevParse(context.TODO(), opts.Root, "--is-inside-work-tree"); err == nil && inside == "true" {
			path := filepath.Join(opts.Root, config.LocalOverrideFileName)
			if _, err := os.Lstat(path); os.IsNotExist(err) {
				fmt.Printf("create: %s\n", path)
			} else if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	if index := projectMemoryIndexFor(opts.Root); opts.MemoryEnabled && index != "" {
		if _, err := os.Lstat(index); os.IsNotExist(err) {
			fmt.Printf("create: %s\n", index)
		}
	}
	note := filepath.Join(opts.Root, importer.AgnosticMainFile)
	if !isUserSourceDir(filepath.Dir(note)) {
		if _, err := os.Lstat(note); os.IsNotExist(err) {
			fmt.Printf("create: %s\n", note)
		} else if err != nil {
			return fmt.Errorf("%s: %w", note, err)
		}
	}
	for _, k := range declaredSourceDirs(opts.Base) {
		fmt.Printf("mkdir:  %s\n", filepath.Join(opts.Root, opts.Base, k))
	}
	baseDir := filepath.Join(opts.Root, opts.Base)
	if opts.Demo {
		if err := listDemoFiles(opts.Root, baseDir); err != nil {
			return err
		}
	}
	if opts.Preset != "" {
		if err := listPresetFiles(baseDir, opts.Preset); err != nil {
			return err
		}
	}
	return nil
}

// scaffoldWrite materializes the scaffold on disk and prints the
// post-scaffold guidance.
func scaffoldWrite(opts scaffoldOptions, cfgPath string) error {
	out := opts.output.OrDefault(defaultOutput)
	// The local override is written only when it is missing, so the
	// memory line names it only when this run created it.
	localOverride := filepath.Join(opts.Root, config.LocalOverrideFileName)
	_, statErr := os.Lstat(localOverride)
	hadLocalOverride := !errors.Is(statErr, fs.ErrNotExist)
	if err := writeScaffold(opts, cfgPath); err != nil {
		return err
	}
	if opts.MemoryEnabled {
		if !hadLocalOverride && projectfs.FileExists(localOverride) {
			out.Summaryf("enabled shared memory (personal memory: repo mode, set in %s)\n", config.LocalOverrideFileName)
		} else {
			out.Summaryf("enabled shared memory (builtins in %s)\n", config.ConfigFileName)
		}
	}
	if opts.Demo {
		out.Summaryf("seeded example specs, one per source folder plus the memory-curator skill. delete or edit to taste.\n")
	}
	if opts.Preset != "" {
		out.Summaryf("seeded preset %q. review and tune the rules to match your house style.\n", opts.Preset)
	}
	if opts.ImportFollows {
		printInitialized(opts.Base, opts.Targets, opts.output.OrDefault(defaultOutput))
		return nil
	}
	printNextSteps(opts.Root, opts.Base, opts.Targets, opts.Demo || opts.Preset != "", opts.output.OrDefault(defaultOutput))
	return nil
}

// declaredSourceDirs names the source folders the scaffold creates up
// front: the ones a custom base writes into `sources:`, since validate
// warns about a declared folder that is missing. The default base
// declares none.
func declaredSourceDirs(base string) []string {
	if isDefaultBase(base) {
		return nil
	}
	return scaffoldKinds
}

// checkScaffoldLinks refuses a scaffold that would write through a link
// leading outside the project. It covers every path writeScaffold
// writes besides the config, which is created exclusively and never
// followed: the .gitignore, the starter note, with memory the project
// memory index and the local override, the custom base and the source
// folders it declares, and each demo or preset file. validateInitBase
// reads only the spelling of [dir], and a folder that exists can be such
// a link. It applies the guard sync applies before a write, and runs
// before anything is created.
func checkScaffoldLinks(root, base, preset string, demo, memory bool) error {
	baseDir := filepath.Join(root, base)
	paths := []string{filepath.Join(root, gitignoreRel(&config.Config{}))}
	// The note is written only when missing, into the spec folder, which
	// may be a link to specs shared between projects, as the lock allows.
	note := filepath.Join(root, importer.AgnosticMainFile)
	if _, err := os.Lstat(note); errors.Is(err, fs.ErrNotExist) && !isUserSourceDir(filepath.Dir(note)) {
		if err := projectfs.CheckBookkeepingPath(root, note); err != nil {
			return err
		}
	}
	if memory {
		// The index is written through a temporary file beside it, so
		// its folder counts even when the index exists.
		if index := projectMemoryIndexFor(root); index != "" {
			paths = append(paths, filepath.Dir(index), index)
		}
		override := filepath.Join(root, config.LocalOverrideFileName)
		if _, err := os.Lstat(override); errors.Is(err, fs.ErrNotExist) {
			paths = append(paths, override)
		}
	}
	if kinds := declaredSourceDirs(base); len(kinds) > 0 {
		paths = append(paths, baseDir)
		for _, k := range kinds {
			paths = append(paths, filepath.Join(baseDir, k))
		}
	}
	collect := func(fsys fs.FS, dir string, dst func(embedded string) string) error {
		return fs.WalkDir(fsys, dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() {
				paths = append(paths, dst(path))
			}
			return nil
		})
	}
	if demo {
		if err := collect(demoFS, "initdata", func(embedded string) string {
			p, _ := demoDestination(root, baseDir, embedded)
			return p
		}); err != nil {
			return err
		}
	}
	if preset != "" {
		dir := presetRoot + "/" + preset
		if err := collect(presetFS, dir, func(embedded string) string {
			return filepath.Join(baseDir, filepath.FromSlash(strings.TrimPrefix(embedded, dir+"/")))
		}); err != nil {
			return err
		}
	}
	for _, p := range paths {
		if err := projectfs.CheckProjectLinks(root, p, "write", false); err != nil {
			return err
		}
	}
	return nil
}

// scaffoldSilently writes the scaffold without the guidance, for the
// project copy `init --from --dry-run` imports into.
func scaffoldSilently(opts scaffoldOptions) error {
	if opts.Base == "" {
		opts.Base = defaultBaseDir
	}
	return writeScaffold(opts, filepath.Join(opts.Root, config.ConfigFileName))
}

// writeScaffold writes the config, the source folders, the managed
// .gitignore block, and any demo or preset specs.
func writeScaffold(opts scaffoldOptions, cfgPath string) error {
	writer := opts.Files.Writer
	baseDir := filepath.Join(opts.Root, opts.Base)
	for _, k := range declaredSourceDirs(opts.Base) {
		if err := writer.MkdirAll(filepath.Join(baseDir, k), 0o755); err != nil {
			return err
		}
	}
	cfgBody := renderConfig(opts.Base, opts.Targets, opts.GitignoreEnabled, opts.Version, opts.MemoryEnabled)
	// Created, never overwritten or followed: a file or link that turned
	// up at this path since the check stops the init.
	// Opened with O_EXCL, not through a temporary file, so the mode is
	// 0644 under the caller's umask as it was with WriteFile.
	if err := writer.CheckGuarded(cfgPath, false); err != nil {
		return err
	}
	f, err := os.OpenFile(cfgPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", config.ConfigFileName)
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", cfgPath, err)
	}
	_, err = f.WriteString(cfgBody)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = writer.Remove(cfgPath)
		return fmt.Errorf("write %s: %w", cfgPath, err)
	}
	// Seed the managed block with the fixed agnostic-ai ignores
	// (local-override config, sync state, packs dir). These must never be
	// committed regardless of `gitignore.enabled`, so init writes them
	// even when sync will not manage the generated-output lines. sync
	// later refreshes the same block with the emitted artifact paths.
	gicfg := &config.Config{}
	if err := updateGitignoreWithAccess(opts.Root, gicfg, buildManagedBlock(gicfg, nil, nil), opts.Files); err != nil {
		return err
	}
	if err := writeStarterNote(opts.Root, writer); err != nil {
		return err
	}
	if opts.MemoryEnabled {
		if err := writeProjectMemoryIndex(opts.Root, writer); err != nil {
			return err
		}
	}
	if opts.MemoryEnabled && opts.GitignoreEnabled && gitIgnores(opts.Root, config.LocalOverrideFileName) {
		if _, err := writeNewFileWithWriter(filepath.Join(opts.Root, config.LocalOverrideFileName), []byte("memory:\n  personal: repo\n"), writer); err != nil {
			return err
		}
	}
	if opts.Demo {
		if err := writeDemoFiles(opts.Root, baseDir, writer); err != nil {
			return err
		}
	}
	if opts.Preset != "" {
		if err := writePresetFilesWithWriter(baseDir, opts.Preset, writer); err != nil {
			return err
		}
	}
	return nil
}

// writeStarterNote seeds AGNOSTIC_AI.md with the text sync would seed,
// so a new project has a file to edit before its first sync. An existing
// note is kept, and an import later replaces the seed. In the home folder
// the file would be the user-level instructions `sync --scope user` shares, so it
// is left alone there.
func writeStarterNote(root string, writer atomicfile.Writer) error {
	path := filepath.Join(root, importer.AgnosticMainFile)
	if isUserSourceDir(filepath.Dir(path)) {
		return nil
	}
	if err := writer.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_, err := writeNewFileWithWriter(path, []byte(adapters.EntryPointBody()), writer)
	return err
}

// projectMemoryIndexFor returns the project memory index of the project
// at root, or "" in the home folder, whose .agnostic-ai/ is the user
// source and holds no project memory.
func projectMemoryIndexFor(root string) string {
	index := filepath.Join(root, filepath.FromSlash(adapters.ProjectMemoryIndexPath))
	if isUserSourceDir(filepath.Dir(filepath.Dir(index))) {
		return ""
	}
	return index
}

// writeProjectMemoryIndex starts an empty project memory index, keeping
// an existing one. The generated CLAUDE.md imports it, and the import
// loads nothing until the file exists (LINT067).
func writeProjectMemoryIndex(root string, writer atomicfile.Writer) error {
	index := projectMemoryIndexFor(root)
	if index == "" {
		return nil
	}
	if err := writer.MkdirAll(filepath.Dir(index), 0o755); err != nil {
		return err
	}
	_, err := writeNewFileWithWriter(index, nil, writer)
	return err
}

// isUserSourceDir reports whether dir is the user source folder,
// which a project in the home folder shares with `sync --scope user`.
func isUserSourceDir(dir string) bool {
	source, err := userSourceRoot(os.Getenv)
	if err != nil {
		return false
	}
	if filepath.Base(dir) == filepath.Base(source) && sameDir(resolvedDir(filepath.Dir(dir)), resolvedDir(filepath.Dir(source))) {
		return true
	}
	a, errA := os.Stat(dir)
	b, errB := os.Stat(source)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// resolvedDir is dir made absolute with symlinks resolved, or dir when it
// cannot be. A relative dir stays relative under EvalSymlinks, and on
// Windows the working directory can keep a short name such as RUNNER~1
// that only an absolute path resolves.
func resolvedDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// listDemoFiles prints the paths that writeDemoFiles would create.
func listDemoFiles(root, baseDir string) error {
	return fs.WalkDir(demoFS, "initdata", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		dst, _ := demoDestination(root, baseDir, path)
		fmt.Printf("create: %s\n", dst)
		return nil
	})
}

// demoDestination maps an embedded demo file to its path on disk and
// mode. Hook scripts land in .agnostic-ai/scripts/ whatever the base,
// since sync reads shared script bodies only from there, and stay
// executable because the demo hook runs its script directly.
func demoDestination(root, baseDir, embedded string) (string, fs.FileMode) {
	rel := strings.TrimPrefix(embedded, "initdata/")
	if script, ok := strings.CutPrefix(rel, "scripts/"); ok {
		return filepath.Join(root, importer.AgnosticScriptsDir, filepath.FromSlash(script)), 0o755
	}
	return filepath.Join(baseDir, filepath.FromSlash(rel)), 0o644
}

// listPresetFiles prints the paths that writePresetFiles would create.
func listPresetFiles(baseDir, preset string) error {
	return fs.WalkDir(presetFS, filepath.Join("initdata/presets", preset), func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(filepath.Join("initdata/presets", preset), path)
		if err != nil {
			return err
		}
		fmt.Printf("create: %s\n", filepath.Join(baseDir, filepath.FromSlash(rel)))
		return nil
	})
}

// printNextSteps emits the post-scaffold guidance. seeded reports
// whether --demo or --preset wrote any source specs, in which case the
// suggested next step is `sync` (the source dirs are not empty).
// Otherwise the suggested next step is `import <target>`. Detected
// CLI configs under root are surfaced as concrete `import` follow-ups.
// A closing tip points at `completion` so first-time users discover
// shell tab-completion (never auto-installed; instructions only).
func printNextSteps(root, base string, targets []string, seeded bool, outputs ...runOutput) {
	out := selectOutput(outputs)
	printInitialized(base, targets, out)
	out.Summaryf("\n")
	out.Summaryf("next steps:\n")
	// Each step is a command and what it does; the notes share a column.
	var steps [][2]string
	if regularFileInside(root, filepath.Join(root, importer.AgnosticMainFile)) && !isUserSourceDir(filepath.Join(root, defaultBaseDir)) {
		steps = append(steps, [2]string{"edit " + importer.AgnosticMainFile, "the note every tool reads; commit it"})
	}
	if seeded {
		steps = append(steps,
			[2]string{"agnostic-ai sync --plan", "preview what changes"},
			[2]string{"agnostic-ai sync", "emit to your configured targets"})
	} else {
		steps = append(steps,
			[2]string{"agnostic-ai new rule <name>", "write your first spec"},
			[2]string{"agnostic-ai import <target>", "or mirror an existing CLI's config into specs"},
			[2]string{"agnostic-ai sync", "emit to your configured targets"})
	}
	width := 0
	for _, step := range steps {
		width = max(width, len(step[0]))
	}
	for _, step := range steps {
		out.Summaryf("  %-*s   # %s\n", width, step[0], step[1])
	}
	if detected, _ := importer.DetectImportSources(root); len(detected) > 0 {
		out.Summaryf("\n")
		out.Summaryf("detected existing config:\n")
		for i, d := range detected {
			if i >= 3 {
				out.Summaryf("  (and %d more)\n", len(detected)-3)
				break
			}
			out.Summaryf("  agnostic-ai import %s\n", d)
		}
	}
	out.Summaryf("\n")
	out.Summaryf("tip: enable shell tab-completion with `agnostic-ai completion <shell>` (bash, zsh, fish, powershell).\n")
}

// printInitialized confirms the scaffold and names the enabled targets.
func printInitialized(base string, targets []string, outputs ...runOutput) {
	out := selectOutput(outputs)
	out.Summaryf("✓ initialized agnostic-ai project at %s\n", baseLabel(base))
	if len(targets) > 0 {
		out.Summaryf("  enabled: %s\n", strings.Join(targets, ", "))
	}
}

// baseLabel renders the user-facing label for the scaffold root. "."
// means the legacy root-level layout, so show the project root instead
// of a bare dot; any other base gets a trailing slash to read as a dir.
func baseLabel(base string) string {
	if base == "" || base == "." {
		return "./"
	}
	return filepath.ToSlash(base) + "/"
}

// writeDemoFiles mirrors every file under initdata/ into baseDir,
// preserving the kind subfolder, and hook scripts into root's
// .agnostic-ai/scripts/. Existing files are left untouched so a rerun
// against a partially populated tree never clobbers user content.
func writeDemoFiles(root, baseDir string, writer atomicfile.Writer) error {
	return fs.WalkDir(demoFS, "initdata", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		dst, mode := demoDestination(root, baseDir, path)
		if _, err := os.Stat(dst); err == nil {
			return nil
		}
		data, err := demoFS.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", path, err)
		}
		if err := writer.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := writer.CheckGuarded(dst, true); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, mode); err != nil {
			return fmt.Errorf("write %s: %w", dst, err)
		}
		return nil
	})
}
