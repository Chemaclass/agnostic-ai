package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Execute runs root with args and ctx, as the binary does. It first
// refuses an unknown subcommand of a group command: cobra answers --help
// before it checks arguments, so `hook memori --help` printed the hook
// help and exited 0, and a script that probes a subcommand with --help
// passed. A command that fails once ctx is done was interrupted.
func Execute(ctx context.Context, root *cobra.Command, args []string) (*cobra.Command, error) {
	resetOutputFlags(root)
	if cmd, err := unknownGroupSubcommand(root, args); err != nil {
		return cmd, err
	}
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(ctx)
	if err != nil && ctx.Err() != nil {
		if errors.Is(err, ctx.Err()) {
			return cmd, interruptedError{}
		}
		return cmd, interruptedError{err: err}
	}
	return cmd, err
}

// interruptedError is the failure of a command whose context was
// canceled, and exits with the status of a shell whose job got SIGINT.
// It keeps an error that is not the cancel itself, such as a write that
// ran to its end and failed.
type interruptedError struct{ err error }

func (e interruptedError) Error() string {
	if e.err == nil {
		return "interrupted"
	}
	return "interrupted: " + e.err.Error()
}

func (interruptedError) ExitCode() int { return 130 }

func resetOutputFlags(root *cobra.Command) {
	for _, name := range []string{"quiet", "verbose"} {
		if flag := root.PersistentFlags().Lookup(name); flag != nil {
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		}
	}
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
