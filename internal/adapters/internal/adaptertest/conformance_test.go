package adaptertest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type fakeAdapter struct{}

var fakeKinds = []spec.Kind{spec.KindRule, spec.KindHook}

func (fakeAdapter) Capabilities() []spec.Kind { return fakeKinds }

func (fakeAdapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, _ bool) error {
	if err := emit.ReportUnsupported(emit.Capabilities{Target: "fake", Supports: fakeKinds}, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if len(b.Rules) == 0 && len(b.Hooks) == 0 {
		return nil
	}
	if err := os.MkdirAll(".fake", 0o755); err != nil {
		return err
	}
	for _, r := range b.Rules {
		if err := os.WriteFile(filepath.Join(".fake", r.Name+".md"), []byte(header.With(r.Body, header.FormatMarkdown)), 0o644); err != nil {
			return err
		}
	}
	if len(b.Hooks) > 0 {
		return os.WriteFile(filepath.Join(".fake", "hooks.json"), []byte("{}\n"), 0o644)
	}
	return nil
}

func fakeConformance() Conformance {
	return Conformance{
		Adapter: fakeAdapter{},
		Bundle: spec.NewBundle([]spec.Entry{
			{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule body"},
			{Kind: spec.KindHook, Name: "fmt", Meta: map[string]any{"event": "PostToolUse", "command": "gofmt -w"}},
		}),
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule: {".fake/r1.md"},
			spec.KindHook: {".fake/hooks.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	}
}

func TestRunConformance_PassesForAConformingAdapter(t *testing.T) {
	RunConformance(t, fakeConformance())
}

const conformanceChildEnv = "AGNOSTIC_AI_ADAPTERTEST_CONFORMANCE_CHILD"

func TestRunConformance_FailsNamingADeclaredKindWithoutExpectedPaths(t *testing.T) {
	if os.Getenv(conformanceChildEnv) == "1" {
		c := fakeConformance()
		delete(c.ExpectedPaths, spec.KindHook)
		RunConformance(t, c)
		return
	}
	got := failingChildOutput(t, "TestRunConformance_FailsNamingADeclaredKindWithoutExpectedPaths")
	for _, want := range []string{
		"--- FAIL: TestRunConformance_FailsNamingADeclaredKindWithoutExpectedPaths/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "hook" has no expected path in ExpectedPaths`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in the suite's output:\n%s", want, got)
		}
	}
	if strings.Contains(got, `declared kind "rule"`) {
		t.Errorf("the suite blamed a kind with an expected path:\n%s", got)
	}
}

func failingChildOutput(t *testing.T, name string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.v")
	cmd.Env = append(os.Environ(), conformanceChildEnv+"=1")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err == nil {
		t.Fatalf("expected the suite to fail, it passed:\n%s", out.String())
	}
	return out.String()
}

// configFakeAdapter reports hooks as unsupported unless
// outputs.fake.commands-dir is set, and writes rules without a header
// unless outputs.fake.rules-file is set.
type configFakeAdapter struct{}

func (configFakeAdapter) Capabilities() []spec.Kind { return fakeKinds }

func (configFakeAdapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, _ bool) error {
	out := cfg.Outputs["fake"]
	reported := fakeKinds
	if out.CommandsDir == "" {
		reported = []spec.Kind{spec.KindRule}
	}
	if err := emit.ReportUnsupported(emit.Capabilities{Target: "fake", Supports: reported}, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if len(b.Rules) == 0 && len(b.Hooks) == 0 {
		return nil
	}
	if err := os.MkdirAll(".fake", 0o755); err != nil {
		return err
	}
	for _, r := range b.Rules {
		body := r.Body
		if out.RulesFile != "" {
			body = header.With(body, header.FormatMarkdown)
		}
		if err := os.WriteFile(filepath.Join(".fake", r.Name+".md"), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if len(b.Hooks) > 0 {
		return os.WriteFile(filepath.Join(".fake", "hooks.json"), []byte("{}\n"), 0o644)
	}
	return nil
}

func fakeOutput(o config.Output) *config.Config {
	return &config.Config{Outputs: map[string]config.Output{"fake": o}}
}

func TestRunConformance_PerCheckConfigsReachTheirChecks(t *testing.T) {
	c := fakeConformance()
	c.Adapter = configFakeAdapter{}
	c.NoWarningsConfig = fakeOutput(config.Output{CommandsDir: "on"})
	c.HeaderConfig = fakeOutput(config.Output{RulesFile: "on"})
	RunConformance(t, c)
}

func TestRunConformance_NoWarningsCheckRunsInWarnMode(t *testing.T) {
	if os.Getenv(conformanceChildEnv) == "1" {
		c := fakeConformance()
		c.Adapter = configFakeAdapter{}
		c.Config = &config.Config{OnUnsupported: emit.OnUnsupportedSilent}
		c.HeaderConfig = fakeOutput(config.Output{RulesFile: "on"})
		RunConformance(t, c)
		return
	}
	got := failingChildOutput(t, "TestRunConformance_NoWarningsCheckRunsInWarnMode")
	want := "--- FAIL: TestRunConformance_NoWarningsCheckRunsInWarnMode/NoCapabilityWarningsForKitSinkBundle"
	if !strings.Contains(got, want) {
		t.Errorf("missing %q in the suite's output:\n%s", want, got)
	}
}
