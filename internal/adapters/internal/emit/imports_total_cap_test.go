package emit

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func writeImport(t *testing.T, name string, size int) {
	t.Helper()
	if err := os.WriteFile(name, []byte(strings.Repeat("a", size)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Each import line inlines its file again, so the cap is on the bytes all
// the lines pull in, not on each file.
func TestApplyImportMode_InlineRefusesImportsOverTheCapInTotal(t *testing.T) {
	cases := map[string]struct {
		files map[string]int
		lines []string
	}{
		"one file repeated": {map[string]int{"b.md": 200_000}, repeat("@b.md", 60)},
		"several files":     {map[string]int{"a.md": 3 << 20, "b.md": 3 << 20, "c.md": 3 << 20}, []string{"@a.md", "@b.md", "@c.md"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			for file, size := range c.files {
				writeImport(t, file, size)
			}
			_, err := ApplyImportMode(strings.Join(c.lines, "\n"), ImportModeInline)
			if err == nil {
				t.Fatal("imports over the cap in total must be refused")
			}
			for _, want := range []string{"8388608", c.lines[len(c.lines)-1]} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q should name %q", err, want)
				}
			}
		})
	}
}

func TestApplyImportMode_InlineAcceptsImportsUnderTheCapInTotal(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeImport(t, "b.md", 100_000)
	body := strings.Join(repeat("@b.md", 20), "\n")
	out, err := ApplyImportMode(body, ImportModeInline)
	if err != nil || strings.Count(out, "aaaa") == 0 || len(out) < 20*100_000 {
		t.Fatalf("2 MB of imports must inline, got %d bytes, %v", len(out), err)
	}
	if projectfs.MaxFileBytes != 8<<20 {
		t.Fatal("the test assumes the 8 MiB limit")
	}
}

func repeat(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

// The markers around each inlined file are output too: many lines of an
// empty file must not slip under the cap.
func TestApplyImportMode_InlineCountsTheMarkersAroundEachFile(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeImport(t, "a.md", 0)
	_, err := ApplyImportMode(strings.Join(repeat("@a.md", 150_000), "\n"), ImportModeInline)
	if err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a refusal for 150000 import lines, got %v", err)
	}
}
