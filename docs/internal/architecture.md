# Architecture

[Contributor docs](README.md)

Each adapter writes configuration for one coding tool.

## Code layout

```
agnostic-ai/
├── cmd/agnostic-ai/main.go         # entry point
├── internal/
│   ├── cli/                        # command tree and each command's logic
│   ├── config/                     # agnostic-ai.yaml loader
│   ├── spec/                       # loads Markdown/YAML specs and folder-specific rules
│   ├── ...                         # more packages, listed under Boundaries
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
| `internal/adapters/` | the adapter interface, the target registry, and one package per target; adapters take a `spec.Bundle` and do not load source specs from disk; shared write helpers live in `internal/adapters/internal/emit/` |
| `internal/applypatch/` | reads the file operations out of a Codex `apply_patch` body |
| `internal/approvals/` | decides whether a tool call may be approved without the person |
| `internal/atomicfile/` | replaces a file whole, so a stop mid-write never leaves it short |
| `internal/authority/` | builds the view of which subject may perform which action on which target |
| `internal/buildstamp/` | reads the version and commit Go recorded in the running build, and tells a published release from any other build |
| `internal/builtins/` | the built-in specs embedded in the binary, and their cached copies |
| `internal/chromeidb/` | reads one record from a Chromium app's IndexedDB folder |
| `internal/cli/` | builds the command tree and holds each command's own logic (sync, watch, gitignore, import, lint, doctor, serve); reusable helpers go to leaf packages |
| `internal/companionapp/` | finds, installs and updates the companion app and the CLI it bundles, and looks up, verifies and installs releases for `upgrade` |
| `internal/config/` | loads and validates `agnostic-ai.yaml` and its local override, and resolves spec source paths without depending on adapters |
| `internal/conversations/` | lists, reopens and deletes chats from the coding tools' own stores |
| `internal/english/` | English word forms in messages, such as the plural suffix |
| `internal/envref/` | finds environment variable references and translates them between the spec form `${NAME}` and each tool's spelling |
| `internal/errs/` | stable, user-facing error codes |
| `internal/filealias/` | resolves paths and tells when two names reach the same file |
| `internal/filelock/` | exclusive locks on open files |
| `internal/filetxn/` | applies a set of file changes together, with a journal and checks that the files did not change meanwhile |
| `internal/gitexclude/` | serializes reads and writes of a repository's `info/exclude` |
| `internal/gitquery/` | answers the Git questions sync asks: repository location, tracked files, ignored paths |
| `internal/hookpaths/` | reads the files an edit touches out of a hook payload |
| `internal/hookrun/` | runs one hook command the way a target would and reads the result |
| `internal/importer/` | reads each tool's native files and turns them into specs for `import`; the `import` command and the project host stay in `internal/cli/`, and this package must not import `internal/cli` |
| `internal/jsonvalue/` | walks decoded values and compares them as JSON reads them, so numbers from YAML, TOML and JSON match |
| `internal/ledger/` | reads and replaces the sync state file, checks its paths, and compares file sums |
| `internal/localhttp/` | JSON replies and browser-origin checks for the local HTTP servers |
| `internal/lsp/` | a minimal language server for spec files |
| `internal/macos/` | reads which macOS this Mac runs |
| `internal/mailbox/` | stores and stages messages between local conversations |
| `internal/markdown/` | scans code fences, reads and shifts headings, and turns copied HTML into Markdown |
| `internal/mcpprobe/` | asks an MCP server which tools it offers |
| `internal/mdlink/` | finds and rewrites relative file links in Markdown |
| `internal/overview/` | builds the harness overview document |
| `internal/ownedprocess/` | starts a command as an owned process tree and cleans it up |
| `internal/permrule/` | parses a permission rule (`Tool` or `Tool(pattern)`) and decides whether a hook matcher or `if` rule fires for a tool call |
| `internal/preview/` | decides which text is safe to show in a preview, and masks credentials |
| `internal/projectfs/` | project file reads, link checks, and preview path mapping |
| `internal/runout/` | carries a command's output writers and verbosity through its context |
| `internal/shellquote/` | quotes text for POSIX shells |
| `internal/spec/` | loads and parses source specs, with no adapter knowledge |
| `internal/suggest/` | suggests the closest name to a mistyped one |
| `internal/term/` | terminal color detection and symbols |
| `internal/testutil/` | helpers shared across test files |
| `internal/textedit/` | edits YAML, JSONC and TOML text in place, reads frontmatter and TOML tables and records, and renders YAML values |

Adapter packages do not import each other.
