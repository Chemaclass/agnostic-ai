package cli

import (
	"slices"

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
func completeMigrationGroups(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	var groups []string
	for _, m := range specMigrations {
		groups = append(groups, m.Group)
	}
	slices.Sort(groups)
	return slices.Compact(groups), cobra.ShellCompDirectiveNoFileComp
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
		names = append(names, p.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
