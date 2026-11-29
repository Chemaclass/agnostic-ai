package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/chemaclass/agnostic-ai/internal/mailbox"
)

func TestMailboxCommandsThatSendNothing_DoNotSayNotSent(t *testing.T) {
	f := newMailboxAgentFixture(t)
	isolateGit(t)
	gitInit(t, f.project)
	git(t, f.project, "config", "user.name", "Mailbox Test")
	git(t, f.project, "config", "user.email", "mailbox@example.test")
	writeFile(t, filepath.Join(f.project, "a.txt"), "a\n")
	git(t, f.project, "add", ".")
	git(t, f.project, "commit", "-qm", "base")
	f.as(agentClaude)
	missing := filepath.Join(f.project, "nonexistent")
	for _, test := range []struct {
		want string
		args []string
	}{
		{"No thread th_20261129_00000000.", []string{"mailbox", "show", "th_20261129_00000000"}},
		{"--base", []string{"mailbox", "refs"}},
		{"--worktree is not the Git worktree of the current folder.", []string{"mailbox", "claim", "--worktree", missing, "x"}},
		{"Not claimed (guard: format). Each path must stay inside the Git worktree.", []string{"mailbox", "claim", "../outside"}},
		{"Not resolved (guard: refs). The commit or base could not be resolved", []string{"mailbox", "refs", "--base", "nonesuch"}},
	} {
		out, err := runRoot(t, test.args...)
		if err == nil || out != "" {
			t.Fatalf("%v = %q, %v; want an error", test.args, out, err)
		}
		text := err.Error()
		if !strings.Contains(text, test.want) || !strings.Contains(text, "(guard: ") {
			t.Errorf("%v = %q, want %q and its guard", test.args, text, test.want)
		}
		if strings.Contains(text, missing) {
			t.Errorf("%v printed the unchecked worktree: %q", test.args, text)
		}
		rest := strings.ReplaceAll(text, "(guard: format)", "")
		for _, word := range []string{"Not sent", "form", "Refresh"} {
			if strings.Contains(rest, word) {
				t.Errorf("%v = %q, holds %q", test.args, text, word)
			}
		}
	}
}

func TestMailboxCommands_NameAMalformedThreadIDAndN(t *testing.T) {
	f := newMailboxAgentFixture(t)
	f.approval(false)
	f.as(agentClaude)
	id := threadOf(t, f.mustSend(question(agentCodex)))
	for _, test := range []struct {
		want string
		args []string
	}{
		{"That is not a thread ID.", []string{"mailbox", "show", "th_nope"}},
		{"That is not a thread ID.", []string{"mailbox", "done", "--thread", "th_nope"}},
		{"That is not a thread ID.", []string{"mailbox", "accept", "--thread", "th_nope", "--n", "1"}},
		{"That is not a thread ID.", []string{"mailbox", "show", "th_\x1b[31mred"}},
		{"That is not a thread ID.", []string{"mailbox", "show", "ghx_16C7e42F292c6912E7710c838347Ae178B4a"}},
		{"name different threads", []string{"mailbox", "done", id, "--thread", "ghx_16C7e42F292c6912E7710c838347Ae178B4a"}},
		{"name different threads", []string{"mailbox", "accept", "ghx_16C7e42F292c6912E7710c838347Ae178B4a", "--thread", id, "--n", "1"}},
		{"Not accepted (guard: format). --n starts at 1.", []string{"mailbox", "accept", "--thread", id, "--n", "0"}},
		{"Not declined (guard: format). --n starts at 1.", []string{"mailbox", "decline", "--thread", id, "--n", "-2"}},
	} {
		out, err := runRoot(t, test.args...)
		if err == nil || out != "" || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "supplied fields") {
			t.Errorf("%v = %q, %v; want %q", test.args, out, err, test.want)
		}
		if err != nil && strings.ContainsAny(err.Error(), "\x1b") {
			t.Errorf("%v printed a control character: %q", test.args, err)
		}
		if err != nil && (strings.Contains(err.Error(), "ghx_") || strings.Contains(err.Error(), "th_nope")) {
			t.Errorf("%v printed the value it was given: %q", test.args, err)
		}
	}
}

func TestMailboxSend_SaysWhenTheInputIsEmptyOrNotAnObject(t *testing.T) {
	f := newMailboxAgentFixture(t)
	f.as(agentClaude)
	for _, test := range []struct{ input, want string }{
		{"", "No message"},
		{" \n", "No message"},
		{"{x", "not a JSON object"},
		{"[]", "not a JSON object"},
	} {
		out, err := f.send(test.input)
		requireMailboxRefusal(t, out, err, "format")
		if err != nil && (strings.Contains(err.Error(), "Remove the other fields") || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("send %q = %q, want %q", test.input, err, test.want)
		}
	}
	out, err := f.send(`{"to":"codex:` + mailboxCodexID + `","type":"question","body":"Hi","by":"human"}`)
	requireMailboxRefusal(t, out, err, "format")
	if err != nil && !strings.Contains(err.Error(), "Remove the other fields") {
		t.Errorf("an unknown key = %q", err)
	}
}

func TestMailboxRelease_PrintsHowManyPathsItReleased(t *testing.T) {
	f := newMailboxAgentFixture(t)
	root := claimFixtureRepo(t, f)
	f.as(agentClaude)
	if _, err := runRoot(t, "mailbox", "claim", "src"); err != nil {
		t.Fatal(err)
	}
	none := "Released 0 paths: this session holds none of them.\n"
	if out, err := runRoot(t, "mailbox", "release", "never-claimed.txt"); err != nil || out != none {
		t.Errorf("release of an unheld path = %q, %v", out, err)
	}
	if out, err := runRoot(t, "mailbox", "release", "src", "never-claimed.txt"); err != nil || out != "Released 1 path in "+root+".\n" {
		t.Errorf("release of one held and one unheld path = %q, %v", out, err)
	}
	if out, err := runRoot(t, "mailbox", "release", "src"); err != nil || out != none {
		t.Errorf("second release = %q, %v", out, err)
	}
}

func TestMailboxRelease_CountsOverlappingPathsTheSameInAnyOrder(t *testing.T) {
	f := newMailboxAgentFixture(t)
	root := claimFixtureRepo(t, f)
	f.as(agentClaude)
	for _, paths := range [][]string{{"src", "src/parser.go"}, {"src/parser.go", "src"}, {"src/parser.go", "src", "src", "never-claimed.txt"}} {
		if _, err := runRoot(t, "mailbox", "claim", "src"); err != nil {
			t.Fatal(err)
		}
		out, err := runRoot(t, append([]string{"mailbox", "release"}, paths...)...)
		if err != nil || out != "Released 2 paths in "+root+".\n" {
			t.Errorf("release %v = %q, %v", paths, out, err)
		}
		if view, err := f.store.ClaimsOf(context.Background(), agentClaude); err != nil || len(view.Claims) != 0 {
			t.Errorf("claims after release %v = %+v, %v", paths, view, err)
		}
	}
}

func TestMailboxAccept_SaysWhenTheOfferedWorktreeIsGone(t *testing.T) {
	f := newMailboxAgentFixture(t)
	f.approval(false)
	root := claimFixtureRepo(t, f)
	f.as(agentClaude)
	if _, err := runRoot(t, "mailbox", "claim", "src"); err != nil {
		t.Fatal(err)
	}
	id := threadOf(t, f.mustSend(fmt.Sprintf(`{"to":"codex:%s","type":"handoff","gives":{"worktree":%q,"paths":["src"]}}`, mailboxCodexID, root)))
	runHookMailbox(t, "codex", hookPayload(mailboxCodexID, "UserPromptSubmit", ""))
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, ".git-gone")); err != nil {
		t.Fatal(err)
	}
	f.as(agentCodex)
	out, err := runRoot(t, "mailbox", "accept", id, "--n", "1")
	requireMailboxRefusal(t, out, err, "format")
	if err != nil && (!strings.HasPrefix(err.Error(), "Not accepted (guard: format). The worktree this handoff offers is no longer there") ||
		!strings.Contains(err.Error(), "Ask the sender for a new offer.") || strings.Contains(err.Error(), "Run this inside")) {
		t.Errorf("accept of an offer whose worktree is gone = %q", err)
	}
	if got := f.thread(id).Messages[0].Handoff; got != mailbox.Offered {
		t.Errorf("handoff after a refused accept = %q", got)
	}
}

func TestMailboxRelease_PrintsTheWorktreeOfTheClaimOnOneLine(t *testing.T) {
	f := newMailboxAgentFixture(t)
	root := claimFixtureRepo(t, f)
	f.as(agentClaude)
	if _, err := runRoot(t, "mailbox", "claim", "src"); err != nil {
		t.Fatal(err)
	}
	typed := root + "/never\x1b[31m\nthere/.."
	out, err := runRoot(t, "mailbox", "release", "--worktree", typed, "src")
	if err != nil || out != "Released 1 path in "+root+".\n" {
		t.Errorf("release through a worktree argument that is not canonical = %q, %v", out, err)
	}
	if got := mailboxShown("/tmp/a\x1b[31m\nb"); strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("a worktree with control characters prints as %q", got)
	}
}

func TestMailboxRelease_FailsWhenTheWorktreeCannotBeLookedUp(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot read")
	}
	f := newMailboxAgentFixture(t)
	claimFixtureRepo(t, f)
	f.as(agentClaude)
	if _, err := runRoot(t, "mailbox", "claim", "src"); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(realDir(t), "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	alias := filepath.Join(locked, "alias")
	out, err := runRoot(t, "mailbox", "release", "--worktree", alias, "src")
	if err == nil || out != "" || !strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), alias) {
		t.Errorf("release through a worktree that cannot be looked up = %q, %v", out, err)
	}
	if view, err := f.store.ClaimsOf(context.Background(), agentClaude); err != nil || len(view.Claims) != 1 {
		t.Errorf("claims after a failed release = %+v, %v", view, err)
	}
	gone := filepath.Join(f.project, "gone")
	if out, err := runRoot(t, "mailbox", "release", "--worktree", gone, "src"); err != nil || out != "Released 0 paths: this session holds none of them.\n" {
		t.Errorf("release in a worktree that does not exist = %q, %v", out, err)
	}
}

func TestMailboxDone_ASecondDoneSaysOneAlreadyWaits(t *testing.T) {
	f := newMailboxAgentFixture(t)
	f.as(agentClaude)
	id := threadOf(t, f.mustSend(question(agentCodex)))
	if _, err := runRoot(t, "mailbox", "done", "--thread", id); err != nil {
		t.Fatal(err)
	}
	out, err := runRoot(t, "mailbox", "done", "--thread", id)
	requireMailboxRefusal(t, out, err, "closed")
	if f.thread(id).Status != mailbox.Open {
		t.Fatalf("status = %q", f.thread(id).Status)
	}
	if err != nil && (strings.Contains(err.Error(), "closing or closed") || !strings.Contains(err.Error(), "waits for approval")) {
		t.Errorf("second done on an open thread = %q", err)
	}
	list := newMailboxListCmd().Long
	if !strings.Contains(list, "count") || !strings.Contains(list, "cap") {
		t.Errorf("mailbox list help does not explain count and cap: %s", list)
	}
}

func TestMailboxDone_TakesTheThreadAsArgumentOrFlag(t *testing.T) {
	f := newMailboxAgentFixture(t)
	f.approval(false)
	f.as(agentClaude)
	id := threadOf(t, f.mustSend(question(agentCodex)))
	other := threadOf(t, f.mustSend(question(agentCodex)))
	for _, args := range [][]string{{"mailbox", "done"}, {"mailbox", "done", id, "--thread", other}, {"mailbox", "accept", "--n", "1"}} {
		if out, err := runRoot(t, args...); err == nil || !strings.Contains(err.Error(), "thread") {
			t.Errorf("%v = %q, %v; want an error that names the thread", args, out, err)
		}
	}
	if f.thread(id).Status != mailbox.Open || f.thread(other).Status != mailbox.Open {
		t.Error("a refused done closed a thread")
	}
	if out, err := runRoot(t, "mailbox", "done", id, "--thread", id); err != nil || !strings.HasPrefix(out, "The thread is closing.") {
		t.Errorf("done with the same thread twice = %q, %v", out, err)
	}
	if out, err := runRoot(t, "mailbox", "done", other); err != nil || !strings.HasPrefix(out, "The thread is closing.") {
		t.Errorf("done <thread> = %q, %v", out, err)
	}
}

func TestMailboxStats_PlainOutputRoundsRatios(t *testing.T) {
	ratio, seconds := 17.0/21, 0.023458
	stats := mailbox.Stats{}
	stats.Refusals.PerSendAttempt = &ratio
	stats.DeliverySeconds.Median = &seconds
	var out strings.Builder
	if err := printMailboxStats(&out, stats, ""); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"refusals.perSendAttempt: 0.81\n", "deliverySeconds.median: 0.023\n", "threads.total: 0\n"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("plain stats miss %q:\n%s", line, out.String())
		}
	}
}

func TestMailboxHelp_FlagsStartUpperCaseAndCommandsHaveAnExample(t *testing.T) {
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.Runnable() && !cmd.HasSubCommands() && cmd.Example == "" {
			t.Errorf("%s has no example", cmd.CommandPath())
		}
		cmd.LocalFlags().VisitAll(func(flag *pflag.Flag) {
			if first := []rune(flag.Usage)[0]; !unicode.IsUpper(first) {
				t.Errorf("%s --%s: %q does not start with an upper-case letter", cmd.CommandPath(), flag.Name, flag.Usage)
			}
		})
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(newMailboxCmd())
	// The usage line and the flag list show at least what earlier releases showed.
	for name, want := range map[string][]string{
		"claim":   {"mailbox claim [--worktree <dir>] <path>...", "--worktree string"},
		"release": {"mailbox release [--worktree <dir>] <path>...", "--worktree string"},
		"stats":   {"mailbox stats [--since <date>] [--json]", "--since string", "--json"},
		"done":    {"mailbox done <thread>", "--thread string"},
		"accept":  {"mailbox accept <thread> --n <n>", "--thread string", "--n int"},
		"decline": {"mailbox decline <thread> --n <n>", "--thread string", "--n int"},
		"refs":    {"mailbox refs", "--base string", "--commit string"},
	} {
		root := NewRootCmd("test")
		sub, _, err := root.Find([]string{"mailbox", name})
		if err != nil {
			t.Fatal(err)
		}
		usage := sub.UsageString()
		for _, part := range want {
			if !strings.Contains(usage, part) {
				t.Errorf("mailbox %s usage misses %q:\n%s", name, part, usage)
			}
		}
	}
	decline := newMailboxAnswerCmd("decline").Long
	if !strings.Contains(decline, "Declin") || strings.Contains(decline, "Accepting moves") {
		t.Errorf("decline help = %q", decline)
	}
	if !strings.Contains(newMailboxRefsCmd().Long, "mailbox send") {
		t.Errorf("refs help does not name mailbox send: %q", newMailboxRefsCmd().Long)
	}
}
