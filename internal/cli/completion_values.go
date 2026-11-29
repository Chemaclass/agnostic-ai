package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

type completionFunc = func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)

// flagValueCompletions lists the flags that take one of a fixed set of
// values, by command path under the root and flag name.
var flagValueCompletions = []struct {
	path     []string
	flag     string
	complete completionFunc
}{
	{[]string{"migrate"}, "only", completeMigrationGroups},
	{[]string{"project"}, "against", cobra.FixedCompletions([]string{againstIndex, againstHEAD}, cobra.ShellCompDirectiveNoFileComp)},
}

// argValueCompletions lists the commands whose argument is one of a
// fixed set of values, by command path under the root.
var argValueCompletions = []struct {
	path     []string
	complete completionFunc
}{
	{[]string{"packs", "remove"}, completeInstalledPack},
	{[]string{"packs", "update"}, completeInstalledPack},
}

// registerValueCompletions attaches value completion to the built
// command tree, so the shell offers the accepted values in place of
// file names. It skips a command or flag the tree does not have.
func registerValueCompletions(root *cobra.Command) {
	for _, c := range flagValueCompletions {
		if cmd := findCommand(root, c.path); cmd != nil && cmd.Flags().Lookup(c.flag) != nil {
			_ = cmd.RegisterFlagCompletionFunc(c.flag, c.complete)
		}
	}
	for _, c := range argValueCompletions {
		if cmd := findCommand(root, c.path); cmd != nil && cmd.ValidArgsFunction == nil {
			cmd.ValidArgsFunction = c.complete
		}
	}
}

func findCommand(root *cobra.Command, path []string) *cobra.Command {
	cmd := root
	for _, name := range path {
		i := slices.IndexFunc(cmd.Commands(), func(sub *cobra.Command) bool { return sub.Name() == name })
		if i < 0 {
			return nil
		}
		cmd = cmd.Commands()[i]
	}
	return cmd
}

// completeMigrationGroups offers the groups of the migration registry,
// the list migrate --only checks its values against.
//
// --only takes a comma-separated list, and a shell matches a candidate
// against the whole word. So each candidate keeps the groups already
// typed: at "hooks,co" it offers "hooks,config". NoSpace lets the user
// go on with a comma.
func completeMigrationGroups(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var groups []string
	for _, m := range specMigrations {
		groups = append(groups, m.Group)
	}
	slices.Sort(groups)
	groups = slices.Compact(groups)
	typed := ""
	if i := strings.LastIndex(toComplete, ","); i >= 0 {
		typed = toComplete[:i+1]
	}
	given := strings.Split(typed, ",")
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if !slices.Contains(given, g) {
			out = append(out, typed+g)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace
}

// completeInstalledPack offers the packs in the lockfile for the one
// name the command takes.
func completeInstalledPack(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	lock, err := readPacksLock(".")
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(lock.Packs))
	for _, p := range lock.Packs {
		// A name that starts with a dash would be read as a flag once
		// the shell inserts it, and `packs update --latest` with no
		// name updates every pack.
		if strings.HasPrefix(p.Name, "-") {
			continue
		}
		names = append(names, p.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
