package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

func newPacksNewCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "new <folder>",
		Short: "Create a pack folder to fill in.",
		Long: "Create a pack folder with a skill, an MCP server that starts with command candidates, " +
			"and a README for the library's users. It needs no project and writes only inside <folder>, " +
			"which must not exist or must be empty. Existing files are never replaced. " +
			"The skill and the server are named after the folder; --name sets another name. " +
			"Run packs check on the folder next.",
		Example: `  agnostic-ai packs new ./agents-pack
  agnostic-ai packs new ./agents-pack --name acme
  agnostic-ai packs check ./agents-pack`,
		Args: cobra.ExactArgs(1),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("name") && !slugRe.MatchString(name) {
				return errs.Coded(errs.CodeFlagConflict, "--name %q: use lowercase letters, digits, and hyphens (e.g. acme)", safeText(name))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			folder := args[0]
			if !cmd.Flags().Changed("name") {
				name = filepath.Base(filepath.Clean(folder))
				if !slugRe.MatchString(name) {
					return errs.Coded(errs.CodeFlagConflict, "the folder name %q is not a spec name; pass --name with lowercase letters, digits, and hyphens", safeText(name))
				}
			}
			// packs check names the pack after its folder, as packs add does.
			if err := validatePackName(filepath.Base(filepath.Clean(folder))); err != nil {
				return errs.Coded(errs.CodeFlagConflict, "the folder name %q cannot name a pack: it must not start with a dot", safeText(filepath.Base(filepath.Clean(folder))))
			}
			files, err := writePackScaffold(folder, name)
			if err != nil {
				// The folder name can hold a control character.
				return &plainError{msg: safeText(err.Error()), err: err}
			}
			out := outputFor(cmd)
			out.Summaryf("created pack %s\n", safeText(folder))
			for _, file := range files {
				out.Summaryf("  %s\n", file)
			}
			shown := folder
			if strings.HasPrefix(shown, "-") {
				shown = "./" + shown
			}
			out.Summaryf("-> check it with `agnostic-ai packs check %s`, then install it with `agnostic-ai packs add %s`\n",
				safeText(newRenderPathArg(shown)), safeText(newRenderPathArg(packAddArg(shown))))
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Name of the skill and the MCP server (default: the folder name)")
	return cmd
}

// packAddArg is the folder as packs add reads it: a local folder starts
// with ./, ../ or a slash.
func packAddArg(folder string) string {
	if isLocalSource(folder) {
		return folder
	}
	return "./" + folder
}

type packScaffoldFile struct{ path, content string }

func packScaffold(name string) []packScaffoldFile {
	return []packScaffoldFile{
		{path.Join("skills", name, "SKILL.md"), fmt.Sprintf(`---
name: %[1]s
description: Use when working with %[1]s. Replace this line with the words that should make a tool pick this skill.
---

# %[1]s

Describe how to use the library here: the steps, the commands to run, and the mistakes to avoid.
`, name)},
		{path.Join("mcps", name+".yaml"), fmt.Sprintf(`name: %[1]s
description: Tools of %[1]s for coding agents. Replace this line with what the server offers.
type: stdio
# The first candidate the project can run is written. Keep the last one as the fallback.
command-candidates:
  - command: ./vendor/bin/%[1]s
    args: [mcp]
  - command: %[1]s
    args: [mcp]
`, name)},
		{"README.md", fmt.Sprintf(`# %[1]s agent pack

Skills and MCP servers for coding agents that work with %[1]s.

## Install

With agnostic-ai in the project:

`+"```"+`
agnostic-ai packs add ./path/to/this/folder --name %[1]s
agnostic-ai sync
`+"```"+`

Without it, in a project that already has tool files:

`+"```"+`
agnostic-ai packs apply ./path/to/this/folder --targets claude,codex,cursor
`+"```"+`

## Check before publishing

`+"```"+`
agnostic-ai packs check ./path/to/this/folder
`+"```"+`
`, name)},
	}
}

// writePackScaffold creates folder with the pack files for name. The
// folder is new or empty, and every file is made with O_EXCL under a
// root that holds it, so no existing file is replaced and no path
// leaves the folder. A failure removes what this call made.
func writePackScaffold(folder, name string) (written []string, resultErr error) {
	// A trailing slash makes Lstat follow a link, so it reads the clean path.
	folder = filepath.Clean(folder)
	info, err := os.Lstat(folder)
	var createdDirs []string
	switch {
	case errors.Is(err, fs.ErrNotExist):
		for dir := folder; ; dir = filepath.Dir(dir) {
			if _, err := os.Lstat(dir); err == nil || dir == filepath.Dir(dir) {
				break
			}
			createdDirs = append(createdDirs, dir)
		}
		if err := os.MkdirAll(folder, 0o755); err != nil {
			for _, dir := range createdDirs {
				_ = os.Remove(dir)
			}
			return nil, fmt.Errorf("create %s: %w", safeText(folder), err)
		}
	case err != nil:
		return nil, fmt.Errorf("%s: %w", safeText(folder), err)
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, fmt.Errorf("%s is a link; name a folder that does not exist yet", safeText(folder))
	case !info.IsDir():
		return nil, fmt.Errorf("%s is a file; name a folder that does not exist yet", safeText(folder))
	default:
		entries, err := os.ReadDir(folder)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", safeText(folder), err)
		}
		if len(entries) > 0 {
			return nil, fmt.Errorf("%s is not empty; name a folder that does not exist yet, or an empty one", safeText(folder))
		}
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", safeText(folder), err)
	}
	var madeFiles, madeDirs []string
	defer func() {
		_ = root.Close()
		if resultErr == nil {
			return
		}
		for _, file := range madeFiles {
			_ = os.Remove(filepath.Join(folder, filepath.FromSlash(file)))
		}
		for _, dir := range slices.Backward(madeDirs) {
			_ = os.Remove(filepath.Join(folder, filepath.FromSlash(dir)))
		}
		for _, dir := range createdDirs {
			_ = os.Remove(dir)
		}
	}()
	for _, file := range packScaffold(name) {
		dir := path.Dir(file.path)
		if dir != "." {
			if _, err := root.Stat(dir); errors.Is(err, fs.ErrNotExist) {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					return nil, fmt.Errorf("create %s: %w", dir, err)
				}
				madeDirs = append(madeDirs, dir)
			}
		}
		f, err := root.OpenFile(filepath.FromSlash(file.path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return nil, fmt.Errorf("write %s: %w", file.path, err)
		}
		madeFiles = append(madeFiles, file.path)
		_, werr := f.WriteString(file.content)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return nil, fmt.Errorf("write %s: %w", file.path, werr)
		}
		written = append(written, file.path)
	}
	return written, nil
}
