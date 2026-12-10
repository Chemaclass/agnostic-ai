package cli

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

const projectProbeCacheMax = 4096

type projectProbeCache struct {
	dir, filename, stamp string
}

type projectProbeRecord struct {
	Stamp   string `json:"stamp"`
	Version string `json:"version"`
}

func newProjectProbeCache(root string, binary projectBinary, selected string) projectProbeCache {
	base, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(base) {
		return projectProbeCache{}
	}
	dir := projectProbeCachePath(filepath.Join(base, "agnostic-ai", "project-probes-v1"))
	project := canonicalDir(root)
	if dir == "" || filealias.PathWithin(project, dir) {
		return projectProbeCache{}
	}
	for parent := filepath.Dir(project); parent != project; parent = filepath.Dir(parent) {
		if filealias.PathWithin(parent, dir) {
			if _, err := os.Lstat(filepath.Join(parent, ".git")); !os.IsNotExist(err) {
				return projectProbeCache{}
			}
		}
		if filepath.Dir(parent) == parent {
			break
		}
	}
	stamp := binary.probeStamp(false)
	if stamp == "" {
		return projectProbeCache{}
	}
	filename := fmt.Sprintf("%x.json", sha256.Sum256([]byte(project+"\x00"+selected)))
	return projectProbeCache{dir: dir, filename: filename, stamp: stamp}
}

func projectProbeCachePath(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	} else if !os.IsNotExist(err) {
		return ""
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return ""
	}
	real := projectProbeCachePath(parent)
	if real == "" {
		return ""
	}
	return filepath.Join(real, filepath.Base(dir))
}

func (c projectProbeCache) openDir() *os.Root {
	info, err := os.Lstat(c.dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return nil
	}
	f, err := root.Open(".")
	if err == nil {
		opened, statErr := f.Stat()
		private := statErr == nil && os.SameFile(info, opened) && projectProbePrivate(f, opened)
		_ = f.Close()
		if private {
			return root
		}
	}
	_ = root.Close()
	return nil
}

func (c projectProbeCache) readVersion() string {
	if c.dir == "" {
		return ""
	}
	root := c.openDir()
	if root == nil {
		return ""
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(c.filename)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := root.OpenFile(c.filename, projectProbeReadFlags, 0)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !projectProbePrivate(f, opened) || opened.Size() > projectProbeCacheMax {
		return ""
	}
	var record projectProbeRecord
	data, err := io.ReadAll(io.LimitReader(f, projectProbeCacheMax+1))
	if err != nil || len(data) > projectProbeCacheMax || json.Unmarshal(data, &record) != nil ||
		record.Stamp != c.stamp || !cacheableProjectVersion(record.Version) {
		return ""
	}
	return record.Version
}

func (c projectProbeCache) saveVersion(binary projectBinary, version string) {
	if c.dir == "" || !cacheableProjectVersion(version) || binary.probeStamp(true) != c.stamp {
		return
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	root := c.openDir()
	if root == nil {
		return
	}
	defer func() { _ = root.Close() }()
	temp := ".probe-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = root.Remove(temp) }()
	err = json.NewEncoder(f).Encode(projectProbeRecord{Stamp: c.stamp, Version: version})
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = root.Rename(temp, c.filename)
	}
}

func cacheableProjectVersion(version string) bool {
	return version != "" && len(version) <= 256 && strings.IndexFunc(version, unicode.IsSpace) == -1
}
