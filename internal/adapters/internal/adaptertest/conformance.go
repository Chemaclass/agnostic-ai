package adaptertest

import (
	"cmp"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Adapter is the part of a target adapter the conformance suite drives.
// It is declared here because importing internal/adapters from a test
// helper would cycle through every adapter's tests.
type Adapter interface {
	Capabilities() []spec.Kind
	Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error
}

// Conformance describes one adapter for RunConformance.
type Conformance struct {
	Adapter Adapter
	// Bundle holds every kind the adapter declares and no other kind.
	Bundle spec.Bundle
	// Config is what Bundle is emitted with; nil means an empty config.
	Config *config.Config
	// NoWarningsConfig and HeaderConfig replace Config for one check
	// when set.
	NoWarningsConfig *config.Config
	HeaderConfig     *config.Config
	// ExpectedPaths lists, for each declared kind, emitted paths that
	// prove the kind was written. One present path is enough.
	ExpectedPaths map[spec.Kind][]string
	// ExpectedText proves a declared kind by text inside one emitted
	// file instead, for a kind that shares its file with others or has
	// no file of its own. A kind takes ExpectedPaths or ExpectedText,
	// not both.
	ExpectedText map[spec.Kind]FileText
	// ExactPaths matches each expected path as a whole path to a non-empty
	// regular file, instead of a fragment of any emitted path. One match
	// per kind is still enough.
	ExactPaths bool
	// UnwrittenKinds names declared kinds the adapter writes no file of
	// its own for. The kit-sink entries of those kinds alone must write
	// no file, and when the list holds every declared kind, neither may
	// the whole kit-sink bundle.
	UnwrittenKinds []spec.Kind
	// EmptyBundlePaths lists the files the adapter writes even for an
	// empty bundle, such as an entry point it always owns. The empty-bundle
	// check then requires exactly these files.
	EmptyBundlePaths []string
	// HeaderlessSuffixes names the file endings of formats with no
	// comment syntax. Those files carry no provenance header, but must
	// not be empty.
	HeaderlessSuffixes []string
}

// FileText is emitted text that proves a kind: Path holds any of AnyOf.
type FileText struct {
	Path  string
	AnyOf []string
}

// RunConformance runs the contract every adapter keeps, one subtest per
// check.
func RunConformance(t *testing.T, c Conformance) {
	t.Helper()
	cfg := c.Config
	if cfg == nil {
		cfg = &config.Config{}
	}
	t.Run("CapabilityMatrixCoversEveryDeclaredKind", func(t *testing.T) {
		dir := testutil.TempCwd(t)
		emitBundle(t, c.Adapter, c.Bundle, cfg)
		assertDeclaredKindsEmitted(t, c, dir)
		if len(c.UnwrittenKinds) > 0 {
			assertUnwrittenKindsWriteNoFile(t, c, cfg)
		}
	})
	t.Run("NoCapabilityWarningsForKitSinkBundle", func(t *testing.T) {
		testutil.TempCwd(t)
		warnCfg := *cmp.Or(c.NoWarningsConfig, cfg)
		// An empty mode means warn too; setting it keeps the check off that default.
		warnCfg.OnUnsupported = emit.OnUnsupportedWarn
		notes := emitBundle(t, c.Adapter, c.Bundle, &warnCfg)
		if got := notes.PendingCapabilityWarningsCount(); got != 0 {
			t.Errorf("expected no capability warnings for the kit-sink bundle, got %d", got)
		}
	})
	t.Run("ProvenanceHeaderOnEveryEmittedFile", func(t *testing.T) {
		dir := testutil.TempCwd(t)
		emitBundle(t, c.Adapter, c.Bundle, cmp.Or(c.HeaderConfig, cfg))
		if writesNoFile(c) {
			if paths := testutil.WalkRel(t, dir); len(paths) != 0 {
				t.Errorf("expected no file, since every declared kind is in UnwrittenKinds, got %v", paths)
			}
			return
		}
		assertProvenanceHeaders(t, dir, c.HeaderlessSuffixes)
	})
	t.Run("UnsupportedKindsWarn", func(t *testing.T) {
		unsupported := slices.DeleteFunc(slices.Clone(spec.AllKinds), func(k spec.Kind) bool {
			return slices.Contains(c.Adapter.Capabilities(), k)
		})
		if len(unsupported) == 0 {
			t.Skip("the adapter declares every kind")
		}
		testutil.TempCwd(t)
		notes := emitBundle(t, c.Adapter, probeBundle(t, unsupported), &config.Config{OnUnsupported: emit.OnUnsupportedWarn})
		if got := notes.PendingCapabilityWarningsCount(); got != len(unsupported) {
			t.Errorf("expected %d capability warnings (%v), got %d", len(unsupported), unsupported, got)
		}
	})
	t.Run("EmptyBundle_WritesNothing", func(t *testing.T) {
		dir := testutil.TempCwd(t)
		emitBundle(t, c.Adapter, spec.NewBundle(nil), &config.Config{})
		if len(c.EmptyBundlePaths) > 0 {
			assertWritesExactly(t, dir, c.EmptyBundlePaths, c.HeaderlessSuffixes)
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("expected an empty directory for an empty bundle, got %v", entries)
		}
	})
}

func emitBundle(t *testing.T, a Adapter, b spec.Bundle, cfg *config.Config) *emit.Notes {
	t.Helper()
	notes := emit.NewNotes(io.Discard)
	if err := a.Emit(emit.NewSession(notes), b, cfg, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	return notes
}

func assertDeclaredKindsEmitted(t *testing.T, c Conformance, dir string) {
	t.Helper()
	declared := c.Adapter.Capabilities()
	if dups := repeatedKinds(declared); len(dups) > 0 {
		t.Errorf("Capabilities() lists %v more than once", dups)
	}
	paths := testutil.WalkRel(t, dir)
	emitted := func(m string) bool { return PathSetContains(paths, m) }
	if c.ExactPaths {
		emitted = func(m string) bool {
			info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m)))
			return err == nil && info.Mode().IsRegular() && info.Size() > 0
		}
	}
	for _, k := range declared {
		if slices.Contains(c.UnwrittenKinds, k) {
			continue
		}
		if text, ok := c.ExpectedText[k]; ok {
			assertFileHoldsText(t, k, dir, text)
			continue
		}
		matchers := c.ExpectedPaths[k]
		if len(matchers) == 0 {
			t.Errorf("declared kind %q has no expected path in ExpectedPaths", k)
			continue
		}
		if !slices.ContainsFunc(matchers, emitted) {
			t.Errorf("declared kind %q has no observable output: none of %v in paths %v", k, matchers, paths)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c.ExpectedPaths)) {
		if !slices.Contains(declared, k) {
			t.Errorf("ExpectedPaths names kind %q, which the adapter does not declare", k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c.ExpectedText)) {
		if !slices.Contains(declared, k) {
			t.Errorf("ExpectedText names kind %q, which the adapter does not declare", k)
		}
		if _, ok := c.ExpectedPaths[k]; ok {
			t.Errorf("kind %q is in both ExpectedText and ExpectedPaths", k)
		}
		if slices.Contains(c.UnwrittenKinds, k) {
			t.Errorf("kind %q is in both ExpectedText and UnwrittenKinds", k)
		}
	}
	for _, k := range c.UnwrittenKinds {
		if !slices.Contains(declared, k) {
			t.Errorf("UnwrittenKinds names kind %q, which the adapter does not declare", k)
		}
		if _, ok := c.ExpectedPaths[k]; ok {
			t.Errorf("kind %q is in both UnwrittenKinds and ExpectedPaths", k)
		}
	}
}

func assertFileHoldsText(t *testing.T, k spec.Kind, dir string, text FileText) {
	t.Helper()
	if len(text.AnyOf) == 0 {
		t.Errorf("declared kind %q has no text in ExpectedText", k)
		return
	}
	if slices.Contains(text.AnyOf, "") {
		t.Errorf("declared kind %q has an empty string in ExpectedText, which any file holds", k)
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(text.Path)))
	if err != nil {
		t.Errorf("declared kind %q has no observable output: %v", k, err)
		return
	}
	if !slices.ContainsFunc(text.AnyOf, func(s string) bool { return strings.Contains(string(data), s) }) {
		t.Errorf("declared kind %q has no observable output: none of %q in %s:\n%s", k, text.AnyOf, text.Path, data)
	}
}

func assertUnwrittenKindsWriteNoFile(t *testing.T, c Conformance, cfg *config.Config) {
	t.Helper()
	dir := testutil.TempCwd(t)
	entries := slices.DeleteFunc(c.Bundle.All(), func(e spec.Entry) bool { return !slices.Contains(c.UnwrittenKinds, e.Kind) })
	emitBundle(t, c.Adapter, spec.NewBundle(entries), cfg)
	if paths := testutil.WalkRel(t, dir); len(paths) != 0 {
		t.Errorf("UnwrittenKinds %v wrote files %v", c.UnwrittenKinds, paths)
	}
}

func writesNoFile(c Conformance) bool {
	return !slices.ContainsFunc(c.Adapter.Capabilities(), func(k spec.Kind) bool {
		return !slices.Contains(c.UnwrittenKinds, k)
	})
}

func assertProvenanceHeaders(t *testing.T, dir string, headerless []string) {
	t.Helper()
	var checked int
	for _, rel := range testutil.WalkRel(t, dir) {
		if strings.HasPrefix(rel, ".agnostic-ai/") {
			continue
		}
		if assertProvenance(t, dir, rel, headerless) {
			checked++
		}
	}
	if checked == 0 {
		t.Fatalf("no header-bearing files inspected; the kit-sink bundle likely emitted nothing")
	}
}

// assertProvenance reports whether rel carries the provenance header. A
// file with a headerless suffix only has to be non-empty.
func assertProvenance(t *testing.T, dir, rel string, headerless []string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(headerless, func(suffix string) bool { return strings.HasSuffix(rel, suffix) }) {
		if len(data) == 0 {
			t.Errorf("expected non-empty output %s", rel)
		}
		return false
	}
	if !header.Has(string(data)) {
		t.Errorf("missing provenance header in %s:\n%s", rel, HeadFor(t, data))
		return false
	}
	return true
}

func assertWritesExactly(t *testing.T, dir string, want, headerless []string) {
	t.Helper()
	want = slices.Sorted(slices.Values(want))
	parents := map[string]bool{}
	for _, p := range want {
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			parents[d] = true
		}
	}
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !d.IsDir() {
			files = append(files, rel)
		} else if !parents[rel] {
			t.Errorf("expected no folder %s for an empty bundle", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	if !slices.Equal(files, want) {
		t.Errorf("expected an empty bundle to write exactly %v, got %v", want, files)
	}
	for _, rel := range want {
		if slices.Contains(files, rel) {
			assertProvenance(t, dir, rel, headerless)
		}
	}
}

func repeatedKinds(kinds []spec.Kind) []spec.Kind {
	var dups []spec.Kind
	for i, k := range kinds {
		if slices.Contains(kinds[:i], k) && !slices.Contains(dups, k) {
			dups = append(dups, k)
		}
	}
	return dups
}

func probeBundle(t *testing.T, kinds []spec.Kind) spec.Bundle {
	t.Helper()
	entries := make([]spec.Entry, 0, len(kinds))
	for _, k := range kinds {
		e, ok := probeEntries[k]
		if !ok {
			t.Fatalf("no probe entry for kind %q", k)
		}
		entries = append(entries, e)
	}
	return spec.NewBundle(entries)
}

var probeEntries = map[spec.Kind]spec.Entry{
	spec.KindAgent:       {Kind: spec.KindAgent, Name: "probe", Path: "agents/probe.md", Body: "probe agent body"},
	spec.KindSkill:       {Kind: spec.KindSkill, Name: "probe", Path: "skills/probe/SKILL.md", Body: "probe skill body"},
	spec.KindRule:        {Kind: spec.KindRule, Name: "probe", Path: "rules/probe.md", Body: "probe rule body"},
	spec.KindHook:        {Kind: spec.KindHook, Name: "probe", Meta: map[string]any{"event": "PostToolUse", "command": "echo probe"}},
	spec.KindMCP:         {Kind: spec.KindMCP, Name: "probe", Meta: map[string]any{"command": "probe"}},
	spec.KindCommand:     {Kind: spec.KindCommand, Name: "probe", Path: "commands/probe.md", Body: "probe command body"},
	spec.KindSettings:    {Kind: spec.KindSettings, Name: "probe", Path: "settings/probe.yaml"},
	spec.KindReview:      {Kind: spec.KindReview, Name: "probe", Path: "reviews/probe.md", Body: "probe review body"},
	spec.KindEnvironment: {Kind: spec.KindEnvironment, Name: "probe", Path: "environments/probe.yaml", Meta: map[string]any{"name": "probe", "install": "true"}},
	spec.KindIgnore:      {Kind: spec.KindIgnore, Name: "probe", Path: "ignore/probe.md", Body: "*.env"},
}
