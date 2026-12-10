package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/shellquote"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

type packsDiscoverOptions struct {
	add        []string
	allowHooks bool
	json       bool
}

func newPacksDiscoverCmd() *cobra.Command {
	var opts packsDiscoverOptions
	cmd := &cobra.Command{
		Use:   "discover",
		Short: "List the packs your Composer and npm dependencies ship.",
		Long: `List the packs that installed dependencies declare, read from
vendor/composer/installed.json and node_modules/.package-lock.json. For
each pack it prints the package, its installed version, the pack folder,
the specs it holds by kind, and every hook and MCP server command, since
those run on your machine. It reads files only: it runs no package
manager, fetches nothing, and installs nothing.

A Composer package declares its pack in its composer.json:

  "extra": {"agnostic-ai": {"pack": "agents/pack"}}

An npm package declares it in its package.json:

  "agnostic-ai": {"pack": "agents/pack"}

The pack folder is a path inside the package. "name" next to "pack" sets
the pack name; without it the pack is named after the package, with /
replaced by - and a leading @ dropped.

--add installs the named packages' packs as local folder packs and
records the package and version in agnostic.packs.lock, as packs add
does. It refuses a pack name that another installed pack holds. It also
refuses, unless --allow-hooks is given, a pack holding hooks,
environments, settings, or agents, skills or commands with hooks, since
those run commands or change what agents may run. Run agnostic-ai sync
afterwards.`,
		Example: `  # List the packs your dependencies ship
  agnostic-ai packs discover

  # Install one of them, then write its specs to your tools
  agnostic-ai packs discover --add acme/lib
  agnostic-ai sync

  # Install a pack that holds hooks, after reviewing them
  agnostic-ai packs discover --add @acme/lib --allow-hooks`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(opts.add) > 0 {
				if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
					return err
				}
				if _, _, err := config.ResolveConfigPath("."); err != nil {
					return err
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runPacksDiscover(ctx, ".", opts, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringSliceVar(&opts.add, "add", nil, "Install the pack of each named package (Composer or npm name)")
	cmd.Flags().BoolVar(&opts.allowHooks, "allow-hooks", false, "Let --add install a pack that holds hooks, environments or settings")
	cmd.Flags().BoolVar(&opts.json, "json", false, "Print the packs as JSON")
	cmd.MarkFlagsMutuallyExclusive("add", "json")
	return cmd
}

// Install records and manifests come from the project, which may be a
// cloned repository, so each read has a size limit.
var (
	discoverRecordLimit   int64 = 32 << 20
	discoverManifestLimit int64 = 1 << 20
)

var (
	composerPackageName = regexp.MustCompile(`^[a-z0-9]([_.-]?[a-z0-9]+)*/[a-z0-9](([_.]|-{1,2})?[a-z0-9]+)*$`)
	npmPackageName      = regexp.MustCompile(`^(@[A-Za-z0-9~-][A-Za-z0-9._~-]*/)?[A-Za-z0-9~-][A-Za-z0-9._~-]*$`)
	dependencyVersion   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+~/-]{0,127}$`)
	dependencyPackName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// dependencyManager is one package manager whose install record
// discover reads. Composer and npm package names never overlap: a
// Composer name is vendor/name, an npm name has no slash or starts
// with @.
type dependencyManager struct {
	name     string
	record   string
	manifest string
	install  string
	owns     func(pkg string) bool
	packages func(data []byte) ([]installedPackage, []refusedPackage, error)
	declared func(manifest map[string]json.RawMessage) (json.RawMessage, bool)
}

var composerManager, npmManager *dependencyManager

func init() {
	composerManager = &dependencyManager{
		name: "composer", record: "vendor/composer/installed.json", manifest: "composer.json", install: "composer install",
		owns: func(pkg string) bool { return composerPackageName.MatchString(pkg) },
		declared: func(manifest map[string]json.RawMessage) (json.RawMessage, bool) {
			var extra map[string]json.RawMessage
			if json.Unmarshal(manifest["extra"], &extra) != nil {
				return nil, false
			}
			raw, ok := extra["agnostic-ai"]
			return raw, ok
		},
	}
	composerManager.packages = composerPackages
	npmManager = &dependencyManager{
		name: "npm", record: "node_modules/.package-lock.json", manifest: "package.json", install: "npm ci",
		owns: func(pkg string) bool { return len(pkg) <= 214 && npmPackageName.MatchString(pkg) },
		declared: func(manifest map[string]json.RawMessage) (json.RawMessage, bool) {
			raw, ok := manifest["agnostic-ai"]
			return raw, ok
		},
	}
	npmManager.packages = npmPackages
}

func dependencyManagers() []*dependencyManager {
	return []*dependencyManager{composerManager, npmManager}
}

func managerOf(pkg string) *dependencyManager {
	for _, m := range dependencyManagers() {
		if m.owns(pkg) {
			return m
		}
	}
	return nil
}

// installedPackage is one package an install record lists. dir is its
// folder relative to the project root, with forward slashes.
type installedPackage struct {
	manager *dependencyManager
	name    string
	version string
	dir     string
}

// discoveredHook is a spec that makes an agent run a command or changes
// what it may run: a hook, frontmatter hooks of an agent, skill or
// command, an environment, or settings. --allow-hooks covers them all.
type discoveredHook struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Command        string `json:"command"`
	CommandWindows string `json:"commandWindows,omitempty"`
}

type discoveredServer struct {
	Name    string   `json:"name"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	URL     string   `json:"url,omitempty"`
}

type discoveredPack struct {
	// ServerSpecs is what each MCP server of the pack runs and sets, as
	// compact JSON by name, for the review packs update asks for.
	ServerSpecs map[string]string   `json:"-"`
	Package     string              `json:"package"`
	Manager     string              `json:"manager"`
	Version     string              `json:"version"`
	Folder      string              `json:"folder"`
	Name        string              `json:"name"`
	Outside     string              `json:"outsideProject,omitempty"`
	Kinds       map[string][]string `json:"kinds"`
	Hooks       []discoveredHook    `json:"hooks"`
	Servers     []discoveredServer  `json:"servers"`
	SameName    []string            `json:"sameName,omitempty"`
}

type refusedPackage struct {
	Package string `json:"package"`
	Manager string `json:"manager"`
	Reason  string `json:"reason"`
}

type discoverReport struct {
	Packs   []discoveredPack `json:"packs"`
	Refused []refusedPackage `json:"refused"`
	Errors  []string         `json:"errors"`
	records int
}

func runPacksDiscover(ctx context.Context, root string, opts packsDiscoverOptions, out io.Writer) error {
	report := discoverPacks(root)
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(opts.add) > 0 {
		return addDiscoveredPacks(ctx, root, report, opts, out)
	}
	if opts.json {
		if err := printDiscoverJSON(out, report); err != nil {
			return err
		}
	} else {
		printDiscoverReport(out, report)
	}
	if len(report.Errors) > 0 {
		return fmt.Errorf("packs discover: %s", strings.Join(report.Errors, "; "))
	}
	return nil
}

// discoverPacks reads each install record in root and the manifest of
// each package it lists. A record or package it cannot trust is
// reported, never followed.
func discoverPacks(root string) discoverReport {
	report := discoverReport{Packs: []discoveredPack{}, Refused: []refusedPackage{}, Errors: []string{}}
	for _, m := range dependencyManagers() {
		pkgs, refused, err := readInstallRecord(root, m)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			report.Errors = append(report.Errors, term.Printable(fmt.Sprintf("%s: %v", m.record, err)))
			continue
		}
		report.records++
		report.Refused = append(report.Refused, refused...)
		for _, pkg := range pkgs {
			pack, declared, err := inspectPackage(root, pkg)
			switch {
			case err != nil:
				report.Refused = append(report.Refused, refusedPackage{Package: pkg.name, Manager: m.name, Reason: term.Printable(err.Error())})
			case declared:
				report.Packs = append(report.Packs, pack)
			}
		}
	}
	byName := map[string][]int{}
	for i, p := range report.Packs {
		byName[strings.ToLower(p.Name)] = append(byName[strings.ToLower(p.Name)], i)
	}
	for _, same := range byName {
		for _, i := range same {
			for _, j := range same {
				if i != j {
					report.Packs[i].SameName = append(report.Packs[i].SameName, report.Packs[j].Package)
				}
			}
		}
	}
	return report
}

func readInstallRecord(root string, m *dependencyManager) ([]installedPackage, []refusedPackage, error) {
	data, err := readBoundedFile(filepath.Join(root, filepath.FromSlash(m.record)), root, discoverRecordLimit)
	if err != nil {
		return nil, nil, err
	}
	return m.packages(data)
}

// composerPackages reads vendor/composer/installed.json as Composer 2
// writes it. Each install-path is relative to vendor/composer.
func composerPackages(data []byte) ([]installedPackage, []refusedPackage, error) {
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '[' {
		return nil, nil, errors.New("this is a Composer 1 install record; run composer install with Composer 2")
	}
	var record struct {
		Packages []json.RawMessage `json:"packages"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, nil, fmt.Errorf("not a Composer install record: %w", err)
	}
	var pkgs []installedPackage
	var refused []refusedPackage
	for _, raw := range record.Packages {
		var entry struct {
			Name        string  `json:"name"`
			Version     string  `json:"version"`
			InstallPath *string `json:"install-path"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			refused = append(refused, refusedPackage{Package: "?", Manager: "composer", Reason: "an entry is not a package: " + term.Printable(err.Error())})
			continue
		}
		// A metapackage has no folder.
		if entry.InstallPath == nil {
			continue
		}
		pkg := installedPackage{manager: composerManager, name: entry.Name, version: entry.Version}
		dir, err := recordedFolder(path.Join("vendor/composer", *entry.InstallPath), *entry.InstallPath)
		if err == nil {
			pkg.dir = dir
			err = checkInstalledPackage(pkg)
		}
		if err != nil {
			refused = append(refused, refusedPackage{Package: shownPackage(entry.Name), Manager: "composer", Reason: err.Error()})
			continue
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs, refused, nil
}

// npmPackages reads node_modules/.package-lock.json, the record npm 7
// and later keep of what node_modules holds. Only top-level packages
// are read: a nested copy serves the package that depends on it.
func npmPackages(data []byte) ([]installedPackage, []refusedPackage, error) {
	var record struct {
		Packages map[string]json.RawMessage `json:"packages"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, nil, fmt.Errorf("not an npm install record: %w", err)
	}
	var pkgs []installedPackage
	var refused []refusedPackage
	for _, key := range slices.Sorted(maps.Keys(record.Packages)) {
		name, ok := strings.CutPrefix(key, "node_modules/")
		if !ok || strings.Contains(name, "/node_modules/") {
			continue
		}
		var entry struct {
			Version string `json:"version"`
		}
		_ = json.Unmarshal(record.Packages[key], &entry)
		pkg := installedPackage{manager: npmManager, name: name, version: entry.Version, dir: key}
		if err := checkInstalledPackage(pkg); err != nil {
			refused = append(refused, refusedPackage{Package: shownPackage(name), Manager: "npm", Reason: err.Error()})
			continue
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs, refused, nil
}

// recordedFolder checks a folder an install record names, joined as
// written, and returns it relative to the project root. raw is the
// record's own spelling, for the refusal.
func recordedFolder(joined, raw string) (string, error) {
	if strings.ContainsFunc(raw, func(r rune) bool { return !strconv.IsPrint(r) || r == '\\' }) ||
		path.IsAbs(raw) || (len(raw) >= 2 && raw[1] == ':') {
		return "", fmt.Errorf("install path %s is not a folder inside the project", term.Printable(strconv.Quote(raw)))
	}
	clean := path.Clean(joined)
	if clean == "." || !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "", fmt.Errorf("install path %s leads outside the project", strconv.Quote(raw))
	}
	// A package there would be copied from agnostic-ai's own folder or
	// from Git's.
	top, _, _ := strings.Cut(strings.ToLower(clean), "/")
	if top == ".agnostic-ai" || top == ".git" {
		return "", fmt.Errorf("install path %s leads into %s", strconv.Quote(raw), top)
	}
	return clean, nil
}

// checkInstalledPackage refuses a name or version no package manager
// writes, so none reaches the output, the lockfile, or a command.
func checkInstalledPackage(pkg installedPackage) error {
	if !pkg.manager.owns(pkg.name) {
		return fmt.Errorf("%s is not a package name %s writes", strconv.Quote(pkg.name), pkg.manager.name)
	}
	if pkg.version != "" && !dependencyVersion.MatchString(pkg.version) {
		return fmt.Errorf("version %s is not a package version", strconv.Quote(pkg.version))
	}
	return nil
}

// shownPackage is a package name from a record, safe to print.
func shownPackage(name string) string {
	if len(name) > 100 {
		name = name[:100] + "..."
	}
	if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(name)
	}
	return name
}

// inspectPackage reads the declaration of pkg and the pack it names.
// declared is false for a package without a declaration. The package
// folder itself may be a link out of the project, as a Composer path
// repository or npm link installs it; the folders above it, the
// manifest, and the pack folder may not leave the project or the
// package.
func inspectPackage(root string, pkg installedPackage) (discoveredPack, bool, error) {
	var pack discoveredPack
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return pack, false, err
	}
	dir := filepath.Join(root, filepath.FromSlash(pkg.dir))
	parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return pack, false, nil
	}
	if err != nil {
		return pack, false, err
	}
	if _, inside := filealias.PathBelow(realRoot, parent); !inside {
		return pack, false, fmt.Errorf("%s is in a folder that links outside the project", pkg.dir)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return pack, false, nil
	}
	if err != nil {
		return pack, false, err
	}
	if info, err := os.Stat(realDir); err != nil || !info.IsDir() {
		return pack, false, nil
	}
	// A link to the project, or to a folder holding it, would make the
	// project's own files the package; a link into its Git or agnostic-ai
	// folder would copy those.
	if _, holds := filealias.PathBelow(realDir, realRoot); holds {
		return pack, false, fmt.Errorf("%s links to a folder that holds the project", pkg.dir)
	}
	if rel, inside := filealias.PathBelow(realRoot, realDir); inside {
		top, _, _ := strings.Cut(strings.ToLower(filepath.ToSlash(rel)), "/")
		if top == ".git" || top == ".agnostic-ai" {
			return pack, false, fmt.Errorf("%s links into %s", pkg.dir, top)
		}
	}
	data, err := readBoundedFile(filepath.Join(realDir, pkg.manager.manifest), realDir, discoverManifestLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return pack, false, nil
	}
	if err != nil {
		return pack, true, fmt.Errorf("%s: %w", pkg.manager.manifest, err)
	}
	var manifest map[string]json.RawMessage
	if json.Unmarshal(data, &manifest) != nil {
		return pack, false, nil
	}
	raw, declared := pkg.manager.declared(manifest)
	if !declared {
		return pack, false, nil
	}
	var decl struct {
		Pack *string `json:"pack"`
		Name *string `json:"name"`
	}
	if err := json.Unmarshal(raw, &decl); err != nil || decl.Pack == nil {
		return pack, true, errors.New(`the agnostic-ai declaration must be {"pack": "<folder>"}`)
	}
	folder := strings.TrimRight(*decl.Pack, "/")
	if strings.ContainsFunc(folder, func(r rune) bool { return !strconv.IsPrint(r) }) || checkSourceFolder(folder) != nil ||
		slices.ContainsFunc(strings.Split(folder, "/"), func(part string) bool { return strings.EqualFold(part, ".git") }) {
		return pack, true, fmt.Errorf("pack folder %s is not a folder inside the package", strconv.Quote(*decl.Pack))
	}
	name := strings.ReplaceAll(strings.TrimPrefix(pkg.name, "@"), "/", "-")
	if decl.Name != nil {
		name = *decl.Name
	}
	if !dependencyPackName.MatchString(name) || validatePackName(name) != nil {
		return pack, true, fmt.Errorf("pack name %s must be letters, digits, '.', '_' and '-'", strconv.Quote(name))
	}
	version := pkg.version
	if version == "" {
		var own struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(data, &own) == nil && dependencyVersion.MatchString(own.Version) {
			version = own.Version
		}
	}
	pack = discoveredPack{
		Package: pkg.name, Manager: pkg.manager.name, Version: version,
		Folder: "./" + pkg.dir + "/" + folder, Name: name,
	}
	if _, inside := filealias.PathBelow(realRoot, realDir); !inside {
		pack.Outside = realDir
	}
	realPack, err := filepath.EvalSymlinks(filepath.Join(realDir, filepath.FromSlash(folder)))
	if errors.Is(err, fs.ErrNotExist) {
		return pack, true, fmt.Errorf("the package has no folder %s", folder)
	}
	if err != nil {
		return pack, true, err
	}
	if rel, inside := filealias.PathBelow(realDir, realPack); !inside || rel == "." {
		return pack, true, fmt.Errorf("pack folder %s is a link that leads outside the package", folder)
	}
	// packs add copies the folder by its name, and a copy does not
	// follow a folder that is a link.
	if realPack != filepath.Join(realDir, filepath.FromSlash(folder)) {
		rel, _ := filealias.PathBelow(realDir, realPack)
		return pack, true, fmt.Errorf("pack folder %s is a link to %s; declare that folder instead", folder, filepath.ToSlash(rel))
	}
	if info, err := os.Stat(realPack); err != nil || !info.IsDir() {
		return pack, true, fmt.Errorf("pack folder %s is not a folder", folder)
	}
	if err := checkClonedPackLinks(pack.Folder, realPack); err != nil {
		return pack, true, err
	}
	if err := checkPackTree(realPack); err != nil {
		return pack, true, err
	}
	bundle, err := spec.LoadLayered([]spec.Layer{{
		Name: layerNamePackPrefix + name, Root: realPack, Sources: defaultLayerSources(), RuleRoot: root, ReadRoot: realPack,
	}})
	if err != nil {
		return pack, true, err
	}
	describePack(&pack, bundle)
	return pack, true, nil
}

// describePack lists what bundle holds by kind, with every hook command
// and MCP server command, since those run on the user's machine.
func describePack(pack *discoveredPack, bundle spec.Bundle) {
	src := defaultLayerSources()
	pack.Kinds = map[string][]string{}
	for kind, entries := range map[string][]spec.Entry{
		src.Agents: bundle.Agents, src.Skills: bundle.Skills, src.Rules: bundle.Rules, src.Commands: bundle.Commands,
		src.Hooks: bundle.Hooks, src.MCPs: bundle.MCPs, src.Settings: bundle.Settings, src.Reviews: bundle.Reviews,
		src.Environments: bundle.Environments, src.Ignore: bundle.Ignores,
	} {
		for _, e := range entries {
			pack.Kinds[kind] = append(pack.Kinds[kind], e.Name)
		}
		slices.Sort(pack.Kinds[kind])
	}
	pack.Hooks = runningSpecs(bundle)
	pack.Servers = []discoveredServer{}
	pack.ServerSpecs = map[string]string{}
	for _, e := range bundle.MCPs {
		pack.ServerSpecs[e.Name] = specJSON(e.Meta)
		url, _ := e.Meta["url"].(string)
		if command, ok := e.Meta["command"].(string); ok || url != "" {
			pack.Servers = append(pack.Servers, discoveredServer{Name: e.Name, Command: command, Args: stringList(e.Meta["args"]), URL: url})
		}
		candidates, _ := e.Meta[spec.MCPCommandCandidatesField].([]any)
		for _, c := range candidates {
			item, _ := c.(map[string]any)
			command, _ := item["command"].(string)
			pack.Servers = append(pack.Servers, discoveredServer{Name: e.Name, Command: command, Args: stringList(item["args"])})
		}
	}
}

func stringList(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, fmt.Sprint(item))
	}
	return out
}

// runningSpecs lists the specs of bundle that make an agent run a
// command or change what it may run, with what they run.
func runningSpecs(bundle spec.Bundle) []discoveredHook {
	hooks := []discoveredHook{}
	for _, e := range bundle.Hooks {
		command, ok := e.Meta["command"].(string)
		windows, _ := e.Meta["commandWindows"].(string)
		if !ok {
			command = specJSON(e.Meta)
		}
		hooks = append(hooks, discoveredHook{Kind: "hook", Name: e.Name, Command: command, CommandWindows: windows})
	}
	for kind, entries := range map[string][]spec.Entry{"agent": bundle.Agents, "skill": bundle.Skills, "command": bundle.Commands} {
		for _, e := range entries {
			if e.Meta["hooks"] != nil {
				hooks = append(hooks, discoveredHook{Kind: kind, Name: e.Name, Command: specJSON(e.Meta["hooks"])})
			}
		}
	}
	for kind, entries := range map[string][]spec.Entry{"environment": bundle.Environments, "settings": bundle.Settings} {
		for _, e := range entries {
			hooks = append(hooks, discoveredHook{Kind: kind, Name: e.Name, Command: specJSON(e.Meta)})
		}
	}
	slices.SortFunc(hooks, func(a, b discoveredHook) int {
		return strings.Compare(a.Kind+"\x00"+a.Name, b.Kind+"\x00"+b.Name)
	})
	return hooks
}

// specJSON is v as compact JSON with sorted keys, without the name and
// description of a spec, which run nothing.
func specJSON(v any) string {
	if m, ok := v.(map[string]any); ok {
		m = maps.Clone(m)
		delete(m, "name")
		delete(m, "description")
		v = m
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}

func (h discoveredHook) label() string {
	if h.Kind == "hook" {
		return "hook " + term.Printable(h.Name)
	}
	if h.Kind == "environment" || h.Kind == "settings" {
		return h.Kind + " " + term.Printable(h.Name)
	}
	return h.Kind + " " + term.Printable(h.Name) + " hooks"
}

// readBoundedFile reads path when it resolves to a regular file inside
// within, at most limit bytes. A missing file is fs.ErrNotExist.
func readBoundedFile(path, within string, limit int64) ([]byte, error) {
	realWithin, err := filepath.EvalSymlinks(within)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if _, inside := filealias.PathBelow(realWithin, real); !inside {
		return nil, errors.New("it is a link that leads outside " + realWithin)
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%d bytes, over the %d byte limit", info.Size(), limit)
	}
	file, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("it changed while it was read; run the command again")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("over the %d byte limit", limit)
	}
	return data, nil
}

func printDiscoverReport(out io.Writer, report discoverReport) {
	if report.records == 0 && len(report.Errors) == 0 {
		_, _ = fmt.Fprintln(out, "no install records found; install your dependencies first (composer install, npm ci).")
		return
	}
	if len(report.Packs) == 0 && len(report.Refused) == 0 && len(report.Errors) == 0 {
		_, _ = fmt.Fprintln(out, "no installed package declares an agnostic-ai pack.")
	}
	src := defaultLayerSources()
	kinds := []string{src.Agents, src.Skills, src.Rules, src.Commands, src.Hooks, src.MCPs, src.Settings, src.Reviews, src.Environments, src.Ignore}
	for _, p := range report.Packs {
		_, _ = fmt.Fprintf(out, "%s %s(%s)\n", p.Package, versionPrefix(p.Version), p.Manager)
		_, _ = fmt.Fprintf(out, "  folder: %s\n  name: %s\n", p.Folder, p.Name)
		if p.Outside != "" {
			_, _ = fmt.Fprintf(out, "  ! the package links outside the project, to %s; packs update refuses it, so run packs discover --add again after %s\n", term.Printable(p.Outside), managerOf(p.Package).install)
		}
		for _, kind := range kinds {
			if names := p.Kinds[kind]; len(names) > 0 {
				_, _ = fmt.Fprintf(out, "  %s: %s\n", kind, printableList(names))
			}
		}
		for _, h := range p.Hooks {
			_, _ = fmt.Fprintf(out, "  %s: %s\n", h.label(), term.Printable(h.Command))
			if h.CommandWindows != "" {
				_, _ = fmt.Fprintf(out, "  %s on Windows: %s\n", h.label(), term.Printable(h.CommandWindows))
			}
		}
		for _, s := range p.Servers {
			if s.URL != "" {
				_, _ = fmt.Fprintf(out, "  mcp %s: %s\n", term.Printable(s.Name), term.Printable(s.URL))
				continue
			}
			_, _ = fmt.Fprintf(out, "  mcp %s: %s\n", term.Printable(s.Name), printableList(append([]string{s.Command}, s.Args...)))
		}
		if len(p.SameName) > 0 {
			_, _ = fmt.Fprintf(out, "  ! %s is also the name of the pack of %s; add only one of them\n", p.Name, strings.Join(p.SameName, ", "))
		}
		_, _ = fmt.Fprintf(out, "  add it: agnostic-ai packs discover --add %s\n", p.Package)
	}
	for _, r := range report.Refused {
		_, _ = fmt.Fprintf(out, "! %s (%s): %s\n", r.Package, r.Manager, r.Reason)
	}
	for _, e := range report.Errors {
		_, _ = fmt.Fprintf(out, "! %s\n", e)
	}
}

func versionPrefix(version string) string {
	if version == "" {
		return ""
	}
	return version + " "
}

func printableList(items []string) string {
	shown := make([]string, len(items))
	for i, item := range items {
		shown[i] = term.Printable(item)
	}
	return strings.Join(shown, " ")
}

// printDiscoverJSON prints report as JSON. Values read from a pack keep
// their characters, but DEL, the C1 controls and the bidirectional
// controls, which encoding/json leaves as they are and a terminal may act
// on, are escaped.
func printDiscoverJSON(out io.Writer, report discoverReport) error {
	return writeEscapedJSON(out, report)
}

// addDiscoveredPacks installs the packs of the named packages. Every
// package is checked before any is installed.
func addDiscoveredPacks(ctx context.Context, root string, report discoverReport, opts packsDiscoverOptions, out io.Writer) error {
	lock, err := readPacksLock(root)
	if err != nil {
		return err
	}
	var problems []string
	var chosen []discoveredPack
	names := map[string]string{}
	for _, want := range opts.add {
		if slices.ContainsFunc(chosen, func(p discoveredPack) bool { return p.Package == want }) {
			continue
		}
		pack, problem := pickDiscoveredPack(report, want, opts.allowHooks)
		if problem == "" {
			if other, taken := names[strings.ToLower(pack.Name)]; taken {
				problem = fmt.Sprintf("its pack name %s is also the name of the pack of %s; add one of them", pack.Name, other)
			}
		}
		if problem == "" {
			for _, p := range lock.Packs {
				if strings.EqualFold(p.Name, pack.Name) && (p.Name != pack.Name || p.Package != pack.Package) {
					problem = fmt.Sprintf("a pack named %s is already installed from %s; remove it with `agnostic-ai packs remove %s` first", pack.Name, term.Printable(maskSourcePath(p.Source)), pack.Name)
				}
			}
		}
		if problem != "" {
			problems = append(problems, shownPackage(want)+": "+problem)
			continue
		}
		names[strings.ToLower(pack.Name)] = pack.Package
		chosen = append(chosen, pack)
	}
	if len(problems) > 0 {
		return fmt.Errorf("packs discover --add: %s", strings.Join(problems, "; "))
	}
	for _, pack := range chosen {
		if pack.Outside != "" {
			_, _ = fmt.Fprintf(out, "! %s links outside the project; packs update skips it, so run this command again after %s\n", pack.Package, managerOf(pack.Package).install)
		}
		if err := addPack(ctx, root, pack.Folder, pack.Name, packOrigin{Package: pack.Package, Version: pack.Version}, out); err != nil {
			return err
		}
	}
	return nil
}

func pickDiscoveredPack(report discoverReport, want string, allowHooks bool) (discoveredPack, string) {
	for _, p := range report.Packs {
		if p.Package != want {
			continue
		}
		if len(p.Hooks) > 0 && !allowHooks {
			return p, fmt.Sprintf("the pack holds specs that run commands or change what agents may run (%s); review them with packs discover and pass --allow-hooks", runningLabels(p.Hooks))
		}
		return p, ""
	}
	for _, r := range report.Refused {
		if r.Package == want {
			return discoveredPack{}, "refused: " + r.Reason
		}
	}
	problem := "no installed Composer or npm package of that name declares a pack"
	if len(report.Errors) > 0 {
		problem += " (" + strings.Join(report.Errors, "; ") + ")"
	}
	return discoveredPack{}, problem
}

// packOrigin is the package a pack came from, recorded in its lockfile
// entry. It is empty for a pack added by source.
type packOrigin struct {
	Package string
	Version string
}

// checkLockedPackage refuses a lockfile package or version no package
// manager writes, since the lockfile is not trusted input.
func checkLockedPackage(p packEntry) error {
	if p.Package != "" && managerOf(p.Package) == nil {
		return fmt.Errorf("package %q is not a Composer or npm package name", p.Package)
	}
	if p.Version != "" && !dependencyVersion.MatchString(p.Version) {
		return fmt.Errorf("version %q is not a package version", p.Version)
	}
	return nil
}

// refreshCommand is the command that installs p again from where it
// came from.
func refreshCommand(p packEntry) string {
	if p.Package != "" && managerOf(p.Package) != nil {
		return "agnostic-ai packs discover --add " + shellquote.POSIX(p.Package)
	}
	return fmt.Sprintf("agnostic-ai packs add %s --name %s", shellquote.POSIX(p.Source), shellquote.POSIX(p.Name))
}

// dependencyInstallCommand names the package manager command that puts
// the source of p on disk, or "" when no package manager does.
func dependencyInstallCommand(p packEntry) string {
	if m := managerOf(p.Package); p.Package != "" && m != nil {
		return m.install
	}
	switch {
	case strings.HasPrefix(p.Source, "./vendor/"):
		return composerManager.install
	case strings.HasPrefix(p.Source, "./node_modules/"):
		return npmManager.install
	}
	return ""
}

// lockedDependencyVersion reads the installed version of the package p
// came from, and refuses when the package no longer ships the same pack
// folder, or now ships hooks the installed pack does not hold, which
// packs discover --add would ask about.
func lockedDependencyVersion(root string, p packEntry) (string, error) {
	m := managerOf(p.Package)
	pkgs, _, err := readInstallRecord(root, m)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s is missing; run `%s` first", m.record, m.install)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", m.record, err)
	}
	again := refreshCommand(p)
	i := slices.IndexFunc(pkgs, func(pkg installedPackage) bool { return pkg.name == p.Package })
	if i < 0 {
		return "", fmt.Errorf("%s is not in %s; run `%s`, or remove the pack with `agnostic-ai packs remove %s`", p.Package, m.record, m.install, p.Name)
	}
	pack, declared, err := inspectPackage(root, pkgs[i])
	switch {
	case err != nil:
		return "", fmt.Errorf("%s: %s", p.Package, term.Printable(err.Error()))
	case !declared:
		return "", fmt.Errorf("%s no longer declares a pack; remove it with `agnostic-ai packs remove %s`", p.Package, p.Name)
	case pack.Folder != p.Source:
		return "", fmt.Errorf("%s now keeps its pack in %s; run `%s`", p.Package, pack.Folder, again)
	}
	// What runs commands must match the installed pack. On a fresh clone
	// there is none: the lockfile entry says the project took the
	// recorded version, so only another version is refused.
	var accepted []discoveredHook
	var acceptedServers map[string]string
	dest := filepath.Join(root, packsDir, p.Name)
	if projectfs.DirExists(dest) {
		installed, err := spec.LoadLayered([]spec.Layer{{
			Name: layerNamePackPrefix + p.Name, Root: dest, Sources: defaultLayerSources(), RuleRoot: root, ReadRoot: dest,
		}})
		if err == nil {
			accepted = runningSpecs(installed)
			var held discoveredPack
			describePack(&held, installed)
			acceptedServers = held.ServerSpecs
		}
	} else if pack.Version == p.Version {
		accepted = pack.Hooks
		acceptedServers = pack.ServerSpecs
	}
	var changed []discoveredHook
	for _, hook := range pack.Hooks {
		if !slices.Contains(accepted, hook) {
			changed = append(changed, hook)
		}
	}
	if len(changed) > 0 {
		return "", fmt.Errorf("%s %s changes specs that run commands (%s); review them with `agnostic-ai packs discover`, then run `%s --allow-hooks`", p.Package, pack.Version, runningLabels(changed), again)
	}
	// An MCP server starts on the user's machine too: a new one, or one
	// whose spec changed in any field, such as its command, environment,
	// working folder or headers helper, is reviewed as a hook is.
	var changedServers []string
	for _, name := range slices.Sorted(maps.Keys(pack.ServerSpecs)) {
		if accepted, ok := acceptedServers[name]; !ok || accepted != pack.ServerSpecs[name] {
			changedServers = append(changedServers, "MCP server "+term.Printable(name))
		}
	}
	if len(changedServers) > 0 {
		return "", fmt.Errorf("%s %s changes MCP servers (%s); review them with `agnostic-ai packs discover`, then run `%s`", p.Package, pack.Version, strings.Join(changedServers, ", "), again)
	}
	return pack.Version, nil
}

func runningLabels(hooks []discoveredHook) string {
	labels := make([]string, len(hooks))
	for i, h := range hooks {
		labels[i] = h.label()
	}
	return strings.Join(labels, ", ")
}

// dependencyLabel is the package and version packs list prints after
// the source of a pack that came from a dependency.
func dependencyLabel(p packEntry) string {
	if p.Package == "" {
		return ""
	}
	if p.Version == "" {
		return " (" + term.Printable(p.Package) + ")"
	}
	return " (" + term.Printable(p.Package) + " " + term.Printable(p.Version) + ")"
}

func reportDependencyUpdate(out io.Writer, p packEntry, version string) {
	switch {
	case p.Version != "" && version != "" && p.Version != version:
		packsStatusf(out, "✓ updated %s from %s %s to %s\n", p.Name, p.Package, p.Version, version)
	case version != "":
		packsStatusf(out, "✓ updated %s at %s %s\n", p.Name, p.Package, version)
	default:
		packsStatusf(out, "✓ updated %s from %s\n", p.Name, p.Package)
	}
}
