package filetxn

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

func SameSnapshot(a, b Snapshot) bool {
	if a.info == nil || b.info == nil {
		return a.info == nil && b.info == nil
	}
	return bytes.Equal(a.data, b.data) && a.info.Mode() == b.info.Mode() && os.SameFile(a.info, b.info) &&
		a.info.ModTime().Equal(b.info.ModTime()) && SameFileMetadata(a.info, b.info)
}

type Snapshot struct {
	data []byte
	info os.FileInfo
}

func (s Snapshot) Data() []byte { return s.data }

func (s Snapshot) Info() os.FileInfo { return s.info }

func ReadSnapshot(path string, readFile func(string) ([]byte, error)) (Snapshot, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return Snapshot{}, fmt.Errorf("%s: is not a regular file", path)
	}
	data, err := readFile(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	after, err := os.Lstat(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: reread metadata: %w", path, err)
	}
	if !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return Snapshot{}, fmt.Errorf("%s: changed while reading", path)
	}
	return Snapshot{data: data, info: after}, nil
}

func (s Snapshot) Check(path string, readFile func(string) ([]byte, error)) error {
	now, err := ReadSnapshot(path, readFile)
	if err != nil {
		return err
	}
	same := s.info == nil && now.info == nil
	if s.info != nil && now.info != nil {
		same = os.SameFile(s.info, now.info) && s.info.Mode() == now.info.Mode() && s.info.ModTime().Equal(now.info.ModTime()) && bytes.Equal(s.data, now.data)
	}
	if !same {
		return fmt.Errorf("%s: changed since it was read; keeping the current file", path)
	}
	return nil
}

func (s Snapshot) Replace(path string, readFile func(string) ([]byte, error), data []byte, modes ...os.FileMode) (Snapshot, error) {
	return s.ReplaceGuarded(path, readFile, data, nil, modes...)
}

func (s Snapshot) ReplaceGuarded(path string, readFile func(string) ([]byte, error), data []byte, guard func() error, modes ...os.FileMode) (Snapshot, error) {
	if err := s.Check(path, readFile); err != nil {
		return Snapshot{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".agnostic-ai-edit-*")
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	mode := os.FileMode(0o600)
	if s.info != nil {
		mode = s.info.Mode().Perm()
	}
	if len(modes) > 0 {
		mode = modes[0]
	}
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	identity, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return Snapshot{}, fmt.Errorf("%s: inspect pending edit identity: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	info, err := os.Lstat(f.Name())
	if err != nil {
		return Snapshot{}, fmt.Errorf("%s: inspect pending edit: %w", path, err)
	}
	// Windows Lstat resolves identity lazily, so compare while the temp path exists.
	if !os.SameFile(identity, info) {
		return Snapshot{}, fmt.Errorf("%s: pending edit changed before replacement", path)
	}
	if err := s.Check(path, readFile); err != nil {
		return Snapshot{}, err
	}
	if guard != nil {
		if err := guard(); err != nil {
			return Snapshot{}, err
		}
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return Snapshot{}, fmt.Errorf("%s: %w", path, err)
	}
	return Snapshot{data: slices.Clone(data), info: info}, nil
}
