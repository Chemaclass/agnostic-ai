package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

const (
	// packsDir is the on-disk root for all installed packs, relative to
	// the project root.
	packsDir = ".agnostic-ai/packs"
	// packsLockfile pins each installed pack to a specific source and
	// revision so layered loads stay reproducible across machines.
	packsLockfile = "agnostic.packs.lock"

	layerNamePackPrefix = "pack:"
)

// packEntry is one row of agnostic.packs.lock. Source is the user-given
// argument verbatim (Git URL or local path); Ref is the resolved branch,
// tag, or commit; Sha is the commit hash captured at install time, which
// `update` restores exactly. Package and Version name the Composer or
// npm package a pack from `packs discover --add` came from.
type packEntry struct {
	Name    string `yaml:"name"`
	Source  string `yaml:"source"`
	Ref     string `yaml:"ref,omitempty"`
	Sha     string `yaml:"sha,omitempty"`
	Package string `yaml:"package,omitempty"`
	Version string `yaml:"version,omitempty"`
}

// packsLock is the on-disk format of agnostic.packs.lock.
type packsLock struct {
	Version int         `yaml:"version"`
	Packs   []packEntry `yaml:"packs"`
}

func newPacksCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "packs",
		Short: "Manage shareable spec packs.",
		Long: "Spec packs are versioned directories of agnostic specs " +
			"published as Git repos or local directories. Installed packs " +
			"are loaded as a layer below the project layer, so the project " +
			"can override any pack-supplied entry by name.",
		Example: `  # Install a pack at a tag
  agnostic-ai packs add github.com/obra/superpowers@v6.4.2

  # Install from a local directory
  agnostic-ai packs add ./path/to/pack

  # List the packs your Composer and npm dependencies ship
  agnostic-ai packs discover

  # List installed packs
  agnostic-ai packs list

  # Reinstall one or all packs at the commits in agnostic.packs.lock
  agnostic-ai packs update
  agnostic-ai packs update superpowers

  # Move packs to the newest commit of their recorded tag or branch
  agnostic-ai packs update --latest

  # Remove a pack
  agnostic-ai packs remove superpowers`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newPacksAddCmd(), newPacksApplyCmd(), newPacksCheckCmd(), newPacksDiscoverCmd(), newPacksNewCmd(), newPacksRemoveCmd(), newPacksListCmd(), newPacksUpdateCmd())
	return cmd
}

func newPacksAddCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "add <source>",
		Short: "Install a spec pack from a Git URL or local directory.",
		Long: `Install a spec pack into .agnostic-ai/packs/<name>/ and record it in
agnostic.packs.lock. Run it from the project root, then run
agnostic-ai sync to write the pack's specs to your tools.

A source is one of:

  github.com/org/repo      a host path, cloned over https
  https://host/org/repo    an https URL
  ssh://git@host/org/repo  an ssh URL
  git@host:org/repo        the short ssh form
  ./folder, ../folder, /abs/folder, file:///abs/folder
                           a local folder, copied as it is now

Add @ref to a Git source to install a tag or branch, as in
github.com/org/repo@v1.2.0. Without it the default branch is installed.
A local folder takes no ref, and must start with ./, ../, / or file://.

Add //folder after a Git repository to install only that folder, as in
github.com/org/repo//agents/pack@v1.2.0. The folder is a path inside the
repository: it cannot start with a slash or hold "..".

The pack is named after the last part of the source, without a .git
suffix; --name sets another name, which is the better choice for a
folder with a common name such as pack. Adding a pack that is already
installed reinstalls it.`,
		Example: `  # Install a pack at a tag
  agnostic-ai packs add github.com/obra/superpowers@v6.4.2

  # Install the default branch over ssh
  agnostic-ai packs add git@github.com:obra/superpowers

  # Install the folder agents/pack of a library's repository
  agnostic-ai packs add github.com/acme/lib//agents/pack@v1.2.0 --name acme

  # Install from a local directory, under another name
  agnostic-ai packs add ./path/to/pack --name team-rules`,
		Args: cobra.ExactArgs(1),
		// An explicit --name is checked in PreRunE, before the guided
		// upgrade can ask anything in RunE. A name derived from the
		// source is checked in runPacksAdd.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("name") {
				if err := validatePackName(name); err != nil {
					return errs.Coded(errs.CodeFlagConflict, "%w", err)
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			// Without a config this folder is no project: the pack
			// would land where no sync reads it.
			if _, _, err := config.ResolveConfigPath("."); err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runPacksAdd(ctx, ".", args[0], name, outputFor(cmd).StatusWriter())
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Override the install directory name (default: derived from source)")
	return cmd
}

func newPacksRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Uninstall a spec pack.",
		Long: `Delete the pack's folder under .agnostic-ai/packs/ and its entry in
agnostic.packs.lock. The name is the first column of agnostic-ai packs
list. Run agnostic-ai sync afterwards to remove the files the pack
generated for your tools.`,
		Example: `  agnostic-ai packs remove superpowers
  agnostic-ai sync`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			// A pack an older version installed in a folder with no
			// config can still be removed there. Any other name gets
			// the missing config error, which names the project to
			// run the command from.
			if _, _, err := config.ResolveConfigPath("."); err != nil {
				if lock, lockErr := readPacksLock("."); lockErr != nil || !lock.has(args[0]) {
					return err
				}
			}
			return runPacksRemove(".", args[0], outputFor(cmd).StatusWriter())
		},
	}
}

func newPacksListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List installed spec packs.",
		Long: `List the packs recorded in agnostic.packs.lock, one per line: the pack
name, a tab, then its source. A Git pack shows source@ref, with HEAD for
the default branch, and the first 8 characters of the recorded commit in
parentheses. A local pack shows its path. A pack from packs discover
--add ends with its package and version in parentheses.`,
		Example: `  agnostic-ai packs list`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPacksList(".", cmd.OutOrStdout())
		},
	}
}

func newPacksUpdateCmd() *cobra.Command {
	var latest bool
	cmd := &cobra.Command{
		Use:   "update [<name>]",
		Short: "Reinstall packs at the commit recorded in the lockfile.",
		Long: `Reinstall every pack in agnostic.packs.lock, or the one named. Run it
after a fresh clone, where the lockfile is present and the packs folder
is not.

A Git pack is installed at its recorded commit, even if its tag or
branch has moved. With --latest it moves to the newest commit of its
recorded tag or branch and the lockfile records that commit. A local
pack is copied again as it is now. A pack from packs discover --add is
copied again from its installed package, and the old and new package
version are printed: install your dependencies first.`,
		Example: `  # Reinstall all packs at the commits in agnostic.packs.lock
  agnostic-ai packs update

  # Reinstall one pack
  agnostic-ai packs update superpowers

  # Move packs to the newest commit of their recorded tag or branch
  agnostic-ai packs update --latest`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			only := ""
			if len(args) == 1 {
				only = args[0]
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runPacksUpdate(ctx, ".", only, latest, outputFor(cmd).StatusWriter())
		},
	}
	cmd.Flags().BoolVar(&latest, "latest", false, "Move each pack to the newest commit of its recorded tag or branch and record it; it does not switch to a newer tag")
	return cmd
}

// runPacksAdd installs one pack and updates the lockfile. Re-installing
// an existing pack overwrites its directory and lockfile entry so an
// `add` after a manual edit restores a clean state.
func runPacksAdd(ctx context.Context, root, source, nameOverride string, out io.Writer) error {
	return addPack(ctx, root, source, nameOverride, packOrigin{}, out)
}

// addPack is runPacksAdd recording the package the pack came from.
func addPack(ctx context.Context, root, source, nameOverride string, origin packOrigin, out io.Writer) error {
	name := nameOverride
	src, ref := splitAddSource(source)
	// Before any other error or write, so none can carry a credential.
	// src is what Git is given. The whole argument is read too when it
	// has a path, since "TOKEN@host/org/repo" would otherwise be split
	// at its only "@". Without a path the text before that "@" would be
	// given to Git as a host, so "TOKEN@host" is refused as a user name.
	if host, found := sourcePassword(src); found {
		return sourceCredentialError(host)
	}
	if host, found := sourcePassword(source); found && sourceHasPath(source) {
		return sourceCredentialError(host)
	}
	if _, local := bareLocalFolder(source, src); ref != "" && !isLocalSource(src) && !local && !strings.HasPrefix(src, "git@") && !sourceHasPath(src) {
		return errors.New("packs add: the source has a user name before @ and no repository path; " +
			"write host/org/repo, leave the token out and use a Git credential helper, or use an SSH source")
	}
	if strings.Contains(ref, "//") {
		return errors.New("packs add: write the ref after the folder, as in host/org/repo//folder@v1.2.0")
	}
	// Git refuses a ? in a ref, so none is one; the query of a source
	// written as repo//folder@ref?token=... would otherwise reach Git
	// and its output.
	if refHasQuery(ref) {
		return errors.New("packs add: the ref must not hold ?; write the ref after the folder, as in host/org/repo//folder@v1.2.0")
	}
	// Before the name and every message that could print the source. A
	// local folder may hold either character, so it is left to its checks.
	if _, local := bareLocalFolder(source, src); !isLocalSource(src) && !local {
		if hasControl(source) || hasEncodedControl(source) {
			return fmt.Errorf("packs add: %w", errSourceControl)
		}
		if err := checkSourceQuery(src); err != nil {
			return fmt.Errorf("packs add: %w", err)
		}
	}
	src = trimSourceFolder(src)
	// Before the name, which would otherwise be read from a bad folder.
	// A local folder written without ./ is left to the checks below,
	// which end in the advice to write ./.
	if _, folder, hasFolder := splitSourceFolder(src); hasFolder {
		if _, local := bareLocalFolder(source, src); !local {
			if err := checkSourceFolder(folder); err != nil {
				return fmt.Errorf("packs add: %w", err)
			}
		}
	}
	if name == "" {
		name = derivePackName(src)
	}
	if name == "" {
		return fmt.Errorf("packs add: cannot derive a pack name from %s; pass --name", maskSourcePath(source))
	}
	if err := validatePackName(name); err != nil {
		if nameOverride != "" {
			return errs.Coded(errs.CodeFlagConflict, "%w", err)
		}
		// The name came from the path, which a token can ride in.
		return fmt.Errorf("packs add: the last part of the path of %s is not a pack name; pass --name", maskSourcePath(source))
	}
	if !isLocalSource(src) {
		if folder, ok := bareLocalFolder(source, src); ok {
			return fmt.Errorf("packs add: %s is a local folder; write ./%s", folder, folder)
		}
		if err := checkLockedSource(root, src); err != nil {
			return fmt.Errorf("packs add: %w", err)
		}
	}
	if err := checkPacksDirInsideProject(root); err != nil {
		return fmt.Errorf("packs add %q: %w", name, err)
	}
	projectLock, err := openProjectLock(root, "packs add")
	if err != nil {
		return err
	}
	defer func() { _ = projectLock.Close() }()

	lock, err := readPacksLock(root)
	if err != nil {
		return err
	}
	verb := "added"
	if lock.has(name) {
		verb = "reinstalled"
	}
	dest := filepath.Join(root, packsDir, name)
	if err := recoverPackStaging(filepath.Dir(dest)); err != nil {
		return fmt.Errorf("packs add: %w", err)
	}
	err = installPack(ctx, dest, func(staged string) (string, error) {
		return fetchPack(ctx, src, ref, staged)
	}, func(sha string) error {
		lock.upsert(packEntry{Name: name, Source: src, Ref: ref, Sha: sha, Package: origin.Package, Version: origin.Version})
		return writePacksLock(ctx, root, lock)
	})
	if err != nil {
		return fmt.Errorf("packs add: %w", err)
	}
	if err := ensureManagedGitignore(root); err != nil {
		return fmt.Errorf("packs add: gitignore: %w", err)
	}
	packsStatusf(out, "✓ %s %s; run agnostic-ai sync to write its specs to your tools\n", verb, term.Printable(name))
	return nil
}

func runPacksRemove(root, name string, out io.Writer) error {
	if _, err := os.Lstat(filepath.Join(root, packsLockfile)); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("packs remove: %q not installed", name)
	}
	if err := checkPacksDirInsideProject(root); err != nil {
		return fmt.Errorf("packs remove %q: %w", name, err)
	}
	projectLock, err := openProjectLock(root, "packs remove")
	if err != nil {
		return err
	}
	defer func() { _ = projectLock.Close() }()

	lock, err := readPacksLock(root)
	if err != nil {
		return err
	}
	if !lock.has(name) {
		return fmt.Errorf("packs remove: %q not installed", name)
	}
	if err := validatePackName(name); err != nil {
		return fmt.Errorf("packs remove %q: %w", name, err)
	}
	dest := filepath.Join(root, packsDir, name)
	if err := recoverPackStaging(filepath.Dir(dest)); err != nil {
		return fmt.Errorf("packs remove: %w", err)
	}
	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("packs remove: %w", err)
	}
	lock.remove(name)
	if err := writePacksLock(context.Background(), root, lock); err != nil {
		return err
	}
	packsStatusf(out, "✓ removed %s; run agnostic-ai sync to remove its files\n", term.Printable(name))
	return nil
}

func runPacksList(root string, out io.Writer) error {
	lock, err := readPacksLock(root)
	if err != nil {
		return err
	}
	if len(lock.Packs) == 0 {
		reportNoPacks(root, out, "list")
		return nil
	}
	for _, p := range lock.Packs {
		ref := p.Ref
		if ref == "" {
			ref = "HEAD"
		}
		if isLocalSource(p.Source) {
			_, _ = fmt.Fprintf(out, "%s\t%s", term.Printable(p.Name), term.Printable(p.Source))
		} else {
			_, _ = fmt.Fprintf(out, "%s\t%s@%s", term.Printable(p.Name), term.Printable(maskSourcePassword(p.Source)), term.Printable(maskRef(ref)))
		}
		if p.Sha != "" {
			_, _ = fmt.Fprintf(out, " (%s)", term.Printable(short(p.Sha)))
		}
		_, _ = fmt.Fprintln(out, dependencyLabel(p))
	}
	return nil
}

func runPacksUpdate(ctx context.Context, root, only string, latest bool, out io.Writer) error {
	parent := filepath.Join(root, packsDir)
	if _, err := os.Lstat(parent); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(filepath.Join(root, packsLockfile)); errors.Is(err, fs.ErrNotExist) {
			return reportEmptyPackUpdate(root, only, out)
		}
	}
	if err := checkPacksDirInsideProject(root); err != nil {
		return fmt.Errorf("packs update: %w", err)
	}
	projectLock, err := openProjectLock(root, "packs update")
	if err != nil {
		return err
	}
	defer func() { _ = projectLock.Close() }()

	lock, err := readPacksLock(root)
	if err != nil {
		return err
	}
	if err := recoverPackStaging(parent); err != nil {
		return fmt.Errorf("packs update: %w", err)
	}
	skipped := map[string]bool{}
	versions := map[string]string{}
	for _, p := range lock.Packs {
		if only != "" && p.Name != only {
			continue
		}
		err := checkLockedEntry(root, p)
		if only == "" && errors.Is(err, errLocalSourceOutsideProject) {
			_, _ = fmt.Fprintf(out, "! skipped %s: %v\n", p.Name, err)
			skipped[p.Name] = true
			continue
		}
		if err == nil && p.Package != "" {
			versions[p.Name], err = lockedDependencyVersion(root, p)
		}
		if err != nil {
			return fmt.Errorf("packs update %q: %w", p.Name, err)
		}
	}
	if len(lock.Packs) == 0 {
		return reportEmptyPackUpdate(root, only, out)
	}
	updated := 0
	for _, p := range slices.Clone(lock.Packs) {
		if (only != "" && p.Name != only) || skipped[p.Name] {
			continue
		}
		dest := filepath.Join(parent, p.Name)
		var sha string
		err := installPack(ctx, dest, func(staged string) (string, error) {
			return fetchLockedPack(ctx, p, latest, staged)
		}, func(fetched string) error {
			sha = fetched
			updated := p
			updated.Sha = fetched
			if p.Package != "" {
				updated.Version = versions[p.Name]
			}
			lock.upsert(updated)
			return writePacksLock(ctx, root, lock)
		})
		if err != nil {
			return fmt.Errorf("packs update %s: %w", p.Name, err)
		}
		if p.Package != "" {
			reportDependencyUpdate(out, p, versions[p.Name])
		} else {
			reportPackUpdate(out, p, sha)
		}
		updated++
	}
	if only != "" && updated == 0 {
		return fmt.Errorf("packs update: %q not installed", only)
	}
	return nil
}

func reportEmptyPackUpdate(root, only string, out io.Writer) error {
	if only != "" {
		return fmt.Errorf("packs update: %q not installed", only)
	}
	reportNoPacks(root, out, "update")
	return nil
}

// sourceCredentialError refuses a source that sourcePassword flags. It
// names the host only, cut at the first character a host name cannot
// hold, so neither the credential nor a token written after the host is
// printed.
func sourceCredentialError(host string) error {
	if end := strings.IndexFunc(host, func(r rune) bool { return !isHostNameRune(r) }); end >= 0 {
		host = host[:end]
	}
	return fmt.Errorf("packs add: the source holds a user name or password for host %s, and %s would record it; "+
		"leave it out and use a Git credential helper, or use an SSH source", host, packsLockfile)
}

// splitAddSource is splitSourceRef for the argument of packs add. A
// local folder has no ref, so its path is kept whole, "@" included. The
// one exception keeps an older command line working: "./pack@v1" still
// installs ./pack when that is a folder and "./pack@v1" does not exist.
// The "@" must sit in the last path element, so a missing
// "./team@work/rules" never installs ./team.
func splitAddSource(source string) (src, ref string) {
	if !isLocalSource(source) {
		return splitSourceRef(source)
	}
	cut, cutRef := splitSourceRef(source)
	if cutRef == "" || strings.ContainsAny(cutRef, `/\`) {
		return source, ""
	}
	if _, err := os.Stat(localPath(source)); !errors.Is(err, fs.ErrNotExist) {
		return source, ""
	}
	if info, err := os.Stat(localPath(cut)); err != nil || !info.IsDir() {
		return source, ""
	}
	return cut, cutRef
}

// bareLocalFolder reports the candidate that names an existing folder
// and cannot be a Git host path, so packs add can ask for "./" instead
// of sending the name to Git as a host. A host has a dot or a port in
// its first segment; a name without one that is a folder here is local.
func bareLocalFolder(candidates ...string) (string, bool) {
	for _, c := range candidates {
		if c == "" || strings.HasPrefix(c, "-") || strings.HasPrefix(c, "git@") || strings.Contains(c, "://") {
			continue
		}
		first, _, _ := strings.Cut(filepath.ToSlash(c), "/")
		if strings.ContainsAny(first, ".:") {
			continue
		}
		if projectfs.DirExists(c) {
			return c, true
		}
	}
	return "", false
}

// checkLockedEntry refuses a lockfile entry that update does not trust,
// because a cloned project's lockfile is not trusted input.
func checkLockedEntry(root string, p packEntry) error {
	if err := validatePackName(p.Name); err != nil {
		return lockedNameError(err)
	}
	if err := checkPacksDirInsideProject(root); err != nil {
		return err
	}
	if err := checkRef(p.Ref); err != nil {
		return err
	}
	if err := checkLockedPackage(p); err != nil {
		return err
	}
	err := checkLockedSource(root, p.Source)
	if errors.Is(err, errLocalSourceOutsideProject) {
		return fmt.Errorf("%w; refresh it with `%s`", err, refreshCommand(p))
	}
	if install := dependencyInstallCommand(p); install != "" && errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w; run `%s` first, then agnostic-ai packs update", err, install)
	}
	return err
}

func checkPacksDirInsideProject(root string) error {
	realRoot, err := filealias.RealAbs(root)
	if err != nil {
		return err
	}
	for _, dir := range []string{packsDir, filepath.Dir(packsDir)} {
		path := filepath.Join(root, dir)
		real, err := filealias.RealAbs(path)
		if errors.Is(err, fs.ErrNotExist) {
			if _, lerr := os.Lstat(path); lerr == nil {
				return fmt.Errorf("%s is a broken link; remove it and try again", dir)
			}
			continue
		}
		if err != nil {
			return err
		}
		if _, inside := filealias.PathBelow(realRoot, real); !inside {
			return fmt.Errorf("%s links outside the project; remove the link and try again", dir)
		}
		return nil
	}
	return nil
}

func checkLockedSource(root, source string) error {
	if strings.HasPrefix(source, "-") {
		return fmt.Errorf("source %s must not start with -", maskSourcePath(source))
	}
	if isLocalSource(source) {
		return checkLocalSource(root, source)
	}
	if hasControl(source) || hasEncodedControl(source) {
		return errSourceControl
	}
	if err := checkSourceQuery(source); err != nil {
		return err
	}
	repo, folder, hasFolder := splitSourceFolder(source)
	if hasFolder {
		if err := checkSourceFolder(folder); err != nil {
			return err
		}
	}
	switch {
	case strings.HasPrefix(repo, "https://"), strings.HasPrefix(repo, "ssh://"):
		return nil
	case strings.HasPrefix(repo, "git@"):
		if !isSCPLikeSource(repo) {
			return fmt.Errorf("source %s must have the form git@host:path", maskSourcePath(source))
		}
		return nil
	case strings.Contains(repo, "://") || strings.Contains(repo, "::"):
		return fmt.Errorf("source %s: only https://, ssh://, git@host:path, and local folders are allowed", maskSourcePath(source))
	}
	return nil
}

func isSCPLikeSource(source string) bool {
	host, path, ok := strings.Cut(strings.TrimPrefix(source, "git@"), ":")
	return ok && host != "" && path != "" && !strings.ContainsAny(host, `/\`)
}

var errLocalSourceOutsideProject = errors.New("local source is outside the project")

// checkLocalSource compares volumes before resolving links so a Windows
// network path is refused without being opened.
func checkLocalSource(root, source string) error {
	path := localPath(source)
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.VolumeName(absRoot), filepath.VolumeName(absPath)) {
		return errLocalSourceOutsideProject
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return err
	}
	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return fmt.Errorf("local source %q: %w", source, err)
	}
	if _, inside := filealias.PathBelow(realRoot, realPath); !inside {
		return errLocalSourceOutsideProject
	}
	// Lowercase so a case-insensitive disk cannot spell the packs folder differently.
	packs := strings.ToLower(filepath.Join(realRoot, packsDir))
	lowerPath := strings.ToLower(realPath)
	_, holdsPacks := filealias.PathBelow(lowerPath, packs)
	_, insidePacks := filealias.PathBelow(packs, lowerPath)
	if holdsPacks || insidePacks {
		return fmt.Errorf("local source %q must not hold or sit inside %s", source, packsDir)
	}
	return nil
}

// fetchLockedPack restores a Git pack at its recorded commit, so a moved
// tag or a force-pushed branch cannot change what the project gets. With
// latest, or when no commit is recorded yet, it fetches the ref's tip.
func fetchLockedPack(ctx context.Context, p packEntry, latest bool, dest string) (string, error) {
	if latest || p.Sha == "" || isLocalSource(p.Source) {
		return fetchPack(ctx, p.Source, p.Ref, dest)
	}
	if !isCommitHash(p.Sha) {
		return "", fmt.Errorf("%w; run `agnostic-ai packs update --latest %s` to move to the newest commit of its ref", errShaNotACommit, p.Name)
	}
	sha, err := gitFetchCommit(ctx, p.Source, p.Sha, dest)
	if err == nil {
		return sha, nil
	}
	if errors.Is(err, context.Canceled) || ctx.Err() != nil {
		return "", err
	}
	if _, refused := errors.AsType[*packRefusedError](err); refused {
		return "", err
	}
	// A server on the old wire protocol refuses a fetch by commit unless
	// that commit is a branch or tag tip, so try the ref and keep it only
	// when it still points at the recorded commit.
	if os.RemoveAll(dest) == nil {
		tip, cloneErr := gitClone(ctx, p.Source, p.Ref, dest)
		if errors.Is(cloneErr, context.Canceled) {
			return "", cloneErr
		}
		if _, refused := errors.AsType[*packRefusedError](cloneErr); refused {
			return "", cloneErr
		}
		if cloneErr == nil && strings.EqualFold(tip, p.Sha) {
			return p.Sha, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	_ = os.RemoveAll(dest)
	return "", fmt.Errorf("restore recorded commit %s (run `agnostic-ai packs update --latest %s` to move to the newest commit of its ref): %w", short(p.Sha), p.Name, err)
}

// packsStatusf prints the line that reports a finished add, remove or
// update. --quiet drops it; a skipped pack and every error still print.
func packsStatusf(out io.Writer, format string, a ...any) {
	if verbosity < levelDefault {
		return
	}
	_, _ = fmt.Fprintf(out, format, a...)
}

func reportPackUpdate(out io.Writer, p packEntry, sha string) {
	switch {
	case isCommitHash(p.Sha) && sha != "" && p.Sha != sha:
		packsStatusf(out, "✓ updated %s from %s to %s\n", term.Printable(p.Name), term.Printable(short(p.Sha)), short(sha))
	case sha != "":
		packsStatusf(out, "✓ updated %s at %s\n", term.Printable(p.Name), short(sha))
	default:
		packsStatusf(out, "✓ updated %s\n", term.Printable(p.Name))
	}
}

// fetchPack populates dest with the pack contents and returns the
// resolved commit sha when the source is a Git URL. Local-directory
// sources (file://, ./, ../, /) copy the tree and return an empty sha.
func fetchPack(ctx context.Context, source, ref, dest string) (string, error) {
	if isLocalSource(source) {
		return "", copyTree(ctx, localPath(source), dest)
	}
	return gitClone(ctx, source, ref, dest)
}

func isLocalSource(s string) bool {
	if strings.HasPrefix(s, "file://") {
		return true
	}
	if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
		return true
	}
	if filepath.IsAbs(s) {
		return true
	}
	return false
}

func localPath(s string) string {
	return strings.TrimPrefix(s, "file://")
}

// plainError says msg in place of the text of err, which a user cannot
// act on, and still unwraps to err for errors.Is and errors.As.
type plainError struct {
	msg string
	err error
}

func (e *plainError) Error() string { return e.msg }
func (e *plainError) Unwrap() error { return e.err }

func copyTree(ctx context.Context, src, dst string) error {
	info, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return &plainError{msg: src + " does not exist", err: err}
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: not a directory", src)
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return packPathError(path, walkErr)
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		// A pack cloned from Git comes without its Git folder, so a
		// local one does too.
		if d.Name() == ".git" && rel != "." {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return packPathError(target, err)
			}
			return nil
		}
		// A link is read through, so one that leaves the pack would
		// copy a file the pack does not hold, from anywhere on disk.
		if d.Type()&fs.ModeSymlink != 0 {
			if err := checkPackLink(src, path, path, src); err != nil {
				return err
			}
		}
		// The type is read, through a link, before any open: opening a
		// pipe waits for a writer.
		if err := checkPackEntry(path); err != nil {
			return packPathError(path, err)
		}
		data, mode, err := readPackFile(path)
		if err != nil {
			return packPathError(path, err)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return packPathError(target, err)
		}
		// Keep the execute bits a skill script needs, and keep the copy
		// writable by its owner.
		if err := os.WriteFile(target, data, mode.Perm()|0o600); err != nil {
			return packPathError(target, err)
		}
		return nil
	})
}

// checkPackLink refuses the link at path, inside the pack at root, when
// it leads outside root or into a Git folder. name and pack spell the
// link and the pack for the message.
func checkPackLink(root, path, name, pack string) error {
	err := projectfs.CheckProjectLinks(root, path, "copy", false)
	if err == nil {
		return nil
	}
	if _, refused := errors.AsType[*projectfs.LinkRefusal](err); !refused {
		return packPathError(name, err)
	}
	return packLinkRefusal(name, pack, err)
}

func packLinkRefusal(name, pack string, err error) error {
	return &plainError{msg: fmt.Sprintf("%s is a link that leads outside the pack folder %s or into its Git folder; a pack is copied only from the files it holds", term.Printable(name), term.Printable(pack)), err: err}
}

// checkClonedPackLinks walks a pack fetched from source into dest and
// refuses it when a link in it leads outside it, as a local copy does,
// since sync would read the linked file into its output.
func checkClonedPackLinks(source, dest string) error {
	return filepath.WalkDir(dest, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		// The folder listing says what is a link even when the entry's
		// own path is too long to open, which IsLink reads as no link.
		listed := d.Type()&fs.ModeSymlink != 0
		if !listed && !projectfs.IsLink(path) {
			return nil
		}
		rel, err := filepath.Rel(dest, path)
		if err != nil {
			return err
		}
		// Such a link would go unchecked and land at a shorter path.
		if _, err := os.Readlink(path); err != nil && listed {
			reason := err
			if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
				reason = pathErr.Err
			}
			return &plainError{msg: fmt.Sprintf("%s is a link that cannot be read (%v), so it cannot be checked", term.Printable(filepath.ToSlash(rel)), reason), err: err}
		}
		// The pack is moved after this check, so a link that climbs out
		// and comes back by the folder's own name would point elsewhere
		// once installed.
		if packLinkLeaves(dest, rel) {
			return packLinkRefusal(filepath.ToSlash(rel), source, nil)
		}
		if err := checkPackLink(dest, path, filepath.ToSlash(rel), source); err != nil {
			return err
		}
		return checkPackLinkTarget(dest, path, filepath.ToSlash(rel), source)
	})
}

// packSpecExts gives the extension sync reads in each spec folder of a
// pack, as the loaders in internal/spec do.
func packSpecExts() map[string]string {
	src := defaultLayerSources()
	return map[string]string{
		src.Agents: ".md", src.Skills: ".md", src.Rules: ".md", src.Commands: ".md",
		src.Reviews: ".md", src.Ignore: ".md",
		src.Hooks: ".yaml", src.MCPs: ".yaml", src.Settings: ".yaml", src.Environments: ".yaml",
	}
}

// checkPackLinkTarget refuses the link at path, named rel inside the pack
// at root, when sync would load it as a spec and its target is missing or
// unreadable: that read fails and stops every sync of the project. A link
// elsewhere in the pack, such as under docs/ or a skill's asset file, is
// never read by sync, so it installs.
func checkPackLinkTarget(root, path, rel, pack string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	// Sync follows a spec folder that is itself a link, so the folder is
	// matched by where it leads, not by its name.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	real := filepath.Join(realRoot, filepath.FromSlash(rel))
	for folder, ext := range packSpecExts() {
		top, err := filepath.EvalSymlinks(filepath.Join(realRoot, folder))
		if err != nil {
			continue
		}
		inside, ok := filealias.PathBelow(top, real)
		if !ok || inside == "" || filepath.Ext(real) != ext {
			continue
		}
		// A markdown file in a skill's own folder is a bundled asset.
		if folder == defaultLayerSources().Skills && filepath.Base(real) != "SKILL.md" {
			for dir := filepath.Dir(real); ; dir = filepath.Dir(dir) {
				if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
					return nil
				}
				if dir == top || dir == filepath.Dir(dir) {
					break
				}
			}
		}
		return &plainError{msg: fmt.Sprintf("%s is a link whose target is missing or cannot be read in the pack %s; sync would fail reading it, so the pack is not installed", term.Printable(rel), term.Printable(pack))}
	}
	return nil
}

// packLinkMaxHops matches the limit most systems put on links followed
// while opening one path.
const packLinkMaxHops = 40

// packLinkLeaves reports whether following rel, a link inside the pack
// at root, takes a step outside root. The link is followed one part at a
// time, as the system does, so ".." after a linked folder climbs from
// where that folder points, which the link's text alone does not show.
// Only names below root are read, so the answer holds wherever the pack
// is moved. A part the pack lacks counts as a plain name, as it does
// when sync checks the link (projectfs.CheckLinkedRead), so a link past a
// missing folder is judged by where it would lead.
func packLinkLeaves(root, rel string) bool {
	var at []string
	pending := strings.Split(filepath.ToSlash(rel), "/")
	for hops := 0; len(pending) > 0; {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(at) == 0 {
				return true
			}
			at = at[:len(at)-1]
			continue
		}
		target, err := os.Readlink(filepath.Join(root, filepath.Join(at...), part))
		if err != nil {
			at = append(at, part)
			continue
		}
		if hops++; hops > packLinkMaxHops {
			return true
		}
		text := filepath.ToSlash(target)
		if filepath.VolumeName(target) != "" || strings.HasPrefix(text, "/") {
			return true
		}
		pending = append(strings.Split(text, "/"), pending...)
	}
	return false
}

// gitClone installs the pack of source at ref into dest and returns the
// resolved HEAD commit. When ref is empty the default branch is fetched.
func gitClone(ctx context.Context, source, ref, dest string) (string, error) {
	return fetchGitPack(ctx, source, dest, func(repo, into string) (string, error) {
		return gitCloneRepo(ctx, repo, ref, into)
	})
}

// gitCloneRepo clones the repository source at ref into dest using the
// system git binary, strips its Git folder and returns the HEAD commit.
func gitCloneRepo(ctx context.Context, source, ref, dest string) (string, error) {
	if strings.HasPrefix(source, "-") {
		return "", fmt.Errorf("source %q must not start with -", maskSourcePassword(source))
	}
	if err := checkRef(ref); err != nil {
		return "", err
	}
	if err := runSourceGit(ctx, "clone", source, gitCloneArgs(gitSourceURL(source), ref, dest)...); err != nil {
		return "", err
	}
	sha, err := captureCmd(ctx, dest, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w", err)
	}
	if err := os.RemoveAll(filepath.Join(dest, ".git")); err != nil {
		return "", fmt.Errorf("strip .git: %w", err)
	}
	return strings.TrimSpace(sha), nil
}

func gitCloneArgs(source, ref, dest string) []string {
	args := []string{"-c", "protocol.ext.allow=never", "clone", "--depth", "1"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	return append(args, "--", source, dest)
}

func gitSourceURL(source string) string {
	if !strings.Contains(source, "://") && !strings.HasPrefix(source, "git@") {
		return "https://" + source
	}
	return source
}

// gitFetchCommit installs the pack of source at exactly one commit into
// dest and fails when the remote no longer has it.
func gitFetchCommit(ctx context.Context, source, sha, dest string) (string, error) {
	return fetchGitPack(ctx, source, dest, func(repo, into string) (string, error) {
		return gitFetchRepoCommit(ctx, repo, sha, into)
	})
}

func gitFetchRepoCommit(ctx context.Context, source, sha, dest string) (string, error) {
	if !isCommitHash(sha) {
		return "", errShaNotACommit
	}
	if err := runCmd(ctx, initArgs(sha, dest)...); err != nil {
		return "", fmt.Errorf("git init: %w", err)
	}
	fetch := []string{"-C", dest, "-c", "protocol.ext.allow=never", "fetch", "--quiet", "--depth", "1", "--", gitSourceURL(source), sha}
	if err := runSourceGit(ctx, "fetch", source, fetch...); err != nil {
		return "", err
	}
	if err := runCmd(ctx, "-C", dest, "-c", "advice.detachedHead=false", "checkout", "--quiet", "FETCH_HEAD"); err != nil {
		return "", fmt.Errorf("git checkout: %w", err)
	}
	got, err := captureCmd(ctx, dest, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w", err)
	}
	if got = strings.TrimSpace(got); !strings.EqualFold(got, sha) {
		return "", fmt.Errorf("fetched commit %s, want %s", short(got), short(sha))
	}
	if err := os.RemoveAll(filepath.Join(dest, ".git")); err != nil {
		return "", fmt.Errorf("strip .git: %w", err)
	}
	return sha, nil
}

func initArgs(sha, dest string) []string {
	if len(sha) == 64 {
		return []string{"init", "--quiet", "--object-format=sha256", dest}
	}
	return []string{"init", "--quiet", dest}
}

// errShaNotACommit names no part of the recorded commit, which a cloned
// project's lockfile can fill with anything.
var errShaNotACommit = errors.New("the recorded commit is not a commit hash of 40 or 64 hex digits")

func isCommitHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

func runCmd(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return runPackGit(ctx, cmd)
}

// runSourceGit runs a Git command that is given source, and keeps what
// Git prints off the terminal: Git quotes the repository path as written,
// or as an insteadOf rule rewrote it, and a token can ride in any part of
// that path. On failure the error names the source as maskSourcePath
// shows it, with Git's reason. Git still asks for a password on the
// terminal itself.
func runSourceGit(ctx context.Context, op, source string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	var traceOff bool
	cmd.Env, traceOff = sourceGitEnv(os.Environ())
	var out packGitOutput
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := runPackGit(ctx, cmd)
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || ctx.Err() != nil {
		return err
	}
	shown := maskSourcePath(source)
	msg := fmt.Sprintf("git %s of %s failed", op, shown)
	if reason := gitReason(out.String(), source, shown); reason != "" {
		msg += ":\n" + reason
	}
	if traceOff {
		msg += "\nGit tracing to the terminal is off for a pack source; set the trace variable, such as GIT_TRACE or GIT_TRACE_CURL, to an absolute file path to trace it"
	}
	return &plainError{msg: msg, err: err}
}

// sourceGitEnv is environ without the Git tracing that would reach the
// terminal, directly or through the output runSourceGit captures: a trace
// holds the repository path after Git decoded it, which gitReason cannot
// match. A trace written to a file, named by an absolute path to a regular
// file or to none yet, is kept; the person chose where it goes. The trace2
// targets are set to 0 unless kept, since a target in the Git config would
// otherwise apply. traceOff reports that a trace the person set was dropped.
func sourceGitEnv(environ []string) (env []string, traceOff bool) {
	kept := map[string]bool{}
	for _, kv := range environ {
		key, value, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(key)
		switch {
		case upper == "GIT_CURL_VERBOSE":
			traceOff = traceOff || gitTraceOn(value)
			continue
		case strings.HasPrefix(upper, "GIT_TRACE") && !gitTraceModifiers[upper]:
			if !gitTraceToFile(value) {
				traceOff = traceOff || gitTraceOn(value)
				continue
			}
			// Git on Windows reads an environment key in any case.
			if runtime.GOOS == "windows" {
				key = upper
			}
			kept[key] = true
		}
		env = append(env, kv)
	}
	for _, target := range []string{"GIT_TRACE2", "GIT_TRACE2_EVENT", "GIT_TRACE2_PERF"} {
		if !kept[target] {
			env = append(env, target+"=0")
		}
	}
	return env, traceOff
}

// gitTraceModifiers change what a trace holds or how it is written, and
// print nothing of their own.
var gitTraceModifiers = map[string]bool{
	"GIT_TRACE_REDACT": true, "GIT_TRACE_CURL_NO_DATA": true,
	"GIT_TRACE2_BRIEF": true, "GIT_TRACE2_PERF_BRIEF": true, "GIT_TRACE2_EVENT_NESTING": true,
	"GIT_TRACE2_CONFIG_PARAMS": true, "GIT_TRACE2_ENV_VARS": true, "GIT_TRACE2_MAX_FILES": true,
	"GIT_TRACE2_DST_DEBUG": true, "GIT_TRACE2_REDACT": true,
}

func gitTraceOn(value string) bool {
	switch strings.ToLower(value) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// gitTraceToFile reports a trace value Git writes to a file the person
// chose. A link and a path under /dev or /proc are refused: a descriptor
// path such as /dev/stderr names Git's own output there, which
// runSourceGit captures, even when it names a regular file here.
func gitTraceToFile(value string) bool {
	if !filepath.IsAbs(value) || underDeviceFolder(value) {
		return false
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(value)); err == nil && underDeviceFolder(filepath.Join(dir, filepath.Base(value))) {
		return false
	}
	info, err := os.Lstat(value)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return err == nil && info.Mode().IsRegular()
}

func underDeviceFolder(path string) bool {
	slashed := filepath.ToSlash(filepath.Clean(path))
	return strings.HasPrefix(slashed, "/dev/") || strings.HasPrefix(slashed, "/proc/")
}

// gitReason is what Git printed, with every spelling of source it can
// hold shown as shown: the source and the URL Git was given, the path
// after the host, and the span Git quotes, which holds the URL after an
// insteadOf rule rewrote it. That span opens at the first quote after a
// space and closes at the last quote before a space, a colon or the end
// of the line, so a quote inside the path stays inside it and a word
// such as "couldn't" is kept.
func gitReason(output, source, shown string) string {
	cloneURL := gitSourceURL(source)
	typed := []string{cloneURL, source}
	if _, rest, ok := strings.Cut(cloneURL, "://"); ok {
		// A short path would match ordinary words in Git's reason.
		if _, path, ok := strings.Cut(rest, "/"); ok && len(path) >= 8 {
			typed = append(typed, path)
		}
	}
	var reason []string
	for _, line := range strings.FieldsFunc(output, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Cloning into ") {
			continue
		}
		for _, t := range typed {
			line = strings.ReplaceAll(line, t, shown)
		}
		if first, last := gitQuotedSpan(line); first >= 0 {
			line = line[:first] + "'" + shown + "'" + line[last+1:]
		}
		reason = append(reason, line)
		if len(reason) == maxGitReasonLines {
			break
		}
	}
	return strings.Join(reason, "\n")
}

const maxGitReasonLines = 10

// gitQuotedSpan returns where the span Git quotes opens and closes, or -1.
func gitQuotedSpan(line string) (first, last int) {
	first = -1
	for i := range len(line) {
		if line[i] == '\'' && (i == 0 || line[i-1] == ' ') {
			first = i
			break
		}
	}
	if first < 0 {
		return -1, -1
	}
	for j := len(line) - 1; j > first; j-- {
		if line[j] == '\'' && (j == len(line)-1 || line[j+1] == ' ' || line[j+1] == ':') {
			return first, j
		}
	}
	return -1, -1
}

// packGitOutput keeps the first 64 KiB Git prints, so a server that sends
// endless text cannot fill memory.
type packGitOutput struct{ bytes.Buffer }

func (o *packGitOutput) Write(p []byte) (int, error) {
	if room := 64<<10 - o.Len(); room > 0 {
		_, _ = o.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func captureCmd(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	err := runPackGit(ctx, cmd)
	return out.String(), err
}

// packGitEnv is environ without what Git sets for a hook to name the
// project's repository and object store, which would win over the folder
// a pack is fetched into. The rest stays: a private source can need it.
func packGitEnv(environ []string) []string {
	return slices.DeleteFunc(gitquery.IsolatedEnv(environ), func(value string) bool {
		key, _, _ := strings.Cut(value, "=")
		switch strings.ToUpper(key) {
		case "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_QUARANTINE_PATH":
			return true
		}
		return false
	})
}

func runPackGit(ctx context.Context, cmd *exec.Cmd) error {
	cmd.Env = packGitEnv(cmd.Environ())
	cmd.WaitDelay = 250 * time.Millisecond
	return errors.Join(runPackProcess(ctx, cmd), ctx.Err())
}

// splitSourceRef splits "github.com/foo/bar@v1.2.0" into
// ("github.com/foo/bar", "v1.2.0"). A bare source returns ref "".
// The split honors only the last "@", and never the one that ends the
// user part of an SSH or URL source, so "git@host:path" has no ref and
// "git@host:path@ref" still parses correctly.
func splitSourceRef(s string) (src, ref string) {
	at := strings.LastIndex(s, "@")
	if at < sourceUserEnd(s) {
		return s, ""
	}
	return s[:at], s[at+1:]
}

// sourceUserEnd returns the index just past the "@" that ends the user
// part of s, as in "git@host:path" or "ssh://git@host/path", or 0 when
// s has no user part.
func sourceUserEnd(s string) int {
	if strings.HasPrefix(s, "git@") {
		return len("git@")
	}
	scheme := strings.Index(s, "://")
	if scheme < 0 {
		return 0
	}
	start := scheme + len("://")
	host := s[start:]
	if slash := strings.Index(host, "/"); slash >= 0 {
		host = host[:slash]
	}
	if at := strings.LastIndex(host, "@"); at >= 0 {
		return start + at + 1
	}
	return 0
}

// sourceUserPart finds the user part of a Git source in the URL Git is
// given for it (see gitSourceURL), so a host path such as
// "user:secret@host/path", cloned over https, is read like
// "https://user:secret@host/path". It returns that URL, the index in it
// where "user:secret" starts, that text, and "host". The last "@" before
// the path ends the user part, as Git reads it. The short ssh form
// "git@host:path" has no "://" and so no password.
func sourceUserPart(s string) (cloneURL string, start int, user, host string, ok bool) {
	cloneURL = gitSourceURL(s)
	scheme := strings.Index(cloneURL, "://")
	if scheme < 0 {
		return cloneURL, 0, "", "", false
	}
	start = scheme + len("://")
	authority := cloneURL[start:]
	if slash := strings.Index(authority, "/"); slash >= 0 {
		authority = authority[:slash]
	}
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return cloneURL, 0, "", "", false
	}
	return cloneURL, start, authority[:at], authority[at+1:], true
}

// sourcePassword reports the host of a Git source whose user part
// carries a credential. Over http and https, which a host path such as
// "host/org/repo" is cloned with, any user part counts: a token is often
// given as the user name alone, as in "https://TOKEN@host/path". Over
// another scheme only a password does, so the user name of
// "ssh://git@host/path" is not one.
func sourcePassword(s string) (host string, found bool) {
	if isLocalSource(s) {
		return "", false
	}
	cloneURL, _, user, host, ok := sourceUserPart(s)
	if !ok {
		return "", false
	}
	if sourceOverHTTP(cloneURL) {
		return host, user != ""
	}
	_, password, has := strings.Cut(user, ":")
	return host, has && password != ""
}

// sourceHasPath reports whether the URL Git is given for s has a path
// after its host.
func sourceHasPath(s string) bool {
	_, rest, ok := strings.Cut(gitSourceURL(s), "://")
	return ok && strings.Contains(rest, "/")
}

func sourceOverHTTP(cloneURL string) bool {
	scheme, _, _ := strings.Cut(strings.ToLower(cloneURL), "://")
	return scheme == "http" || scheme == "https"
}

// errSourceQuery names no part of the source, since a token can ride in
// the query or fragment it refuses.
var errSourceQuery = errors.New("the source must not hold a query or fragment (?, #, %3F or %23); " +
	"leave it out and use a Git credential helper, or use an SSH source")

// sourceQuery finds where the query or fragment of a Git source starts,
// written as ? or # or percent-encoded, and how many bytes that spelling
// takes. It returns -1 when there is none.
func sourceQuery(s string) (at, width int) {
	for i := range len(s) {
		switch {
		case s[i] == '?' || s[i] == '#':
			return i, 1
		case s[i] == '%' && i+3 <= len(s) && (strings.EqualFold(s[i+1:i+3], "3f") || s[i+1:i+3] == "23"):
			return i, 3
		}
	}
	return -1, 0
}

// checkSourceQuery refuses a Git source whose repository holds a query or
// fragment. The folder after // is left to checkSourceFolder, which names
// it.
func checkSourceQuery(source string) error {
	repo, _, _ := splitSourceFolder(source)
	if sourceHasQuery(repo) {
		return errSourceQuery
	}
	return nil
}

// errSourceControl names no part of the source: Git would quote a line
// break in it across two lines of its output, out of reach of gitReason.
var errSourceControl = errors.New("the source must not hold a control character, such as a line break, written as is or percent-encoded")

func hasControl(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

// hasEncodedControl reports a percent-encoded C0 control or DEL, which
// Git decodes into the path it prints.
func hasEncodedControl(s string) bool {
	for i := 0; i+3 <= len(s); i++ {
		if s[i] != '%' {
			continue
		}
		if b, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil && (b < 0x20 || b == 0x7f) {
			return true
		}
	}
	return false
}

func sourceHasQuery(s string) bool {
	at, _ := sourceQuery(s)
	return at >= 0
}

// checkRef refuses a ref that Git could read as an option or that holds
// a query, without printing it: Git allows neither in a ref name.
func checkRef(ref string) error {
	if strings.HasPrefix(ref, "-") {
		return errors.New("the ref must not start with -")
	}
	if hasControl(ref) {
		return errors.New("the ref must not hold a control character")
	}
	if refHasQuery(ref) {
		return errors.New("the ref must not hold ?")
	}
	return nil
}

// refHasQuery reports a ? or its percent-encoded form in a ref. Git allows
// a # or %23 in a ref name, so those are not refused.
func refHasQuery(ref string) bool {
	return strings.Contains(ref, "?") || strings.Contains(strings.ToLower(ref), "%3f")
}

// maskRef hides what follows a ? or %3F in a lockfile ref, and a ref that
// starts with -, none of which Git allows in a ref name and a token can
// ride in.
func maskRef(ref string) string {
	if strings.HasPrefix(ref, "-") {
		return "***"
	}
	for i := range len(ref) {
		switch {
		case ref[i] == '?':
			return ref[:i+1] + "***"
		case ref[i] == '%' && i+3 <= len(ref) && strings.EqualFold(ref[i+1:i+3], "3f"):
			return ref[:i+3] + "***"
		}
	}
	return ref
}

// maskSourcePassword is the one way a Git source is turned into text for
// a person. It keeps the source as it was written and hides what can
// carry a token: the whole user part over http and https, the password
// alone over another scheme, and everything after a query or fragment.
// A lockfile written before packs add refused such a source may hold
// either. A local folder may hold ? and # and is left whole.
func maskSourcePassword(s string) string {
	if isLocalSource(s) {
		return s
	}
	if at, width := sourceQuery(s); at >= 0 {
		s = s[:at+width] + "***"
	}
	if _, found := sourcePassword(s); !found {
		return s
	}
	cloneURL, start, user, _, _ := sourceUserPart(s)
	shown := "***"
	if !sourceOverHTTP(cloneURL) {
		name, _, _ := strings.Cut(user, ":")
		shown = name + ":***"
	}
	masked := cloneURL[:start] + shown + cloneURL[start+len(user):]
	// Drop the scheme gitSourceURL added, which the user did not write.
	return masked[len(cloneURL)-len(s):]
}

// maskSourcePath is maskSourcePassword showing only the scheme, the user
// part and the host of a Git source, and *** for the rest. A refusal or a
// failed fetch names the source this way, since a token can ride in the
// path or the folder in a spelling no check can tell from a real name.
// The host is cut at the first character a host name cannot hold, and an
// unknown scheme is shown as ***.
func maskSourcePath(s string) string {
	if strings.HasPrefix(s, "-") {
		return "***"
	}
	if isLocalSource(s) {
		return s
	}
	rest := maskSourcePassword(s)
	// The short ssh form has its path after the first ":", which may hold
	// "@" or only digits.
	if after, ok := strings.CutPrefix(rest, "git@"); ok {
		host, _, hasPath := strings.Cut(after, ":")
		if end := strings.IndexFunc(host, func(r rune) bool { return !isHostNameRune(r) }); end >= 0 {
			return "git@" + host[:end] + ":***"
		}
		if hasPath {
			return "git@" + host + ":***"
		}
		return "git@" + host
	}
	shown := ""
	if scheme, after, ok := strings.Cut(rest, "://"); ok {
		switch strings.ToLower(scheme) {
		case "https", "http", "ssh", "git", "file":
			shown = scheme + "://"
		default:
			shown = "***://"
		}
		rest = after
	}
	authority := rest
	if slash := strings.IndexByte(authority, '/'); slash >= 0 {
		authority = authority[:slash]
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		shown += rest[:at+1]
		rest = rest[at+1:]
	}
	host := len(rest)
	for i, r := range rest {
		if !isHostNameRune(r) {
			host = i
			break
		}
	}
	shown += rest[:host]
	rest = rest[host:]
	if port, after, ok := strings.Cut(rest, ":"); ok && port == "" {
		digits, _, _ := strings.Cut(after, "/")
		if digits != "" && strings.Trim(digits, "0123456789") == "" {
			shown += ":" + digits
			rest = after[len(digits):]
		}
	}
	if rest == "" {
		return shown
	}
	return shown + "/***"
}

func isHostNameRune(r rune) bool {
	return r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// derivePackName picks an install directory name from a source string.
// Strategy: take the last path component, drop a `.git` suffix. Path
// separators are normalized so an absolute Windows path like
// `C:\Users\me\pack` still produces `pack`.
func derivePackName(source string) string {
	s := strings.TrimPrefix(source, "file://")
	s = filepath.ToSlash(s)
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	if u, err := url.Parse(s); err == nil && u.Path != "" && u.Host != "" {
		s = strings.TrimPrefix(u.Path, "/")
	}
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// validatePackName rejects names that would escape the packs directory
// or collide with disallowed characters. A pack name is a single path
// segment.
func validatePackName(name string) error {
	if name == "" {
		return fmt.Errorf("packs: invalid pack name %q", name)
	}
	if strings.HasPrefix(name, ".") {
		return fmt.Errorf("packs: pack name must not start with a dot, got %q", name)
	}
	if strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("packs: pack name must be a single path segment, got %q", name)
	}
	return nil
}

func short(sha string) string {
	if len(sha) < 8 {
		return sha
	}
	return sha[:8]
}

// readPacksLock loads agnostic.packs.lock, returning an empty lock if
// the file does not exist.
func readPacksLock(root string) (*packsLock, error) {
	path := filepath.Join(root, packsLockfile)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &packsLock{Version: 1}, nil
		}
		return nil, fmt.Errorf("read %s: %w", packsLockfile, err)
	}
	var lock packsLock
	if err := yaml.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("parse %s: %w", packsLockfile, err)
	}
	if lock.Version == 0 {
		lock.Version = 1
	}
	for _, p := range lock.Packs {
		if err := validatePackName(p.Name); err != nil {
			return nil, fmt.Errorf("%s: %w", packsLockfile, lockedNameError(err))
		}
	}
	return &lock, nil
}

// lockedNameError points at the one command that can replace a lockfile
// entry whose name update and sync refuse.
func lockedNameError(err error) error {
	return fmt.Errorf("%w; reinstall it with `agnostic-ai packs add <source> --name <name>`", err)
}

// writePacksLock atomically rewrites agnostic.packs.lock. When the
// resulting list is empty the file is removed so adding then removing a
// pack leaves no residue.
func writePacksLock(ctx context.Context, root string, lock *packsLock) error {
	path := filepath.Join(root, packsLockfile)
	if len(lock.Packs) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", packsLockfile, err)
		}
		return nil
	}
	sort.Slice(lock.Packs, func(i, j int) bool { return lock.Packs[i].Name < lock.Packs[j].Name })
	data, err := yaml.Marshal(lock)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", packsLockfile, err)
	}
	snapshot, err := filetxn.ReadSnapshot(path, projectfs.ReadWhole)
	if err != nil {
		return err
	}
	if snapshot.Info() == nil {
		_, err = snapshot.ReplaceGuarded(path, projectfs.ReadWhole, data, ctx.Err, 0o644)
	} else {
		_, err = snapshot.ReplaceGuarded(path, projectfs.ReadWhole, data, ctx.Err)
	}
	return err
}

func (l *packsLock) has(name string) bool {
	for _, p := range l.Packs {
		if p.Name == name {
			return true
		}
	}
	return false
}

func (l *packsLock) upsert(p packEntry) {
	for i, ex := range l.Packs {
		if ex.Name == p.Name {
			l.Packs[i] = p
			return
		}
	}
	l.Packs = append(l.Packs, p)
}

func (l *packsLock) remove(name string) {
	out := l.Packs[:0]
	for _, p := range l.Packs {
		if p.Name == name {
			continue
		}
		out = append(out, p)
	}
	l.Packs = out
}

// stopOnMissingPacks refuses a sync while a locked pack is not
// installed, as on a fresh clone where the packs folder is ignored:
// the sync would otherwise remove every output the pack generated.
func stopOnMissingPacks(projectRoot string) error {
	return stopOnMissingPacksWithWarnings(projectRoot, os.Stderr)
}

func stopOnMissingPacksWithWarnings(projectRoot string, warnings io.Writer) error {
	lock, err := readPacksLock(projectRoot)
	if err != nil {
		return fmt.Errorf("%w; fix it before syncing so pack outputs are not removed", err)
	}
	return missingPacks(projectRoot, lock, warnings)
}

// missingPacks names the locked packs not installed under projectRoot,
// and how to install them. It returns nil when every pack is installed.
func missingPacks(projectRoot string, lock *packsLock, warnings io.Writer) error {
	var missing, outside, installs []string
	updatable := false
	for _, p := range lock.Packs {
		if projectfs.DirExistsWarning(filepath.Join(projectRoot, packsDir, p.Name), warnings) {
			continue
		}
		missing = append(missing, strconv.Quote(p.Name))
		if install := dependencyInstallCommand(p); install != "" && !slices.Contains(installs, "`"+install+"`") {
			installs = append(installs, "`"+install+"`")
		}
		if err := checkLockedEntry(projectRoot, p); errors.Is(err, errLocalSourceOutsideProject) {
			outside = append(outside, fmt.Sprintf("pack %q: %v", p.Name, err))
		} else {
			updatable = true
		}
	}
	if len(missing) == 0 {
		return nil
	}
	msg := fmt.Sprintf("%s lists %s %s, not installed in %s/",
		packsLockfile, migrationWord(len(missing), "pack", "packs"), strings.Join(missing, ", "), packsDir)
	if updatable && len(installs) > 0 {
		msg += "; install your dependencies with " + strings.Join(installs, " and ") + ", then run `agnostic-ai packs update` before syncing"
	} else if updatable {
		msg += "; run `agnostic-ai packs update` before syncing"
	}
	if len(outside) > 0 {
		msg += "\n  " + strings.Join(outside, "\n  ")
	}
	return errors.New(msg)
}

// warnedMissingPacks holds each project root whose missing packs were
// already warned about, since one command reads the layers many times.
var warnedMissingPacks sync.Map

// warnMissingPacks warns once per process about the locked packs not
// installed under projectRoot.
func warnMissingPacks(projectRoot string, lock *packsLock, warnings io.Writer) {
	err := missingPacks(projectRoot, lock, warnings)
	if err == nil {
		return
	}
	key, absErr := filepath.Abs(projectRoot)
	if absErr != nil {
		key = projectRoot
	}
	if _, warned := warnedMissingPacks.LoadOrStore(key+"\x00"+err.Error(), true); warned {
		return
	}
	_, _ = fmt.Fprintf(warnings, "! %v\n", err)
}

// resolvePacksLayers returns one spec.Layer per installed pack, in
// alphabetical order so emit output stays deterministic across runs.
// Each pack is named "pack:<name>" so list/validate output is
// self-explanatory. Returns nil when no packs are installed.
func resolvePacksLayers(projectRoot string, warnings io.Writer) []spec.Layer {
	lock, err := readPacksLock(projectRoot)
	if err != nil {
		_, _ = fmt.Fprintf(warnings, "! %v\n", err)
		return nil
	}
	if len(lock.Packs) == 0 {
		return nil
	}
	out := make([]spec.Layer, 0, len(lock.Packs))
	missing := false
	for _, p := range lock.Packs {
		if err := validatePackName(p.Name); err != nil {
			_, _ = fmt.Fprintf(warnings, "! %v in %s; skipped\n", err, packsLockfile)
			continue
		}
		root := filepath.Join(projectRoot, packsDir, p.Name)
		if !projectfs.DirExistsWarning(root, warnings) {
			missing = true
			continue
		}
		out = append(out, spec.Layer{
			Name:     layerNamePackPrefix + p.Name,
			Root:     root,
			Sources:  defaultLayerSources(),
			RuleRoot: projectRoot,
			ReadRoot: root,
			RepoRoot: projectRoot,
		})
	}
	if missing {
		warnMissingPacks(projectRoot, lock, warnings)
	}
	return out
}

// reportNoPacks says no packs are installed in root, and names the
// enclosing project when root has no config of its own, since its packs
// are the ones the user is after.
func reportNoPacks(root string, out io.Writer, command string) {
	if _, _, missing := config.ResolveConfigPath(root); missing != nil {
		if dir, ok := enclosingProject(root); ok {
			_, _ = fmt.Fprintf(out, "no packs installed here; %s.\n", insideProjectHint(dir, "packs "+command))
			return
		}
	}
	_, _ = fmt.Fprintln(out, "no packs installed.")
}
