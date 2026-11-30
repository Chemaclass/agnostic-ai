package cli

import (
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// Each expected text below is what pflag 1.0.9's FlagUsagesWrapped printed
// for the same flags. pflag 1.1.0 renders a bool flag as
// --force[=true|false], as if it took a value; help keeps the 1.0.9 lines.
func TestFlagUsages_BoolFlagShowsNoValue(t *testing.T) {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.BoolP("force", "f", false, "Overwrite files")
	fs.Bool("color", true, "Color the output")

	got := flagUsages(fs, 0)
	want := "" +
		"      --color   Color the output (default true)\n" +
		"  -f, --force   Overwrite files\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

func TestFlagUsages_InitGitignoreShowsItsWordsAndOptionalValue(t *testing.T) {
	cmd, _, err := NewRootCmd("test").Find([]string{"init"})
	if err != nil {
		t.Fatal(err)
	}
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.AddFlag(cmd.Flags().Lookup("gitignore"))

	got := flagUsages(fs, 0)
	if !strings.HasPrefix(got, "      --gitignore on|off[=on]   on or off: ") || !strings.HasSuffix(got, " (default on)\n") {
		t.Errorf("init --gitignore line: %q", got)
	}
}

func TestFlagUsages_NoOptDefValByType(t *testing.T) {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.String("mode", "", "Mode")
	fs.Lookup("mode").NoOptDefVal = "auto"
	fs.Int("depth", 1, "Depth")
	fs.Lookup("depth").NoOptDefVal = "3"

	got := flagUsages(fs, 0)
	want := "" +
		"      --depth int[=3]          Depth (default 1)\n" +
		"      --mode string[=\"auto\"]   Mode\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

func TestFlagUsages_DeprecatedAndHiddenFlags(t *testing.T) {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.Bool("keep", false, "Kept")
	fs.Bool("old", false, "Old way")
	fs.Lookup("old").Deprecated = "use --keep"
	fs.Bool("gone", false, "Gone")
	if err := fs.MarkDeprecated("gone", "use --keep"); err != nil {
		t.Fatal(err)
	}
	fs.Bool("secret", false, "Secret")
	if err := fs.MarkHidden("secret"); err != nil {
		t.Fatal(err)
	}
	fs.BoolP("short", "s", false, "Short gone")
	if err := fs.MarkShorthandDeprecated("short", "use --short"); err != nil {
		t.Fatal(err)
	}

	got := flagUsages(fs, 0)
	want := "" +
		"      --keep    Kept\n" +
		"      --old     Old way (DEPRECATED: use --keep)\n" +
		"      --short   Short gone\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

func TestFlagUsages_WrapsLongUsageUnderItsColumn(t *testing.T) {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.String("name", "x", "The name the generated files carry in every target that writes one")

	got := flagUsages(fs, 60)
	want := "" +
		"      --name string   The name the generated files\n" +
		"                      carry in every target that\n" +
		"                      writes one (default \"x\")\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if unwrapped := flagUsages(fs, 0); strings.Count(unwrapped, "\n") != 1 {
		t.Errorf("cols 0 wrapped the line: %q", unwrapped)
	}
}
