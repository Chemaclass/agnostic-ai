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
	cmd := exec.Command(os.Args[0], "-test.run=^TestRunConformance_FailsNamingADeclaredKindWithoutExpectedPaths$", "-test.v")
	cmd.Env = append(os.Environ(), conformanceChildEnv+"=1")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err == nil {
		t.Fatalf("expected the suite to fail, it passed:\n%s", out.String())
	}
	got := out.String()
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
