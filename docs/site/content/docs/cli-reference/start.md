+++
title = "Start a project"
description = "Commands that set up a project, create specs, and list what loads."
weight = 10

[extra]
group = "Reference"

[extra.moved]
import = "@/docs/cli-reference/import.md#import"
import-behavior = "@/docs/cli-reference/import.md#import-behavior"
keep-existing-specs = "@/docs/cli-reference/import.md#keep-existing-specs"
bring-tool-edits-back = "@/docs/cli-reference/import.md#bring-tool-edits-back"
files-and-source-order = "@/docs/cli-reference/import.md#files-and-source-order"
filename-prefix-reclassification = "@/docs/cli-reference/import.md#filename-prefix-reclassification"
import-reconcile = "@/docs/cli-reference/import.md#import-reconcile"
+++

# Start a project

## Import {#import .legacy-anchor}

## Import behavior {#import-behavior .legacy-anchor}

## Keep existing specs {#keep-existing-specs .legacy-anchor}

## Bring tool edits back {#bring-tool-edits-back .legacy-anchor}

## Files and source order {#files-and-source-order .legacy-anchor}

## Filename prefix reclassification {#filename-prefix-reclassification .legacy-anchor}

## Import reconcile {#import-reconcile .legacy-anchor}

`use <tool>` adds a tool and generates its files in one step; `init` and [`import`](@/docs/cli-reference/import.md#import) let you review existing instructions first. `new` creates a spec, and `list` shows what loads. Run them from the project root, and name the tools in scripts to skip interactive selection.

## use

Add an AI tool using the project's existing specs:

```bash
agnostic-ai use codex                  # switching to Codex this month
agnostic-ai use claude codex cursor    # a team on several tools
```

| Project state | What `use` does |
|---------------|-----------------|
| No `agnostic-ai.yaml` | Creates one enabling the detected tools plus the named ones. Imports their instructions, skills, agents, hooks, and MCP servers into `.agnostic-ai/`. Asks about the `.gitignore` block, as `init` does. |
| Existing project | Imports each named tool's own config, such as a hand-written `AGENTS.md`, then adds the tool to `targets`. |

- If an import would replace a spec with content that tool never read, `use` writes no spec, lists each one, and names the `agnostic-ai import <tool> --overwrite` command.
- If an import fails, `use` leaves that tool out of `targets` and names the retry command on the last line of the error. It prints `added <tool> to targets` only for a tool whose import passed.

It then syncs and shows what each added tool now reads:

```
✓ codex now reads, from .agnostic-ai/:
    instructions     AGENTS.md
    1 skill          .agents/skills/        review
    1 MCP server     .codex/config.toml     github
  edit .agnostic-ai/ and run agnostic-ai sync to change what every tool reads
```

The names column starts after the longest location, and a kind with one file in a tool's folder shows that folder.

The sync writes each tool's native files from `.agnostic-ai/`. An MCP file such as `.mcp.json` that `use` imported in the same run is written again without a backup when it holds the same servers. A file the import read in another form, and a generated file edited by hand before the run, are kept as `<file>.bak` and reported.

To see what `use` would do first, add `--dry-run`. It runs the same steps in a temporary copy of the project and prints the change to `agnostic-ai.yaml`, the import plan in the shape `import --dry-run` prints, and the files the sync would create, change, or remove. It also names the `.bak` copy the sync keeps of a hand edit, a hand edit it leaves in place because its `.bak` holds an earlier one, a generated file at an old path that it moves to a backup, the `.bak` copy it keeps of a JSON file before a spec replaces a value you wrote there, and a skill folder that `sync.shared-skills` turns into a link, or a link it turns back into a folder. Outside the project it lists only two kinds of write: a line it would add to `.git/info/exclude`, and the facts it would seed into an empty personal memory folder from the other one. A seed from Claude Code's own memory folder, and the empty personal memory folder repo mode creates, are not listed. It writes nothing: not the config, specs, ledger, lock file, or `.gitignore`, and nothing in your home folder.

```
$ agnostic-ai use codex --dry-run
would create agnostic-ai.yaml with targets: claude, codex
  would create .gitignore
import plan:
  would write .agnostic-ai/AGNOSTIC_AI.md
  would write .agnostic-ai/mcps/fs.yaml
dry-run: 2 files would be written
sync plan:
  would create .codex/config.toml
  would change .mcp.json
  would create AGENTS.md
  would change CLAUDE.md
✓ would sync 2 targets
nothing was written; run agnostic-ai use codex to write this plan
```

A `use` that would fail prints `dry-run: agnostic-ai use <tool> would fail; nothing was written`, then the error, and exits 1. That includes a spec file the real run refuses to read, such as a link to a file Git ignores: the dry run checks each spec it reads against the file in your project, where Git answers, so it stops with the same message. On Linux and macOS, a file or folder you cannot read stops it when the import or the spec load reads it, with the real run's message, and not when neither the import nor the sync touches it. A folder or file you cannot write stops it where the real run stops, such as a read-only spec folder, `.gitignore` or project folder, also with the real run's message. It also leaves out what the real run leaves out: a skill asset that is a link, and a skill folder that is a link. `--dry-run` with `--quiet` is refused, since the plan is the whole output. In a new project the dry run asks the `.gitignore` question, as the real run does, because the answer changes the plan.

A tool already in `targets` changes nothing, and an interrupted run finishes on the next try. A mistyped name suggests the closest one, and any other unknown name lists the tools `use` takes. With `--quiet`, `use` prints no list, and later runs do not print it for the tools that run added either. To remove a tool, edit `targets` by hand.

{% <details summary="When use refuses or stops"> %}

- A tool whose instructions file is in `sync.unmanaged` stops `use`, because importing it would copy that file to every tool. Import it by hand.
- If `use` is interrupted before its imports finish, `sync` stops until `use` runs again.
- It refuses to start a project inside an existing project's directory.
- It refuses to add a tool when `agnostic-ai.local.yaml` sets `targets`, because that list wins. Add the tool there.

{% </details> %}

## init

Create `agnostic-ai.yaml`, the managed `.gitignore` block, and `.agnostic-ai/AGNOSTIC_AI.md` with a placeholder note when it does not exist. Errors if `agnostic-ai.yaml` exists, or if a parent folder up to the Git root already holds a project, as `use` does. It creates only the source folders `--demo` or `--preset` fill; `new` and `import` create the rest.

```bash
echo "claude,codex" | agnostic-ai init
agnostic-ai sync
```

| Flag | Description |
|------|-------------|
| `[dir]` | Base directory for the source folders (`.` for the old root layout). Writes matching `sources:` paths and creates the folders; the default `.agnostic-ai/` writes none. Must be a folder inside the project: an absolute path, a path that leaves the project with `..` or through a symlink, and the name of a config file are refused. |
| `--memory` | Enable shared memory, confirmed by an `enabled shared memory` line, and start an empty project index, `.agnostic-ai/memory/MEMORY.md`. In Git with managed ignores, also write `memory.personal: repo` to a new `agnostic-ai.local.yaml`, never to an existing one. See [repo memory](@/docs/memory.md#one-store-per-repository) for Kilo Code. |
| `--demo` | Add example specs, one per source folder plus the `memory-curator` skill and two [spec guard hooks](@/docs/spec-format/hook-reference.md#spec-guard). The [`no-force-push` hook](@/docs/spec-format/hook-recipes.md#shared-hook-scripts) script goes to `.agnostic-ai/scripts/` whatever the base dir. Never overwrites files. |
| `--preset <name>` | Add starter specs for a stack: `go`, `ts-react`, `python`. Combines with `--demo` and `--all`. Never overwrites files. |
| `-a, --all` | Skip the target picker and enable every supported target, except `jules`, which closes on December 31, 2026. |
| `--gitignore[=on\|off]` | On by default: generated outputs go into a managed `.gitignore` block; `off` commits them. `true` and `false` work too, here and on `sync`. Write the value after `=`: `--gitignore off` stops with a hint, since `off` would read as the folder. |
| `--from <cli>` | Then import existing config from this [import source](@/docs/cli-reference/import.md#import), or `all`. An unknown source fails before anything is written. The next steps printed are the import's. |
| `--dry-run` | List the files it, and with `--from` the import, would write. |

{% <details summary="How init picks targets and offers an import"> %}

Without `--all`, `init` takes targets from a terminal prompt or a comma-separated list on stdin. Names match in any case. Unknown names error, with the closest name when one is near, and write nothing. The prompt preselects the first nonempty set below. Press Enter to accept it:

1. Tools the project uses, by a marker such as `.claude/`, a root `CLAUDE.md`, `.codex/`, `.gemini/`, `.cursor/`, or `.github/copilot-instructions.md`. A root `AGENTS.md` is not a marker, since most tools read it.
2. Tools whose CLI is on `PATH`, as [`doctor install`](@/docs/cli-reference/doctor.md#doctor) reports.
3. `claude` and `codex`.

With no terminal and nothing piped (CI), or an empty piped line, `init` enables that default and names it. If a root `AGENTS.md` exists and `codex` is not in the set, it suggests enabling it.

In a terminal, when the project has config an importer reads, or a root `AGENTS.md`, plain `init` offers to import it, as `--from all` does. Without a terminal, the summary lists the `agnostic-ai import <tool>` commands instead. `--all` and `--dry-run` skip the question.

The [first-sync picker](@/docs/cli-reference/sync.md#first-sync-target-picker) ticks only the tools it detects.

{% </details> %}

## list

Print all loaded specs as `kind<tab>name<tab>layer`; built-ins add their name and the running version, and a local spec that changes a shared one adds `overrides:<layer>`. With no specs, a hint goes to stderr and stdout stays empty.

A script that splits on tabs gets three fields on most lines and four on these two. `list --help` shows the same columns.

```text
rule	tone	local	overrides:project
skill	handoff	builtin	builtin:handoff (agnostic-ai v1.2.3)
```

Layers are `builtin`, `pack:<name>`, `project` and `local` in a project, and `user` and `user-local` at user scope. Releases up to v0.96.0 printed `project-user`, `global` and `global-local`.

| Flag | Description |
|------|-------------|
| `--scope user` | List the specs in effect from `$AGNOSTIC_AI_HOME` (default `~/.agnostic-ai`) and its `local/` overrides, including enabled built-ins. Works outside a project. |
| `--scope local` | List only your personal specs in this project, from `.agnostic-ai/local/`. |
| `--json` | Print an `entries` array of `kind`, `name`, `path`, and `layer`. A built-in has an empty `path` and a `builtin` object with `name` and `version`. A local spec that changes a shared one has an `overrides` object with that spec's `layer` and `path`. An empty scope prints an empty array. |

## new

Create one spec in its configured `sources:` directory. Kinds: `agent`, `skill`, `rule`, `hook`, `mcp`, `command`, `settings`, `review`, `environment`, and `ignore`. Hooks, MCP, settings, and environments use YAML. Other kinds use Markdown.

```bash
agnostic-ai new rule no-console-log     # → <rules>/no-console-log.md
agnostic-ai new hook fmt-on-save        # → <hooks>/fmt-on-save.yaml
agnostic-ai new rule payments-context --dir services/payments
agnostic-ai new rule scratch-notes --scope local   # → .agnostic-ai/local/rules/scratch-notes.md
agnostic-ai new rule my-style --scope user         # → ~/.agnostic-ai/rules/my-style.md
```

| Flag | Description |
|------|-------------|
| `--dry-run` | Preview the destination and exact content. `--quiet` keeps the preview. |
| `--scope <project\|local\|user>` | Where the spec lives. `project` (default) is shared with the team. `local` is yours in this project: see [local overrides](@/docs/local-overrides.md#add-a-spec). `user` is yours in every project and works from any directory: see [user configuration](@/docs/global-configuration.md#source-and-targets). |
| `--dir <dir>` | `new rule` only. Create a flat rule for a project-relative directory. `--scope <dir>` is the older spelling, still accepted with a deprecation warning on stderr. See [scoped context](@/docs/scoped-context.md). |

Names are lowercase slugs (`[a-z0-9][a-z0-9-]*`). Replace the `TODO` description and body afterward; `lint` reports the placeholder description as LINT031.

{% <details summary="Details: errors and empty templates"> %}
- Local destinations stay inside the project. Project destinations also stay there unless their `sources:` entry names an absolute folder elsewhere. With `--scope user`, the destination stays inside your user source folder, which can itself be a link.
- An existing destination, including a symlink, stops creation. `--dry-run` checks the same destination rules.
- Settings and environment templates hold only commented hints.
- An ignore spec excludes no paths until you add patterns.
{% </details> %}
