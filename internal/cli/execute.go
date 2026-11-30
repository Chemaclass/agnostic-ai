package cli

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Execute runs root with args, as the binary does. It first refuses an
// unknown subcommand of a group command: cobra answers --help before it
// checks arguments, so `hook memori --help` printed the hook help and
// exited 0, and a script that probes a subcommand with --help passed.
func Execute(root *cobra.Command, args []string) (*cobra.Command, error) {
	if cmd, err := unknownGroupSubcommand(root, args); err != nil {
		return cmd, err
	}
	resetRunFlags(root)
	root.SetArgs(args)
	return root.ExecuteC()
}

// resetRunFlags puts --quiet and --verbose back to their defaults before
// a run. Cobra keeps parsed flag values on the command, so a root run a
// second time would otherwise still be quiet, and -v would then clash
// with the --quiet of the run before. They are reset here, not when the
// run ends, so code after the run still reads its flags.
func resetRunFlags(root *cobra.Command) {
	for _, f := range runFlags(root) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	}
}

// markRunFlagsSeen runs when an execution ends. It keeps the values of
// --quiet and --verbose, which code after the run still reads, and
// clears their parsed mark, so the next run of the same root can tell a
// value left over from one it parsed itself.
func markRunFlagsSeen(root *cobra.Command) {
	for _, f := range runFlags(root) {
		f.Changed = false
	}
}

// dropStaleRunFlags resets --quiet and --verbose that the current run
// did not set, so a root run again directly, without Execute, does not
// keep the flags of the run before.
func dropStaleRunFlags(root *cobra.Command) {
	for _, f := range runFlags(root) {
		if !f.Changed {
			_ = f.Value.Set(f.DefValue)
		}
	}
}

func runFlags(root *cobra.Command) []*pflag.Flag {
	var out []*pflag.Flag
	for _, name := range []string{"quiet", "verbose"} {
		if f := root.PersistentFlags().Lookup(name); f != nil {
			out = append(out, f)
		}
	}
	return out
}

// unknownGroupSubcommand resolves args without parsing a flag, so the
// run that follows starts from untouched flag values. Only a command
// that rejectUnknownSubcommands marked can fail here.
func unknownGroupSubcommand(root *cobra.Command, args []string) (*cobra.Command, error) {
	cmd, rest, err := root.Find(args)
	if err != nil || cmd == nil || cmd.Annotations[groupOnlyAnnotation] == "" {
		return nil, nil
	}
	words := positionalArgs(cmd, rest)
	// cobra stops at the group when a flag such as --help comes before
	// the subcommand, so a word left over can still name a real one.
	if len(words) > 0 && hasSubcommand(cmd, words[0]) {
		return nil, nil
	}
	return cmd, unknownSubcommand(cmd, words)
}

// hasSubcommand reports whether word is the name or an alias of one of
// cmd's subcommands.
func hasSubcommand(cmd *cobra.Command, word string) bool {
	for _, sub := range cmd.Commands() {
		if sub.Name() == word || sub.HasAlias(word) {
			return true
		}
	}
	return false
}

// positionalArgs returns the words of args that are no flag and no flag
// value, by the rules cobra uses to find a subcommand.
func positionalArgs(cmd *cobra.Command, args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return append(out, args[i+1:]...)
		case len(arg) > 1 && arg[0] == '-':
			if !strings.Contains(arg, "=") && flagTakesValue(cmd, arg) {
				i++
			}
		default:
			out = append(out, arg)
		}
	}
	return out
}

// flagTakesValue reports whether arg, a flag without "=", reads the next
// word as its value.
func flagTakesValue(cmd *cobra.Command, arg string) bool {
	var flag *pflag.Flag
	if name, long := strings.CutPrefix(arg, "--"); long {
		if flag = cmd.Flags().Lookup(name); flag == nil {
			flag = cmd.InheritedFlags().Lookup(name)
		}
	} else {
		// In a cluster such as -qv only the last letter can take a value.
		short := arg[len(arg)-1:]
		if flag = cmd.Flags().ShorthandLookup(short); flag == nil {
			flag = cmd.InheritedFlags().ShorthandLookup(short)
		}
	}
	return flag != nil && flag.NoOptDefVal == ""
}
