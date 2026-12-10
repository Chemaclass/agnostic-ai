package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestPreviewBuiltinLayerResolver_OwnsItsFallback(t *testing.T) {
	builtinCache(t, false)
	t.Cleanup(func() {
		if err := cleanupBuiltinLayers(); err != nil {
			t.Error(err)
		}
	})
	ordinary, err := materializeBuiltin("memory")
	if err != nil {
		t.Fatal(err)
	}
	preview := newPreviewBuiltinLayerResolver()
	t.Cleanup(func() {
		if err := preview.Close(); err != nil {
			t.Error(err)
		}
	})
	projectRoot := t.TempDir()
	cfg := &config.Config{Builtins: []string{"memory"}}
	layers, err := resolveLayersWithBuiltins(projectRoot, cfg, preview, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	root := layers[0].Root
	if root == ordinary {
		t.Fatal("preview reused an ordinary fallback")
	}
	again, err := resolveLayersWithBuiltins(projectRoot, cfg, preview, os.Stderr)
	if err != nil || len(again) == 0 || again[0].Root != root {
		t.Fatalf("preview did not reuse its fallback: %v, %v", again, err)
	}

	bundle, err := spec.LoadLayered(layers[:1])
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Rules) == 0 {
		t.Fatal("memory builtin loaded no rules")
	}
	for _, rule := range bundle.Rules {
		if ref := builtinForEntry(rule); ref == nil || ref.Name != "memory" {
			t.Errorf("provenance for %q = %+v, want memory", rule.Name, ref)
		}
	}
	if err := preview.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("preview fallback survived close: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ordinary, ".complete")); err != nil {
		t.Errorf("ordinary fallback was removed: %v", err)
	}
}

func TestImportDryRun_LeavesOrdinaryBuiltinFallbackInUse(t *testing.T) {
	builtinProject(t, "memory")
	builtinCache(t, false)
	ordinary, err := materializeBuiltin("memory")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".claude/rules/example.md", "An ordinary rule.\n")
	if out, err := useOutput(t, "import", "claude", "--dry-run"); err != nil {
		t.Fatalf("import preview: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(ordinary, ".complete")); err != nil {
		t.Errorf("ordinary fallback was removed: %v", err)
	}
}

func TestUseDryRun_DoesNotCacheUserBuiltinsDuringNameClashChecks(t *testing.T) {
	builtinProject(t, "")
	builtinCache(t, true)
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(os.Getenv(envUserRoot), config.ConfigFileName), "version: 1\nbuiltins: [memory]\n")
	if out, err := useOutput(t, "use", "qwen", "--dry-run"); err != nil {
		t.Fatalf("use preview: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(cache, "agnostic-ai", "builtins")); !os.IsNotExist(err) {
		t.Errorf("the preview changed the builtins cache: %v", err)
	}
}
