package cli

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// emptyValueAllowed lists the text flags, by command path without the
// root and flag name, where an explicitly empty value means something.
// Every other text flag passed empty is a mistake: most commands read an
// empty value as the flag left out, so --only "" selected everything,
// verify --record "" recorded nothing and sync --against "" skipped the
// --check it needs.
var emptyValueAllowed = map[string]bool{
	// An empty --profile writes no profile, or the one
	// AGNOSTIC_AI_PROFILE names, so a script can pass --profile "$P"
	// with P unset. It is a root flag, so it is listed for every command.
	"* profile": true,
	// An empty --dir reads the current folder, as the default "." does.
	"serve dir":     true,
	"view dir":      true,
	"mcp tools dir": true,
	// An empty prompt is a prompt a UserPromptSubmit hook can receive.
	"hook run prompt": true,
	// Agent tools run these hooks on every event, and they must never
	// block one. An empty --target falls back to $AGNOSTIC_AI_TARGET,
	// as leaving it out does, so a hook line with an unset variable
	// still works.
	"hook approve target":  true,
	"hook autosync target": true,
	"hook guard target":    true,
	"hook mailbox target":  true,
	"hook memory target":   true,
}

// emptyValueChecked lists the text flags whose own check already refuses
// an empty value with the flag error code and a fuller message, which
// this rule would replace with a terser one.
var emptyValueChecked = map[string]bool{
	// --scope "" names the scopes it takes, and --dir for a rule.
	scopeFlagName: true,
}

// checkEmptyFlags refuses a text flag passed with an empty or blank
// value, before the command reads or writes anything.
func checkEmptyFlags(cmd *cobra.Command) error {
	path := strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()))
	var err error
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if err != nil || !f.Changed || !isTextFlag(f) || !emptyFlagValue(f) {
			return
		}
		if emptyValueChecked[f.Name] || emptyValueAllowed["* "+f.Name] || emptyValueAllowed[path+" "+f.Name] {
			return
		}
		err = errs.Coded(errs.CodeFlagConflict, "--%s needs a value", f.Name)
	})
	return err
}

func isTextFlag(f *pflag.Flag) bool {
	switch f.Value.Type() {
	case "string", "stringSlice", "stringArray":
		return true
	}
	return false
}

func emptyFlagValue(f *pflag.Flag) bool {
	if list, ok := f.Value.(pflag.SliceValue); ok {
		for _, v := range list.GetSlice() {
			if strings.TrimSpace(v) != "" {
				return false
			}
		}
		return true
	}
	return strings.TrimSpace(f.Value.String()) == ""
}
