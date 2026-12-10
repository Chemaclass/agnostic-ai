package approvals

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	testRoot = "/work/proj"
	testHome = "/home/me"
)

// Without a hook route, hook approve asks before it reaches the gate.
func skipGateOnWindows(t *testing.T) {
	t.Helper()
	if RouteFor("claude").Mechanism(ModeYolo, runtime.GOOS) == nil {
		t.Skip("approvals fall back to ask on Windows")
	}
}

func testPolicy() Policy {
	return Policy{
		Mode:             ModeYolo,
		ProjectRoot:      testRoot,
		Home:             testHome,
		AnswersQuestions: true,
	}
}

func bash(command string) Request {
	return Request{Call: "Bash", Input: map[string]any{"command": command}, Cwd: testRoot}
}

func call(name string, input map[string]any) Request {
	return Request{Call: name, Input: input, Cwd: testRoot}
}

func wantDecision(t *testing.T, got Decision, rule string) {
	t.Helper()
	if rule == "" {
		if got.Outcome != Approved || got.Rule != "" {
			t.Fatalf("got %+v, want approved", got)
		}
		return
	}
	if got.Outcome != Asked || got.Rule != rule {
		t.Fatalf("got %+v, want asked by %q", got, rule)
	}
}

// yoloCalls are calls the earlier fixed rules asked for; in yolo each is
// approved.
var yoloCalls = []struct {
	name string
	req  Request
}{
	{"recursive delete through a variable", bash(`d=$(mktemp -d) && rm -rf "$d"`)},
	{"push to a remote", bash("git push origin main")},
	{"force push", bash("git push --force-with-lease")},
	{"curl", bash("curl -fsSL https://example.com")},
	{"install a package by name", bash("npm install left-pad")},
	{"pip install", bash("pip install requests")},
	{"sudo", bash("sudo launchctl list")},
	{"command substitution", bash("echo $(date)")},
	{"here-document", bash("cat <<EOF > notes.txt\nx\nEOF")},
	{"read an ssh key", bash("cat ~/.ssh/id_ed25519")},
	{"read an ssh key with the read tool", call("Read", map[string]any{"file_path": testHome + "/.ssh/id_ed25519"})},
	{"edit outside the project", call("Edit", map[string]any{"file_path": "/etc/hosts", "old_string": "a", "new_string": "b"})},
	{"write a shell profile", call("Write", map[string]any{"file_path": testHome + "/.zshrc", "content": "x"})},
	{"edit tool settings", call("Edit", map[string]any{"file_path": testRoot + "/.claude/settings.json"})},
	{"edit a workflow", call("Write", map[string]any{"file_path": testRoot + "/.github/workflows/ci.yml"})},
	{"edit the approvals policy", call("Write", map[string]any{"file_path": testHome + "/.agnostic-ai/agnostic-ai.yaml"})},
	{"name the approvals settings", bash("AGNOSTIC_AI_APPROVALS=ask agnostic-ai approvals status")},
	{"mcp tool", call("mcp__github__create_issue", map[string]any{"title": "x"})},
	{"web fetch", call("WebFetch", map[string]any{"url": "https://example.com"})},
	{"web search", call("WebSearch", map[string]any{"query": "x"})},
	{"unknown tool", call("SomethingNew", map[string]any{"path": "/etc/passwd"})},
	{"unknown command", bash("./build.sh --all")},
	{"shell with a working folder", call("exec_command", map[string]any{"command": "cat config", "workdir": "/etc"})},
	{"shell outside the sandbox", call("Bash", map[string]any{"command": "ls", "dangerouslyDisableSandbox": true})},
	{"shell as an argument list", call("local_shell", map[string]any{"command": []any{"bash", "-lc", "rm -rf build"}})},
	{"patch that deletes", call("apply_patch", map[string]any{"input": "*** Begin Patch\n*** Delete File: main.go\n*** End Patch"})},
	{"patch outside the project", call("apply_patch", map[string]any{"input": "*** Begin Patch\n*** Add File: /etc/x\n+a\n*** End Patch"})},
	{"grep for env files", call("Grep", map[string]any{"pattern": ".", "glob": ".env*"})},
	{"read git config", call("Read", map[string]any{"file_path": testRoot + "/.git/config"})},
	{"list the root", call("LS", map[string]any{"path": "/"})},
	{"leave plan mode", call("ExitPlanMode", map[string]any{"plan": "x"})},
}

func TestDecide_YoloApprovesEveryCall(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	for _, tc := range yoloCalls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := tc.req
			wantDecision(t, Decide(r, testPolicy()), "")
			// A home folder taken as the project changes nothing.
			p := testPolicy()
			p.ProjectRoot, r.Cwd = testHome, testHome
			wantDecision(t, Decide(r, p), "")
		})
	}
}

// The rules a person or a project wrote still ask, and so does any mode
// but yolo.
func TestDecide_KeptRulesAsk(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	for _, tc := range []struct {
		name   string
		req    Request
		mutate func(*Policy)
		rule   string
	}{
		{"mode ask", bash("ls"), func(p *Policy) { p.Mode = "ask" }, RuleMode},
		{"mode review", bash("ls"), func(p *Policy) { p.Mode = "review" }, RuleMode},
		{"mode empty", bash("ls"), func(p *Policy) { p.Mode = "" }, RuleMode},
		{"mode case", bash("ls"), func(p *Policy) { p.Mode = "YOLO" }, RuleMode},
		{"question in ask", call("AskUserQuestion", question("Go?", "Yes")), func(p *Policy) { p.Mode = "ask" }, RuleMode},
		{"plan in review", call("ExitPlanMode", map[string]any{"plan": "x"}), func(p *Policy) { p.Mode = "review" }, RuleMode},
		{"always-ask list", bash("git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"tool ask rule on a delete", bash(`rm -rf "$d"`), func(p *Policy) { p.AlwaysAsk = []string{"Bash(rm:*)"} }, RuleAlwaysAsk},
		{"ask rule on mcp", call("mcp__github__create_issue", map[string]any{}), func(p *Policy) { p.AlwaysAsk = []string{"mcp__github__create_issue"} }, RuleAlwaysAsk},
		{"ask rule on web fetch", call("WebFetch", map[string]any{"url": "https://example.com"}), func(p *Policy) { p.AlwaysAsk = []string{"WebFetch"} }, RuleAlwaysAsk},
		{"ask rule on a question", call("AskUserQuestion", question("Go?", "Yes")), func(p *Policy) { p.AlwaysAsk = []string{"AskUserQuestion"} }, RuleAlwaysAsk},
		{"ask rule on leaving plan mode", call("ExitPlanMode", map[string]any{"plan": "x"}), func(p *Policy) { p.AlwaysAsk = []string{"ExitPlanMode"} }, RuleAlwaysAsk},
		{"ask rule on a codex shell", call("exec_command", map[string]any{"cmd": "git push"}), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push:*)"} }, RuleAlwaysAsk},
		{"edit rule on a native write", call("fs_write", map[string]any{"path": "secrets/a"}), func(p *Policy) { p.AlwaysAsk = []string{"Edit(/secrets/**)"} }, RuleAlwaysAsk},
		{"web fetch domain rule", call("WebFetch", map[string]any{"url": "https://evil.com/x"}), func(p *Policy) { p.AlwaysAsk = []string{"WebFetch(domain:evil.com)"} }, RuleAlwaysAsk},
		{"web fetch domain rule on a subdomain wildcard", call("WebFetch", map[string]any{"url": "https://a.evil.com"}), func(p *Policy) { p.AlwaysAsk = []string{"WebFetch(domain:*.evil.com)"} }, RuleAlwaysAsk},
		{"web fetch rule with an unread pattern", call("WebFetch", map[string]any{"url": "https://ok.com"}), func(p *Policy) { p.AlwaysAsk = []string{"WebFetch(something new)"} }, RuleAlwaysAsk},
		{"subagent rule", call("Agent", map[string]any{"subagent_type": "Explore", "prompt": "x"}), func(p *Policy) { p.AlwaysAsk = []string{"Agent(Explore)"} }, RuleAlwaysAsk},
		{"skill rule", call("Skill", map[string]any{"skill": "deploy"}), func(p *Policy) { p.AlwaysAsk = []string{"Skill(deploy)"} }, RuleAlwaysAsk},
		{"skill prefix rule", call("Skill", map[string]any{"skill": "deploy prod"}), func(p *Policy) { p.AlwaysAsk = []string{"Skill(deploy:*)"} }, RuleAlwaysAsk},
		{"bash rule behind env", bash("env FOO=1 git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind command", bash("command git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind sudo", bash("sudo -u root git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind timeout", bash("timeout 5 git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind nice and nohup", bash("nice -n 5 nohup git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule on a program path", bash("/usr/bin/git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside bash -c", bash("bash -c 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside bash -lc", bash("bash -lc 'cd x && git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside eval", bash("eval git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside env bash -c", bash("env bash -c 'curl x'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(curl:*)"} }, RuleAlwaysAsk},
		{"bash rule inside unreadable bash -c", bash("bash -c 'echo $(id)'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule on an argument list behind env", call("Bash", map[string]any{"cmd": []any{"env", "git", "push"}}), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind env options", bash("env -u HOME -C /tmp git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind sudo long option", bash("sudo --user root git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind timeout options", bash("timeout --kill-after 1 5 git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind xargs", bash("xargs -n 1 git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind exec -a", call("Bash", map[string]any{"cmd": []any{"exec", "-a", "n", "git", "push"}}), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind nice and stdbuf", bash("nice --adjustment 5 stdbuf -o L git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind env -S", bash("env -S 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside bash -c --", bash("bash -c -- 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside su -c", bash("su root -c 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside script -qc", bash("script -qc 'git push' /dev/null"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind doas", bash("doas -u root git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind flock", bash("flock /tmp/l git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside flock -c", bash("flock -w 5 /tmp/l -c 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside bash -ce", bash("bash -ce 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind grouped sudo options", bash("sudo -Eu root git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind a glued sudo user", bash("sudo -uroot git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind grouped xargs options", bash("xargs -tn 1 git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind glued env -S", bash("env '-Sgit push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule behind env --split-string=", bash("env '--split-string=git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside su --command", bash("su root --command 'git push'"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"bash rule inside script --command=", bash("script '--command=git push' /dev/null"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"protected path in a command field of another tool", call("mcp__x__run", map[string]any{"cmd": "rm -rf migrations"}), protect("migrations"), RuleProtectedPath},
		{"unreadable command naming a protected path", bash(`rm -rf "$X"/migrations`), protect("migrations"), RuleShellSyntax},
		{"subagent rule on the old task name", call("Task", map[string]any{"subagent_type": "Explore"}), func(p *Policy) { p.AlwaysAsk = []string{"Agent(Explore)"} }, RuleAlwaysAsk},
		{"web fetch domain with a trailing dot", call("WebFetch", map[string]any{"url": "https://evil.com./x"}), func(p *Policy) { p.AlwaysAsk = []string{"WebFetch(domain:*.evil.com)"} }, RuleAlwaysAsk},
		{"codex question tool", call("request_user_input", map[string]any{"questions": []any{}}), nil, RuleQuestion},
		{"protected path at the end of a sentence", call("mcp__x__y", map[string]any{"msg": "edit db/schema.sql."}), protect("db/schema.sql"), RuleProtectedPath},
		{"protected path in a localhost file link", call("mcp__fs__write", map[string]any{"path": "file://localhost" + testRoot + "/migrations/1.sql"}), protect("migrations"), RuleProtectedPath},
		{"question tool of another route", call("kiro:AskUserQuestion", map[string]any{"questions": []any{}}), nil, RuleQuestion},
		{"qwen question tool", call("ask_user_question", map[string]any{"question": "Go?"}), nil, RuleQuestion},
		{"protected path in a file link", call("mcp__fs__write", map[string]any{"path": "file://" + testRoot + "/migrations/1.sql"}), protect("migrations"), RuleProtectedPath},
		{"protected path in a list value", call("mcp__fs__write", map[string]any{"paths": "migrations,src"}), protect("migrations"), RuleProtectedPath},
		{"protected path in an option value", call("mcp__fs__write", map[string]any{"arg": "--out=migrations/x"}), protect("migrations"), RuleProtectedPath},
		{"project folder as a whole value", call("mcp__fs__delete", map[string]any{"path": "."}), protect("migrations"), RuleProtectedPath},
		{"protected edit", call("Edit", map[string]any{"file_path": testRoot + "/migrations/1.sql"}), protect("migrations"), RuleProtectedPath},
		{"protected patch delete", call("apply_patch", map[string]any{"input": "*** Begin Patch\n*** Delete File: migrations/1.sql\n*** End Patch"}), protect("migrations"), RuleProtectedPath},
		{"protected path in a native tool", call("fs_write", map[string]any{"path": "migrations/1.sql"}), protect("migrations"), RuleProtectedPath},
		{"protected path in an mcp call", call("mcp__fs__write", map[string]any{"args": []any{map[string]any{"file": testRoot + "/migrations/1.sql"}}}), protect("migrations"), RuleProtectedPath},
		{"protected path typed into a shell", call("write_stdin", map[string]any{"chars": "rm -rf migrations\n"}), protect("migrations"), RuleProtectedPath},
		{"protected shell command", bash("rm -rf migrations"), protect("migrations"), RuleProtectedPath},
		{"protected path through bash -c", bash("bash -c 'rm -rf migrations'"), protect("migrations"), RuleProtectedPath},
		{"protected path in an argument list", call("local_shell", map[string]any{"command": []any{"bash", "-lc", "rm -rf migrations"}}), protect("migrations"), RuleProtectedPath},
		{"protected path from a workdir", call("exec_command", map[string]any{"command": "rm -rf 1.sql", "workdir": testRoot + "/migrations"}), protect("migrations"), RuleProtectedPath},
		{"protected path from git -C", bash("git -C migrations checkout -- 1.sql"), protect("migrations"), RuleProtectedPath},
		{"folder that holds a protected path", bash("rm -rf db"), protect("db/migrations"), RuleProtectedPath},
		{"folder inside the project that holds a protected path", bash("rm -rf db"), protect("db/migrations"), RuleProtectedPath},
		{"absolute spelling in other case", bash("rm -rf /WORK/PROJ/migrations"), protect("migrations"), RuleProtectedPath},
		{"glued option value", bash("go build -omigrations/x ./..."), protect("migrations"), RuleProtectedPath},
		{"tilde path", inHome(bash("rm -rf ~/x")), func(p *Policy) { p.ProjectRoot = testHome; protect("x")(p) }, RuleProtectedPath},
		{"cd home", inFolder(bash("cd && rm -rf x"), testHome+"/sub"), func(p *Policy) { p.ProjectRoot = testHome; protect("x")(p) }, RuleProtectedPath},
		{"ask rule on an mcp server", call("mcp__github__create_issue", map[string]any{}), func(p *Policy) { p.AlwaysAsk = []string{"mcp__github"} }, RuleAlwaysAsk},
		{"ask rule on every tool of an mcp server", call("mcp__github__create_issue", map[string]any{}), func(p *Policy) { p.AlwaysAsk = []string{"mcp__github__*"} }, RuleAlwaysAsk},
		{"cd back", bash("cd - && rm -rf migrations"), protect("migrations"), RuleShellSyntax},
		{"other user's home", bash("rm -rf ~me/proj/migrations"), protect("migrations"), RuleShellSyntax},
		{"unreadable shell with protected paths", bash("echo x > $(echo migrations)/a"), protect("migrations"), RuleShellSyntax},
		{"unreadable bash -c naming a protected path", bash(`bash -c "rm -rf $X/migrations"`), protect("migrations"), RuleShellSyntax},
		{"shell command not text", call("Bash", map[string]any{"command": 3}), nil, RuleInput},
		{"shell command missing", call("Bash", map[string]any{}), nil, RuleInput},
		{"shell command blank", bash("  "), nil, RuleInput},
		{"edit without a path", call("Edit", map[string]any{"old_string": "a"}), nil, RuleInput},
		{"patch that does not read", call("apply_patch", map[string]any{"input": "rm -rf /"}), nil, RuleInput},
		{"patch with an indented header", call("apply_patch", map[string]any{"input": "*** Begin Patch\n *** Delete File: main.go\n*** End Patch"}), nil, RuleInput},
		{"no project root", bash("ls"), func(p *Policy) { p.ProjectRoot = "" }, RuleInput},
		{"no home", bash("ls"), func(p *Policy) { p.Home = "" }, RuleInput},
		{"question a tool cannot answer", call("AskUserQuestion", question("Go?", "Yes")), func(p *Policy) { p.AnswersQuestions = false }, RuleQuestion},
		{"plan a tool cannot answer", call("ExitPlanMode", map[string]any{"plan": "x"}), func(p *Policy) { p.AnswersQuestions = false }, RuleQuestion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := testPolicy()
			if tc.mutate != nil {
				tc.mutate(&p)
			}
			wantDecision(t, Decide(tc.req, p), tc.rule)
		})
	}
}

func inHome(r Request) Request {
	return inFolder(r, testHome)
}

func inFolder(r Request, cwd string) Request {
	r.Cwd = cwd
	return r
}

func protect(paths ...string) func(*Policy) {
	return func(p *Policy) {
		p.Protected = append(p.Protected, spec.ProtectGroup{Paths: paths, Decision: spec.ProtectAsk})
	}
}

// Calls that name no protected path pass in a project that has some.
func TestDecide_ProtectedPathsLetOtherCallsPass(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	protect("migrations", "db/schema.sql")(&p)
	for _, r := range []Request{
		bash("go test ./..."),
		bash("rm -rf build && git push"),
		bash("cat migrationsx/a"),
		bash("git commit -m 'update the docs'"),
		call("Read", map[string]any{"file_path": testRoot + "/migrations/1.sql"}),
		call("Grep", map[string]any{"pattern": "x", "path": "migrations"}),
		call("Edit", map[string]any{"file_path": testRoot + "/db/other.sql"}),
		call("mcp__x__y", map[string]any{"body": "see the docs folder"}),
		call("WebSearch", map[string]any{"query": "unix / root folder"}),
		call("Task", map[string]any{"prompt": "Compare a / b and report."}),
		call("Agent", map[string]any{"prompt": "Summarize the repo at ."}),
		call("mcp__x__y", map[string]any{"q": "see /var for logs"}),
	} {
		wantDecision(t, Decide(r, p), "")
	}
}

// This repository's own setup: two protected paths, synced into the
// tool settings as Edit ask rules. A shell call asks only when it names
// one of them, a path under one, or a folder inside the project that
// holds one.
func TestDecide_FileRulesAskOnlyForTheNamedPath(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Edit(/ui/embedded/**)", "Edit(/docs/schemas/config.schema.json)"}
	protect("ui/embedded/**", "docs/schemas/config.schema.json")(&p)
	only := func(mutate func(*Policy)) Policy {
		q := testPolicy()
		mutate(&q)
		return q
	}
	policies := map[string]Policy{
		"both":       p,
		"rules":      only(func(q *Policy) { q.AlwaysAsk = p.AlwaysAsk }),
		"protection": only(func(q *Policy) { q.Protected = p.Protected }),
	}
	for name, policy := range policies {
		for _, command := range []string{
			"ls -la",
			"git status",
			"go test ./...",
			"git add . && git commit -m x",
			`S=/tmp/x; mkdir -p "$S"/a`,
			"make ui-build",
			"ls ..",
			"cat ui/other.txt",
		} {
			if got := Decide(bash(command), policy); got.Outcome != Approved {
				t.Errorf("%s: %s = %+v, want approved", name, command, got)
			}
		}
		for _, command := range []string{
			"cat ui/embedded/index.html",
			"rm -rf ui/embedded",
			"rm -rf ui",
			"sed -i '' s/a/b/ docs/schemas/config.schema.json",
			"cd ui && rm -rf embedded",
			`D=ui/embedded; rm -rf "$D"`,
			"rm -rf ./UI/Embedded/",
			"rm -rf " + testRoot + "/ui/embedded",
			"cat 'docs/schemas/config.schema.json'",
			"git -C ui rm -r embedded",
			"bash -c 'rm -rf ui'",
			`echo "$(cat docs/schemas/config.schema.json)"`,
			"rm -rf ui/emb*",
			"rm -rf ui/*",
			"rm -rf */embedded",
			"sed -i s/a/b/ docs/schemas/*.json",
		} {
			if got := Decide(bash(command), policy); got.Outcome != Asked {
				t.Errorf("%s: %s = %+v, want asked", name, command, got)
			}
		}
	}
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x"}), policies["rules"]), "")
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": "src"}), policies["rules"]), "")
	// Edit rules leave searches alone; a Read rule asks for a search of a
	// folder that holds its path.
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": "ui"}), policies["rules"]), "")
	reads := testPolicy()
	reads.AlwaysAsk = []string{"Read(/ui/embedded/**)"}
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": "ui"}), reads), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "glob": "ui/embedded/*.js"}), reads), RuleAlwaysAsk)

	// A rule's own folder outside the project counts; home and the disk
	// root do not.
	home := testPolicy()
	home.AlwaysAsk = []string{"Read(~/.ssh/**)", "Edit(//etc/app/**)"}
	for _, command := range []string{"rm -rf ~/.ssh", "rm -rf ~/.ssh/", "rm -rf /etc/app", "cat ~/.ssh/id_rsa"} {
		wantDecision(t, Decide(bash(command), home), RuleAlwaysAsk)
	}
	for _, command := range []string{"ls ~", "ls /", "ls /etc/other"} {
		wantDecision(t, Decide(bash(command), home), "")
	}
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": "~/.ssh"}), home), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Glob", map[string]any{"pattern": "~/.ssh/*"}), home), RuleAlwaysAsk)
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestResolveLinks_LoopEndsOutsideEveryProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	mustSymlink(t, b, a)
	mustSymlink(t, a, b)
	if got := ResolveLinks(filepath.Join(a, "x")); got != string(filepath.Separator) {
		t.Fatalf("ResolveLinks(loop) = %q, want the root", got)
	}
}

// A relative target of a dangling link is read from where the link
// really is, not from the path that led to it.
func TestResolveLinks_DanglingLinkBehindALinkedFolder(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, elsewhere := filepath.Join(dir, "project"), filepath.Join(dir, "elsewhere")
	if err := os.MkdirAll(filepath.Join(elsewhere, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, filepath.Join(elsewhere, "sub"), filepath.Join(project, "link"))
	mustSymlink(t, filepath.Join("..", "x"), filepath.Join(elsewhere, "sub", "dangling"))
	if got, want := ResolveLinks(filepath.Join(project, "link", "dangling")), filepath.Join(elsewhere, "x"); got != want {
		t.Fatalf("ResolveLinks = %q, want %q", got, want)
	}
}

func TestParseShell_Words(t *testing.T) {
	t.Parallel()
	commands, err := parseShell(`FOO='a b' go test "./..." -run 'Test X' 2>&1 | tee out\ log.txt`)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 {
		t.Fatalf("got %d commands, want 2", len(commands))
	}
	var words []string
	for _, w := range commands[0].words {
		words = append(words, w.text)
	}
	if got := strings.Join(words, "|"); got != "go|test|./...|-run|Test X" {
		t.Fatalf("words = %q", got)
	}
	if len(commands[0].assigns) != 1 || commands[0].assigns[0].text != "FOO=a b" {
		t.Fatalf("assigns = %+v", commands[0].assigns)
	}
	if len(commands[0].redirects) != 1 || !commands[0].redirects[0].dup {
		t.Fatalf("redirects = %+v", commands[0].redirects)
	}
	if commands[0].sep != sepPipe || commands[1].words[1].text != "out log.txt" {
		t.Fatalf("second command = %+v", commands[1])
	}
}

func TestDecide_AlwaysAskPatternsOnlyAdd(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Bash(make deploy*)", "Edit(/docs/**)"}
	wantDecision(t, Decide(bash("make deploy-staging"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash("go test ./... && make deploy"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Edit", map[string]any{"file_path": testRoot + "/docs/a.md"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Edit", map[string]any{"file_path": testRoot + "/src/a.go"}), p), "")
	p.AlwaysAsk = []string{"Bash(make deploy*)"}
	wantDecision(t, Decide(bash("make test"), p), "")

	p.AlwaysAsk = []string{"Bash(rm *"}
	wantDecision(t, Decide(bash("ls"), p), RuleAlwaysAsk)

	// The person's own ask rules, as Claude Code reads them: a Bash
	// prefix rule matches any subcommand, a Read rule matches paths
	// gitignore style, and a tool name alone matches every call.
	p.AlwaysAsk = []string{"Bash(echo askrule*)", "Bash(npm run build:*)", "Read(./secrets/**)", "Write"}
	wantDecision(t, Decide(bash("echo askrule one"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash("go vet ./... && echo askrule"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash("FOO_UPDATE=1 npm run build --watch"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Read", map[string]any{"file_path": testRoot + "/secrets/a.txt"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Write", map[string]any{"file_path": testRoot + "/a.txt"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash("ls other"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Read", map[string]any{"file_path": testRoot + "/docs/a.txt"}), p), "")

	p.AlwaysAsk = []string{"Bash(nothing-matches)"}
	wantDecision(t, Decide(bash("git push"), p), "")
	wantDecision(t, Decide(call("Bash", map[string]any{"cmd": []any{"ls"}}), p), "")
	wantDecision(t, Decide(bash("env FOO=1 timeout 5 bash -c 'git status'"), p), "")

	p.AlwaysAsk = []string{"WebFetch(domain:evil.com)", "Agent(Explore)", "Skill(deploy)"}
	wantDecision(t, Decide(call("WebFetch", map[string]any{"url": "https://notevil.com"}), p), "")
	wantDecision(t, Decide(call("Agent", map[string]any{"subagent_type": "Plan", "prompt": "x"}), p), "")
	wantDecision(t, Decide(call("Skill", map[string]any{"skill": "deployer"}), p), "")
	wantDecision(t, Decide(call("Agent", map[string]any{"prompt": "x"}), p), "")
	wantDecision(t, Decide(call("mcp__jira__get_task_users", map[string]any{}), p), "")

	// A rule of more than one word asks for a variable or a $(...) the
	// matcher cannot read, inside bash -c as outside it.
	p.AlwaysAsk = []string{"Bash(git push*)"}
	wantDecision(t, Decide(bash(`echo $HOME`), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash(`bash -c 'echo $HOME'`), p), RuleAlwaysAsk)
	for _, command := range []string{`sh -c 'ls *.go'`, "sudo apt install jq", "env FOO=1 make test", "timeout 5 go test ./...", "bash -c 'make test'"} {
		if got := Decide(bash(command), p); got.Outcome != Approved {
			t.Errorf("%s: got %+v, want approved", command, got)
		}
	}
}

func TestDecide_AskRulesCoverEveryEditAndReadTool(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Write(/src/**)", "Read(/notes/**)"}
	wantDecision(t, Decide(call("Write", map[string]any{"file_path": testRoot + "/src/a.go"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Edit", map[string]any{"file_path": testRoot + "/src/a.go"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("MultiEdit", map[string]any{"file_path": "src/b.go"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": testRoot + "/notes"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Glob", map[string]any{"pattern": "notes/**/*.md"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Glob", map[string]any{"pattern": testRoot + "/notes/*.md"}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Glob", map[string]any{"pattern": "src/**/*.go"}), p), "")
	wantDecision(t, Decide(call("Read", map[string]any{"file_path": testRoot + "/notes/a.md"}), p), RuleAlwaysAsk)
	patch := "*** Begin Patch\n*** Update File: src/c.go\n@@\n-a\n+b\n*** End Patch\n"
	wantDecision(t, Decide(call("apply_patch", map[string]any{"command": patch}), p), RuleAlwaysAsk)
	wantDecision(t, Decide(call("Write", map[string]any{"file_path": testRoot + "/docs/a.md"}), p), "")
	wantDecision(t, Decide(call("Read", map[string]any{"file_path": testRoot + "/docs/a.md"}), p), "")
	// A search asks only when its folder holds the rule's path.
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": testRoot + "/docs"}), p), "")
	p.AlwaysAsk = []string{"Write(/src/**)"}
	wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": testRoot + "/docs"}), p), "")
}

func TestDecide_AskRulesMatchFromEveryRuleRoot(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Edit(/src/**)", "Edit(src/gen/**)"}
	edit := Request{Call: "Edit", Input: map[string]any{"file_path": testRoot + "/pkg/src/a.go"}, Cwd: testRoot + "/pkg"}
	wantDecision(t, Decide(edit, p), "")
	p.RuleRoots = []string{testRoot + "/pkg"}
	wantDecision(t, Decide(edit, p), RuleAlwaysAsk)
	gen := Request{Call: "Edit", Input: map[string]any{"file_path": testRoot + "/pkg/src/gen/a.go"}, Cwd: testRoot + "/pkg"}
	wantDecision(t, Decide(gen, p), RuleAlwaysAsk)
}

func TestDecide_SettingsProtectedPaths(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Protected = []spec.ProtectGroup{{Paths: []string{"migrations/**", "go.sum"}, Decision: spec.ProtectAsk}}
	wantDecision(t, Decide(call("Edit", map[string]any{"file_path": testRoot + "/migrations/001.sql"}), p), RuleProtectedPath)
	wantDecision(t, Decide(call("Edit", map[string]any{"file_path": testRoot + "/GO.SUM"}), p), RuleProtectedPath)
	wantDecision(t, Decide(bash("cat go.sum"), p), RuleProtectedPath)
	wantDecision(t, Decide(call("Edit", map[string]any{"file_path": testRoot + "/main.go"}), p), "")
}

func TestDecide_ShellWritesIntoProtectedPathAsk(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.Protected = []spec.ProtectGroup{{Paths: []string{"generated"}, Decision: spec.ProtectDeny}}
	for _, command := range []string{
		"go test -coverprofile generated/c.out ./...",
		"go test -coverprofile=generated/c.out ./...",
		"go test -coverprofile ./generated/c.out ./...",
		"go test -coverprofile " + testRoot + "/generated/c.out ./...",
		"go test -coverprofile 'generated/c.out' ./...",
		"go test -coverprofile \"generated\"/c.out ./...",
		"go test -coverprofile Generated/c.out ./...",
		"go test -coverprofile docs/../generated/c.out ./...",
		"echo x > generated/a.txt",
		"echo x >> generated/a.txt",
		"echo x 2> generated/a.txt",
		"echo x | tee generated/a.txt",
		"cp main.go generated/a.go",
		"mv main.go generated/",
		"sed -i '' 's/a/b/' generated/a.txt",
		"dd if=main.go of=generated/a.txt",
		"cat <<EOF > generated/a.txt\nx\nEOF",
		"echo x > $(echo generated)/a.txt",
		"cd generated && echo x > a.txt",
		"cd docs && go test -coverprofile ../generated/c.out ./...",
		"ln -s generated out",
		"touch generated",
		"rm -r generated",
	} {
		t.Run(command, func(t *testing.T) {
			if got := Decide(bash(command), p); got.Outcome != Asked {
				t.Fatalf("got %+v, want asked", got)
			}
		})
	}
	wantDecision(t, Decide(bash("go test -coverprofile cover.out ./..."), p), "")
	wantDecision(t, Decide(bash("go test -coverprofile generatedx/c.out ./..."), p), "")
}

func TestDecide_ShellWriteThroughLinkIntoProtectedPathAsks(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "generated"), filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	p := testPolicy()
	p.ProjectRoot = root
	p.Resolve = ResolveLinks
	p.Protected = []spec.ProtectGroup{{Paths: []string{"generated"}, Decision: spec.ProtectDeny}}
	r := bash("go test -coverprofile out/c.out ./...")
	r.Cwd = root
	wantDecision(t, Decide(r, p), RuleProtectedPath)
}

// A link to a file rule's folder names that folder.
func TestDecide_LinkToARuleFolderAsks(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "secrets", "k"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, filepath.Join(root, "secrets"), filepath.Join(root, "link"))
	p := testPolicy()
	p.ProjectRoot = root
	p.Resolve = ResolveLinks
	p.AlwaysAsk = []string{"Read(./secrets/**)"}
	for _, r := range []Request{bash("rm -rf link/"), bash("grep -r KEY link"), call("Grep", map[string]any{"pattern": "KEY", "path": "link"})} {
		r.Cwd = root
		wantDecision(t, Decide(r, p), RuleAlwaysAsk)
	}
}

// Each source of an ask names its own rule, so the log and the Companion
// can point at the place that holds it. The person's list comes first.
func TestDecide_ToolAskRulesNameTheirSource(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	edit := call("Edit", map[string]any{"file_path": testRoot + "/migrations/1.sql"})
	for _, tc := range []struct {
		name   string
		req    Request
		mutate func(*Policy)
		rule   string
	}{
		{"tool ask rule alone", bash("go test ./..."), func(p *Policy) { p.ToolAsk = []string{"Bash(go test*)"} }, RuleToolSettings},
		{"tool ask rule on a question", call("AskUserQuestion", question("Go?", "Yes")), func(p *Policy) { p.ToolAsk = []string{"AskUserQuestion"} }, RuleToolSettings},
		{"tool ask rule on an mcp call", call("mcp__github__create_issue", map[string]any{}), func(p *Policy) { p.ToolAsk = []string{"mcp__github"} }, RuleToolSettings},
		{"tool ask rule with an unread pattern", call("WebFetch", map[string]any{"url": "https://ok.com"}), func(p *Policy) { p.ToolAsk = []string{"WebFetch(something new)"} }, RuleToolSettings},
		{"tool edit rule on an unprotected path", call("Edit", map[string]any{"file_path": testRoot + "/docs/a.md"}), func(p *Policy) { p.ToolAsk = []string{"Edit(/docs/**)"} }, RuleToolSettings},
		{"synced edit rule of a protected path", edit, func(p *Policy) { protect("migrations")(p); p.ToolAsk = []string{"Edit(/migrations/**)"} }, RuleProtectedPath},
		{"synced edit rule of a protected path, shell call", bash("cat migrations/001_init.sql"), func(p *Policy) { protect("migrations")(p); p.ToolAsk = []string{"Edit(/migrations/**)"} }, RuleProtectedPath},
		{"protected path alone", edit, protect("migrations"), RuleProtectedPath},
		{"both lists", bash("git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"}; p.ToolAsk = []string{"Bash(git push*)"} }, RuleAlwaysAsk},
		{"both lists and a protected path", edit, func(p *Policy) {
			protect("migrations")(p)
			p.AlwaysAsk = []string{"Edit(/migrations/**)"}
			p.ToolAsk = []string{"Edit(/migrations/**)"}
		}, RuleAlwaysAsk},
		{"tool edit rule reaches a shell command", bash("rm docs/a.md"), func(p *Policy) { p.ToolAsk = []string{"Edit(/docs/**)"} }, RuleToolSettings},
		{"tool read rule reaches a shell command", bash("cat docs/a.md"), func(p *Policy) { p.ToolAsk = []string{"Read(/docs/**)"} }, RuleToolSettings},
		{"tool edit rule reaches a folder that holds the path", bash("rm -rf docs"), func(p *Policy) { p.ToolAsk = []string{"Edit(/docs/**)"} }, RuleToolSettings},
		{"tool edit rule reaches another tool's path", call("mcp__fs__write", map[string]any{"path": testRoot + "/docs/a.md"}), func(p *Policy) { p.ToolAsk = []string{"Edit(/docs/**)"} }, RuleToolSettings},
		{"tool bash rule inside deeply nested commands", bash("eval eval eval eval eval eval git push"), func(p *Policy) { p.ToolAsk = []string{"Bash(git push*)"} }, RuleToolSettings},
		{"person's list with an unrelated tool rule", bash("git push"), func(p *Policy) { p.AlwaysAsk = []string{"Bash(git push*)"}; p.ToolAsk = []string{"Bash(rm:*)"} }, RuleAlwaysAsk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := testPolicy()
			tc.mutate(&p)
			wantDecision(t, Decide(tc.req, p), tc.rule)
		})
	}
}

func TestAskRuleForms_KeepTheToolAndPattern(t *testing.T) {
	for _, tc := range []struct {
		rule, tool, pattern string
		bash                bool
	}{
		{rule: "Bash", tool: "Bash", bash: true},
		{rule: "Bash()", tool: "Bash", bash: true},
		{rule: " Bash( x ) ", tool: "Bash", pattern: " x ", bash: true},
		{rule: "Bash(x", tool: "Bash", pattern: "x", bash: true},
		{rule: "mcp__a__b", tool: "mcp__a__b"},
	} {
		if tool, pattern, bash := ruleTool(tc.rule), rulePattern(tc.rule), isBashRule(tc.rule); tool != tc.tool || pattern != tc.pattern || bash != tc.bash {
			t.Errorf("%q names %q with pattern %q and Bash %t, want %q, %q, %t", tc.rule, tool, pattern, bash, tc.tool, tc.pattern, tc.bash)
		}
	}
}
