//go:build unix

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// rawControl returns the first character of s a terminal would act on:
// below 0x20 other than a line break, DEL, or a C1 control.
func rawControl(s string) (rune, bool) {
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f, r == 0x2028, r == 0x2029, r == 0x202e:
			return r, true
		}
	}
	return 0, false
}

func wantNoRawControl(t *testing.T, what, got string) {
	t.Helper()
	if r, found := rawControl(got); found {
		t.Errorf("%s holds the raw control character U+%04X:\n%q", what, r, got)
	}
}

const hostileName = "a\x1b]0;PWN\x07\x1b[2J\u009b31m"

func TestRawControl_FindsEachKindOfControl(t *testing.T) {
	for _, bad := range []string{"\x1b[2J", "\x07", "a\rb", "\x7f", "\u009b31m", "\u0085"} {
		if _, found := rawControl(bad); !found {
			t.Errorf("rawControl(%q) found nothing", bad)
		}
	}
	if _, found := rawControl("line one\nline\ttwo \"\\x1b\" é"); found {
		t.Error("rawControl flags plain text")
	}
	if !utf8.ValidString(hostileName) {
		t.Fatal("the fixture name is not text")
	}
}

func TestPacksAdd_AnUnreadableFileNameIsQuotedInTheCopyError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	root := testutil.TempCwd(t)
	pack := filepath.Join(root, "shared")
	writeFile(t, filepath.Join(pack, "rules", "x.md"), "---\nname: x\n---\nv1")
	hidden := filepath.Join(pack, "rules", hostileName)
	writeFile(t, hidden, "x")
	if err := os.Chmod(hidden, 0); err != nil {
		t.Skipf("no file modes here: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o644) })

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, pack, "", &out)

	if err == nil {
		t.Fatal("an unreadable file did not stop the copy")
	}
	wantNoRawControl(t, "the copy error", err.Error()+out.String())
	if !strings.Contains(err.Error(), `\x1b`) || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("err = %q, want the quoted name and the cause", err)
	}
	if strings.Count(err.Error(), "PWN") != 1 {
		t.Errorf("err = %q, want the name once", err)
	}
}

func TestPacksAdd_AnUnreadableFolderNameIsQuotedInTheCopyError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder of mode 000")
	}
	root := testutil.TempCwd(t)
	pack := filepath.Join(root, "shared")
	writeFile(t, filepath.Join(pack, "rules", "x.md"), "---\nname: x\n---\nv1")
	hidden := filepath.Join(pack, hostileName)
	writeFile(t, filepath.Join(hidden, "y.md"), "x")
	if err := os.Chmod(hidden, 0); err != nil {
		t.Skipf("no file modes here: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, pack, "", &out)

	if err == nil {
		t.Fatal("an unreadable folder did not stop the copy")
	}
	wantNoRawControl(t, "the copy error", err.Error()+out.String())
}

func TestPacksAdd_ALinkNamedWithControlsIsQuotedWhenItLeavesThePack(t *testing.T) {
	root := testutil.TempCwd(t)
	pack := filepath.Join(root, "shared")
	writeFile(t, filepath.Join(pack, "rules", "x.md"), "---\nname: x\n---\nv1")
	writeFile(t, filepath.Join(root, "outside.md"), "x")
	if err := os.Symlink(filepath.Join(root, "outside.md"), filepath.Join(pack, "rules", hostileName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, pack, "", &out)

	if err == nil {
		t.Fatal("a link out of the pack was copied")
	}
	wantNoRawControl(t, "the link refusal", err.Error()+out.String())
}

func TestSync_ASkillFolderNamedWithControlsPrintsNoRawControl(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, "shared", "skills", hostileName, "SKILL.md"), "---\ndescription: d\n---\nbody\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}

	for _, args := range [][]string{{"sync"}, {"sync"}, {"sync", "--dry-run"}, {"sync", "--verbose"}, {"sync", "--check"}} {
		out, _ := runCLI(t, args...)
		wantNoRawControl(t, strings.Join(args, " ")+" output", out)
	}
}

func TestSync_ATargetThatRefusesAPackSkillNamesItQuoted(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - zed\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, "shared", "skills", hostileName, "SKILL.md"), "---\ndescription: d\n---\nbody\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}

	out, err := runCLI(t, "sync")

	if err == nil {
		t.Fatalf("zed took the skill name:\n%s", out)
	}
	wantNoRawControl(t, "the refusal", out+err.Error())
}

func TestPacksCheck_AFileNameWithControlsIsQuotedInTheRefusal(t *testing.T) {
	makePackCheckFixture(t)
	pipe := filepath.Join("pack", "skills", "guide", hostileName)
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}

	out, err := runCLI(t, "packs", "check", "pack")

	if err == nil {
		t.Fatalf("a FIFO in the pack did not stop the check:\n%s", out)
	}
	wantNoRawControl(t, "the check refusal", out+err.Error())
}

func TestSyncCheck_AMissingFileNamedWithControlsPrintsNoRawControl(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, "shared", "skills", hostileName, "SKILL.md"), "---\ndescription: d\n---\nbody\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}

	out, err := runCLI(t, "sync", "--check")

	if err == nil || !strings.Contains(out, "PWN") {
		t.Fatalf("sync --check did not list the missing file: %v\n%q", err, out)
	}
	wantNoRawControl(t, "sync --check output", out)
}
