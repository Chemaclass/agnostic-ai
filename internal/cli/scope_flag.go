package cli

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// The values --scope takes: where the specs a command works on live.
const (
	specScopeUser    = "user"
	specScopeProject = "project"
	specScopeLocal   = "local"
)

const (
	scopeFlagName        = "scope"
	legacyGlobalFlagName = "global"
)

// scopeFlag holds what --scope and the deprecated --global were given.
// Each flag updates *user as it is parsed, so an Args check that runs
// before the command already sees the scope.
type scopeFlag struct {
	user *bool
	// local is nil for a command that cannot run at local scope.
	local  *bool
	scope  string
	legacy bool
	// accepts lists the scopes the command runs at, in the order help
	// names them. The parse error, the refusal of a scope the command
	// cannot take, and completion are all built from it.
	accepts []string
}

// accepted reports whether the command runs at scope.
func (f *scopeFlag) accepted(scope string) bool { return slices.Contains(f.accepts, scope) }

// scopeList words scopes as an English list: "project", "project or
// user", "project, local, or user".
func scopeList(scopes []string) string {
	switch len(scopes) {
	case 0:
		return ""
	case 1:
		return scopes[0]
	case 2:
		return scopes[0] + " or " + scopes[1]
	}
	return strings.Join(scopes[:len(scopes)-1], ", ") + ", or " + scopes[len(scopes)-1]
}

// scopeValueError is the parse error of a --scope value no command
// knows. scopeFlagError gives it the flag error code.
type scopeValueError struct{ accepts []string }

func (e *scopeValueError) Error() string { return "must be " + scopeList(e.accepts) }

func (f *scopeFlag) apply() {
	*f.user = f.legacy || f.scope == specScopeUser
	if f.local != nil {
		*f.local = !*f.user && f.scope == specScopeLocal
	}
}

type scopeValue struct{ flag *scopeFlag }

func (v scopeValue) String() string { return v.flag.scope }
func (v scopeValue) Type() string   { return "string" }
func (v scopeValue) Set(s string) error {
	switch s {
	case specScopeUser, specScopeProject, specScopeLocal:
		// A known scope the command does not take is refused before the
		// arguments are checked, with what to run instead.
	default:
		return &scopeValueError{accepts: v.flag.accepts}
	}
	v.flag.scope = s
	v.flag.apply()
	return nil
}

type legacyGlobalValue struct{ flag *scopeFlag }

func (v legacyGlobalValue) String() string   { return strconv.FormatBool(v.flag.legacy) }
func (v legacyGlobalValue) Type() string     { return "bool" }
func (v legacyGlobalValue) IsBoolFlag() bool { return true }
func (v legacyGlobalValue) Set(s string) error {
	on, err := strconv.ParseBool(s)
	if err != nil {
		return err
	}
	v.flag.legacy = on
	v.flag.apply()
	return nil
}

// addScopeFlag registers --scope and the deprecated --global, which
// means --scope user. It sets *user while the flags are parsed. userHelp
// says what the command does at user level.
func addScopeFlag(cmd *cobra.Command, user *bool, userHelp string) {
	state := &scopeFlag{user: user, scope: specScopeProject, accepts: []string{specScopeProject, specScopeUser}}
	registerScopeFlag(cmd, state, "Where the specs live: "+scopeList(state.accepts)+". user: "+userHelp)
}

// addScopeFlagWithLocal is addScopeFlag for a command that also runs at
// local scope, the personal layer of a project. It sets *local for it.
func addScopeFlagWithLocal(cmd *cobra.Command, user, local *bool, help string) {
	state := &scopeFlag{user: user, local: local, scope: specScopeProject, accepts: []string{specScopeProject, specScopeLocal, specScopeUser}}
	registerScopeFlag(cmd, state, "Where the specs live: "+scopeList(state.accepts)+". "+help)
}

func registerScopeFlag(cmd *cobra.Command, state *scopeFlag, help string) {
	flags := cmd.Flags()
	flags.Var(scopeValue{state}, scopeFlagName, help)
	flags.Var(legacyGlobalValue{state}, legacyGlobalFlagName, "Same as --scope user.")
	flags.Lookup(legacyGlobalFlagName).NoOptDefVal = "true"
	// Not MarkDeprecated: cobra prints that notice on stdout, where it
	// would corrupt --json output.
	_ = flags.MarkHidden(legacyGlobalFlagName)
	registerScopeCompletionAndErrors(cmd, state)

	checkScopeBeforeArgs(cmd, func(cmd *cobra.Command) error {
		return checkScopeFlag(cmd.CommandPath(), state, flags.Changed(scopeFlagName))
	})
	before := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if flags.Changed(legacyGlobalFlagName) && outputFor(cmd).Verbosity >= levelDefault {
			instead := specScopeProject
			if *state.user {
				instead = specScopeUser
			}
			cmd.PrintErrf("warning: --global is deprecated; use --scope %s\n", instead)
		}
		if before != nil {
			return before(cmd, args)
		}
		return nil
	}
}

// registerScopeCompletionAndErrors offers the scopes the command takes
// for completion, and gives a --scope value no command knows the flag
// error code, so it prints the code and its fix line as other bad flag
// values do. Every other flag error goes to the error handler cmd would
// use without the flag.
func registerScopeCompletionAndErrors(cmd *cobra.Command, state *scopeFlag) {
	_ = cmd.RegisterFlagCompletionFunc(scopeFlagName, func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return slices.Clone(state.accepts), cobra.ShellCompDirectiveNoFileComp
	})
	owner := cmd
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		if _, ok := errors.AsType[*scopeValueError](err); ok {
			return errs.Coded(errs.CodeFlagConflict, "%w", err)
		}
		// The handler of owner's parent, read when the error happens:
		// the command tree is not built yet at registration. A child of
		// owner that inherits this handler still lands above owner.
		if owner.HasParent() {
			return owner.Parent().FlagErrorFunc()(c, err)
		}
		return err
	})
}

// checkScopeFlag rejects a scope the command cannot run at. command
// names it in the error. explicit says --scope was passed.
func checkScopeFlag(command string, state *scopeFlag, explicit bool) error {
	if state.legacy && explicit && state.scope != specScopeUser {
		return errs.Coded(errs.CodeFlagConflict, "--global means --scope %s and cannot be combined with --scope %s", specScopeUser, state.scope)
	}
	if !state.accepted(state.scope) {
		return errs.Coded(errs.CodeFlagConflict, "%s does not support --scope %s; use %s", command, state.scope, scopeList(state.accepts))
	}
	return nil
}

// userScopeSet reports whether cmd was asked to run at user scope, with
// either spelling. False for a command without the flag.
func userScopeSet(cmd *cobra.Command) bool {
	f := cmd.Flags().Lookup(scopeFlagName)
	if f == nil {
		return false
	}
	v, ok := f.Value.(scopeValue)
	return ok && *v.flag.user
}

// addProjectOnlyScopeFlag registers --scope on a command that works on
// a project's specs only, so it takes the flag every command takes.
// userInstead names what does the same job at user scope and is shown
// when the flag asks for it.
func addProjectOnlyScopeFlag(cmd *cobra.Command, userInstead string) {
	var user bool
	state := &scopeFlag{user: &user, scope: specScopeProject, accepts: []string{specScopeProject}}
	flags := cmd.Flags()
	flags.Var(scopeValue{state}, scopeFlagName, "Where the specs live. This command reads a project: only project is accepted.")
	registerScopeCompletionAndErrors(cmd, state)
	checkScopeBeforeArgs(cmd, func(cmd *cobra.Command) error {
		if state.accepted(state.scope) {
			return nil
		}
		switch state.scope {
		case specScopeUser:
			return errs.Coded(errs.CodeFlagConflict, "%s works on a project and does not support --scope %s; %s", cmd.CommandPath(), specScopeUser, userInstead)
		case specScopeLocal:
			return errs.Coded(errs.CodeFlagConflict, "%s works on a whole project and does not support --scope %s; `agnostic-ai list --scope %s` shows your personal specs", cmd.CommandPath(), specScopeLocal, specScopeLocal)
		}
		return nil
	})
}

// checkScopeBeforeArgs runs check ahead of the command's own argument
// check, which cobra runs before any PreRun. A scope the command cannot
// take is then reported as that, not as a missing argument.
func checkScopeBeforeArgs(cmd *cobra.Command, check func(*cobra.Command) error) {
	args := cmd.Args
	cmd.Args = func(cmd *cobra.Command, positional []string) error {
		if err := check(cmd); err != nil {
			return err
		}
		if args != nil {
			return args(cmd, positional)
		}
		return nil
	}
}
