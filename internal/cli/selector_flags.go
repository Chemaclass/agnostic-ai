package cli

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// selectorAnnotation marks a list flag that picks a subset, such as
// sync --only or memory import --skip.
const selectorAnnotation = "agnostic-ai/selector"

// markSelectorFlags marks cmd's list flags names as subset selectors. An
// empty value, such as --only "", parses to an empty list, which each of
// these commands reads as no filter at all and so widens to everything.
func markSelectorFlags(cmd *cobra.Command, names ...string) {
	for _, name := range names {
		_ = cmd.Flags().SetAnnotation(name, selectorAnnotation, []string{"true"})
	}
}

// checkSelectorFlags refuses a selector flag that was passed but holds
// no value, before the command reads or writes anything.
func checkSelectorFlags(cmd *cobra.Command) error {
	var err error
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if err != nil || !f.Changed || len(f.Annotations[selectorAnnotation]) == 0 {
			return
		}
		if values, getErr := cmd.Flags().GetStringSlice(f.Name); getErr == nil && len(values) == 0 {
			err = errs.Coded(errs.CodeFlagConflict, "--%s needs a value; an empty one would select everything", f.Name)
		}
	})
	return err
}
