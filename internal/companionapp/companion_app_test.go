package companionapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

func testDownloadableApp(t *testing.T, parent string) string {
	t.Helper()
	return testDownloadableAppLayout(t, parent, companionAppName+".app", companionName)
}

func testDownloadableAppLayout(t *testing.T, parent, bundle, executable string) string {
	t.Helper()
	app := filepath.Join(parent, bundle)
	plist := strings.Replace(string(companionInfoPlist("1.2.3")), "<string>"+companionName+"</string>", "<string>"+executable+"</string>", 1)
	for path, data := range map[string][]byte{
		filepath.Join(app, "Contents", "Info.plist"):            []byte(plist),
		filepath.Join(app, "Contents", "Resources", BinaryName): []byte("cli"),
		filepath.Join(app, "Contents", "MacOS", executable):     []byte("companion"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0755); err != nil {
			t.Fatal(err)
		}
	}
	resolved, err := filepath.EvalSymlinks(app)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestCompanionInstallCommand_LeavesExistingCommandAlone(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	folder := t.TempDir()
	existing := filepath.Join(folder, BinaryName)
	if err := os.WriteFile(existing, []byte("from npm"), 0755); err != nil {
		t.Fatal(err)
	}
	err := installCompanionCommand(io.Discard, app, []string{folder}, func(string) (string, error) { return existing, nil })
	raw, readErr := os.ReadFile(existing)
	if err == nil || readErr != nil || string(raw) != "from npm" {
		t.Errorf("existing command changed: %q, %v, %v", raw, err, readErr)
	}
}

func TestCompanionInstallCommand_LinksBundledCLIAndRepeats(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	folder := filepath.Join(t.TempDir(), "bin")
	missing := func(string) (string, error) { return "", os.ErrNotExist }
	for range 2 {
		if err := installCompanionCommand(io.Discard, app, []string{folder}, missing); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.Readlink(filepath.Join(folder, BinaryName))
	want := filepath.Join(app, "Contents", "Resources", BinaryName)
	if err != nil || got != want {
		t.Errorf("link = %q, %v; want %q", got, err, want)
	}
}

func TestCompanionInstallCommand_AsksToMoveTheAppFromItsDiskImageFirst(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	folder := filepath.Join(t.TempDir(), "bin")
	previous := onReadOnlyDisk
	t.Cleanup(func() { onReadOnlyDisk = previous })
	onReadOnlyDisk = func(path string) bool { return path == app }

	err := installCompanionCommand(io.Discard, app, []string{folder}, func(string) (string, error) { return "", os.ErrNotExist })

	if err == nil || !strings.Contains(err.Error(), "Move the app to Applications, open it from there") {
		t.Errorf("err = %v; want one that asks to move the app first", err)
	}
	if _, err := os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused install made %s: %v", folder, err)
	}
}

func TestOnReadOnlyDisk_FollowsTheSystem(t *testing.T) {
	if onReadOnlyDisk(filepath.Join(t.TempDir(), "Agnostic Companion.app")) {
		t.Error("a temporary folder counts as read-only")
	}
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS keeps its root folder on a read-only disk")
	}
	if !onReadOnlyDisk("/Agnostic Companion.app") {
		t.Error("the system disk counts as writable")
	}
}

func TestCompanionInstallCommand_ReplacesOnlyItsOwnDeadLink(t *testing.T) {
	inApp := filepath.Join("Contents", "Resources", BinaryName)
	apps := t.TempDir()
	for _, tc := range []struct {
		name     string
		before   string
		replaced bool
	}{
		{"an app that is gone", filepath.Join(apps, "ejected", companionAppName+".app", inApp), true},
		{"an app that is still there", filepath.Join(testDownloadableApp(t, apps), inApp), false},
		{"another program that is gone", filepath.Join(apps, "Cellar", "agnostic-ai", "1.0.0", "bin", BinaryName), false},
		{"another app that is gone", filepath.Join(apps, "Not "+companionAppName+".app", inApp), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := testDownloadableApp(t, t.TempDir())
			target := filepath.Join(t.TempDir(), BinaryName)
			if err := os.Symlink(tc.before, target); err != nil {
				t.Skip(err)
			}

			err := installCompanionCommand(io.Discard, app, []string{filepath.Dir(target)}, func(string) (string, error) { return "", os.ErrNotExist })

			want := tc.before
			if tc.replaced {
				want = filepath.Join(app, inApp)
			}
			if got, _ := os.Readlink(target); got != want || (err == nil) != tc.replaced {
				t.Errorf("link = %q, err %v; want %q", got, err, want)
			}
		})
	}
}

func TestCompanionUpdateApp_VerifiesBeforeStoppingAndReplacesTogether(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	tools := builtTools(t)
	stopped := false
	tools.quit = func(context.Context, string) (bool, error) { stopped = true; return false, nil }
	tools.rename = os.Rename
	started := false
	deps := companionAppDeps{
		prepare: func(_ context.Context, _ io.Writer, version, staging string) (string, error) {
			if stopped {
				t.Error("stopped before verification")
			}
			if version != "2.0.0" {
				t.Errorf("version %q", version)
			}
			built := testDownloadableApp(t, staging)
			if err := os.WriteFile(filepath.Join(built, "Contents", "Resources", BinaryName), []byte("updated cli"), 0755); err != nil {
				t.Fatal(err)
			}
			return built, nil
		},
		start: func(path string) error {
			started = true
			if path != app {
				t.Errorf("start %q", path)
			}
			return nil
		},
	}
	deps.sameSigner = acceptSigner
	deps.runBuilt = acceptBuilt
	if err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", tools, deps); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(app, "Contents", "Resources", BinaryName))
	if err != nil || string(raw) != "updated cli" || !stopped || !started {
		t.Errorf("update = %q, %v, stopped %v, started %v", raw, err, stopped, started)
	}
}

func TestCompanionUpdateApp_UsesEachBundlesExecutable(t *testing.T) {
	app := testDownloadableAppLayout(t, t.TempDir(), "My Companion.app", legacyCompanionName)
	oldProgram := filepath.Join(app, "Contents", "MacOS", legacyCompanionName)
	newProgram := filepath.Join(app, "Contents", "MacOS", "agnostic-companion")
	tools := builtTools(t)
	var quits []string
	tools.quit = func(_ context.Context, path string) (bool, error) {
		quits = append(quits, path)
		return false, nil
	}
	started := false
	tools.running = func(_ context.Context, path string) (bool, error) {
		if path != newProgram {
			t.Errorf("looked for %q, want %q", path, newProgram)
		}
		return started, nil
	}
	deps := companionAppDeps{
		prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
			return testDownloadableAppLayout(t, staging, "Agnostic Companion.app", "agnostic-companion"), nil
		},
		sameSigner: acceptSigner,
		runBuilt:   acceptBuilt,
		start: func(path string) error {
			started = true
			if path != app {
				t.Errorf("started %q, want %q", path, app)
			}
			return nil
		},
	}
	if err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", tools, deps); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(quits, []string{oldProgram}) || !started {
		t.Errorf("quit %q, started %t; want %q stopped before the new app starts", quits, started, oldProgram)
	}
	if _, err := os.Stat(newProgram); err != nil {
		t.Errorf("the new executable must be installed at the chosen app path: %v", err)
	}
	if _, err := os.Stat(oldProgram); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old executable must be gone: %v", err)
	}
}

func TestRunBuiltCompanionApp_UsesItsDeclaredExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the app executables in this test are shell scripts")
	}
	app := testDownloadableAppLayout(t, t.TempDir(), "Agnostic Companion.app", "agnostic-companion")
	for path, script := range map[string]string{
		filepath.Join(app, "Contents", "MacOS", "agnostic-companion"): "#!/bin/sh\necho 2.0.0\n",
		filepath.Join(app, "Contents", "MacOS", legacyCompanionName):  "#!/bin/sh\necho 1.0.0\n",
		filepath.Join(app, "Contents", "Resources", BinaryName):       "#!/bin/sh\necho 'agnostic-ai version 2.0.0'\n",
	} {
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	layout, err := downloadableCompanionApp(app)
	if err != nil {
		t.Fatal(err)
	}
	if err := runBuiltCompanionApp(context.Background(), layout, "2.0.0"); err != nil {
		t.Error(err)
	}
}

func TestDownloadableCompanionApp_RequiresKnownBundleMetadata(t *testing.T) {
	for _, edit := range []struct{ name, from, to string }{
		{"different bundle", "<string>" + companionBundleID + "</string>", "<string>dev.example.companion</string>"},
		{"arbitrary executable", "<string>" + companionName + "</string>", "<string>../unexpected</string>"},
		{"missing declared executable", "<string>" + companionName + "</string>", "<string>" + legacyCompanionName + "</string>"},
		{"dangling property", "</dict>", "<key>MissingValue</key></dict>"},
	} {
		t.Run(edit.name, func(t *testing.T) {
			app := testDownloadableApp(t, t.TempDir())
			plist := filepath.Join(app, "Contents", "Info.plist")
			raw := strings.Replace(string(companionInfoPlist("1.2.3")), edit.from, edit.to, 1)
			if err := os.WriteFile(plist, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := downloadableCompanionApp(app); err == nil {
				t.Error("accepted an invalid Companion layout")
			}
		})
	}
}

func TestCompanionUpdateApp_NamesTheVersionItRefusesAndTheFormat(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	deps := companionAppDeps{prepare: func(context.Context, io.Writer, string, string) (string, error) {
		t.Error("downloaded a refused version")
		return "", nil
	}}
	for _, version := range []string{"v1.2", "", "1.2.3-rc1", "latest"} {
		err := updateCompanionApp(context.Background(), io.Discard, app, version, builtTools(t), deps)
		want := fmt.Sprintf("[AAI-302] update %s: version %q is not a stable release; use X.Y.Z, such as 1.4.0", app, version)
		if err == nil || err.Error() != want {
			t.Errorf("version %q: error %v; want %q", version, err, want)
		}
	}
}

func TestCompanionAppCommands_HelpShowsAnExampleAndTheRestart(t *testing.T) {
	for _, command := range companionAppCommands(companionTools{}) {
		if !strings.Contains(command.Example, "agnostic-ai companion "+command.Name()+" --app") {
			t.Errorf("%s example = %q", command.Name(), command.Example)
		}
	}
	update := companionAppCommands(companionTools{})[1]
	if !strings.Contains(update.Long, "quits the running companion") || !strings.Contains(update.Long, "starts it again") {
		t.Errorf("update-app long = %q", update.Long)
	}
}

func TestCompanionUpdateApp_FailedVerificationKeepsRunningApp(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	tools := builtTools(t)
	tools.quit = func(context.Context, string) (bool, error) {
		t.Error("stopped on failed verification")
		return false, nil
	}
	deps := companionAppDeps{prepare: func(context.Context, io.Writer, string, string) (string, error) {
		return "", errors.New("checksum mismatch")
	}}
	err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", tools, deps)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("error %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(app, "Contents", "Resources", BinaryName))
	if string(raw) != "cli" {
		t.Errorf("changed CLI: %q", raw)
	}
}

func TestCompanionUpdateApp_RestoresOldAppWhenReplacementFails(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	tools := builtTools(t)
	tools.quit = func(context.Context, string) (bool, error) { return false, nil }
	tools.rename = func(from, to string) error {
		if to == app && filepath.Base(from) != companionAsideName {
			return errors.New("replace failed")
		}
		return os.Rename(from, to)
	}
	restarted := false
	deps := companionAppDeps{prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
		return testDownloadableApp(t, staging), nil
	}, sameSigner: acceptSigner, runBuilt: acceptBuilt, start: func(string) error { restarted = true; return nil }}
	err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", tools, deps)
	if err == nil || !restarted {
		t.Errorf("update = %v, restarted %v", err, restarted)
	}
	raw, _ := os.ReadFile(filepath.Join(app, "Contents", "Resources", BinaryName))
	if string(raw) != "cli" {
		t.Errorf("old app not restored: %q", raw)
	}
}

func TestCompanionAppUpgrade_LeavesSignedBundleIntact(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	path := filepath.Join(app, "Contents", "Resources", BinaryName)
	err := installVerifiedRelease(io.Discard, path, "2.0.0", "http://127.0.0.1:1", http.DefaultClient, nil)
	if err == nil || !strings.Contains(err.Error(), "Check for updates") {
		t.Errorf("bundled upgrade error = %v", err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "cli" {
		t.Errorf("bundled CLI changed: %q", raw)
	}
}

func TestCompanionUpdateApp_NamesEachStepForTheCompanion(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	tools := builtTools(t)
	tools.rename = os.Rename
	var out bytes.Buffer
	tools.quit = func(context.Context, string) (bool, error) {
		if !strings.HasSuffix(out.String(), "Restarting the companion.\n") {
			t.Errorf("stopped the companion after %q", out.String())
		}
		return false, nil
	}
	deps := companionAppDeps{prepare: func(_ context.Context, w io.Writer, _ string, staging string) (string, error) {
		if w.(*bytes.Buffer).String() != "Downloading agnostic-ai 2.0.0.\n" {
			t.Errorf("prepared after %q", out.String())
		}
		return testDownloadableApp(t, staging), nil
	}, sameSigner: acceptSigner, runBuilt: acceptBuilt, start: func(string) error {
		if !strings.HasSuffix(out.String(), "Swapped the companion app.\n") {
			t.Errorf("started after %q", out.String())
		}
		return nil
	}}

	if err := updateCompanionApp(context.Background(), &out, app, "2.0.0", tools, deps); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Replaced the companion app.\n") {
		t.Errorf("completed update log = %q", out.String())
	}
}

func acceptSigner(context.Context, string, string) error { return nil }

func acceptBuilt(context.Context, companionAppLayout, string) error { return nil }

func TestCompanionUpdateApp_RunsNoDownloadedBinaryBeforeTheSignerCheck(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	for _, signer := range []error{errors.New("codesign: test-requirement: failed"), fmt.Errorf("%s: %w", app, errInstalledUnpinned)} {
		deps := companionAppDeps{prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
			return testDownloadableApp(t, staging), nil
		}, sameSigner: func(context.Context, string, string) error { return signer }, runBuilt: func(context.Context, companionAppLayout, string) error {
			t.Errorf("ran a binary from the downloaded app before refusing its signer %v", signer)
			return nil
		}}

		if err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", builtTools(t), deps); err == nil {
			t.Errorf("signer %v: updated anyway", signer)
		}
	}
}

func TestCompanionUpdateApp_RefusesAnAppWhoseBinariesFailTheirCheck(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	tools := builtTools(t)
	tools.quit = func(context.Context, string) (bool, error) {
		t.Error("stopped the companion for an app whose binaries failed")
		return false, nil
	}
	signed := false
	deps := companionAppDeps{prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
		return testDownloadableApp(t, staging), nil
	}, sameSigner: func(context.Context, string, string) error { signed = true; return nil }, runBuilt: func(_ context.Context, built companionAppLayout, version string) error {
		if !signed || filepath.Base(built.path) != companionAppName+".app" || version != "2.0.0" {
			t.Errorf("ran %q for %q, signer checked %v", built.path, version, signed)
		}
		return errors.New("companion version \"1.0.0\", expected 2.0.0")
	}}

	err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", tools, deps)

	if err == nil || !strings.Contains(err.Error(), "expected 2.0.0") {
		t.Errorf("error %v", err)
	}
}

func TestCompanionUpdateApp_RefusesAnAppSignedByAnotherCertificate(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	tools := builtTools(t)
	tools.quit = func(context.Context, string) (bool, error) {
		t.Error("stopped the companion for an app signed by someone else")
		return false, nil
	}
	deps := companionAppDeps{prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
		return testDownloadableApp(t, staging), nil
	}, sameSigner: func(_ context.Context, installed, built string) error {
		if installed != app || filepath.Base(built) != companionAppName+".app" {
			t.Errorf("compared %q with %q", installed, built)
		}
		return errors.New("codesign: test-requirement: failed")
	}}

	err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", tools, deps)

	if err == nil || !strings.Contains(err.Error(), "is not signed by this project") {
		t.Errorf("error %v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(app, "Contents", "Resources", BinaryName)); string(raw) != "cli" {
		t.Errorf("changed CLI: %q", raw)
	}
}

func TestCompanionUpdateApp_RefusesAFolderItCannotWriteBeforeDownloading(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write")
	}
	parent := t.TempDir()
	app := testDownloadableApp(t, parent)
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	deps := companionAppDeps{prepare: func(context.Context, io.Writer, string, string) (string, error) {
		t.Error("downloaded for an app it cannot replace")
		return "", nil
	}}

	err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", builtTools(t), deps)

	if err == nil || !strings.Contains(err.Error(), "Move the app to Applications, open it from there, then update") {
		t.Errorf("error %v", err)
	}
}

func TestCompanionUpdateApp_AsksForAnAdministratorOnlyInAnApplicationsFolderItCannotWrite(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write")
	}
	previous := applicationsFolder
	t.Cleanup(func() { applicationsFolder = previous })
	for _, tc := range []struct {
		name           string
		inApplications bool
		want           string
	}{
		{"in Applications", true, "app-needs-administrator"},
		{"elsewhere", false, "app-location-unwritable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			applicationsFolder = parent
			if !tc.inApplications {
				applicationsFolder = t.TempDir()
			}
			app := testDownloadableApp(t, parent)
			if err := os.Chmod(parent, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })

			err = updateCompanionApp(t.Context(), io.Discard, app, "2.0.0", builtTools(t), companionAppDeps{})

			if got := companionOutcome(err); got != tc.want {
				t.Errorf("outcome %q (%v); want %q", got, err, tc.want)
			}
		})
	}
}

func TestPinnedRequirement_ReadsOnlyARequirementThatPinsACertificate(t *testing.T) {
	pinned := `identifier "dev.agnostic-ai.companion" and certificate leaf = H"0e01a50348aa6d59f2ccc808b8ca966bdcd25585"`
	for _, tc := range []struct {
		name, output, want string
		ok                 bool
	}{
		{"pinned", "Executable=/A.app/Contents/MacOS/agnostic-companion\ndesignated => " + pinned + "\n", pinned, true},
		{"ad hoc", "Executable=/A.app/Contents/MacOS/agnostic-companion\n# designated => cdhash H\"8b8f\"\n", "", false},
		{"identifier only", "designated => identifier \"dev.agnostic-ai.companion\"\n", "", false},
		{"empty", "", "", false},
	} {
		if got, ok := pinnedRequirement(tc.output); got != tc.want || ok != tc.ok {
			t.Errorf("%s: pinnedRequirement = %q, %v; want %q, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCompanionUpdateApp_BlamesAnInstalledAppWithoutAProjectSignature(t *testing.T) {
	app := testDownloadableApp(t, t.TempDir())
	deps := companionAppDeps{prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
		return testDownloadableApp(t, staging), nil
	}, sameSigner: func(context.Context, string, string) error { return fmt.Errorf("%s: %w", app, errInstalledUnpinned) }}

	err := updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", builtTools(t), deps)

	if err == nil || strings.Contains(err.Error(), "is not signed by this project") || !strings.Contains(err.Error(), "Download the new disk image by hand once") {
		t.Errorf("error %v", err)
	}
}

func TestCompanionUpdateApp_RestoresAndRelaunchesOldAppWhenOpenFails(t *testing.T) {
	tools := builtTools(t)
	tools.quit = func(context.Context, string) (bool, error) { return false, nil }
	refused := errors.New("open failed")
	for _, rollbackFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("rollback fails %t", rollbackFails), func(t *testing.T) {
			app := testDownloadableApp(t, t.TempDir())
			resultPath := filepath.Join(t.TempDir(), "companion-update-result-test.json")
			t.Setenv(UpdateResultEnv, resultPath)
			tools := tools
			tools.rename = func(from, to string) error {
				if rollbackFails && filepath.Base(from) == companionAsideName {
					return errors.New("restore failed")
				}
				return os.Rename(from, to)
			}
			var out bytes.Buffer
			var launches []string
			deps := companionAppDeps{
				prepare: func(_ context.Context, _ io.Writer, _ string, staging string) (string, error) {
					built := testDownloadableApp(t, staging)
					if err := os.WriteFile(filepath.Join(built, "Contents", "Resources", BinaryName), []byte("new cli"), 0o700); err != nil {
						t.Fatal(err)
					}
					return built, nil
				}, sameSigner: acceptSigner, runBuilt: acceptBuilt, start: func(path string) error {
					raw, err := os.ReadFile(filepath.Join(path, "Contents", "Resources", BinaryName))
					if err != nil {
						t.Fatal(err)
					}
					launches = append(launches, string(raw))
					if string(raw) == "new cli" {
						return refused
					}
					want := UpdateRecord{"2.0.0", "app", "restarting", "updated-app-restored"}
					if got, ok := ReadUpdateRecord(resultPath); !ok || got != want {
						t.Errorf("result before the earlier app starts = %+v, %t, want %+v", got, ok, want)
					}
					return nil
				},
			}
			err := updateCompanionApp(context.Background(), &out, app, "2.0.0", tools, deps)
			if !errors.Is(err, refused) || !strings.Contains(out.String(), "Could not start the updated companion.") {
				t.Errorf("error = %v, log = %s; want the launch failure", err, &out)
			}
			if rollbackFails {
				want := UpdateRecord{"2.0.0", "app", "restarting", "restore-failed"}
				if got, ok := ReadUpdateRecord(resultPath); !ok || got != want {
					t.Errorf("result after failure = %+v, %t, want %+v", got, ok, want)
				}
				kept, ok := errors.AsType[companionKeptAside](err)
				if !ok {
					t.Fatalf("error = %v; want the saved app path", err)
				}
				if !strings.Contains(out.String(), kept.aside) {
					t.Errorf("log %q does not name the saved app %s", &out, kept.aside)
				}
				raw, err := os.ReadFile(filepath.Join(kept.aside, "Contents", "Resources", BinaryName))
				if err != nil || string(raw) != "cli" {
					t.Errorf("saved CLI = %q, %v; want the old CLI", raw, err)
				}
			} else if strings.Join(launches, ", ") != "new cli, cli" || !strings.Contains(out.String(), "Started the earlier companion.") {
				t.Errorf("launches = %q, log = %s; want a relaunch of the restored app", launches, &out)
			}
		})
	}
}

func TestCompanionUpdateApp_RefusesASecondUpdateOfTheSameApp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("update-app runs on macOS; Windows takes no folder lock")
	}
	app := testDownloadableApp(t, t.TempDir())
	release, err := lockCompanionFolder(filepath.Dir(app))
	if err != nil {
		t.Fatal(err)
	}
	deps := companionAppDeps{prepare: func(context.Context, io.Writer, string, string) (string, error) {
		t.Error("downloaded while another update ran")
		return "", errors.New("unreachable")
	}}

	err = updateCompanionApp(context.Background(), io.Discard, app, "2.0.0", builtTools(t), deps)

	if err == nil || !strings.Contains(err.Error(), "another install or update of the companion in "+filepath.Dir(app)+" is running") || companionOutcome(err) != "update-running" {
		t.Errorf("err = %v, outcome %q; want the second update refused", err, companionOutcome(err))
	}
	release()
	again, err := lockCompanionFolder(filepath.Dir(app))
	if err != nil {
		t.Fatalf("the refused update kept the lock: %v", err)
	}
	again()
}

func TestCompanionAppCommands_HelpSaysMacOSOnlyAndWhatInstallCommandChanges(t *testing.T) {
	commands := companionAppCommands(companionTools{})
	for _, command := range commands {
		if !strings.Contains(command.Long, "macOS only") {
			t.Errorf("%s long = %q; want it to say macOS only", command.Name(), command.Long)
		}
	}
	for _, want := range []string{"/usr/local/bin", "~/.local/bin", "another agnostic-ai", "disk image", "app that is gone"} {
		if !strings.Contains(commands[0].Long, want) {
			t.Errorf("install-command long = %q; want %q", commands[0].Long, want)
		}
	}
}

func TestCompanionApp_AMissingAppIsNamedWithoutTheSystemCall(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone", "Agnostic.app")
	want := "no companion app at " + missing
	lookPath := func(string) (string, error) {
		t.Error("looked for a command before the app was found")
		return "", os.ErrNotExist
	}
	if err := installCompanionCommand(io.Discard, missing, []string{t.TempDir()}, lookPath); err == nil || err.Error() != want {
		t.Errorf("install-command error = %v; want %q", err, want)
	}
	if err := updateCompanionApp(context.Background(), io.Discard, missing, "1.4.0", companionTools{}, companionAppDeps{}); err == nil || err.Error() != want {
		t.Errorf("update-app error = %v; want %q", err, want)
	}
	// The odd name sits below a missing folder: Windows refuses such a name where the folder exists.
	odd := filepath.Join(t.TempDir(), "gone", "a\x1b[31m\nb.app")
	if err := installCompanionCommand(io.Discard, odd, nil, lookPath); err == nil || err.Error() != fmt.Sprintf("no companion app at %q", odd) {
		t.Errorf("control characters error = %q", err)
	}
}

// A bad --version or --app is a flag mistake, named before the app is
// looked at, so a missing app neither hides it nor starts a download.
func TestCompanionUpdateApp_NamesABadVersionWhenTheAppIsMissingToo(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "Agnostic.app")
	deps := companionAppDeps{prepare: func(context.Context, io.Writer, string, string) (string, error) {
		t.Error("downloaded for a refused version")
		return "", nil
	}}
	err := updateCompanionApp(context.Background(), io.Discard, missing, "typo", companionTools{}, deps)
	want := fmt.Sprintf("update %s: version %q is not a stable release; use X.Y.Z, such as 1.4.0", missing, "typo")
	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v; want %s with %q", err, errs.CodeFlagConflict, want)
	}
	err = updateCompanionApp(context.Background(), io.Discard, "Agnostic.app", "bogus", companionTools{}, deps)
	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "expected an absolute app path") {
		t.Errorf("relative app error = %v; want %s", err, errs.CodeFlagConflict)
	}
	if err := installCompanionCommand(io.Discard, "Agnostic.app", nil, nil); errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Errorf("install-command relative app error = %v; want %s", err, errs.CodeFlagConflict)
	}
}

func TestCompanionCommandFolders_MatchesWholePATHEntries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install-command is macOS only, and these lists use the Unix separator")
	}
	local := filepath.Join("/home/me", ".local", "bin")
	for path, first := range map[string]string{
		"/opt/usr/local/bin:/bin":      local,
		"/usr/local/bin-old:/bin":      local,
		"/usr/local/bin/sub":           local,
		"":                             local,
		"/bin:/usr/local/bin":          "/usr/local/bin",
		"/usr/local/bin/:/bin":         "/usr/local/bin",
		"/usr/local/bin//:/bin":        "/usr/local/bin",
		"/usr/local/bin/.:/usr/bin":    "/usr/local/bin",
		"/bin:/usr/./local/bin":        "/usr/local/bin",
		"/usr/local/bin/..":            local,
		"usr/local/bin":                local,
		"/bin:/usr/local/../local/bin": local,
		"/usr/local/removed/../bin":    local,
	} {
		folders := companionCommandFolders("/home/me", path)
		if folders[0] != first || folders[len(folders)-1] != local {
			t.Errorf("PATH %q: folders = %v; want %s first and %s last", path, folders, first, local)
		}
	}
}
