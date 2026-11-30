package cli

import (
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// pflag takes the first back-quoted word of a usage string as the value
// name, so `--backup` showed as `--backup agnostic-ai revert`, as if it
// took a value.
func TestSyncHelp_BackupShowsNoValuePlaceholder(t *testing.T) {
	out, err := runCLI(t, "sync", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(out, "\n") {
		if !strings.HasPrefix(line, "      --backup ") {
			continue
		}
		rest := strings.TrimLeft(strings.TrimPrefix(line, "      --backup "), " ")
		if !strings.HasPrefix(rest, "Copy") {
			t.Errorf("--backup help line shows a value placeholder: %q", line)
		}
		return
	}
	t.Errorf("no --backup line in sync --help:\n%s", out)
}

func TestSyncFlags_NoBoolFlagShowsAValuePlaceholder(t *testing.T) {
	cmd, _, err := NewRootCmd("test").Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if f.Value.Type() != "bool" {
			return
		}
		if name, _ := pflag.UnquoteUsage(f); name != "" {
			t.Errorf("sync --%s: help shows value %q; back quotes in a usage string name the value", f.Name, name)
		}
	})
}
