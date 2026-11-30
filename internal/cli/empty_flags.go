package cli

import (
	"encoding/csv"
	"errors"
	"io"
	"slices"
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
		blank := false
		if v, ok := f.Value.(*blankCheckedList); ok {
			// The mark belongs to this parse only; a root run again
			// starts clean.
			blank, v.blank = v.blank, false
		}
		if err != nil || !f.Changed || !isTextFlag(f) || !blank && !emptyFlagValue(f) {
			return
		}
		if emptyValueChecked[f.Name] || emptyValueAllowed["* "+f.Name] || emptyValueAllowed[path+" "+f.Name] {
			return
		}
		err = errs.Coded(errs.CodeFlagConflict, "--%s needs a value", f.Name)
	})
	return err
}

// blankCheckedList wraps a string-slice or string-array flag value and
// marks a blank occurrence, or a blank element of a comma list, as it is
// parsed. pflag drops those, so --except claude --except "" read as
// --except claude, and checking the parsed list alone missed it.
type blankCheckedList struct {
	pflag.Value
	blank bool
}

func (v *blankCheckedList) Set(s string) error {
	if blankOccurrence(s, v.Type() == "stringSlice") {
		v.blank = true
	}
	return v.Value.Set(s)
}

func (v *blankCheckedList) GetSlice() []string { return v.Value.(pflag.SliceValue).GetSlice() }

func (v *blankCheckedList) Append(s string) error { return v.Value.(pflag.SliceValue).Append(s) }

func (v *blankCheckedList) Replace(s []string) error { return v.Value.(pflag.SliceValue).Replace(s) }

// blankOccurrence reports whether one occurrence of a list flag is blank
// or, for a comma list, holds a blank element, read the way pflag reads
// it.
func blankOccurrence(s string, commaList bool) bool {
	if strings.TrimSpace(s) == "" {
		return true
	}
	if !commaList {
		return false
	}
	r := csv.NewReader(strings.NewReader(s))
	fields, err := r.Read()
	if err != nil {
		return true
	}
	// pflag keeps only the first line of a value, so a name on a later
	// line would be dropped without a word.
	if _, err := r.Read(); !errors.Is(err, io.EOF) {
		return true
	}
	return slices.ContainsFunc(fields, func(field string) bool { return strings.TrimSpace(field) == "" })
}

// checkBlankListOccurrences wraps every string-slice and string-array
// flag of cmd and its subcommands, so checkEmptyFlags sees a blank
// occurrence that pflag would drop.
func checkBlankListOccurrences(cmd *cobra.Command) {
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if _, done := f.Value.(*blankCheckedList); done {
			return
		}
		if t := f.Value.Type(); t == "stringSlice" || t == "stringArray" {
			if _, ok := f.Value.(pflag.SliceValue); ok {
				f.Value = &blankCheckedList{Value: f.Value}
			}
		}
	})
	for _, sub := range cmd.Commands() {
		checkBlankListOccurrences(sub)
	}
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
