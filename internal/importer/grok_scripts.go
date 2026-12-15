package importer

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
)

func (im Importer) captureGrokHookScripts(src, dst string) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("%s: %w", path, walkErr)
		}
		if path == src {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if isPackagesDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || im.GuardScope().Local.leavesHookScript(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if header.Leads(path, string(data)) {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out := filepath.Join(dst, rel)
		if err := im.ImportMkdirAll(filepath.Dir(out)); err != nil {
			return fmt.Errorf("%s: %w", out, err)
		}
		if err := im.ImportWriteFile(out, data, info.Mode().Perm()); err != nil {
			return fmt.Errorf("%s: %w", out, err)
		}
		return nil
	})
}
