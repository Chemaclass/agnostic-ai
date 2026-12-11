package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRunEnv_ResolvesWindowsPaths(t *testing.T) {
	t.Parallel()
	env := runEnv{
		dir: "C:\\workspace\\project",
		otherDrivePath: func(path string) (string, error) {
			if path != "D:profile" {
				t.Errorf("native resolver saw %q, want D:profile", path)
			}
			return "D:\\windows-workspace\\profile", nil
		},
	}
	for path, want := range map[string]string{
		"C:profile":   "C:\\workspace\\project\\profile",
		"D:profile":   "D:\\windows-workspace\\profile",
		"\\profile":   "C:\\profile",
		"D:\\profile": "D:\\profile",
	} {
		got, err := env.resolvePath(path)
		if err != nil || got != want {
			t.Errorf("resolve %q = %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestRunEnv_UsesTheNativeDirectoryForAnotherWindowsDrive(t *testing.T) {
	t.Parallel()
	env := processRunEnv()
	drive := "D:"
	if strings.EqualFold(filepath.VolumeName(env.dir), drive) {
		drive = "C:"
	}
	path := drive + "profile"
	want, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := env.resolvePath(path)
	if err != nil || got != want {
		t.Errorf("resolve %q = %q, %v; want native path %q", path, got, err, want)
	}
}
