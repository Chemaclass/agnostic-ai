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

// TestCommandFieldDroppers_MatchWhatEachToolWrites syncs one command to
// each tool on its own and compares the fields missing from its command
// file with the table behind the "has no effect" notes.
func TestCommandFieldDroppers_MatchWhatEachToolWrites(t *testing.T) {
	const body = "PARITY-COMMAND-BODY"
	for _, target := range adapters.Names() {
		t.Run(target, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "fix.md"),
				"---\nname: fix\ndescription: fix an issue\nargument-hint: \"<issue>\"\nmodel: some-model\nallowed-tools: [Read]\n---\n"+body+"\n")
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
