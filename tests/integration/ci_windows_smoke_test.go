package integration

import (
	"os"
	"regexp"
	"slices"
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

func TestWindowsSmoke_LocalAPIUsesSeparateJob(t *testing.T) {
	data, err := os.ReadFile(ciWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			RunsOn  string         `yaml:"runs-on"`
			Timeout string         `yaml:"timeout-minutes"`
			Steps   []workflowStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	const stepName = "Windows local API, verification, and MCP lifecycle"
	for _, step := range workflow.Jobs["test"].Steps {
		if step.Name == stepName {
			t.Error("the smoke job still runs the local API suite")
		}
	}
	job, ok := workflow.Jobs["windows-local-api"]
	if !ok {
		t.Fatal("CI has no separate Windows local API job")
	}
	if job.RunsOn != "windows-latest" || job.Timeout != "7" {
		t.Errorf("local API suite runs on %q with a %q minute budget", job.RunsOn, job.Timeout)
	}
	for _, step := range job.Steps {
		if step.Name != stepName {
			continue
		}
		for _, command := range []string{
			"go test -timeout=2m -count=1 ./internal/authority ./internal/overview ./internal/preview ./internal/mcpprobe",
			"go test -timeout=4m -count=1 ./internal/cli -run '^(TestServe|TestVerify|TestBuiltinChanges_|TestEdit|TestSetBool|TestMCPTools_|TestMCPServer_|TestHookWorktreeRefresh_CancelsReadyDescendant|TestHookWorktreeRefresh_KeepsSuccessfulBackgroundSetup)'",
		} {
			if !slices.Contains(strings.Split(step.Run, "\n"), command) {
				t.Errorf("local API step omits %q", command)
			}
		}
		return
	}
	t.Error("Windows local API job omits the lifecycle step")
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
	for _, job := range []string{"test", "macos-cli", "macos-integration", "windows-handoffs", "windows-local-api"} {
		if got := workflow.Jobs[job].If; got != want {
			t.Errorf("job %s runs when %q, want %q", job, got, want)
		}
	}
}
