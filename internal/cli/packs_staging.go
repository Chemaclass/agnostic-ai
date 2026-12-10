package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

const packStagePrefix = ".pack-"
const packStageOwnerFile = "pack-name"

// packStageRepoDir holds the whole repository of a "repo//folder" source
// while its folder is copied into the staged pack.
const packStageRepoDir = "repo"

func installPack(ctx context.Context, dest string, fetch func(string) (string, error), record func(string) error) (installErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", parent, err)
	}
	tmp, err := os.MkdirTemp(parent, packStagePrefix+"*")
	if err != nil {
		return fmt.Errorf("stage %s: %w", dest, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			if err := removePackStage(tmp); err != nil {
				installErr = errors.Join(installErr, err)
			}
		}
	}()
	staged, backup := filepath.Join(tmp, "new"), filepath.Join(tmp, "previous")
	sha, err := fetch(staged)
	if err != nil {
		return err
	}
	ownerPath := filepath.Join(tmp, packStageOwnerFile)
	if err := os.WriteFile(ownerPath, []byte(filepath.Base(dest)), 0o600); err != nil {
		return fmt.Errorf("%s: %w", ownerPath, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	hadPrevious := false
	if err := os.Rename(dest, backup); err == nil {
		hadPrevious = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("save %s: %w", dest, err)
	}
	restore := func() error {
		if err := os.RemoveAll(dest); err != nil {
			cleanup = false
			return fmt.Errorf("remove %s: %w; previous pack saved at %s", dest, err, backup)
		}
		if hadPrevious {
			if err := os.Rename(backup, dest); err != nil {
				cleanup = false
				return fmt.Errorf("restore %s from %s: %w", dest, backup, err)
			}
		}
		return nil
	}
	if err := os.Rename(staged, dest); err != nil {
		return errors.Join(fmt.Errorf("install %s: %w", dest, err), restore())
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, restore())
	}
	if err := record(sha); err != nil {
		return errors.Join(err, restore())
	}
	return nil
}

// recoverPackStaging runs under the project command lock, which guards all pack writes.
func recoverPackStaging(parent string) error {
	entries, err := os.ReadDir(parent)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", parent, err)
	}
	var recoveryErr error
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), packStagePrefix) {
			recoveryErr = errors.Join(recoveryErr, recoverPackStage(parent, filepath.Join(parent, entry.Name())))
		}
	}
	return recoveryErr
}

func recoverPackStage(parent, stage string) error {
	owner, ownerErr := filetxn.ReadSnapshot(filepath.Join(stage, packStageOwnerFile), projectfs.ReadWhole)
	name := string(owner.Data())
	owned := ownerErr == nil && validatePackName(name) == nil && filepath.IsLocal(name)
	if !owned {
		legacy, err := isLegacyPackStage(stage)
		if err != nil || !legacy {
			return err
		}
	}

	previous := filepath.Join(stage, "previous")
	info, err := os.Lstat(previous)
	if errors.Is(err, fs.ErrNotExist) {
		if !owned && (owner.Info() != nil || ownerErr != nil) {
			return nil
		}
		return removePackStage(stage)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", previous, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: previous pack is not a directory; inspect it before retrying", previous)
	}
	if ownerErr != nil {
		return fmt.Errorf("%s: cannot read the previous pack's name: %w", previous, ownerErr)
	}
	if !owned {
		return fmt.Errorf("%s: previous pack has no valid name; inspect it before retrying", previous)
	}
	dest := filepath.Join(parent, name)
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s: %s already exists; inspect the saved previous pack before retrying", previous, dest)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: cannot check destination %s: %w", previous, dest, err)
	}
	if err := os.Rename(previous, dest); err != nil {
		return fmt.Errorf("restore %s from %s: %w", dest, previous, err)
	}
	return removePackStage(stage)
}

func isLegacyPackStage(stage string) (bool, error) {
	suffix := strings.TrimPrefix(filepath.Base(stage), packStagePrefix)
	id, err := strconv.ParseUint(suffix, 10, 32)
	if err != nil || strconv.FormatUint(id, 10) != suffix {
		return false, nil
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return false, fmt.Errorf("%s: %w", stage, err)
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "new", packStageRepoDir:
			if !entry.IsDir() {
				return false, nil
			}
		case "previous", packStageOwnerFile:
		default:
			return false, nil
		}
	}
	return true, nil
}

func removePackStage(stage string) error {
	if err := os.RemoveAll(stage); err != nil {
		return fmt.Errorf("remove staging directory %s: %w", stage, err)
	}
	return nil
}
