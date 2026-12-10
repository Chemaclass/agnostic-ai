package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

const appliedPacksDir = ".agnostic-ai/applied"
const appliedPackVersion = 1

type appliedPack struct {
	Version  int                `json:"version"`
	SourceID string             `json:"sourceId"`
	MCPs     []appliedPackMCP   `json:"mcps,omitempty"`
	Skills   []appliedPackSkill `json:"skills,omitempty"`
}

type appliedPackMCP struct {
	Target           string `json:"target"`
	Path             string `json:"path"`
	Container        string `json:"container"`
	Name             string `json:"name"`
	Hash             string `json:"hash"`
	CreatedFile      bool   `json:"createdFile,omitempty"`
	CreatedContainer bool   `json:"createdContainer,omitempty"`
}

func (entry appliedPackMCP) native() packApplyMCP {
	return packApplyMCP{target: entry.Target, path: entry.Path, container: entry.Container, name: entry.Name}
}

type appliedPackSkill struct {
	Target string             `json:"target"`
	Path   string             `json:"path"`
	Files  []appliedPackAsset `json:"files"`
}

type appliedPackAsset struct {
	Path string      `json:"path"`
	Hash string      `json:"hash"`
	Mode fs.FileMode `json:"mode"`
}

type appliedPackSnapshot struct {
	state  appliedPack
	before filetxn.Snapshot
}

func appliedPackPath(name string) string {
	return filepath.Join(appliedPacksDir, name+".json")
}

func appliedPackHash(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func readAppliedPacks(root *os.Root) (map[string]appliedPackSnapshot, error) {
	records := map[string]appliedPackSnapshot{}
	info, err := root.Lstat(appliedPacksDir)
	if errors.Is(err, os.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", appliedPacksDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: expected a real directory", appliedPacksDir)
	}
	if _, err := filetxn.CaptureParents(root, []filetxn.Change{{Path: appliedPackPath("record")}}); err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(root.FS(), appliedPacksDir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", appliedPacksDir, err)
	}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		path := appliedPackPath(name)
		if err := validatePackName(name); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		before, err := filetxn.ReadSnapshotAt(root, path)
		if err != nil {
			return nil, err
		}
		if before.Info() == nil {
			continue
		}
		var record appliedPack
		if err := json.Unmarshal(before.Data(), &record); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if err := record.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		records[name] = appliedPackSnapshot{state: record, before: before}
	}
	return records, nil
}

func (record appliedPack) validate() error {
	if record.Version != appliedPackVersion || !validAppliedPackHash(record.SourceID) {
		return errors.New("invalid applied pack record version or source")
	}
	for _, entry := range record.MCPs {
		if err := validatePackApplyMCPDestination(entry.native()); err != nil {
			return err
		}
		if entry.Name == "" || !validAppliedPackHash(entry.Hash) {
			return fmt.Errorf("%s: invalid applied server record", entry.Path)
		}
	}
	for _, folder := range record.Skills {
		if !validPackApplySkillPath(folder.Target, folder.Path) || len(folder.Files) == 0 {
			return fmt.Errorf("%s: invalid applied skill folder", folder.Path)
		}
		for _, file := range folder.Files {
			if !validPackApplyPath(file.Path) || !strings.HasPrefix(file.Path, folder.Path+"/") ||
				!validAppliedPackHash(file.Hash) || file.Mode != file.Mode.Perm() {
				return fmt.Errorf("%s: invalid applied skill file", file.Path)
			}
		}
	}
	return nil
}

func validAppliedPackHash(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func validPackApplyPath(path string) bool {
	return filepath.IsLocal(path) && path != "." && path == filepath.ToSlash(filepath.Clean(path)) &&
		!strings.Contains(path, `\`) && !config.UnsafeProjectPath(path) && !projectfs.NamesDataStream(path)
}

func validatePackApplyMCPDestination(entry packApplyMCP) error {
	cfg := &config.Config{Targets: []string{entry.target}}
	path, container := packApplyMCPDestination(cfg, entry.target)
	if !validPackApplyPath(entry.path) || entry.path != filepath.ToSlash(path) || entry.container != container || container == "" {
		return fmt.Errorf("%s: unsupported native MCP file for %s", entry.path, entry.target)
	}
	return nil
}

func validPackApplySkillPath(target, path string) bool {
	if !validPackApplyPath(path) {
		return false
	}
	cfg := &config.Config{Targets: []string{target}}
	root, ok := packApplySkillRoots(cfg)[target]
	if !ok {
		return false
	}
	parts := strings.Split(path, "/")
	want := strings.Split(filepath.ToSlash(root), "/")
	end := len(parts) - 1
	return end >= len(want) && slices.Equal(parts[end-len(want):end], want)
}
