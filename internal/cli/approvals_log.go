package cli

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
	"github.com/chemaclass/agnostic-ai/internal/errs"
)

func newApprovalsLogCmd() *cobra.Command {
	var (
		asJSON bool
		since  time.Duration
	)
	cmd := &cobra.Command{
		Use:   "log",
		Short: "Print the decisions the approvals hook made.",
		Long: "Prints each request the approvals hook saw, oldest first: when, the tool, the call, a detail with " +
			"anything that may hold a credential left out, and whether it approved, answered a question, asked or denied, with the rule that asked. " +
			"A request held for the companion reads \"by companion\", or \"asked (companion)\" when no click came. " +
			"The log is $AGNOSTIC_AI_HOME/local/approvals/decisions.jsonl and one older file beside it.",
		Example: `  agnostic-ai approvals log
  agnostic-ai approvals log --since 1h --json`,
		Args: cobra.NoArgs,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(*cobra.Command, []string) error {
			if since < 0 {
				return errs.Coded(errs.CodeFlagConflict, "--since must not be negative, got %s", sinceText(since))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runApprovalsLog(newRunEnv(cmd), since, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the decisions as a JSON array")
	cmd.Flags().DurationVar(&since, "since", 0, "Only decisions from this long ago on, in s, m or h, such as 30m or 48h")
	return cmd
}

func runApprovalsLog(env runEnv, since time.Duration, asJSON bool) error {
	source, err := userSourceRoot(env.getenv)
	if err != nil {
		return err
	}
	entries, err := approvals.ReadLog(approvals.LogPath(source))
	if err != nil {
		return err
	}
	logged := len(entries)
	if since > 0 {
		cutoff := time.Now().Add(-since)
		kept := entries[:0]
		for _, e := range entries {
			if !e.Time.Before(cutoff) {
				kept = append(kept, e)
			}
		}
		entries = kept
	}
	if asJSON {
		if entries == nil {
			entries = []approvals.Entry{}
		}
		return writeEscapedJSON(env.Out, entries)
	}
	if len(entries) == 0 && logged > 0 {
		_, _ = fmt.Fprintf(env.Out, "No approvals decisions in the last %s (%d older).\n", sinceText(since), logged)
		return nil
	}
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(env.Out, "No approvals decisions logged.")
		return nil
	}
	decisions := make([]string, len(entries))
	tool, decision, call := 7, 16, 10
	for i, e := range entries {
		decisions[i] = approvalsLogDecision(e)
		tool = logColumnWidth(tool, e.Tool)
		decision = logColumnWidth(decision, decisions[i])
		call = logColumnWidth(call, e.Call)
	}
	for i, e := range entries {
		_, _ = fmt.Fprintf(env.Out, "%s  %-*s %-*s %-*s %s\n", e.Time.Local().Format("2006-01-02 15:04:05"), tool, e.Tool, decision, decisions[i], call, e.Call, e.Detail)
	}
	return nil
}

// maxLogColumnWidth bounds a column, so one damaged entry with a huge
// value cannot pad every other row.
const maxLogColumnWidth = 40

// logColumnWidth widens a column to fit value. A column starts at the
// width it always had, so a log of ordinary values prints as before,
// and a value past the bound overflows its own row only.
func logColumnWidth(width int, value string) int {
	return max(width, min(utf8.RuneCountInString(value), maxLogColumnWidth))
}

// sinceText prints d the way a user types it: 1h, not 1h0m0s.
func sinceText(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// approvalsLogDecision is the decision column of one log line: the
// decision, the rule that asked, and who answered when it was not the rule.
func approvalsLogDecision(e approvals.Entry) string {
	decision := string(e.Decision)
	if e.Rule != "" {
		decision += " (" + e.Rule + ")"
	}
	if e.By != "" && e.Rule != e.By {
		decision += " by " + e.By
	}
	return decision
}
