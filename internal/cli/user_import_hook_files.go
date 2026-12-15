package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/kiro"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func stageUserHookFiles(home, stage string, targets []string, have []spec.Entry, warn io.Writer) error {
	im := importer.Importer{Files: cliImportFiles()}
	var antigravityPath string
	for _, target := range targets {
		g := userTargets[target]
		if target == "antigravity" {
			antigravityPath = g.path(home, g.hooks)
			continue
		}
		if target == "copilot" {
			if err := stageUserCopilotHooks(g.path(home, g.hooks), stage, have, warn); err != nil {
				return err
			}
			continue
		}
		if target == "grok" {
			dir := g.path(home, g.hooksDir)
			files, err := os.ReadDir(dir)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return fmt.Errorf("%s: %w", dir, err)
			}
			for _, file := range files {
				if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
					continue
				}
				name := strings.TrimSuffix(file.Name(), ".json")
				covered := false
				for _, h := range have {
					if h.Name == name && h.EmitsTo(target) {
						covered = true
						break
					}
				}
				if covered {
					continue
				}
				path := filepath.Join(dir, file.Name())
				probe, err := im.GrokHookEnvironment(path)
				if err != nil {
					return err
				}
				if err := importer.ValidateGrokHookCredentials(probe); err != nil {
					if _, err := fmt.Fprintf(warn, "warning: %s: skipped hook file; %s\n", path, err); err != nil {
						return err
					}
					continue
				}
				if err := im.ImportGrokHookFile(path, filepath.Join(stage, "hooks")); err != nil {
					return err
				}
			}
			continue
		}
		if g.hooksDir == "" || target == "goose" {
			continue
		}
		dir := g.path(home, g.hooksDir)
		files, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", dir, err)
		}
		for _, file := range files {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
				continue
			}
			name := strings.TrimSuffix(file.Name(), ".json")
			covered := false
			for _, hook := range have {
				if hook.Name == name && hook.EmitsTo(target) {
					covered = true
					break
				}
			}
			if covered {
				continue
			}
			if err := stageUserKiroHook(filepath.Join(dir, file.Name()), name, stage, warn); err != nil {
				return err
			}
		}
	}
	if antigravityPath != "" {
		return stageUserAntigravityHooks(antigravityPath, stage, have, warn)
	}
	return nil
}

func stageUserKiroHook(path, name, stage string, warn io.Writer) error {
	im := importer.Importer{Files: cliImportFiles(), Run: &importer.ImportRun{Out: defaultOutput()}}
	scratch, err := os.MkdirTemp("", "agnostic-ai-import-kiro-hook-")
	if err != nil {
		return fmt.Errorf("create hook staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	skip := func() error {
		_, err := fmt.Fprintf(warn, "warning: %s: skipped hook file; its specs would not write back the same file; split it into one hook spec per file or add it to the home by hand\n", path)
		return err
	}
	if spec.ValidateName(spec.KindHook, name) != nil {
		return skip()
	}
	if _, err := im.ImportKiroHookFile(path, scratch, map[string]bool{}); err != nil {
		return err
	}
	bundle, err := spec.LoadLayered([]spec.Layer{{Name: "import", Root: scratch, Sources: config.Sources{Hooks: "."}}})
	if err != nil {
		return err
	}
	if len(bundle.Hooks) != 1 {
		return skip()
	}
	raw, err := projectfs.ReadWhole(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	hook := bundle.Hooks[0]
	if hook.Name != name {
		return skip()
	}
	rendered, err := kiro.HookFile(hook)
	if err != nil {
		return err
	}
	var want, got any
	if json.Unmarshal(raw, &want) != nil || json.Unmarshal(rendered, &got) != nil || !jsonvalue.SameSetting(want, got) {
		return skip()
	}
	dst := filepath.Join(stage, "hooks")
	if err := im.ImportMkdirAll(dst); err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	return im.WriteHookSpecFile(dst, name, hook.Meta)
}
