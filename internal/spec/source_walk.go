package spec

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// MoveStagingPrefix names the folder a spec move builds in; no walk reads it.
const MoveStagingPrefix = ".agnostic-ai-move-"

// WalkSourceRoot follows only the root alias and retains lexical callback
// paths. It never enters a Git folder.
func WalkSourceRoot(root string, fn fs.WalkDirFunc) error {
	var resolved string
	var err error
	if root == "" {
		err = fs.ErrNotExist
	} else {
		resolved, err = config.ResolveSourceAlias(root)
	}
	if err != nil {
		err = fn(root, nil, sourceWalkError(root, err))
		if errors.Is(err, fs.SkipDir) || errors.Is(err, fs.SkipAll) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(resolved, func(path string, d fs.DirEntry, walkErr error) error {
		lexical := root
		if path != resolved {
			rel, err := filepath.Rel(resolved, path)
			if err != nil {
				return sourceWalkError(root, err)
			}
			lexical = filepath.Join(root, rel)
		} else if d != nil {
			d = sourceRootEntry{DirEntry: d, name: filepath.Base(root)}
		}
		if walkErr != nil {
			walkErr = sourceWalkError(lexical, walkErr)
		} else if path != resolved && config.GitDirName(d.Name()) {
			// A spec folder that is its own clone keeps its history out
			// of the specs and their copies, as the import does.
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		} else if path != resolved && d.IsDir() && strings.HasPrefix(d.Name(), MoveStagingPrefix) {
			return fs.SkipDir
		}
		return fn(lexical, d, walkErr)
	})
}

func sourceWalkError(path string, err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return &fs.PathError{Op: pathErr.Op, Path: path, Err: pathErr.Err}
	}
	return &fs.PathError{Op: "walk", Path: path, Err: err}
}

type sourceRootEntry struct {
	fs.DirEntry
	name string
}

func (d sourceRootEntry) Name() string { return d.name }

func (d sourceRootEntry) Info() (fs.FileInfo, error) {
	info, err := d.DirEntry.Info()
	if err != nil {
		return nil, err
	}
	return sourceRootInfo{FileInfo: info, name: d.name}, nil
}

type sourceRootInfo struct {
	fs.FileInfo
	name string
}

func (info sourceRootInfo) Name() string { return info.name }
