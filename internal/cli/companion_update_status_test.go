package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

func TestCompanionUpdateStatus_ReportsTheLatestStableReleaseAndHowToUpgrade(t *testing.T) {
	info := upgradeInfo{Method: installHomebrew, Version: "0.96.0", Latest: "0.97.0", Command: upgradeCommandFor(installHomebrew)}
	var out bytes.Buffer

	if err := writeCompanionUpdateStatus(&out, info, companionImage{}); err != nil {
		t.Fatal(err)
	}

	var got companionUpdateStatus
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	want := companionUpdateStatus{Installed: "0.96.0", Latest: "0.97.0", Method: "homebrew", Command: upgradeCommandFor(installHomebrew), OneClick: true, ConfirmsRelease: true}
	if got != want {
		t.Errorf("status = %+v; want %+v", got, want)
	}
}

func TestCompanionUpdateStatus_OffersNoOneClickForAnUnknownInstall(t *testing.T) {
	var out bytes.Buffer
	if err := writeCompanionUpdateStatus(&out, upgradeInfo{Method: installUnknown, Version: "0.96.0", Latest: "0.97.0"}, companionImage{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"oneClick":false`) || !strings.Contains(out.String(), `"method":"unknown"`) {
		t.Errorf("output = %s", out.String())
	}
}

func TestCompanionUpdateStatus_UsesTheVerifiedNPMExecutable(t *testing.T) {
	info := upgradeInfo{
		Method: installNPM, Version: "0.96.0", Latest: "0.97.0",
		Command: upgradeCommandFor(installNPM),
	}
	status, err := companionUpdateStatusOf(info, companionImage{})
	if err != nil || status.OneClick || status.Command != "" {
		t.Errorf("unverified npm install: status = %+v, err = %v", status, err)
	}

	info.NPMPrefix = "/owner's prefix"
	info.Path = "/owner's prefix/lib/node_modules/agnostic-ai/node_modules/@agnostic-ai/darwin-arm64/agnostic-ai"
	want := `'/owner'\''s prefix/lib/node_modules/agnostic-ai/node_modules/@agnostic-ai/darwin-arm64/agnostic-ai' upgrade`
	if runtime.GOOS == "windows" {
		info.NPMPrefix = `C:\owner's prefix`
		info.Path = `C:\owner's prefix\node_modules\agnostic-ai\node_modules\@agnostic-ai\win32-x64\agnostic-ai.exe`
		want = `& 'C:\owner''s prefix\node_modules\agnostic-ai\node_modules\@agnostic-ai\win32-x64\agnostic-ai.exe' upgrade`
	}
	var out bytes.Buffer
	if err := writeCompanionUpdateStatus(&out, info, companionImage{}); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.OneClick || status.Command != want {
		t.Errorf("verified npm install: status = %+v, want command %q", status, want)
	}
}

func TestCompanionUpdateStatus_ExplainsUnverifiedNPMOwnership(t *testing.T) {
	info := upgradeInfo{Method: installNPM, Version: "0.96.0", Latest: "0.97.0"}
	cmd := companionUpdateStatusCommand(func(string, bool) (upgradeInfo, companionImage, error) {
		return info, companionImage{}, nil
	})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "Update it with the package manager that installed it.") || strings.Contains(got, "agnostic-ai upgrade") {
		t.Errorf("unverified npm guidance = %q", got)
	}
}

func TestCompanionUpdateStatus_FailsWhenTheLatestReleaseIsUnknown(t *testing.T) {
	var out bytes.Buffer
	err := writeCompanionUpdateStatus(&out, upgradeInfo{Method: installNPM, Version: "0.96.0", LatestError: errors.New("offline")}, companionImage{})
	if err == nil || !strings.Contains(err.Error(), "offline") || out.Len() != 0 {
		t.Errorf("err = %v, output %q", err, out.String())
	}
	err = writeCompanionUpdateStatus(&out, upgradeInfo{Method: installNPM, Version: "0.96.0", Latest: "0.97.0-rc.1"}, companionImage{})
	if err == nil || !strings.Contains(err.Error(), "not a stable release") {
		t.Errorf("prerelease err = %v", err)
	}
}

func TestCompanionUpdateStatus_OneClickFollowsWhatUpgradeCanRun(t *testing.T) {
	status, err := companionUpdateStatusOf(upgradeInfo{Method: installBinary, Version: "0.96.0", Latest: "0.97.0"}, companionImage{})
	if err != nil {
		t.Fatal(err)
	}
	if want := companionapp.StandalonePlatformError(runtime.GOOS) == nil; status.OneClick != want {
		t.Errorf("binary install on %s: oneClick = %v; want %v", runtime.GOOS, status.OneClick, want)
	}
}

func TestCompanionUpdateStatus_NamesTheInstallerForAWindowsBinary(t *testing.T) {
	info := upgradeInfo{Method: installBinary, Version: "0.96.0", Latest: "0.97.0", Path: `C:\owner's tools\agnostic-ai.exe`}
	want := ""
	if runtime.GOOS == "windows" {
		want = `& ([scriptblock]::Create((irm https://raw.githubusercontent.com/Chemaclass/agnostic-ai/main/scripts/install.ps1))) -InstallDir 'C:\owner''s tools'; & 'C:\owner''s tools\agnostic-ai.exe' companion install`
	}
	status, err := companionUpdateStatusOf(info, companionImage{})
	if err != nil || status.Command != want {
		t.Errorf("status = %+v, %v; want command %q", status, err, want)
	}
}

func TestCompanionUpdateStatus_SaysWhetherTheLatestReleaseHasADiskImage(t *testing.T) {
	status, err := companionUpdateStatusOf(upgradeInfo{Method: installHomebrew, Version: "0.96.0", Latest: "0.97.0"}, companionImage{Listed: true})
	if err != nil || !status.Image {
		t.Errorf("status = %+v, %v; want a disk image", status, err)
	}
}

func TestCompanionUpdateStatus_KeepsTheLatestReleaseWhenTheImageListIsUnreadable(t *testing.T) {
	status, err := companionUpdateStatusOf(upgradeInfo{Method: installHomebrew, Version: "0.96.0", Latest: "0.97.0"}, companionImage{Err: errors.New("checksums.txt: 502")})
	if err != nil || status.Latest != "0.97.0" || status.Image || status.ImageError != "checksums.txt: 502" {
		t.Errorf("status = %+v, %v; want the latest release and the image error", status, err)
	}
}

func companionUpdateStatusText(t *testing.T, info upgradeInfo) string {
	t.Helper()
	cmd := companionUpdateStatusCommand(func(string, bool) (upgradeInfo, companionImage, error) {
		return info, companionImage{}, nil
	})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestCompanionUpdateStatus_SaysUpToDateWhenNothingIsNewer(t *testing.T) {
	for _, info := range []upgradeInfo{
		{Method: installHomebrew, Version: "0.97.0", Latest: "0.97.0", Command: upgradeCommandFor(installHomebrew)},
		{Method: installHomebrew, Version: "v0.97.0", Latest: "0.97.0"},
		{Method: installNPM, Version: "0.97.0", Latest: "v0.97.0", NPMPrefix: "/prefix", Path: "/prefix/bin/agnostic-ai"},
		{Method: installBinary, Version: "0.98.0", Latest: "0.97.0"},
	} {
		got := companionUpdateStatusText(t, info)
		want := fmt.Sprintf("Installed: %s\nLatest: 0.97.0\nInstalled with: %s\nUp to date.\n", info.Version, info.Method)
		if got != want {
			t.Errorf("installed %s, latest %s: output %q; want %q", info.Version, info.Latest, got, want)
		}
	}
}

func TestCompanionUpdateStatus_KeepsTheUpgradeLineWhenAnUpgradeExistsOrIsUnknown(t *testing.T) {
	for _, installed := range []string{"0.96.0", "dev", "0.97.0-rc.1", "0.97.0-next"} {
		got := companionUpdateStatusText(t, upgradeInfo{Method: installHomebrew, Version: installed, Latest: "0.97.0"})
		want := fmt.Sprintf("Installed: %s\nLatest: 0.97.0\nInstalled with: homebrew\nUpgrade with: agnostic-ai upgrade\n", installed)
		if got != want {
			t.Errorf("installed %s: output %q; want %q", installed, got, want)
		}
	}
}

func TestCompanionUpdateStatus_JSONFlagNamesEveryField(t *testing.T) {
	raw, err := json.Marshal(companionUpdateStatus{Installed: "0.96.0", Latest: "0.97.0", Method: "npm", Command: "x upgrade", OneClick: true, ConfirmsRelease: true, Image: true, ImageError: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 8 {
		t.Fatalf("fields = %v; want all 8 set", fields)
	}
	usage := companionUpdateStatusCommand(nil).Flag("json").Usage
	for field := range fields {
		if !strings.Contains(usage, field) {
			t.Errorf("--json usage %q does not name %s", usage, field)
		}
	}
}

func TestCompanionUpdateStatus_KeepsTheUnverifiedNPMLineWhenNothingIsNewer(t *testing.T) {
	for _, installed := range []string{"0.97.0", "0.98.0"} {
		got := companionUpdateStatusText(t, upgradeInfo{Method: installNPM, Version: installed, Latest: "0.97.0"})
		want := fmt.Sprintf("Installed: %s\nLatest: 0.97.0\nInstalled with: npm\n%s\n", installed, npmUpgradeGuidance)
		if got != want {
			t.Errorf("installed %s: output %q; want %q", installed, got, want)
		}
	}
}

func TestCompanionUpdateStatus_AFailedCheckDoesNotSayUpToDate(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	offline := func(string) (companionapp.Offer, error) { return companionapp.Offer{}, errors.New("offline") }
	dated := "This check failed. The last successful check, on " + now.Add(-48*time.Hour).Local().Format(time.DateOnly) + ", found 0.97.0 as the latest release."
	for _, tc := range []struct {
		checked   time.Time
		installed string
		method    installMethod
		last      string
	}{
		{now.Add(-48 * time.Hour), "0.97.0", installHomebrew, dated},
		{now.Add(48 * time.Hour), "0.97.0", installHomebrew, "This check failed. The last successful check found 0.97.0 as the latest release."},
		{now.Add(-48 * time.Hour), "0.98.0", installHomebrew, dated},
		{now.Add(-48 * time.Hour), "0.96.0", installHomebrew, dated},
		{now.Add(-48 * time.Hour), "dev", installHomebrew, dated},
		{now.Add(-48 * time.Hour), "0.97.0", installNPM, npmUpgradeGuidance + "\n" + dated},
	} {
		path := filepath.Join(t.TempDir(), "update-check.json")
		cache := fmt.Sprintf(`{"CheckedAt":%q,"Offer":{"Latest":"0.97.0"}}`, tc.checked.Format(time.RFC3339Nano))
		writeFile(t, path, cache+"\n")
		latest, found, err := companionapp.LatestAt(path, tc.installed, now, false, false, offline, nil)
		if err != nil || latest != "0.97.0" {
			t.Fatalf("latest = %q, %v; want the cached release", latest, err)
		}
		cmd := companionUpdateStatusCommand(func(string, bool) (upgradeInfo, companionImage, error) {
			return upgradeInfo{Method: tc.method, Version: tc.installed, Latest: latest}, found, nil
		})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("Installed: %s\nLatest: 0.97.0\nInstalled with: %s\n%s\n", tc.installed, tc.method, tc.last)
		if out.String() != want {
			t.Errorf("installed %s with %s, checked %s: output %q; want %q", tc.installed, tc.method, tc.checked, out.String(), want)
		}
	}
}
