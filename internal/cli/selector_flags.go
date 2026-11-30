package cli

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// nonEmptyAnnotation marks a flag whose empty value would not do what
// was asked; its value says what the empty value would do instead.
const nonEmptyAnnotation = "agnostic-ai/non-empty"

// markSelectorFlags marks cmd's list flags names as subset selectors. An
// empty value, such as --only "", parses to an empty list, which each of
// these commands reads as no filter at all and so widens to everything.
func markSelectorFlags(cmd *cobra.Command, names ...string) {
	markNonEmptyFlags(cmd, "an empty one would select everything", names...)
}

// markPathFlags marks cmd's path flags names. An empty path, such as
// verify --record "", reads the same as leaving the flag out, so the
// feature it asks for silently does not happen.
func markPathFlags(cmd *cobra.Command, names ...string) {
	markNonEmptyFlags(cmd, "an empty one would turn it off", names...)
}

func markNonEmptyFlags(cmd *cobra.Command, effect string, names ...string) {
	for _, name := range names {
		_ = cmd.Flags().SetAnnotation(name, nonEmptyAnnotation, []string{effect})
	}
}

// checkNonEmptyFlags refuses a marked flag that was passed but holds no
// value, before the command reads or writes anything.
func checkNonEmptyFlags(cmd *cobra.Command) error {
	var err error
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		effect := f.Annotations[nonEmptyAnnotation]
		if err != nil || !f.Changed || len(effect) == 0 || !emptyFlagValue(cmd, f) {
			return
		}
		err = errs.Coded(errs.CodeFlagConflict, "--%s needs a value; %s", f.Name, effect[0])
	})
	return err
}

func emptyFlagValue(cmd *cobra.Command, f *pflag.Flag) bool {
	if values, err := cmd.Flags().GetStringSlice(f.Name); err == nil {
		return len(values) == 0
	}
	return strings.TrimSpace(f.Value.String()) == ""
}
