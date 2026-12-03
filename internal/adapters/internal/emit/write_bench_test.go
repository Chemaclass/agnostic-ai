package emit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkSyncWrites writes 200 outputs through one sync session.
// Subjects: inplace is the earlier os.WriteFile over the file, replace is
// the shipped whole replace with a disk sync, and unsynced replaces whole
// with no disk sync. Cases: create writes 200 new files, update changes
// all 200, and resync changes 10 and finds 190 unchanged.
func BenchmarkSyncWrites(b *testing.B) {
	const outputs = 200
	subjects := []struct {
		name  string
		write func(string, []byte, os.FileMode, bool) error
	}{
		{"inplace", writeInPlace},
		{"replace", replaceFile},
		{"unsynced", replaceUnsynced},
	}
	cases := []struct {
		name    string
		existed bool
		changed int
	}{
		{"create", false, outputs},
		{"update", true, outputs},
		{"resync", true, 10},
	}
	for _, c := range cases {
		for _, s := range subjects {
			b.Run(c.name+"/"+s.name, func(b *testing.B) {
				shipped := replaceFile
				replaceFile = s.write
				b.Cleanup(func() { replaceFile = shipped })
				for b.Loop() {
					b.StopTimer()
					dir := b.TempDir()
					paths := make([]string, outputs)
					for i := range paths {
						paths[i] = filepath.Join(dir, fmt.Sprintf("r%02d", i%20), fmt.Sprintf("rule%03d.md", i))
						if !c.existed {
							continue
						}
						if err := os.MkdirAll(filepath.Dir(paths[i]), 0o755); err != nil {
							b.Fatal(err)
						}
						if err := os.WriteFile(paths[i], []byte(ruleBody(i, "old")), 0o644); err != nil {
							b.Fatal(err)
						}
					}
					sess := NewSession()
					sess.StartTransaction()
					sess.StartDetailedRecording()
					b.StartTimer()
					for i, p := range paths {
						body := ruleBody(i, "old")
						if i < c.changed {
							body = ruleBody(i, "new")
						}
						if err := sess.WriteFile(p, body, false); err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					sess.StopDetailedRecording()
					sess.Commit()
					b.StartTimer()
				}
				b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*outputs), "µs/file")
				b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N)/1000, "ms/sync")
			})
		}
	}
}

func ruleBody(i int, version string) string {
	return fmt.Sprintf("---\ndescription: rule %d\n---\n\nKeep rule %d short and %s.\n", i, i, version)
}

func writeInPlace(path string, data []byte, mode os.FileMode, exact bool) error {
	if err := os.WriteFile(path, data, mode); err != nil || !exact {
		return err
	}
	return os.Chmod(path, mode)
}

func replaceUnsynced(path string, data []byte, mode os.FileMode, _ bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Chmod(mode), tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
