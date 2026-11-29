package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// commandFieldSpelling matches each tracked command field as any tool
// spells it in a command file.
var commandFieldSpelling = map[string]*regexp.Regexp{
	"argument-hint": regexp.MustCompile(`argument[-_]?[hH]int`),
	"model":         regexp.MustCompile(`model`),
	"allowed-tools": regexp.MustCompile(`allowed[-_]?[tT]ools`),
}

// syncedCommandFile syncs one command to target alone and returns the
// command file sync wrote, or "" when the tool has none.
func syncedCommandFile(t *testing.T, target, frontmatter string) string {
	t.Helper()
	const body = "PARITY-COMMAND-BODY"
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "fix.md"),
		"---\nname: fix\ndescription: fix an issue\n"+frontmatter+"---\n"+body+"\n")
	if out, err := runCLI(t, "sync", "--gitignore=off"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	var file string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, dir))
		if strings.Contains(rel, "/.agnostic-ai/") || strings.Contains(rel, "/skills/") {
			return nil
		}
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), body) {
			file = string(data)
		}
		return nil
	})
	return file
}

const parityCommandFields = "argument-hint: \"<issue>\"\nmodel: some-model\nallowed-tools: [Read]\n"

// TestCommandFieldDroppers_MatchWhatEachToolWrites syncs one command to
// each tool on its own and compares the fields missing from its command
// file with the table behind the "has no effect" notes.
func TestCommandFieldDroppers_MatchWhatEachToolWrites(t *testing.T) {
	for _, target := range adapters.Names() {
		t.Run(target, func(t *testing.T) {
			file := syncedCommandFile(t, target, parityCommandFields)
			for field, spelling := range commandFieldSpelling {
				listed := slices.Contains(adapters.CommandFieldDroppers(field), target)
				switch {
				case file == "" && listed:
					t.Errorf("%s writes no command file but is listed as dropping %s", target, field)
				case file != "" && listed == spelling.MatchString(file):
					t.Errorf("%s: %s written = %v, but listed as dropping = %v", target, field, spelling.MatchString(file), listed)
				}
			}
		})
	}
}

// TestCommandOverrideFilterers_MatchWhatEachToolWrites sets the same
// fields under `x-<target>` instead. A tool that drops the top-level field
// writes the override, unless it is listed as filtering that block.
func TestCommandOverrideFilterers_MatchWhatEachToolWrites(t *testing.T) {
	for _, target := range adapters.Names() {
		t.Run(target, func(t *testing.T) {
			override := "x-" + target + ":\n  " + strings.ReplaceAll(strings.TrimSuffix(parityCommandFields, "\n"), "\n", "\n  ") + "\n"
			file := syncedCommandFile(t, target, override)
			filters := slices.Contains(adapters.CommandOverrideFilterers(), target)
			for field, spelling := range commandFieldSpelling {
				if file == "" || !slices.Contains(adapters.CommandFieldDroppers(field), target) {
					continue
				}
				if filters == spelling.MatchString(file) {
					t.Errorf("%s: x-%s.%s written = %v, but listed as filtering = %v", target, target, field, spelling.MatchString(file), filters)
				}
			}
		})
	}
}
