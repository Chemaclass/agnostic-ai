package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var benchVSCodeBudgetSink vscodeBudgetFiles

// BenchmarkLintVSCodeProjection measures projection after entry points have
// been rendered and while the lint report holds the sync record.
func BenchmarkLintVSCodeProjection(b *testing.B) {
	for _, n := range []int{100, 500} {
		b.Run(fmt.Sprintf("specs=%d", n), func(b *testing.B) {
			cfg, bundle := benchVSCodeProjectionProject(b, n)
			state := priorStateFile()
			defer holdCaptureState(state)()
			body, err := previewAgnosticBody()
			if err != nil {
				b.Fatal(err)
			}
			entries, err := renderEntryPointFiles(cfg, bundle, cfg.Targets, body, adapters.DiscardNotes)
			if err != nil {
				b.Fatal(err)
			}

			full := newTargetRenders(cfg, bundle, adapters.DiscardNotes)
			found, err := findRenderedCollisions(full, cfg, cfg.Targets, ".", state.Backups)
			if err != nil {
				b.Fatal(err)
			}
			omitted := benchUnrelatedVSCodeTargets(cfg.Targets, found.written)
			if len(omitted) == 0 || slices.Contains(omitted, "claude") {
				b.Fatalf("expected a limited render that includes Claude, omitting %v", omitted)
			}
			statusQuo := func() (vscodeBudgetFiles, error) {
				return projectedVSCodeFiles(cfg, bundle, entries)
			}
			proposed := func() (vscodeBudgetFiles, error) {
				renders := newTargetRenders(cfg, bundle, adapters.DiscardNotes)
				// Blank cache entries skip fixture targets with no relevant output.
				suffix := "\x00" + strings.Join(cfg.Targets, "\x00")
				for _, target := range omitted {
					renders.renders[target+suffix] = targetRender{}
				}
				found, err := findRenderedCollisions(renders, cfg, cfg.Targets, ".", state.Backups)
				if err != nil {
					return vscodeBudgetFiles{}, err
				}
				if len(renders.renders) != len(cfg.Targets) {
					return vscodeBudgetFiles{}, fmt.Errorf("limited render cache has %d entries for %d targets", len(renders.renders), len(cfg.Targets))
				}
				planned := runWrittenFiles(cfg.Targets, entries, found.written, found.winners)
				return benchSelectVSCodeInputs(cfg, planned, entries), nil
			}
			baseline := func() (vscodeBudgetFiles, error) {
				return benchSelectVSCodeInputs(cfg, entries, nil), nil
			}

			want, err := statusQuo()
			if err != nil {
				b.Fatal(err)
			}
			if want.native == nil || want.agents == nil || want.inlinesCopilotRules {
				b.Fatal("expected Claude's native instructions and the root AGENTS.md as the two projected inputs")
			}
			if got, err := proposed(); err != nil || !reflect.DeepEqual(got, want) {
				b.Fatalf("limited projection differs from the full projection: %v", err)
			}
			if got, _ := baseline(); got.native != nil || !reflect.DeepEqual(got.agents, want.agents) {
				b.Fatal("expected the entry-point-only baseline to miss Claude's native instructions")
			}

			for _, subject := range []struct {
				name    string
				project func() (vscodeBudgetFiles, error)
			}{
				{"status-quo", statusQuo},
				{"proposed", proposed},
				{"baseline", baseline},
			} {
				b.Run(subject.name, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for range b.N {
						got, err := subject.project()
						if err != nil {
							b.Fatal(err)
						}
						benchVSCodeBudgetSink = got
					}
					b.StopTimer()
					b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1000, "µs/call")
				})
			}
		})
	}
}

func benchVSCodeProjectionProject(b *testing.B, n int) (*config.Config, spec.Bundle) {
	b.Helper()
	root := benchProject(b, n)
	writeBenchFile(b, filepath.Join(root, "agnostic-ai.yaml"), benchConfigYAML()+`outputs:
  copilot:
    file: COPILOT.md
  claude:
    rules-file: .github/copilot-instructions.md
`)
	benchQuiet(b)
	benchChdir(b, root)
	if err := runSyncOnce(".", nil, false, false, "off", 0, runOutputWithNotes(io.Discard)); err != nil {
		b.Fatal(err)
	}
	return benchLoad(b, root)
}

func benchUnrelatedVSCodeTargets(targets []string, written map[string]map[string]string) []string {
	writers := map[string]bool{}
	for path, byTarget := range written {
		if adapters.IsNativeInstructionsFile(path, vscodeCopilotInstructions) || adapters.IsNativeInstructionsFile(path, "AGENTS.md") {
			for target := range byTarget {
				writers[target] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return writers[target] })
}

// The fixture plans both reads and has no Copilot rules-file override.
func benchSelectVSCodeInputs(cfg *config.Config, planned, entries []entryPointFile) vscodeBudgetFiles {
	var result vscodeBudgetFiles
	find := func(path string) *entryPointFile {
		for i := range planned {
			file := &planned[i]
			if cfg.IsUnmanaged(file.Path) || !adapters.IsNativeInstructionsFile(file.Path, path) {
				continue
			}
			for j := range entries {
				if entries[j].Content == file.Content && adapters.IsNativeInstructionsFile(entries[j].Path, path) {
					return &entries[j]
				}
			}
			return file
		}
		return nil
	}
	result.native = find(vscodeCopilotInstructions)
	if adapters.VSCodeReadsRootAgents(newProjectPredictingSession(), cfg) {
		result.agents = find("AGENTS.md")
	}
	return result
}
