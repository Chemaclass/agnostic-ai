package cli

import (
	"fmt"
	"path/filepath"
	"testing"
)

func BenchmarkApplyUserChanges(b *testing.B) {
	for b.Loop() {
		b.StopTimer()
		dir := b.TempDir()
		writes := make([]userWrite, 200)
		for i := range writes {
			writes[i] = userWrite{path: filepath.Join(dir, fmt.Sprintf("s%03d", i), "SKILL.md"), data: []byte("skill\n"), mode: 0o644}
		}
		b.StartTimer()
		if _, err := applyUserChanges(writes, nil, false, nil); err != nil {
			b.Fatal(err)
		}
	}
}
