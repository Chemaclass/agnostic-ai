package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
	"github.com/chemaclass/agnostic-ai/internal/mailbox"
)

func newMailboxClaimCmd() *cobra.Command {
	var worktree string
	cmd := &cobra.Command{
		Use:     "claim [--worktree <dir>] <path>...",
		Short:   "Claim paths in a worktree for this session.",
		Long:    "Claim paths so other sessions see that this session works on them. Run it inside the worktree; --worktree defaults to the Git root of the current folder. A path another session holds is refused and names the holder.",
		Example: `  agnostic-ai mailbox claim internal/mailbox docs/site/content/docs/mailbox.md`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			return runListedMailboxAgent(cmd, mailboxWording{verb: "Not claimed", worktree: worktree}, func(ctx context.Context, agent mailboxAgent) error {
				gives, err := agent.gives(ctx, worktree, paths)
				if err != nil {
					return err
				}
				if err := agent.store.Claim(ctx, agent.me, gives, agent.folder, "agent"); err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Claimed %d path%s in %s.\n", len(paths), english.Plural(len(paths)), gives.Worktree)
				return err
			})
		},
	}
	cmd.Flags().StringVar(&worktree, "worktree", "", "Worktree that holds the paths (default: the Git root of the current folder)")
	return cmd
}

func newMailboxReleaseCmd() *cobra.Command {
	var worktree string
	cmd := &cobra.Command{
		Use:     "release [--worktree <dir>] <path>...",
		Short:   "Release paths this session claimed.",
		Long:    "Release claimed paths so other sessions can claim them. --worktree defaults to the Git root of the current folder. A path this session does not hold is left as it is.",
		Example: `  agnostic-ai mailbox release internal/mailbox`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			return runListedMailboxAgent(cmd, mailboxWording{verb: "Not released", worktree: worktree}, func(ctx context.Context, agent mailboxAgent) error {
				gives, err := agent.gives(ctx, worktree, paths)
				if err != nil {
					return err
				}
				released, where, err := agent.store.ReleaseCounted(ctx, agent.me, gives)
				if err != nil {
					return err
				}
				if released == 0 {
					// No claim matched the worktree, so it is not printed.
					_, err = fmt.Fprintln(cmd.OutOrStdout(), "Released 0 paths: this session holds none of them.")
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Released %d path%s in %s.\n", released, english.Plural(released), mailboxShown(where))
				return err
			})
		},
	}
	cmd.Flags().StringVar(&worktree, "worktree", "", "Worktree that holds the paths (default: the Git root of the current folder)")
	return cmd
}

// listed applies the companion's unknown-session rule to the sender:
// it must be a local terminal session the conversation list shows.
func (a mailboxAgent) listed(ctx context.Context) error {
	if row, found := a.scanner.Find(ctx, a.me.Tool, a.me.ID, conversations.ScanOptions{}); !found || !mailbox.CanUse(row) {
		return mailbox.NewRefusal("unknown-session")
	}
	return nil
}

func (a mailboxAgent) gives(ctx context.Context, worktree string, paths []string) (mailbox.Gives, error) {
	if worktree == "" {
		root, err := mailbox.ResolveClaimWorktree(ctx, a.folder)
		if err != nil {
			return mailbox.Gives{}, err
		}
		worktree = root
	}
	return mailbox.Gives{Worktree: worktree, Paths: paths}, nil
}

func newMailboxAnswerCmd(action string) *cobra.Command {
	var thread string
	var n int
	short, done, verb := "Accept a handoff offered to this session.", "Handoff accepted.", mailboxNotAccepted
	long := "Accept a handoff that was offered to the session this runs in. Accepting moves the paths to this session only if no other session holds them at that moment."
	if action == "decline" {
		short, done, verb = "Decline a handoff offered to this session.", "Handoff declined.", "Not declined"
		long = "Decline a handoff that was offered to the session this runs in. Declining moves no path: the offered paths stay with the session that holds them, and the thread records the answer."
	}
	cmd := &cobra.Command{
		Use:     action + " <thread> --n <n>",
		Short:   short,
		Long:    long + " Name the thread as the argument; --thread <id> works too. --n is the message number that mailbox show prints.",
		Example: "  agnostic-ai mailbox " + action + " th_20261121_7f3a9c10 --n 2",
		Args:    cobra.MaximumNArgs(1),
		// A flag mistake needs no session, so it is checked first, and
		// before the guided upgrade can ask anything in RunE.
		PreRunE: func(cmd *cobra.Command, args []string) error {
			thread, err := mailboxThreadArg(cmd, thread, args)
			if err != nil {
				return err
			}
			if n < 1 {
				refused := &mailbox.Refusal{Guard: "format", Reason: "--n starts at 1.", Next: "Pass the number of the handoff message that agnostic-ai mailbox show prints."}
				return errs.Coded(errs.CodeFlagConflict, "%w", mailboxWording{verb: verb, thread: thread}.refusal(refused))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			thread, err := mailboxThreadArg(cmd, thread, args)
			if err != nil {
				return err
			}
			return runListedMailboxAgent(cmd, mailboxWording{verb: verb, thread: thread}, func(ctx context.Context, agent mailboxAgent) error {
				if err := agent.store.AnswerHandoffFromAgent(ctx, agent.me, thread, n, action); err != nil {
					return err
				}
				text := done
				if action == "accept" {
					if view, err := agent.store.ThreadFor(ctx, thread, agent.me); err == nil && n <= len(view.Messages) {
						if gives := view.Messages[n-1].Gives; gives != nil {
							text += fmt.Sprintf(" Work only in %s: %s.", gives.Worktree, strings.Join(gives.Paths, ", "))
						}
					}
				}
				_, err := fmt.Fprintln(cmd.OutOrStdout(), text)
				return err
			})
		},
	}
	cmd.Flags().StringVar(&thread, "thread", "", "Thread that holds the handoff (same as the argument)")
	cmd.Flags().IntVar(&n, "n", 0, "Number of the handoff message in the thread")
	_ = cmd.MarkFlagRequired("n")
	return cmd
}

func newMailboxListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "List the mailbox threads this session is in.",
		Example: "  agnostic-ai mailbox list",
		Long: `Print the threads of the session this runs in as JSON. A message's text, refs and paths show only when this session sent it or it was already delivered to this session; a message waiting for approval or delivery shows its type and state only.

Each thread shows "cap", the most messages it takes, and "count", how many count toward that limit. A done message and a rejected message do not count, so "count" can be lower than the number of messages listed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runListedMailboxAgent(cmd, mailboxWording{verb: "Not listed"}, func(ctx context.Context, agent mailboxAgent) error {
				list, err := agent.store.ThreadsFor(ctx, agent.me)
				if err != nil {
					return err
				}
				return printMailboxJSON(cmd.OutOrStdout(), list)
			})
		},
	}
}

func newMailboxShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show <thread>",
		Short:   "Show one mailbox thread this session is in.",
		Long:    "Print one thread of the session this runs in as JSON, with the same limits as mailbox list.",
		Example: "  agnostic-ai mailbox show th_20261121_7f3a9c10",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runListedMailboxAgent(cmd, mailboxWording{verb: "Not shown", thread: args[0]}, func(ctx context.Context, agent mailboxAgent) error {
				thread, err := agent.store.ThreadFor(ctx, args[0], agent.me)
				if err != nil {
					return err
				}
				return printMailboxJSON(cmd.OutOrStdout(), thread)
			})
		},
	}
}
