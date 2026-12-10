package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type nativeMarkdownCommand struct {
	source, name, destination string
}

func importNamespacedMarkdownCommands(src, dst, target string, fields specFields, transform func(data []byte, dst, name string) ([]byte, error)) (int, error) {
	return importer{}.importNamespacedMarkdownCommands(src, dst, target, fields, transform)
}

func (im importer) importNamespacedMarkdownCommands(src, dst, target string, fields specFields, transform func(data []byte, dst, name string) ([]byte, error)) (int, error) {
	root := im.importAllRoot()
	if im.skippedByImportAll(root, src, true) {
		return 0, nil
	}
	existing := im.existingCommandPaths(dst)
	var commands []nativeMarkdownCommand
	destinations := map[string]string{}
	bundles := map[string]bool{}
	err := spec.WalkSourceRoot(src, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == src {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if entry.IsDir() {
			if target == "qoder" {
				skill := filepath.Join(path, "SKILL.md")
				info, err := os.Stat(skill)
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return fmt.Errorf("read %s: %w", skill, err)
				}
				bundles[path] = err == nil && info.Mode().IsRegular()
			}
			return nil
		}
		if filepath.Ext(path) != ".md" || im.skippedByImportAll(root, path, false) {
			return nil
		}
		if bundles[filepath.Dir(path)] {
			if entry.Name() == "SKILL.md" {
				im.output().Keptf("warning: qoder: skipped bundled command %s, which requires its native SKILL.md folder\n", path)
			}
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("resolve command %s: %w", path, err)
		}
		name := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ".md"), "/", ":")
		commandFile, err := spec.NamespacedCommandFile(name)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if commandFile != rel {
			return fmt.Errorf("%s: name contains a colon, which separates command namespaces", path)
		}
		destination := filepath.Join(dst, rel)
		if established := existing[name]; established != "" {
			destination = established
		}
		key := strings.ToLower(destination)
		if previous := destinations[key]; previous != "" {
			return fmt.Errorf("%s: command destination %s conflicts with %s", path, destination, previous)
		}
		destinations[key] = path
		commands = append(commands, nativeMarkdownCommand{path, name, destination})
		return nil
	})
	if err != nil {
		return 0, err
	}
	for i, command := range commands {
		data, err := im.readRegular(command.source)
		if err != nil {
			return i, fmt.Errorf("read %s: %w", command.source, err)
		}
		importReadingNative(command.source)
		out, err := transform([]byte(header.Strip(string(data))), command.destination, command.name)
		if err != nil {
			return i, fmt.Errorf("transform %s: %w", command.source, err)
		}
		if err := im.importMkdirAll(filepath.Dir(command.destination)); err != nil {
			return i, fmt.Errorf("mkdir %s: %w", filepath.Dir(command.destination), err)
		}
		if err := im.importWriteSpecMarkdown(command.destination, out, 0o644, fields); err != nil {
			return i, fmt.Errorf("write %s: %w", command.destination, err)
		}
	}
	return len(commands), nil
}

func (im importer) existingCommandPaths(dir string) map[string]string {
	paths := map[string]string{}
	_ = spec.WalkSourceRoot(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".md" {
			return nil
		}
		data, err := im.readRegular(path)
		if err != nil {
			return nil
		}
		meta, _, _ := markdownSpecFrontmatter(data)
		name, _ := meta["name"].(string)
		if name != "" {
			paths[name] = path
		}
		return nil
	})
	return paths
}
