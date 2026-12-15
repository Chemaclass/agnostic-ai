package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/openhands"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func openhandsProjectAgentDirs(cfg *config.Config) []string {
	dirs := []string{openhandsAgentsDir, openhandsFallbackAgentsDir}
	if cfg != nil {
		if dir := cfg.Outputs["openhands"].AgentsDir; dir != "" && !slices.Contains(dirs, filepath.ToSlash(filepath.Clean(dir))) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func openhandsImportInputPaths(cfg *config.Config) []string {
	return append(openhandsProjectAgentDirs(cfg), openhandsMCPFile)
}

func (im Importer) importOpenhandsProjectAgents(root, dst string) (int, error) {
	seen := map[string]bool{}
	for _, input := range openhandsProjectAgentDirs(im.SourceScope().Config) {
		dir, checkRoot := filepath.Join(root, input), root
		if filepath.IsAbs(input) {
			var inside bool
			dir, checkRoot, inside = im.importProjectSourcePath(root, input)
			if !inside {
				return len(seen), fmt.Errorf("refusing to import OpenHands agent folder outside the project or inside .git: %s", input)
			}
		}
		roots := []string{checkRoot}
		if input == openhandsAgentsDir || input == openhandsFallbackAgentsDir {
			// Native folder links are already checked by the import preflight.
			if resolved, err := filepath.EvalSymlinks(dir); err == nil {
				roots = append(roots, resolved)
			}
		}
		if err := im.Files.CheckLinkedRead(dir, roots...); err != nil {
			return len(seen), err
		}
		if err := im.importOpenhandsAgentDir(dir, dst, seen, roots); err != nil {
			return len(seen), err
		}
	}
	return len(seen), nil
}

func (im Importer) importOpenhandsAgentDir(dir, dst string, seen map[string]bool, roots []string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	for _, file := range entries {
		if !openhands.ProjectAgentFile(file) {
			continue
		}
		path := filepath.Join(dir, file.Name())
		data, err := im.Files.ReadLinkedFile(path, roots...)
		if err != nil {
			return err
		}
		body := []byte(header.Strip(string(data)))
		stem := strings.TrimSuffix(file.Name(), filepath.Ext(file.Name()))
		name, err := openhands.ProjectAgentName(stem, body)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		if seen[name] {
			continue
		}
		if err := spec.ValidateName(spec.KindAgent, name); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		importReadingNative(path)
		body, err = openhandsNativeAgentFields(body)
		if err != nil {
			return fmt.Errorf("transform %s: %w", path, err)
		}
		output := filepath.Join(dst, name+".md")
		if name != stem {
			legacy := filepath.Join(dst, stem+".md")
			if old, err := im.readRegular(legacy); err == nil {
				prior, err := spec.ParseMarkdownBytes(spec.KindAgent, old)
				if err != nil {
					return fmt.Errorf("parse %s: %w", legacy, err)
				}
				if prior.Name == name {
					output = legacy
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("read %s: %w", legacy, err)
			}
		}
		if err := im.importWriteSpecMarkdown(output, body, 0o644, openhandsAgentFields); err != nil {
			return fmt.Errorf("write %s: %w", output, err)
		}
		seen[name] = true
	}
	return nil
}
