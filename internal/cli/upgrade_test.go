package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

func TestDetectInstallMethod_Homebrew(t *testing.T) {
	cases := []string{
		"/opt/homebrew/bin/agnostic-ai",
		"/opt/homebrew/Caskroom/agnostic-ai/0.22.0/agnostic-ai",
		"/usr/local/Cellar/agnostic-ai/0.22.0/bin/agnostic-ai",
		"/home/linuxbrew/.linuxbrew/bin/agnostic-ai",
	}
	for _, p := range cases {
		if got := detectInstallMethod(p); got != installHomebrew {
			t.Errorf("detectInstallMethod(%q) = %v, want homebrew", p, got)
		}
	}
}

func TestDetectInstallMethod_GoInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("path semantics differ on windows")
	}
	tmp := t.TempDir()
	gobin := filepath.Join(tmp, "gobin")
	if err := os.MkdirAll(gobin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOBIN", gobin)
	t.Setenv("GOPATH", "")

	exe := filepath.Join(gobin, "agnostic-ai")
	if got := detectInstallMethod(exe); got != installGoInstall {
		t.Errorf("GOBIN install: got %v, want go install", got)
	}

	t.Setenv("GOBIN", "")
	gopath := filepath.Join(tmp, "gopath")
	if err := os.MkdirAll(filepath.Join(gopath, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOPATH", gopath)
	exe2 := filepath.Join(gopath, "bin", "agnostic-ai")
	if got := detectInstallMethod(exe2); got != installGoInstall {
		t.Errorf("GOPATH/bin install: got %v, want go install", got)
	}
}

func TestDetectInstallMethod_WindowsPackageManagers(t *testing.T) {
	cases := map[string]installMethod{
		`C:\Users\me\scoop\shims\agnostic-ai.exe`:                                          installScoop,
		`C:\Users\me\scoop\apps\agnostic-ai\0.45.0\agnostic-ai.exe`:                        installScoop,
		`C:\Users\me\Scoop\Shims\agnostic-ai.exe`:                                          installScoop,
		`C:\Users\me\AppData\Local\Microsoft\WinGet\Links\agnostic-ai.exe`:                 installWinget,
		`C:\Users\me\AppData\Local\Microsoft\WinGet\Packages\Chemaclass.agnostic-ai\x.exe`: installWinget,
		`/usr/local/lib/node_modules/agnostic-ai/bin/agnostic-ai`:                          installNPM,
	}
	for p, want := range cases {
		if got := detectInstallMethod(p); got != want {
			t.Errorf("detectInstallMethod(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestDetectInstallMethod_Binary(t *testing.T) {
	t.Setenv("GOBIN", "")
	t.Setenv("GOPATH", "/nowhere")
	// HOME guarded too: $HOME/go/bin should not match an unrelated path.
	t.Setenv("HOME", "/nowhere")
	if got := detectInstallMethod("/usr/local/bin/agnostic-ai"); got != installBinary {
		t.Errorf("raw binary: got %v, want binary", got)
	}
}

func TestUpgradeCommandFor(t *testing.T) {
	cases := map[installMethod]string{
		installHomebrew:  "brew update && brew upgrade --cask Chemaclass/tap/agnostic-ai",
		installGoInstall: "go install github.com/chemaclass/agnostic-ai/cmd/agnostic-ai@latest",
		installScoop:     "scoop update agnostic-ai",
		installWinget:    "winget upgrade Chemaclass.agnostic-ai",
		installNPM:       "npm install -g agnostic-ai@latest",
		installBinary:    "",
		installUnknown:   "",
	}
	for m, want := range cases {
		if got := upgradeCommandFor(m); got != want {
			t.Errorf("upgradeCommandFor(%v) = %q, want %q", m, got, want)
		}
	}
}

func TestInstallMethodString(t *testing.T) {
	cases := map[installMethod]string{
		installHomebrew:  "homebrew",
		installGoInstall: "go install",
		installScoop:     "scoop",
		installWinget:    "winget",
		installNPM:       "npm",
		installBinary:    "binary",
		installUnknown:   "unknown",
	}
	for m, want := range cases {
		if got := m.String(); got != want {
			t.Errorf("installMethod(%d).String() = %q, want %q", m, got, want)
		}
	}
}

func TestPrintUpgradeInfo_SaysWhyTheLatestReleaseIsUnknown(t *testing.T) {
	var buf bytes.Buffer
	printUpgradeInfo(&buf, upgradeInfo{
		Method:      installBinary,
		Path:        "/usr/local/bin/agnostic-ai",
		Version:     "0.62.0",
		LatestError: fmt.Errorf("%s: %w", companionapp.LatestReleaseURL, companionapp.ErrReleaseRateLimited),
	}, "")

	out := buf.String()
	if !strings.Contains(out, "Latest:") {
		t.Fatalf("output has no Latest line:\n%s", out)
	}
	if !strings.Contains(out, "rate limiting") {
		t.Errorf("output does not name rate limiting:\n%s", out)
	}
}

func TestVersionsEqual(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.22.0", "v0.22.0", true},
		{" 0.22.0 ", "0.22.0", true},
		{"0.22.0", "0.21.0", false},
		{"", "", true},
	}
	for _, c := range cases {
		if got := versionsEqual(c.a, c.b); got != c.want {
			t.Errorf("versionsEqual(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

// TestOtherInstancesOnPATH_OnlyReportsEarlierCopies pins what a shadow
// is. A copy that sits AFTER the running binary on PATH never wins a
// lookup, so it shadows nothing and must not be reported.
//
// This used to report every other copy regardless of order, which told
// a Homebrew user on a healthy install to delete a stale ~/.local/bin
// file "so agnostic-ai --version resolves to the upgraded binary" when
// it already did. The advice was to remove a file that changed nothing.
func TestOtherInstancesOnPATH_OnlyReportsEarlierCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH separator + exe extension differ on windows")
	}
	tmp := t.TempDir()
	dirA := filepath.Join(tmp, "a")
	dirB := filepath.Join(tmp, "b")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	inA := filepath.Join(dirA, "agnostic-ai")
	inB := filepath.Join(dirB, "agnostic-ai")
	if err := os.WriteFile(inA, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inB, []byte("y"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dirA+string(os.PathListSeparator)+dirB)

	t.Run("a copy earlier on PATH is a shadow", func(t *testing.T) {
		got := otherInstancesOnPATH(inB)
		if len(got) != 1 || got[0] != inA {
			t.Errorf("shadows = %v, want [%s]", got, inA)
		}
	})

	t.Run("a copy later on PATH is not", func(t *testing.T) {
		if got := otherInstancesOnPATH(inA); len(got) != 0 {
			t.Errorf("shadows = %v, want none: %s wins the lookup already", got, inA)
		}
	})
}

// TestOtherInstancesOnPATH_SelfOffPATH covers the case where the
// running binary is not on PATH at all. Then whatever is on PATH does
// win the lookup, so it is a genuine shadow.
func TestOtherInstancesOnPATH_SelfOffPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH semantics differ on windows")
	}
	tmp := t.TempDir()
	onPath := filepath.Join(tmp, "agnostic-ai")
	if err := os.WriteFile(onPath, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "agnostic-ai")
	if err := os.WriteFile(elsewhere, []byte("y"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tmp)
	got := otherInstancesOnPATH(elsewhere)
	if len(got) != 1 || got[0] != onPath {
		t.Errorf("shadows = %v, want [%s]", got, onPath)
	}
}

func TestOtherInstancesOnPATH_NoShadow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH semantics differ on windows")
	}
	tmp := t.TempDir()
	self := filepath.Join(tmp, "agnostic-ai")
	if err := os.WriteFile(self, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tmp)
	if got := otherInstancesOnPATH(self); len(got) != 0 {
		t.Errorf("expected no shadows, got %v", got)
	}
}

// npm puts a link to a script on PATH, and the script starts the binary
// from a package of its own. The advice for a shadow is to remove it.
func TestOtherInstancesOnPATH_NPMLauncherCountsAsTheBinaryItStarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("npm writes no agnostic-ai.exe launcher on windows")
	}
	root := t.TempDir()
	in := func(path string) string { return filepath.Join(root, filepath.FromSlash(path)) }
	platform := filepath.ToSlash(filepath.Join(npmPlatformPath()...))
	platformPackage := strings.TrimSuffix(platform, "/"+binaryName)
	const (
		script   = "node_modules/agnostic-ai/bin/agnostic-ai.js"
		shim     = "node_modules/.bin/agnostic-ai"
		global   = "npm/bin/agnostic-ai"
		released = "released/agnostic-ai"
		store    = "work/node_modules/.pnpm/agnostic-ai@1.0.0/"
	)
	globalBinary := "npm/lib/node_modules/agnostic-ai/" + platform
	storeBinary := "work/node_modules/.pnpm/@agnostic-ai+platform@1.0.0/" + platform
	for _, file := range []string{
		"npm/lib/" + script, globalBinary, released,
		"app/" + script, "app/" + platform, "app/node_modules/tool/" + platform,
		"work/packages/shop/" + shim, store + script, storeBinary,
	} {
		if err := os.MkdirAll(filepath.Dir(in(file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(in(file), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		global:        "npm/lib/" + script,
		"app/" + shim: "app/" + script,
		"work/packages/shop/node_modules/agnostic-ai": store + "node_modules/agnostic-ai",
		store + platformPackage:                       "work/node_modules/.pnpm/@agnostic-ai+platform@1.0.0/" + platformPackage,
	} {
		if err := os.MkdirAll(filepath.Dir(in(link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(in(target), in(link)); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		self   string
		onPATH []string
		want   string
		chosen string
	}{
		"global install":                    {self: globalBinary, onPATH: []string{global}},
		"project install":                   {self: "app/" + platform, onPATH: []string{"app/" + shim}},
		"pnpm workspace package":            {self: storeBinary, onPATH: []string{"work/packages/shop/" + shim}},
		"a copy before the launcher":        {self: globalBinary, onPATH: []string{released, global}, want: released},
		"the launcher of another install":   {self: "app/" + platform, onPATH: []string{global}, want: global},
		"another copy in the same project":  {self: "app/node_modules/tool/" + platform, onPATH: []string{"app/" + shim}, want: "app/" + shim},
		"a binary that npm did not install": {self: released, onPATH: []string{global, released}, want: global},
		"a binary chosen for the launcher":  {self: released, onPATH: []string{global}, chosen: released},
		"another binary chosen for it":      {self: globalBinary, onPATH: []string{global}, want: global, chosen: released},
	} {
		t.Run(name, func(t *testing.T) {
			self, err := filepath.EvalSymlinks(in(tc.self))
			if err != nil {
				t.Fatal(err)
			}
			var dirs, want []string
			for _, file := range tc.onPATH {
				dirs = append(dirs, filepath.Dir(in(file)))
			}
			if tc.want != "" {
				want = []string{in(tc.want)}
			}
			t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
			t.Setenv("AGNOSTIC_AI_BINARY", "")
			if tc.chosen != "" {
				t.Setenv("AGNOSTIC_AI_BINARY", in(tc.chosen))
			}
			if got := otherInstancesOnPATH(self); !slices.Equal(got, want) {
				t.Errorf("shadows = %v, want %v", got, want)
			}
		})
	}
}

func TestPrintUpgradeInfo_RendersAllFields(t *testing.T) {
	var buf bytes.Buffer
	printUpgradeInfo(&buf, upgradeInfo{
		Path:    "/opt/homebrew/bin/agnostic-ai",
		Method:  installHomebrew,
		Version: "0.20.0",
		Latest:  "0.22.0",
		Shadows: []string{"/usr/local/bin/agnostic-ai"},
		Notes:   []string{"shadow detected"},
	}, "")
	out := buf.String()
	for _, want := range []string{
		"Install method: homebrew",
		"Binary:         /opt/homebrew/bin/agnostic-ai",
		"Installed:      0.20.0",
		"Latest:         0.22.0",
		"PATH shadows",
		"/usr/local/bin/agnostic-ai",
		"shadow detected",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\nfull:\n%s", want, out)
		}
	}
}

func TestRunUpgrade_CheckOnlyPrintsAndReturns(t *testing.T) {
	var buf bytes.Buffer
	if err := runUpgrade(&buf, true, "0.22.0"); err != nil {
		t.Fatalf("check-only: %v", err)
	}
	if !strings.Contains(buf.String(), "Install method:") {
		t.Errorf("expected install method line, got:\n%s", buf.String())
	}
}

func TestUpgradeCommand_ExecutesAndChecksBothInstallPaths(t *testing.T) {
	for _, method := range []installMethod{installGoInstall, installBinary} {
		for _, tc := range []struct {
			name, command string
			wantRuns      int
		}{
			{"upgrade defaults to run", "upgrade", 1},
			{"update alias defaults to run", "update", 1},
			{"legacy run flag executes", "upgrade --run", 1},
			{"check suppresses update", "upgrade --check", 0},
			{"check overrides run", "update --run --check", 0},
		} {
			t.Run(method.String()+"/"+tc.name, func(t *testing.T) {
				var runs int
				deps := upgradeDeps{
					detect: func(version string) (upgradeInfo, error) {
						if version != "1.0.0" {
							t.Errorf("version = %q, want 1.0.0", version)
						}
						return upgradeInfo{Path: "/tmp/agnostic-ai", Method: method, Version: version, Latest: "2.0.0", Command: upgradeCommandFor(method)}, nil
					},
					run: func(_ io.Writer, command string) error {
						runs++
						if command != upgradeCommandFor(method) {
							t.Errorf("command = %q", command)
						}
						return nil
					},
					install: func(_ io.Writer, path, version, baseURL string, _ *http.Client) error {
						runs++
						if path != "/tmp/agnostic-ai" || version != "2.0.0" || baseURL != releasesBaseURL {
							t.Errorf("install arguments = %q, %q, %q", path, version, baseURL)
						}
						return nil
					},
				}
				root := &cobra.Command{Use: "agnostic-ai", Version: "1.0.0", SilenceUsage: true}
				root.AddCommand(newUpgradeCmdWithDeps(deps))
				root.SetArgs(strings.Fields(tc.command))
				root.SetOut(&bytes.Buffer{})
				if err := root.Execute(); err != nil {
					t.Fatalf("execute %q: %v", tc.command, err)
				}
				if runs != tc.wantRuns {
					t.Errorf("update calls = %d, want %d", runs, tc.wantRuns)
				}
			})
		}
	}
}

func TestUpgradeCommand_CheckHelpNamesOnlineLookup(t *testing.T) {
	cmd := newUpgradeCmdWithDeps(upgradeDeps{})
	usage := cmd.Flags().Lookup("check").Usage
	if !strings.Contains(usage, "looked up online") {
		t.Errorf("--check usage = %q, want it to name the online lookup", usage)
	}
	for _, want := range []string{"looks up the latest release online", "Latest: unknown"} {
		if !strings.Contains(cmd.Long, want) {
			t.Errorf("upgrade help is missing %q:\n%s", want, cmd.Long)
		}
	}
}

func TestHomebrewBinaryOK_MissingPathIsOK(t *testing.T) {
	tmp := t.TempDir()
	missing := filepath.Join(tmp, "agnostic-ai")
	ok, hint := homebrewBinaryOK(missing)
	if !ok || hint != "" {
		t.Errorf("missing path: ok=%v hint=%q, want ok=true hint=\"\"", ok, hint)
	}
}

func TestHomebrewBinaryOK_RegularFileCollides(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "agnostic-ai")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	ok, hint := homebrewBinaryOK(bin)
	if ok {
		t.Fatalf("regular file should not be OK")
	}
	for _, want := range []string{"regular file", "rm " + bin, "brew install --cask"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint missing %q\nfull:\n%s", want, hint)
		}
	}
}

func TestHomebrewBinaryOK_SymlinkIntoCaskroom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows")
	}
	tmp := t.TempDir()
	caskroom := filepath.Join(tmp, "Caskroom", "agnostic-ai", "0.26.0")
	if err := os.MkdirAll(caskroom, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(caskroom, "agnostic-ai")
	if err := os.WriteFile(target, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(tmp, "bin", "agnostic-ai")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, bin); err != nil {
		t.Fatal(err)
	}
	ok, hint := homebrewBinaryOK(bin)
	if !ok {
		t.Errorf("caskroom symlink should be OK, got hint:\n%s", hint)
	}
}

func TestHomebrewBinaryOK_SymlinkOutsideBrew(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows")
	}
	tmp := t.TempDir()
	target := filepath.Join(tmp, "elsewhere", "agnostic-ai")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(tmp, "bin", "agnostic-ai")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, bin); err != nil {
		t.Fatal(err)
	}
	ok, hint := homebrewBinaryOK(bin)
	if ok {
		t.Fatalf("symlink outside brew prefix should not be OK")
	}
	if !strings.Contains(hint, "outside the brew prefix") {
		t.Errorf("hint missing prefix reason:\n%s", hint)
	}
}

func TestHomebrewBinaryOK_DanglingSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "agnostic-ai")
	if err := os.Symlink(filepath.Join(tmp, "Caskroom", "missing"), bin); err != nil {
		t.Fatal(err)
	}
	ok, hint := homebrewBinaryOK(bin)
	if ok {
		t.Fatalf("dangling symlink should not be OK")
	}
	if !strings.Contains(hint, "dangling symlink") {
		t.Errorf("hint missing dangling reason:\n%s", hint)
	}
}

func TestUpgradeCmd_RegistersOnRoot(t *testing.T) {
	root := NewRootCmd("test")
	var found bool
	for _, c := range root.Commands() {
		if c.Name() == "upgrade" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("upgrade command not registered on root")
	}
}

func TestUpdateAlias_ResolvesToUpgrade(t *testing.T) {
	root := NewRootCmd("test")
	cmd, _, err := root.Find([]string{"update"})
	if err != nil {
		t.Fatalf("find update command: %v", err)
	}
	if cmd.Name() != "upgrade" {
		t.Errorf("update resolves to %q, want upgrade", cmd.Name())
	}
	for _, name := range []string{"run", "check"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("update missing --%s flag", name)
		}
	}
}
