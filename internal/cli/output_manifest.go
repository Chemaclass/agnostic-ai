package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// outputManifestPath is the committed list sync.output-manifest writes.
const outputManifestPath = config.SourceBaseDir + "/outputs.lock"

// renderOutputManifest lists each output as `<sum>  <path>`, sorted by
// path, under the provenance header. The sum is the ContentSum of what
// sync writes, so a file edited since does not count as proven. The spec
// source and the manifest itself are not outputs, so they are left out.
func renderOutputManifest(sums map[string]string) string {
	paths := make([]string, 0, len(sums))
	bySlash := map[string]string{}
	for p, sum := range sums {
		p = filepath.ToSlash(p)
		if p == adapters.AgnosticEntryPointPath || p == outputManifestPath {
			continue
		}
		if _, dup := bySlash[p]; !dup {
			paths = append(paths, p)
		}
		bySlash[p] = sum
	}
	slices.Sort(paths)
	var sb strings.Builder
	for _, p := range paths {
		sb.WriteString(bySlash[p] + "  " + p + "\n")
	}
	return header.With(sb.String(), header.FormatShell)
}

// readOutputManifest returns the sum the manifest on disk lists for each
// path, or nil when there is none.
func readOutputManifest() map[string]string {
	data, err := os.ReadFile(outputManifestPath)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if sum, p, ok := strings.Cut(line, "  "); ok {
			out[strings.TrimSpace(p)] = sum
		}
	}
	return out
}

// writeOutputManifest writes the manifest for a complete sync of every
// configured target, when the config asks for one, from the sums of what
// it wrote, and returns the write events.
func writeOutputManifest(sess *adapters.Session, cfg *config.Config, sums map[string]string, complete, dryRun bool) ([]adapters.WrittenFile, error) {
	if !cfg.Sync.OutputManifest || !complete || dryRun {
		return nil, nil
	}
	sess.StartDetailedRecording()
	err := writeManifestKeepingPrior(sess, renderOutputManifest(sums))
	return sess.StopDetailedRecording(), err
}

// writeManifestFile writes the manifest through sess, with the session's
// edit and ownership checks. A test swaps it to fail a write partway.
var writeManifestFile = func(sess *adapters.Session, content string) error {
	return sess.WriteFile(outputManifestPath, content, false)
}

// writeManifestKeepingPrior writes the manifest and, when the write
// fails, puts back the bytes it held before. The session writes in
// place, so a write that fails after truncating the file would leave it
// short. A copy staged beside it first is renamed back over it, which
// needs no more disk space.
func writeManifestKeepingPrior(sess *adapters.Session, content string) error {
	restore, err := stageManifestCopy(filepath.FromSlash(outputManifestPath))
	if err != nil {
		return err
	}
	werr := writeManifestFile(sess, content)
	return errors.Join(werr, restore(werr != nil))
}

// stageManifestCopy copies the manifest at path to a file beside it and
// returns the function that, after the write, renames the copy back when
// the write failed and removes it otherwise. A link or another kind of
// file is left to the session's checks.
func stageManifestCopy(path string) (func(failed bool) error, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A failed first write leaves no partial manifest behind.
		return func(failed bool) error {
			if info, err := os.Lstat(path); !failed || err != nil || !info.Mode().IsRegular() {
				return nil
			}
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			return nil
		}, nil
	case err != nil:
		return nil, fmt.Errorf("%s: %w", path, err)
	case !info.Mode().IsRegular():
		return func(bool) error { return nil }, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Chmod(info.Mode().Perm()), tmp.Sync(), tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, fmt.Errorf("%s: %w", tmp.Name(), err)
	}
	return func(failed bool) error {
		if !failed {
			if err := os.Remove(tmp.Name()); err != nil {
				return fmt.Errorf("%s: %w", tmp.Name(), err)
			}
			return nil
		}
		if err := os.Rename(tmp.Name(), path); err != nil {
			_ = os.Remove(tmp.Name())
			return fmt.Errorf("restore %s: %w", path, err)
		}
		return nil
	}, nil
}

// checkOutputManifest compares the manifest on disk with the one a full
// sync would write for the outputs a check rendered, and files it in rep.
func checkOutputManifest(cfg *config.Config, rep *driftReport, sums map[string]string) error {
	if !cfg.Sync.OutputManifest {
		return nil
	}
	f := adapters.CapturedFile{Path: outputManifestPath, Content: renderOutputManifest(sums)}
	disk, err := os.ReadFile(f.Path)
	switch {
	case notOnDisk(err):
		rep.Missing = append(rep.Missing, f)
	case err != nil:
		return err
	case string(disk) != f.Content:
		rep.Stale = append(rep.Stale, f)
	default:
		rep.Current = append(rep.Current, f)
	}
	return nil
}
