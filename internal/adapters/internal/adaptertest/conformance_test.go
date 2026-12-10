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

// fakeAdapter writes .fake/hooks.json for hooks unless skipHooks is set.
type fakeAdapter struct{ skipHooks bool }

var fakeKinds = []spec.Kind{spec.KindRule, spec.KindHook}

func (fakeAdapter) Capabilities() []spec.Kind { return fakeKinds }

func (a fakeAdapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, _ bool) error {
	if err := emit.ReportUnsupported(emit.Capabilities{Target: "fake", Supports: fakeKinds}, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	writesHooks := len(b.Hooks) > 0 && !a.skipHooks
	if len(b.Rules) == 0 && !writesHooks {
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
	if writesHooks {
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
	c := fakeConformance()
	delete(c.ExpectedPaths, spec.KindHook)
	got := expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsNamingADeclaredKindWithoutExpectedPaths/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "hook" has no expected path in ExpectedPaths`,
	)
	if strings.Contains(got, `declared kind "rule"`) {
		t.Errorf("the suite blamed a kind with an expected path:\n%s", got)
	}
}

// expectConformanceFailure runs c in a child process, because a failing
// suite fails the test that runs it, and returns the child's output once
// it holds every want.
func expectConformanceFailure(t *testing.T, c Conformance, wants ...string) string {
	t.Helper()
	if os.Getenv(conformanceChildEnv) == "1" {
		RunConformance(t, c)
		return ""
	}
	got := failingChildOutput(t, t.Name())
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in the suite's output:\n%s", want, got)
		}
	}
	return got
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
	c := fakeConformance()
	c.Adapter = configFakeAdapter{}
	c.Config = &config.Config{OnUnsupported: emit.OnUnsupportedSilent}
	c.HeaderConfig = fakeOutput(config.Output{RulesFile: "on"})
	expectConformanceFailure(t, c, "--- FAIL: TestRunConformance_NoWarningsCheckRunsInWarnMode/NoCapabilityWarningsForKitSinkBundle")
}

func TestRunConformance_SkipsAnUnwrittenKind(t *testing.T) {
	c := fakeConformance()
	c.Adapter = fakeAdapter{skipHooks: true}
	delete(c.ExpectedPaths, spec.KindHook)
	c.UnwrittenKinds = []spec.Kind{spec.KindHook}
	RunConformance(t, c)
}

func TestRunConformance_FailsOnAnUndeclaredUnwrittenKind(t *testing.T) {
	c := fakeConformance()
	c.UnwrittenKinds = []spec.Kind{spec.KindAgent}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsOnAnUndeclaredUnwrittenKind/CapabilityMatrixCoversEveryDeclaredKind",
		`UnwrittenKinds names kind "agent", which the adapter does not declare`,
	)
}

func TestRunConformance_FailsOnAKindBothUnwrittenAndExpected(t *testing.T) {
	c := fakeConformance()
	c.UnwrittenKinds = []spec.Kind{spec.KindHook}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsOnAKindBothUnwrittenAndExpected/CapabilityMatrixCoversEveryDeclaredKind",
		`kind "hook" is in both UnwrittenKinds and ExpectedPaths`,
	)
}

type writesNothingAdapter struct{}

func (writesNothingAdapter) Capabilities() []spec.Kind { return []spec.Kind{spec.KindRule} }

func (a writesNothingAdapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, _ bool) error {
	return emit.ReportUnsupported(emit.Capabilities{Target: "fake", Supports: a.Capabilities()}, b, cfg.OnUnsupported, sess)
}

func TestRunConformance_PassesForAnAdapterThatWritesNoFile(t *testing.T) {
	RunConformance(t, Conformance{
		Adapter:        writesNothingAdapter{},
		Bundle:         spec.NewBundle([]spec.Entry{{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule body"}}),
		UnwrittenKinds: []spec.Kind{spec.KindRule},
	})
}

func TestRunConformance_FailsWhenEveryKindIsUnwrittenButAFileIsWritten(t *testing.T) {
	c := fakeConformance()
	c.ExpectedPaths = nil
	c.UnwrittenKinds = fakeKinds
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsWhenEveryKindIsUnwrittenButAFileIsWritten/ProvenanceHeaderOnEveryEmittedFile",
		"expected no file, since every declared kind is in UnwrittenKinds",
	)
}

func TestRunConformance_ExactPathsAcceptWholePaths(t *testing.T) {
	c := fakeConformance()
	c.ExactPaths = true
	RunConformance(t, c)
}

func TestRunConformance_ExactPathsRejectAPathFragment(t *testing.T) {
	c := fakeConformance()
	c.ExactPaths = true
	c.ExpectedPaths[spec.KindRule] = []string{"r1.md"}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_ExactPathsRejectAPathFragment/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "rule" has no observable output`,
	)
}

func TestRunConformance_AcceptsTextInsideAFile(t *testing.T) {
	c := fakeConformance()
	delete(c.ExpectedPaths, spec.KindRule)
	c.ExpectedText = map[spec.Kind]FileText{spec.KindRule: {Path: ".fake/r1.md", AnyOf: []string{"absent", "rule body"}}}
	RunConformance(t, c)
}

func TestRunConformance_FailsWhenTheTextIsMissing(t *testing.T) {
	c := fakeConformance()
	delete(c.ExpectedPaths, spec.KindRule)
	c.ExpectedText = map[spec.Kind]FileText{spec.KindRule: {Path: ".fake/r1.md", AnyOf: []string{"absent"}}}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsWhenTheTextIsMissing/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "rule" has no observable output: none of ["absent"] in .fake/r1.md`,
	)
}

func TestRunConformance_FailsWhenTheTextFileIsMissing(t *testing.T) {
	c := fakeConformance()
	delete(c.ExpectedPaths, spec.KindRule)
	c.ExpectedText = map[spec.Kind]FileText{spec.KindRule: {Path: ".fake/missing.md", AnyOf: []string{"rule body"}}}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsWhenTheTextFileIsMissing/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "rule" has no observable output`,
	)
}

func TestRunConformance_FailsWhenAnUnwrittenKindWritesAFile(t *testing.T) {
	c := fakeConformance()
	delete(c.ExpectedPaths, spec.KindHook)
	c.UnwrittenKinds = []spec.Kind{spec.KindHook}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsWhenAnUnwrittenKindWritesAFile/CapabilityMatrixCoversEveryDeclaredKind",
		"UnwrittenKinds [hook] wrote files [.fake/hooks.json]",
	)
}

// emptyFileFakeAdapter also writes a zero-byte .fake/empty.md.
type emptyFileFakeAdapter struct{ fakeAdapter }

func (a emptyFileFakeAdapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := a.fakeAdapter.Emit(sess, b, cfg, dryRun); err != nil || len(b.Rules) == 0 {
		return err
	}
	return os.WriteFile(filepath.Join(".fake", "empty.md"), nil, 0o644)
}

func TestRunConformance_ExactPathsRejectAnEmptyFile(t *testing.T) {
	c := fakeConformance()
	c.Adapter = emptyFileFakeAdapter{}
	c.ExactPaths = true
	c.ExpectedPaths[spec.KindRule] = []string{".fake/empty.md"}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_ExactPathsRejectAnEmptyFile/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "rule" has no observable output`,
	)
}

func TestRunConformance_FailsOnAKindWithBothTextAndPaths(t *testing.T) {
	c := fakeConformance()
	c.ExpectedText = map[spec.Kind]FileText{spec.KindRule: {Path: ".fake/r1.md", AnyOf: []string{"rule body"}}}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsOnAKindWithBothTextAndPaths/CapabilityMatrixCoversEveryDeclaredKind",
		`kind "rule" is in both ExpectedText and ExpectedPaths`,
	)
}

func TestRunConformance_FailsOnUndeclaredTextEvidence(t *testing.T) {
	c := fakeConformance()
	c.ExpectedText = map[spec.Kind]FileText{spec.KindAgent: {Path: ".fake/r1.md", AnyOf: []string{"rule body"}}}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsOnUndeclaredTextEvidence/CapabilityMatrixCoversEveryDeclaredKind",
		`ExpectedText names kind "agent", which the adapter does not declare`,
	)
}

// entryPointFakeAdapter always writes an entry point, even for an empty
// bundle.
type entryPointFakeAdapter struct{ fakeAdapter }

func (a entryPointFakeAdapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	if err := os.MkdirAll(".fake", 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(".fake", "AGENTS.md"), []byte(header.With("entry", header.FormatMarkdown)), 0o644); err != nil {
		return err
	}
	return a.fakeAdapter.Emit(sess, b, cfg, dryRun)
}

func TestRunConformance_AcceptsTheFilesAnEmptyBundleAlwaysWrites(t *testing.T) {
	c := fakeConformance()
	c.Adapter = entryPointFakeAdapter{}
	c.EmptyBundlePaths = []string{".fake/AGENTS.md"}
	RunConformance(t, c)
}

func TestRunConformance_FailsWhenAnEmptyBundleWritesAnUnlistedFile(t *testing.T) {
	c := fakeConformance()
	c.Adapter = entryPointFakeAdapter{}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsWhenAnEmptyBundleWritesAnUnlistedFile/EmptyBundle_WritesNothing",
		"expected an empty directory for an empty bundle",
	)
}

func TestRunConformance_FailsWhenAnEmptyBundleSkipsAListedFile(t *testing.T) {
	c := fakeConformance()
	c.EmptyBundlePaths = []string{".fake/AGENTS.md"}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_FailsWhenAnEmptyBundleSkipsAListedFile/EmptyBundle_WritesNothing",
		"expected an empty bundle to write exactly [.fake/AGENTS.md], got []",
	)
}

func TestRunConformance_ExactPathsRejectADirectory(t *testing.T) {
	c := fakeConformance()
	c.ExactPaths = true
	c.ExpectedPaths[spec.KindRule] = []string{".fake"}
	expectConformanceFailure(t, c,
		"--- FAIL: TestRunConformance_ExactPathsRejectADirectory/CapabilityMatrixCoversEveryDeclaredKind",
		`declared kind "rule" has no observable output`,
	)
}
