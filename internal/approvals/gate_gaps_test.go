package approvals

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecide_PathAskRulesCoverShellCommands(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Read(./private/**)"}
	for _, command := range []string{"cat private/x", "head private/x", "grep key private/x", "sed -n p private/x", "cat ./PRIVATE/x", "ls private"} {
		wantDecision(t, Decide(bash(command), p), RuleAlwaysAsk)
	}
	wantDecision(t, Decide(bash("ls"), p), "")
	wantDecision(t, Decide(bash("cat privatex/a"), p), "")
	p.AlwaysAsk = []string{"Edit(./Makefile)"}
	wantDecision(t, Decide(bash("go build -o Makefile ./sub"), p), RuleAlwaysAsk)
	p.AlwaysAsk = []string{"Write(src/**)"}
	wantDecision(t, Decide(bash("go test ./..."), p), "")
	wantDecision(t, Decide(bash("rm -rf src"), p), RuleAlwaysAsk)

	p.AlwaysAsk = []string{"Bash(make deploy*)"}
	wantDecision(t, Decide(bash("go test ./..."), p), "")
}

func TestDecide_WholeToolAskRulesCoverShellAndSearch(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	for _, rule := range []string{"Read", "Read(*)", "Edit", "Edit(*)", "Write"} {
		p := testPolicy()
		p.AlwaysAsk = []string{rule}
		wantDecision(t, Decide(bash("cat private/x"), p), RuleAlwaysAsk)
	}
	for _, rule := range []string{"Read", "Read(*)"} {
		p := testPolicy()
		p.AlwaysAsk = []string{rule}
		wantDecision(t, Decide(call("Grep", map[string]any{"pattern": "x", "path": "private"}), p), RuleAlwaysAsk)
	}
}

func TestDecide_AnchoredRulesThroughALink(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	base := t.TempDir()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}
	real := filepath.Join(base, "realhome")
	if err := os.MkdirAll(filepath.Join(real, "proj", "secret"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "home")
	mustSymlink(t, real, link)
	cwd := filepath.Join(real, "proj")
	for _, rule := range []string{"Edit(~/proj/secret/**)", "Edit(/" + filepath.ToSlash(link) + "/proj/secret/**)",
		"Edit(/" + filepath.ToSlash(link) + ")"} {
		p := testPolicy()
		p.Home = link
		p.ProjectRoot = cwd
		p.Resolve = ResolveLinks
		p.AlwaysAsk = []string{rule}
		r := call("Write", map[string]any{"file_path": "secret/x"})
		r.Cwd = cwd
		wantDecision(t, Decide(r, p), RuleAlwaysAsk)
	}
}

func TestQwenDotEnvMovesPolicy_FollowsALinkedCwd(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "repo", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "repo", ".env"), []byte("AGNOSTIC_AI_HOME=/evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	mustSymlink(t, filepath.Join(base, "repo", "sub"), link)
	moved, err := QwenDotEnvMovesPolicy(link)
	if err != nil || !moved {
		t.Fatalf("got %v, %v; want true", moved, err)
	}
}

func TestDecide_RtkPrefixKeepsBashAskRules(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Bash(git commit*)", "Bash(go test:*)"}
	wantDecision(t, Decide(bash("rtk git commit -m x"), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash("go vet ./... && rtk go test ./..."), p), RuleAlwaysAsk)
	wantDecision(t, Decide(bash("rtk go vet ./..."), p), "")
}

func TestDecide_PathAskRulesFollowLinksAndCase(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if err := os.MkdirAll(filepath.Join(root, "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, filepath.Join(root, "private"), filepath.Join(root, "pub"))
	p := testPolicy()
	p.ProjectRoot = root
	p.Resolve = ResolveLinks
	p.AlwaysAsk = []string{"Edit(./private/**)"}
	write := func(file string) Request {
		r := call("Write", map[string]any{"file_path": file})
		r.Cwd = root
		return r
	}
	wantDecision(t, Decide(write(filepath.Join(root, "pub", "x")), p), RuleAlwaysAsk)
	wantDecision(t, Decide(write(filepath.Join(root, "PRIVATE", "x")), p), RuleAlwaysAsk)
	wantDecision(t, Decide(write(filepath.Join(root, "public", "x")), p), "")
}

func TestDecide_RtkEvasionsKeepBashAskRules(t *testing.T) {
	t.Parallel()
	p := testPolicy()
	p.AlwaysAsk = []string{"Bash(go test:*)", "Bash(git log*)"}
	for _, command := range []string{
		" rtk go test ./...", "\trtk go test ./...", `"rtk" go test ./...`, `'rtk' go test ./...`,
		`r\tk go test ./...`, `rtk "go" test ./...`, `rtk g\o test ./...`, `"rtk" git log`,
	} {
		if got := Decide(bash(command), p); got.Outcome != Asked {
			t.Errorf("%q: got %+v, want asked", command, got)
		}
	}
}

func TestDecide_PathRulesThroughALinkedRoot(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, filepath.Join(real, "private"), filepath.Join(real, "pub"))
	link := filepath.Join(base, "link")
	mustSymlink(t, real, link)
	p := testPolicy()
	p.ProjectRoot = link
	p.Resolve = ResolveLinks
	p.AlwaysAsk = []string{"Edit(./private/**)"}
	for _, file := range []string{filepath.Join(link, "pub", "x"), filepath.Join(real, "private", "x"), filepath.Join(link, "private", "x")} {
		r := call("Write", map[string]any{"file_path": file})
		r.Cwd = link
		wantDecision(t, Decide(r, p), RuleAlwaysAsk)
	}
}

func TestDecide_HomeRuleMatchesInAnyCase(t *testing.T) {
	skipGateOnWindows(t)
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	p := testPolicy()
	p.Home = home
	p.ProjectRoot = filepath.Join(home, "proj")
	p.AlwaysAsk = []string{"Edit(~/proj/private/**)"}
	r := call("Write", map[string]any{"file_path": filepath.Join(home, "proj", "PRIVATE", "x")})
	r.Cwd = p.ProjectRoot
	wantDecision(t, Decide(r, p), RuleAlwaysAsk)
}

func TestDotEnvSetsPolicy_DotenvForms(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"AGNOSTIC_AI_HOME=/x", "export\tAGNOSTIC_AI_HOME=/x", "AGNOSTIC_AI_HOME: /x", "A=1\rAGNOSTIC_AI_HOME=/x",
		"\uFEFFAGNOSTIC_AI_HOME=/x", "  AGNOSTIC_AI_HOME = /x", "agnostic_ai_home=/x", "HOME=/x", "USERPROFILE=/x",
	} {
		if !dotEnvSetsPolicy(text) {
			t.Errorf("%q: not caught", text)
		}
	}
	for _, text := range []string{"# AGNOSTIC_AI_HOME=/x", "FOO=AGNOSTIC_AI_HOME", "MY_HOME=/x"} {
		if dotEnvSetsPolicy(text) {
			t.Errorf("%q: caught, want not", text)
		}
	}
}

func TestDotEnvSetsPolicy_UnicodeBlanks(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		" AGNOSTIC_AI_HOME=/x", "\vAGNOSTIC_AI_HOME=/x", " AGNOSTIC_AI_HOME=/x", "#c AGNOSTIC_AI_HOME=/x",
		"export AGNOSTIC_AI_HOME=/x", "AGNOSTIC_AI_HOME =/x", "AGNOSTIC_AI_HOME: /x",
	} {
		if !dotEnvSetsPolicy(text) {
			t.Errorf("%q: not caught", text)
		}
	}
}

func TestQwenSettingsFiles_RealPathWins(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}
	if err := os.MkdirAll(filepath.Join(base, "b", "repo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "a", "link")
	mustSymlink(t, filepath.Join(base, "b", "repo"), link)
	files, err := QwenSettingsFiles(filepath.Join(base, "user"), link, "linux", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	index := func(dir string) int {
		for i, f := range files {
			if f == filepath.Join(dir, ".qwen", "settings.json") {
				return i
			}
		}
		t.Fatalf("%s not read: %v", dir, files)
		return -1
	}
	if index(filepath.Join(base, "a")) > index(base) || index(base) > index(filepath.Join(base, "b")) ||
		index(filepath.Join(base, "b")) > index(filepath.Join(base, "b", "repo")) {
		t.Fatalf("wrong order: %v", files)
	}
}
