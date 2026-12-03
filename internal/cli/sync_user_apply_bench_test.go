package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
)

// BenchmarkApplyUserChanges writes 200 new files per run. Subjects:
// replace syncs every file through atomicfile.Replace, shipped is
// replaceUserFileOnDisk, unsynced creates new files with no disk sync,
// and writefile is plain os.WriteFile with no sync and no rename.
func BenchmarkApplyUserChanges(b *testing.B) {
	const files = 200
	subjects := []struct {
		name  string
		write func(string, []byte, fs.FileMode) error
	}{
		{"replace", atomicfile.Replace},
		{"shipped", replaceUserFileOnDisk},
		{"unsynced", createUnsynced},
		{"writefile", os.WriteFile},
	}
	for _, s := range subjects {
		b.Run(s.name, func(b *testing.B) {
			replaceUserFile = s.write
			b.Cleanup(func() { replaceUserFile = replaceUserFileOnDisk })
			for b.Loop() {
				b.StopTimer()
				dir := b.TempDir()
				writes := make([]userWrite, files)
				for i := range writes {
					writes[i] = userWrite{path: filepath.Join(dir, fmt.Sprintf("s%03d", i), "SKILL.md"), data: []byte("skill\n"), mode: 0o644}
				}
				b.StartTimer()
				if _, err := applyUserChanges(writes, nil, false, nil); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*files), "µs/file")
		})
	}
}

func createUnsynced(path string, data []byte, mode fs.FileMode) error {
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return atomicfile.Replace(path, data, mode)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	return errors.Join(werr, f.Chmod(mode), f.Close())
}
