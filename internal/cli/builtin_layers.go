package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/builtins"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const layerNameBuiltin = spec.BuiltinLayerName

type builtinRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type specSourceRef struct {
	Kind    string      `json:"kind"`
	Name    string      `json:"name"`
	Path    string      `json:"path"`
	Layer   string      `json:"layer,omitempty"`
	Builtin *builtinRef `json:"builtin,omitempty"`
}

// listedSpec is a spec as list --json prints it: its source, and the
// lower-layer spec it changes when it is a local one.
type listedSpec struct {
	specSourceRef
	Overrides *overriddenRef `json:"overrides,omitempty"`
}

// overriddenRef names the spec a local one of the same kind and name
// merges into.
type overriddenRef struct {
	Layer string `json:"layer"`
	Path  string `json:"path,omitempty"`
}

// entryOverrides returns the spec e changes, or nil when e stands alone.
func entryOverrides(e spec.Entry) *overriddenRef {
	if e.Base == nil {
		return nil
	}
	layer := e.Base.Layer
	if layer == "" {
		layer = layerNameProject
	}
	ref := &overriddenRef{Layer: layer}
	if builtinForEntry(*e.Base) == nil {
		ref.Path = filepath.ToSlash(e.Base.Path)
	}
	return ref
}

type builtinMaterialization struct {
	name    string
	root    string
	cleanup func() error
}

type builtinLayerResolver struct {
	mu     sync.Mutex
	cache  map[string]builtinMaterialization
	policy builtins.CachePolicy
}

var ordinaryBuiltinLayers builtinLayerResolver

func newPreviewBuiltinLayerResolver() *builtinLayerResolver {
	return &builtinLayerResolver{policy: builtins.CacheReadOnly}
}

func validateBuiltinNames(names []string, source string) error {
	for _, name := range names {
		if !slices.Contains(builtins.Names(), name) {
			return errs.Coded(errs.CodeConfigDecode, "%s: builtins: unknown name %q; valid names: %s", source, name, strings.Join(builtins.Names(), ", "))
		}
	}
	return nil
}

func (r *builtinLayerResolver) resolve(names []string, projectRoot string) ([]spec.Layer, error) {
	if r == nil {
		r = &ordinaryBuiltinLayers
	}
	if err := validateBuiltinNames(names, "builtins"); err != nil {
		return nil, err
	}
	var layers []spec.Layer
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		root, err := r.materialize(name)
		if err != nil {
			return nil, err
		}
		layers = append(layers, spec.Layer{Name: layerNameBuiltin, BuiltinName: name, Root: root, Sources: defaultLayerSources(), IncludeRoot: projectRoot, RuleRoot: projectRoot})
	}
	return layers, nil
}

func materializeBuiltin(name string) (string, error) {
	return ordinaryBuiltinLayers.materialize(name)
}

func (r *builtinLayerResolver) materialize(name string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cacheDir, _ := os.UserCacheDir()
	key := cacheDir + "\x00" + name
	if m, ok := r.cache[key]; ok {
		if builtins.IsIntact(name, m.root) {
			return m.root, nil
		}
		if err := m.cleanup(); err != nil {
			return "", fmt.Errorf("replace builtin %s: %w", name, err)
		}
		delete(r.cache, key)
	}
	root, cleanup, err := builtins.MaterializeWithCachePolicy(name, r.policy)
	if err != nil {
		return "", fmt.Errorf("materialize builtin %s: %w", name, err)
	}
	if r.cache == nil {
		r.cache = make(map[string]builtinMaterialization)
	}
	r.cache[key] = builtinMaterialization{name: name, root: root, cleanup: cleanup}
	return root, nil
}

// A failed project flag check returns before RunE can release its builtin layers.
func cleanupFailedProjectCheck(err *error) {
	if *err != nil {
		*err = errors.Join(*err, cleanupBuiltinLayers())
	}
}

func cleanupBuiltinLayers() error {
	return ordinaryBuiltinLayers.Close()
}

func (r *builtinLayerResolver) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	for _, m := range r.cache {
		err = errors.Join(err, m.cleanup())
	}
	r.cache = nil
	return err
}

func builtinVersion() string {
	if version, err := normalizeReleaseVersion(runningVersion); err == nil {
		return version
	}
	return "dev"
}

func builtinForEntry(e spec.Entry) *builtinRef {
	if e.Layer != layerNameBuiltin {
		return nil
	}
	if e.BuiltinName != "" {
		return &builtinRef{Name: e.BuiltinName, Version: builtinVersion()}
	}
	ordinaryBuiltinLayers.mu.Lock()
	defer ordinaryBuiltinLayers.mu.Unlock()
	for _, m := range ordinaryBuiltinLayers.cache {
		if filealias.PathWithin(m.root, e.Path) {
			return &builtinRef{Name: m.name, Version: builtinVersion()}
		}
	}
	return &builtinRef{Name: e.Name, Version: builtinVersion()}
}

func (b builtinRef) String() string {
	version := b.Version
	if version != "dev" {
		version = "v" + version
	}
	return "builtin:" + b.Name + " (agnostic-ai " + version + ")"
}

func entrySourceRef(e spec.Entry) specSourceRef {
	r := specSourceRef{Kind: string(e.Kind), Name: e.Name, Path: filepath.ToSlash(e.Path), Layer: e.Layer, Builtin: builtinForEntry(e)}
	if r.Builtin != nil {
		r.Path = ""
	}
	return r
}

func entrySourceText(e spec.Entry) string {
	if b := builtinForEntry(e); b != nil {
		return b.String()
	}
	return filepath.ToSlash(e.Path)
}

func withoutBuiltinEntries(b spec.Bundle) spec.Bundle {
	for _, entries := range []*[]spec.Entry{
		&b.Agents, &b.Skills, &b.Rules, &b.Hooks, &b.MCPs, &b.Commands,
		&b.Settings, &b.Reviews, &b.Environments, &b.Ignores, &b.Shadowed,
	} {
		*entries = slices.DeleteFunc(slices.Clone(*entries), func(e spec.Entry) bool { return e.Layer == layerNameBuiltin })
	}
	return b
}

func withoutBuiltinLayers(layers []spec.Layer) []spec.Layer {
	return slices.DeleteFunc(slices.Clone(layers), func(l spec.Layer) bool { return l.Name == layerNameBuiltin })
}

func withoutBuiltinFindings(findings []lintFinding, b spec.Bundle) []lintFinding {
	paths := map[string]bool{}
	for _, e := range append(b.All(), b.Shadowed...) {
		if e.Layer == layerNameBuiltin {
			paths[filepath.Clean(e.Path)] = true
		}
	}
	return slices.DeleteFunc(findings, func(f lintFinding) bool { return paths[filepath.Clean(f.Path)] })
}
