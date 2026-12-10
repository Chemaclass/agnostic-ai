package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// LoadPlanned gives the verdict and the words Load gives once the
// planned base is written, for a personal config Load refuses and for
// one it accepts.
func TestLoadPlanned_GivesLoadsVerdict(t *testing.T) {
	base := "version: 1\ntargets: [claude]\nbuiltins: [handoff]\n"
	for name, local := range map[string]string{
		"not yaml":           "targets: [\n",
		"wrong shape":        "sync: 5\n",
		"unknown key":        "nope: 5\n",
		"wrong version":      "version: 2\n",
		"bad mode":           "on-unsupported: loud\n",
		"top-level list":     "- a\n",
		"valid":              "on-unsupported: silent\ntargets: [claude, cursor]\n",
		"empty":              "",
		"no personal config": "-",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			if local != "-" {
				testutil.WriteFile(t, filepath.Join(root, LocalOverrideFileName), local)
			}
			_, planned := LoadPlanned(".", []byte(base))
			if _, err := os.Stat(ConfigFileName); err == nil {
				t.Fatalf("the check wrote %s", ConfigFileName)
			}
			testutil.WriteFile(t, filepath.Join(root, ConfigFileName), base)
			_, loaded := Load(".")
			if (planned == nil) != (loaded == nil) || planned != nil && planned.Error() != loaded.Error() {
				t.Fatalf("the check says %v, Load says %v", planned, loaded)
			}
			if wantErr := name != "valid" && name != "empty" && name != "no personal config"; wantErr != (loaded != nil) {
				t.Fatalf("Load says %v", loaded)
			}
		})
	}
}
