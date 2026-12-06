package integration

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestWindowsSmoke_PiCoverageStaysBounded(t *testing.T) {
	data, err := os.ReadFile(ciWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Timeout string         `yaml:"timeout-minutes"`
			Steps   []workflowStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	var step workflowStep
	for _, candidate := range workflow.Jobs["test"].Steps {
		if candidate.Name == "Windows smoke" {
			step = candidate
			break
		}
	}
	if step.Name == "" {
		t.Fatal("CI has no Windows smoke step")
	}
	if !strings.Contains(step.Run, "./internal/adapters/pi") {
		t.Error("Windows smoke omits the Pi adapter package")
	}
	for path, names := range map[string][]string{
		"./internal/cli":      {"TestImportPi_NativeRoundTrip", "TestImportUser_PiAdoptsNativeFilesWithoutChangingBytes", "TestSyncUser_PiInvalidMCPPreservesManagedFiles", "TestPiExposure_UserLevelReorderSurvivesRemovalAndRootMove", "TestPiBOM_ProjectImportAndInPlaceSync", "TestPiBOM_UserOwnedUpdateAndRemovalRestoreOriginalBytes"},
		"./tests/integration": {"TestPiRoundTrip_NativeProject"},
	} {
		var pattern string
		for _, line := range strings.Split(step.Run, "\n") {
			if strings.Contains(line, path) {
				match := regexp.MustCompile(`-run '([^']+)'`).FindStringSubmatch(line)
				if len(match) == 2 {
					pattern = match[1]
				}
				if strings.Contains(line, " -race ") {
					t.Errorf("Windows smoke uses race detection for %s", path)
				}
			}
		}
		if pattern == "" {
			t.Errorf("Windows smoke needs a bounded -run selector for %s", path)
			continue
		}
		selector, err := regexp.Compile(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if !selector.MatchString(name) {
				t.Errorf("Windows smoke does not run %s", name)
			}
		}
	}
	if strings.Contains(step.Run, "./...") {
		t.Error("Windows smoke runs the whole repository suite")
	}
	if got := workflow.Jobs["test"].Timeout; got != "${{ matrix.os == 'windows-latest' && 7 || 10 }}" {
		t.Errorf("Windows default job budget changed: %s", got)
	}
}

func TestFullWindowsRun_LeavesOutTheMacOSGoSuiteAndTheSmokeCheck(t *testing.T) {
	data, err := os.ReadFile(ciWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			If string `yaml:"if"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	const want = "(github.event_name == 'schedule' || github.event_name == 'workflow_dispatch') && inputs.full_windows != true"
	for _, job := range []string{"test", "macos-cli", "macos-integration", "windows-handoffs"} {
		if got := workflow.Jobs[job].If; got != want {
			t.Errorf("job %s runs when %q, want %q", job, got, want)
		}
	}
}
