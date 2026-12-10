# Architecture

[Contributor docs](README.md)

Each adapter writes configuration for one coding tool.

## Code layout

```
agnostic-ai/
├── cmd/agnostic-ai/main.go         # entry point
├── internal/
│   ├── cli/                        # command definitions; gitignore helper; watch loop
│   ├── config/                     # agnostic-ai.yaml loader
│   ├── spec/                       # loads Markdown/YAML specs and folder-specific rules
│   └── adapters/
│       ├── adapter.go              # Adapter interface + registry
│       ├── internal/emit/          # shared write helpers (capture/recording/backup, MCP, output paths)
│       ├── header/                 # source-header helper shared across adapters
│       ├── claudehooks/            # Claude settings.json hook schema (shared by emit + import)
│       ├── external/               # adapter for external plugin programs
│       └── <target>/              # one package per built-in target
├── .agnostic-ai/                   # source specs used by this repository
├── docs/                           # user docs, internal docs, examples
└── Makefile
```

## Data flow

The CLI loads configuration and source specs, selects targets, and calls each adapter to write files. Project specs combine pack defaults, project sources, and personal project overrides. Native user-level sync is a separate path. See [layered specs](../site/content/docs/configuration-reference.md#layered-specs).

### Config layer

```
agnostic-ai.yaml          (committed; team defaults)
  + agnostic-ai.local.yaml (optional, gitignored; per-machine overrides)
        │
        ▼  merge nested maps; replace scalar values and lists
   config.Load ──► *config.Config (defaults applied)
```

Legacy `agnostic.config.yaml` still loads, with one rename warning on stderr.

### Spec layer

```
agents/*.md   ─┐
skills/*.md   ─┤
rules/*.md    ─┼─► spec.LoadLayered ─► spec.Bundle
hooks/*.yaml  ─┤                       (Entries grouped by Kind; each Scope comes from its folder)
mcps/*.yaml   ─┘
```

### Emit layer

```
(Session, Config, spec.Bundle) ──► adapter.Emit(session, bundle, config, dryRun)
```

Each [target page](../site/content/docs/targets/_index.md) lists its outputs.

## Emit modes

The shared `emit` package stores each run's flags and buffers in a `Session`. A mutex protects concurrent operations. Its modes include:

| Mode | Effect | Used by |
|------|--------|---------|
| capture | skips file writes; records `(path, content)` pairs | `sync --check`, `doctor`, `revert` |
| recording | still writes files; records paths only | `sync` with gitignore enabled |
| backup | copies `<path>` → `<path>.bak` before overwrite | `sync --backup` |

Modes can run together. A sync can record paths for `.gitignore` and back up overwritten files.

`sync --watch` reruns sync when sources change. By default, fsnotify watches every source directory and both config files, `agnostic-ai.yaml` and `agnostic-ai.local.yaml`. It groups changes received within 50 ms. Use `--watch-poll` to check modification times every 200 ms on filesystems where fsnotify is unreliable.

## Core types

### `spec.Entry`

```go
type Entry struct {
    Kind  Kind             // One of the ten kinds in spec.AllKinds
    Name  string            // identifier
    Path  string            // source file path (for errors and tracing output)
    Scope string            // folder scope from source layout
    Layer string            // project source: pack:<name> | project | local
    Meta  map[string]any    // frontmatter or YAML fields
    Body  string            // markdown body (empty for hooks/mcps)
}

// Entry also carries MetaKeys and MetaStyles (frontmatter key order
// and YAML scalar styles) so a round-trip keeps the author's formatting.
```

Each spec file becomes one `Entry`. Adapters consume `spec.Bundle` (entries grouped by `Kind`).

### `Adapter` interface

```go
type Adapter interface {
    Name() string
    Capabilities() []spec.Kind
    Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error
}
```

Adapters store no mutable state. Call `New()` once and `Emit` for each sync.

Adapters can implement extra interfaces for features that only some tools support. See [optional adapter interfaces](adding-adapters.md#optional-adapter-interfaces).

### `config.Config`

Mirrors `agnostic-ai.yaml`. See [internal/config/config.go](../../internal/config/config.go) for the full type and [Configuration](../site/content/docs/configuration.md) for user-facing fields.

## Registry

`internal/adapters/adapter.go` holds the `name → Adapter` map. Register a new package here to make its adapter available. See [adding-adapters.md](adding-adapters.md).

## Boundaries

| Package | Responsibility |
|---------|---------------|
| `cmd/` | entry point, no logic |
| `internal/cli/` | read flags and coordinate commands |
| `internal/spec/`, `internal/config/` | parsing, no adapter knowledge |
| `internal/projectfs/` | project file reads, link checks, and preview path mapping |
| `internal/adapters/<target>/` | write files without parsing source specs |
| `internal/adapters/internal/emit/` | shared write helpers |

Adapter packages do not import each other.
