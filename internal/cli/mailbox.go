package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/mailbox"
)

const mailboxCommandTimeout = 30 * time.Second

// mailboxSession is what an agent command reads to name its sender and
// its peers; tests replace mailboxEnv with a fake process table and stores.
type mailboxSession struct {
	scanner *conversations.Scanner
	getenv  func(string) string
	pid     int
}

var mailboxEnv = func() mailboxSession {
	return mailboxSession{scanner: conversations.NewScanner(), getenv: os.Getenv, pid: os.Getpid()}
}

// mailboxAgent is the session an agent command runs in, and its mailbox.
type mailboxAgent struct {
	me      conversations.Ref
	store   mailbox.Store
	scanner *conversations.Scanner
	folder  string
}

func mailboxStoreAt(marksPath string) (mailbox.Store, bool) {
	if marksPath == "" {
		return mailbox.Store{}, false
	}
	return mailbox.Store{Dir: filepath.Join(filepath.Dir(marksPath), "mailbox")}, true
}

// currentMailboxAgent fails before any store call, so a command run
// outside a session leaves nothing behind, not even an audit record.
func currentMailboxAgent() (mailboxAgent, error) {
	env := mailboxEnv()
	ref, _, err := conversations.CurrentSession(env.scanner.Processes, env.scanner.Stores, env.getenv, env.pid)
	if err != nil {
		return mailboxAgent{}, fmt.Errorf("mailbox commands run inside a Claude Code or Codex session: %w", err)
	}
	if refused := mailbox.ValidateRef(ref); refused != nil {
		if refused.Guard == "unknown-session" {
			refused.Reason = "The mailbox works between Claude Code and Codex sessions."
			refused.Next = "Run this from one of those."
		}
		return mailboxAgent{}, refused
	}
	store, ok := mailboxStoreAt(env.scanner.MarksPath)
	if !ok {
		return mailboxAgent{}, errors.New("could not find the agnostic-ai configuration folder that holds the mailbox")
	}
	folder, err := os.Getwd()
	if err != nil {
		return mailboxAgent{}, fmt.Errorf("read the current folder: %w", err)
	}
	return mailboxAgent{me: ref, store: store, scanner: env.scanner, folder: folder}, nil
}

// mailboxWording is how one command words a refusal: what it failed to
// do, and the thread or worktree the user named, to print back.
type mailboxWording struct {
	verb     string
	thread   string
	worktree string
}

// mailboxRefusal prints a refusal for a command line. The store's own
// text says "Not sent" and gives advice for the companion window.
type mailboxRefusal struct {
	refused      *mailbox.Refusal
	verb         string
	reason, next string
}

func (r *mailboxRefusal) Error() string {
	return fmt.Sprintf("%s (guard: %s). %s\n%s", r.verb, r.refused.Guard, r.reason, r.next)
}

func (r *mailboxRefusal) Unwrap() error { return r.refused }

// mailboxShown prints a path on one line: one with a control character is quoted.
func mailboxShown(path string) string {
	if strings.ContainsFunc(path, unicode.IsControl) {
		return strconv.Quote(path)
	}
	return path
}

func (w mailboxWording) refusal(refused *mailbox.Refusal) error {
	reason, next := refused.Reason, refused.Next
	switch refused.Kind() {
	case mailbox.KindMissingThread:
		// The store found no thread only after the ID matched the thread ID shape.
		if w.thread != "" {
			reason = "No thread " + w.thread + "."
		}
		next = "Run agnostic-ai mailbox list."
	case mailbox.KindThreadID:
		// The value is not printed: it is not a thread ID, so it may be anything.
		next = "List yours with agnostic-ai mailbox list."
	case mailbox.KindMissingMessage:
		next = "See its messages with agnostic-ai mailbox show <thread>."
	case mailbox.KindClaimWorktree:
		switch {
		case w.verb == mailboxNotSent:
			reason, next = "gives.worktree takes the absolute path of the Git worktree of the current folder.", "Run this inside that worktree."
		case w.verb == mailboxNotAccepted:
			// The worktree is the one in the offer, which the receiver cannot repair.
			reason, next = "The worktree this handoff offers is no longer there, or is no longer a Git worktree.", "Ask the sender for a new offer."
		case w.worktree == "":
			reason, next = "No Git worktree found for the current folder.", "Run this inside a Git worktree."
		case !filepath.IsAbs(w.worktree):
			reason, next = "--worktree takes an absolute path.", "Leave --worktree out to use the Git root of the current folder."
		default:
			// The value is not printed: nothing has checked it yet.
			reason = "--worktree is not the Git worktree of the current folder."
			next = "Run this inside that worktree, or leave --worktree out."
		}
	}
	return &mailboxRefusal{refused: refused, verb: w.verb, reason: reason, next: next}
}

// commandError words each refusal in err for this command and keeps
// any other error joined to it.
func (w mailboxWording) commandError(err error) error {
	if errors.Is(err, mailbox.ErrBusy) {
		return errors.New("the mailbox is busy; try again")
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		parts := joined.Unwrap()
		worded := make([]error, len(parts))
		for i, part := range parts {
			worded[i] = w.commandError(part)
		}
		return errors.Join(worded...)
	}
	if refused, ok := errors.AsType[*mailbox.Refusal](err); ok {
		return w.refusal(refused)
	}
	return err
}

const (
	mailboxNotSent     = "Not sent"
	mailboxNotAccepted = "Not accepted"
)

// mailboxThreadArg reads the thread from the argument, as show takes
// it, or from --thread, which earlier releases required.
func mailboxThreadArg(cmd *cobra.Command, flag string, args []string) (string, error) {
	switch {
	case len(args) == 1 && flag != "" && flag != args[0]:
		// Neither value is printed: one of them may be a token passed by mistake.
		return "", errs.Coded(errs.CodeFlagConflict, "the argument and --thread name different threads: pass one of them")
	case len(args) == 1:
		return args[0], nil
	case flag != "" || cmd.Flags().Changed("thread"):
		return flag, nil
	}
	return "", fmt.Errorf("name the thread: %s <thread>; list yours with agnostic-ai mailbox list", cmd.CommandPath())
}

func runMailboxAgent(cmd *cobra.Command, wording mailboxWording, run func(context.Context, mailboxAgent) error) error {
	agent, err := currentMailboxAgent()
	if err != nil {
		return wording.commandError(err)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), mailboxCommandTimeout)
	defer cancel()
	return wording.commandError(run(ctx, agent))
}

// runListedMailboxAgent is runMailboxAgent for commands with no target,
// so send's participant check does not cover the sender.
func runListedMailboxAgent(cmd *cobra.Command, wording mailboxWording, run func(context.Context, mailboxAgent) error) error {
	return runMailboxAgent(cmd, wording, func(ctx context.Context, agent mailboxAgent) error {
		if err := agent.listed(ctx); err != nil {
			return err
		}
		return run(ctx, agent)
	})
}

func printMailboxJSON(out io.Writer, value any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func newMailboxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mailbox",
		Short: "Send and answer messages between local agent sessions.",
		Long: `Send and answer messages between local Claude Code and Codex sessions.

Each command detects the session it runs in and uses it as the sender. That detection is context, not proof of who runs the command. Messages from an agent wait for approval in the companion unless that switch is off, and the reader's next prompt delivers them.`,
	}
	cmd.AddCommand(
		newMailboxSendCmd(),
		newMailboxDoneCmd(),
		newMailboxListCmd(),
		newMailboxShowCmd(),
		newMailboxClaimCmd(),
		newMailboxReleaseCmd(),
		newMailboxAnswerCmd("accept"),
		newMailboxAnswerCmd("decline"),
		newMailboxRefsCmd(),
		newMailboxStatsCmd(),
	)
	return rejectUnknownSubcommands(cmd)
}

func newMailboxRefsCmd() *cobra.Command {
	var base, commit string
	cmd := &cobra.Command{
		Use:     "refs",
		Short:   "Print the Git refs for a code review.",
		Long:    `Print the worktree, base, commit and changed paths of a code review as JSON. Run it inside the Git worktree to review. Pass the output as the "refs" field of a review_request to mailbox send. This command only reads Git and needs no session.`,
		Example: "  agnostic-ai mailbox refs --base origin/main",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			folder, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("read the current folder: %w", err)
			}
			refs, err := mailbox.ResolveReviewRefs(cmd.Context(), folder, base, commit)
			if err != nil {
				return mailboxRefsError(err)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(refs)
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "Base ref or commit ID (uses local origin/HEAD when present)")
	cmd.Flags().StringVar(&commit, "commit", "", "Commit ref or ID to review (default HEAD)")
	return cmd
}

// mailboxRefsError words a refusal for mailbox refs, which sends nothing
// and runs outside the companion's review window.
func mailboxRefsError(err error) error {
	refused, ok := errors.AsType[*mailbox.Refusal](err)
	if !ok {
		return err
	}
	worded := &mailboxRefusal{refused: refused, verb: "Not resolved", reason: refused.Reason, next: refused.Next}
	switch refused.Kind() {
	case mailbox.KindMissingBase:
		worded.reason, worded.next = "mailbox refs needs --base: origin/HEAD does not resolve here.", "Pass --base <ref>, such as --base main."
	case mailbox.KindNotWorktree:
		worded.reason, worded.next = "The current folder is outside a Git worktree.", "Run this inside a Git worktree."
	case mailbox.KindUnverifiedRefs:
		worded.next = "Check the base and commit, then run it again."
	}
	return worded
}
