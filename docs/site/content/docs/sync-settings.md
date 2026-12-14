+++
title = "Sync and gitignore settings"
description = "The sync and gitignore keys of agnostic-ai.yaml: collisions, shared skills, unmanaged paths, and the managed .gitignore block."
weight = 132

[extra]
group = "Reference"
+++

# Sync and gitignore settings

Use `sync` and `gitignore` in `agnostic-ai.yaml` to control how sync writes files and which paths it adds to `.gitignore`. See [Configuration](@/docs/configuration.md) for other keys.

## `sync`

Per-run flags such as `--diff`, `--format`, and `--jobs` have no config key ([`sync`](@/docs/cli-reference/sync.md#sync), [failing `--check`](@/docs/cli-reference/sync.md#reading-a-failing---check)).

| Key | Default | Effect |
|-----|---------|--------|
| [`collision-policy`](#synccollision-policy) | `prompt` | Two targets write one path. |
| [`target-overview`](#synctarget-overview) | `false` | List generated file locations in each entry-point file. |
| [`resolve-imports`](#syncresolve-imports) | `passthrough` | What tools that cannot resolve `@path` get. |
| [`dropped-summary`](#syncdropped-summary) | `false` | Summarize dropped and downgraded kinds. |
| [`shared-skills`](#syncshared-skills) | `false` | Link identical skill folders to one copy. |
| [`unmanaged`](#syncunmanaged) | empty | Paths sync never touches. |
| [`output-manifest`](#syncoutput-manifest) | `false` | Write `.agnostic-ai/outputs.lock`. |
| [`allow-global-names`](#syncallow-global-names) | empty | Shared user-level names that do not warn. |
| [`global-name-clash`](#syncglobal-name-clash) | `warn` | Warn about shared user-level names. |
| [`allow-outside-folders`](#syncallow-outside-folders) | empty | Folders outside the project sync may read without Git tracking them. User-level config only. |

### `sync.collision-policy` {#synccollision-policy}

Applies when two targets write different content to one path, such as `outputs.codex.rules-file: AGENTS.md` and `outputs.amp.rules-file: AGENTS.md`. Per-target override: `outputs.<target>.collision-policy`. When the targets that write one path disagree, the strictest value applies: `fail` over `prompt` over `prefer-spec`. So the file resolves as `prefer-spec` only when every target that writes it allows it. Every target in `targets:` counts toward that choice, even one that `-t` leaves out of the run.

| Value | Behavior |
|-------|----------|
| `prompt` | Default. Fail with an `output collision` error and a hint. |
| `prefer-spec` | The last tool in `targets:` that writes the file wins. Use in CI when the overlap is intentional. |
| `fail` | Hard error with no hint. |

```yaml
sync:
  collision-policy: prefer-spec
```

<details>
<summary>How prefer-spec reports</summary>

- `sync --check` expects the winning version.
- Sync prints one note per winning tool, naming the files it won and the tools it overrode.
- Reorder `targets:` to change the winner.

</details>

### `sync.target-overview` {#synctarget-overview}

When `true`, each entry-point file (`CLAUDE.md`, `AGENTS.md`, ...) gets a section listing where that tool's generated files live, following `outputs.<target>.*` overrides.

<details>
<summary>Target overview details</summary>

- A shared entry point such as `AGENTS.md` lists each reader in its own section.
- Sync rewrites the section between `<!-- agnostic-ai:target-overview:start -->` and `<!-- agnostic-ai:target-overview:end -->`. `import` removes it. Aider and external adapters get no section.

</details>

### `sync.resolve-imports` {#syncresolve-imports}

Controls standalone `@path` lines in `AGNOSTIC_AI.md` for tools that cannot resolve imports. Paths resolve from the project root. `CLAUDE.md` always keeps the line. An `@mention` inside a sentence or a fenced code block is untouched.

| Value | Tools that cannot resolve it get |
|-------|---------------------------|
| `passthrough` | Default. The `@`-line as written, as a dead reference. |
| `strip` | Nothing: the line is dropped. |
| `inline` | The file's content. A missing file fails the sync, and so do imports that add up to more than 8 MiB in one instructions file: each line counts its file again, so a line written twice counts twice. |

An `inline` path may leave the project by its spelling, such as `@../CONVENTIONS.md` or an absolute path, so a project inside a larger repository can import a file above it. Such a path must name a file its Git repository tracks, or land in a folder [`sync.allow-outside-folders`](#syncallow-outside-folders) lists. Sync stops on an untracked file outside the project folder, even one Git neither ignores nor shows, such as `~/.aws/credentials` when your home folder is a Git repository, and names the path, the repository and the key. It also stops on one that lands outside every Git repository, such as `@/etc/hosts`, where no ignore rule can mark a file private, and names the path and the key. Sync stops on a path that leaves the project through a link, or leads into a `.git` folder inside the project, or into any Git folder outside it, such as an outer repository's `@../.git/config`, a sibling clone's, a bare clone, or a Git directory under another name, since a Git config can hold a token. It names the path and where it leads, as it does for [spec files](@/docs/configuration-reference.md#sources). This covers `.agnostic-ai/AGNOSTIC_AI.md`, `.agnostic-ai/local/AGNOSTIC_AI.md` and the Junie guidelines file. `explain --inputs` leaves such a path out. Sync also stops on a path naming a file Git ignores, such as `.env`, which may hold secrets, from either instructions file, and names the generated file and the path; `lint` reports it as [LINT053](@/docs/cli-reference/lint-codes.md#linked-files), and `explain --inputs` leaves it out. A tracked file is never ignored, and outside a Git work tree, or without Git, no file is. A file your own ignore rules (`core.excludesFile` or `.git/info/exclude`) ignore stays ignored even when a committed `.gitignore` re-includes it, or a folder above it, with a `!` line, since a cloned repository could otherwise hand sync a file you ignore everywhere, such as `.env`. When Git runs inside a work tree but cannot answer, as in a checkout another user owns (`safe.directory`) or from a folder it reads as a bare repository, sync stops and says Git could not check the file.

```yaml
sync:
  resolve-imports: inline
```

<details>
<summary>Inline markers</summary>

`inline` wraps the content between `<!-- agnostic-ai:import:start <path> -->` and `<!-- agnostic-ai:import:end -->`. `import` restores the `@`-line.

</details>

### `sync.dropped-summary` {#syncdropped-summary}

When `true`, sync ends with a per-target list of kinds that were dropped (no tool support) or downgraded (written only behind an opt-in key, or only in the source directory). It groups capability warnings and [coverage notes](@/docs/configuration-reference.md#coverage-notes) by tool.

### `sync.shared-skills` {#syncshared-skills}

When `true`, tools that share the Agent Skills layout (`<dir>/<name>/SKILL.md` plus assets: Claude, Cursor, Codex, Amp) keep one real copy of each skill and link the others to it with relative symlinks.

<details>
<summary>Shared skill link rules</summary>

- Only folders with identical content link. Skills with per-tool overrides such as `x-cursor` keep real copies.
- Turning the option off restores real copies on the next sync.
- Without symlink support (Windows without the privilege), sync warns once and keeps real copies.

</details>

<details>
<summary>Commit shared skill links</summary>

Git must check committed links out as links. With `core.symlinks=false`, `sync --check --against index` and `--against HEAD` name each link Git exported as a plain file. This setting is separate from the system's permission to create links. To fix it:

- Where the system can create links, run `git config --local core.symlinks true` and rerun the check.
- To keep `core.symlinks=false`, set `sync.shared-skills: false`, run `agnostic-ai sync`, and stage the config and the restored skill copies. Commit that before you check `--against HEAD`.

</details>

### `sync.unmanaged` {#syncunmanaged}

Paths you own. `sync` never writes, merges, copies, or removes them.

```yaml
sync:
  unmanaged:
    - .cursor/rules/legacy.mdc        # exact path
    - .claude/agents/hand-*.md        # glob; `*` stays inside one path segment
    - .claude/skills/legacy/          # trailing slash: everything under the directory
```

<details>
<summary>How unmanaged paths behave</summary>

- Entries are project-relative with forward slashes. Filename patterns use Go `path.Match`; `**` acts like `*` and stays inside one folder name, so `**/x` misses the root and deeper folders and `dir/**` matches only files directly inside `dir/` (write `dir/`). Lint, doctor, and sync warn about it (LINT057). A malformed glob or an empty entry fails config load.
- `sync` prints `~ skip (unmanaged) <path>`. `sync --check`, `status`, and `doctor` never count it as drift. `revert` and `doctor --fix` never touch it.
- Removing the entry deletes nothing. The next sync rewrites the file.
- `sync.shared-skills` never links such a skill folder.
- `agnostic-ai.local.yaml` replaces the entire list.
- Hook script bodies copied from `.agnostic-ai/scripts/` are not covered.

</details>

### `sync.output-manifest` {#syncoutput-manifest}

Use it when you commit generated files. A full `sync` writes `.agnostic-ai/outputs.lock`: one line per generated path, with a checksum. Commit it with the outputs. `sync --check` fails when it is missing or out of date.

```yaml
sync:
  output-manifest: true
```

<details>
<summary>Leftovers, edited files and --against</summary>

- With no `.sync-state`, `doctor` and `sync --check` count a tracked file the generated-path list includes but no spec produces as a leftover. `doctor --fix` removes it.
- A file edited since sync wrote it no longer matches its checksum, so it is left for you.
- `sync --check --against` reads the generated-path list from the state it checks. It catches a deleted spec's outputs even in a shallow clone, unless that list was regenerated in the same commit.

</details>

### `sync.allow-global-names` {#syncallow-global-names}

Skill and agent names this project shares with the [user source](@/docs/global-configuration-reference.md#global-shared-names) on purpose. `sync` does not warn about a listed name; other shared names still warn.

```yaml
# agnostic-ai.local.yaml
sync:
  allow-global-names: [gh-issue, gh-issues]
```

<details>
<summary>Where to put the list and how names match</summary>

- Put the list in `agnostic-ai.local.yaml`, since the home exists only on your machine. A local list replaces the entire shared list.
- Names match the way Claude Code folds skill names: case, spacing, and invisible characters do not count.
- `doctor` still lists each allowed name under **Names shared with the user level**, marked as allowed.

</details>

### `sync.global-name-clash` {#syncglobal-name-clash}

What `sync` does with every name this project shares with the [user source](@/docs/global-configuration-reference.md#global-shared-names): `warn` prints the warning, `ignore` prints nothing.

```yaml
# agnostic-ai.local.yaml
sync:
  global-name-clash: ignore
```

<details>
<summary>When to use it</summary>

- Use it when a project shadows user-level skills or agents as a rule. To accept a few names, use [`sync.allow-global-names`](#syncallow-global-names).
- `doctor` still lists each shared name under **Names shared with the user level**, marked as ignored.
- Any other value fails config load.

</details>

### `sync.allow-outside-folders` {#syncallow-outside-folders}

Folders outside the project that sync may read, listed in your user-level config. A file outside the project folder that its repository does not track needs an entry too, whether an inline `@path` line ([`resolve-imports`](#syncresolve-imports)) or a source or linked folder names it. The same goes for an `@path` line that leads outside every Git repository. Sync stops on a source folder, a spec file, an overlay, an instructions file or an `outputs.codex.exec-policies-file` that leads outside the repository, whether a `sources` path, a full path, or a linked `.agnostic-ai`, `.agnostic-ai/local`, `.agnostic-ai/overlays` or pack folder takes it there. A cloned repository could otherwise point one at your own files, and sync would copy them into generated files. The message names the path, where it leads, and this key. `import` and `use` read the list too, for a tool folder the repository commits as a link that leads outside it (see [import](@/docs/cli-reference/import.md)).

List each folder you trust in `agnostic-ai.yaml` in your user-level folder, `$AGNOSTIC_AI_HOME` (`~/.agnostic-ai` when it is unset), or in its `local/agnostic-ai.yaml`. An entry is a full path or one relative to that folder; one starting with `~` names nothing, since sync does not expand it, and the message says so. A path inside a listed folder loads. The list applies to every project you sync.

```yaml
# ~/.agnostic-ai/agnostic-ai.yaml
sync:
  allow-outside-folders:
    - /home/me/code/main-checkout/.agnostic-ai
    - /home/me/shared-specs
```

The project's own `agnostic-ai.local.yaml` list counts for nothing, inside a repository or not. Git leaving that file untracked shows it is not from a clone, but not that you wrote it: a project handed over as an archive can carry its own `.git` folder and an untracked `agnostic-ai.local.yaml` that lists `~/.aws`. `lint` warns when the project file still sets the key (LINT072), and the message names only the user-level file. When `AGNOSTIC_AI_HOME` is a relative path, its list counts for nothing, since the project folder could hold it; set it to a full path.

<details>
<summary>When to use it</summary>

- Use it when a worktree or a second checkout shares one spec folder by linking `.agnostic-ai` to it, or when `sources` names a folder outside the repository.
- A folder elsewhere in the same repository needs no entry when Git tracks every file sync reads from it, so a project in a subfolder of a larger repository still reads a committed sibling folder. Sync judges the files of the folder's kind: `.md` files in a rules, agents, commands, reviews or ignore folder, `.yaml` files in an MCP, settings or environments folder, and every file in a skills or hooks folder, since a skill copies its assets and a hook can run a script beside it. A stray file such as `.DS_Store` in a rules folder does not count. A file of that kind that Git does not track, ignored or not, needs an entry, or a commit. A file in a submodule or a nested repository counts when that repository tracks it. Sync asks Git about the names on disk, so a path spelled in another letter case is judged as the file it opens. A linked `.agnostic-ai` folder outside the project is checked without its personal `local/` folder, which needs an entry of its own when Git does not track it.
- In a project's `agnostic-ai.yaml`, which a repository commits, it fails config load. In a project's `agnostic-ai.local.yaml` it loads and counts for nothing.
- When Git runs but cannot name the repository's top folder, sync stops on a path outside the project.

</details>

#### A project with no Git repository {#syncallow-outside-folders-without-git}

With no repository, no file outside the project folder is tracked, so every read outside it (an inline `@path` line, a source folder or a linked folder) needs an entry in the user-level list, and `import` and `use` stop before they write into such a folder without one.

<details>
<summary>Upgrading from a project list</summary>

Earlier versions read `sync.allow-outside-folders` from the project's untracked `agnostic-ai.local.yaml`, and read any folder outside a project with no Git repository. Sync now stops on such a read and names the user-level file and the key. Move each entry to `~/.agnostic-ai/agnostic-ai.yaml` (or `$AGNOSTIC_AI_HOME`) as a full path, and remove the key from `agnostic-ai.local.yaml`. A file the project's repository tracks needs no entry, as before.

</details>

## `gitignore`

| Field | Default | Description |
|-------|---------|-------------|
| `enabled` | `false` when absent; `agnostic-ai init` writes `true` | Every `sync` rewrites a managed `.gitignore` block listing every path the configured adapters write. |
| `path` | `.gitignore` | Another file inside the project, such as a nested `.gitignore` or `.git/info/exclude`. Any other path outside the project or in `.git/` fails to load. |
| `commit` | empty | Kinds of generated output to keep in Git, for every target or as `<target>:<kind>` for one, or `cloud` for every file cloud agents read. The block leaves out their paths. |
| `allow` | empty | Globs written as `!` lines at the end of the block, so a hand-written file at a generated path (such as `testdata/AGENTS.md`) is not ignored. One pattern per entry; a line break fails to load. |
| `worktree-include` | `true` | Keep the same block in `.worktreeinclude`. See [Claude Code worktrees](#claude-code-worktrees). |
| `ignore-worktree-include` | `false` | Keep `.worktreeinclude` out of Git. See [Claude Code worktrees](#claude-code-worktrees). |

`sync --gitignore` and `init --gitignore` override it per run ([CLI reference](@/docs/cli-reference/start.md#init)).

Use `commit` for files that review bots, cloud agents, and fresh worktrees read before any sync. Cloud agents such as Codex Cloud and Claude Code on the web start from a clone, so without `instructions` they start with no project instructions; [`doctor`](@/docs/cli-reference/doctor.md#clones-and-cloud-agents) names them:

```yaml
gitignore:
  enabled: true
  commit: [instructions, hooks]
```

<details>
<summary>Commit kinds in detail</summary>

- Kinds: `instructions`, `agents`, `skills`, `commands`, `hooks`, `mcps`, `settings`, `reviews`, `environments`, and `ignores`, plus the [`cloud`](#commit-cloud) preset. An unknown kind fails config loading.
- `instructions` covers entry-point files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`) and rule outputs, root and scoped. Every other kind is named after its spec source.
- A file written by several kinds, such as `.claude/settings.json`, is committed when any of them is listed.
- `ellipsis:reviews`, `ellipsis:environments`, and `ellipsis:mcps` also count the settings spec that holds `x-ellipsis`, because `.ellipsis/code-review.yaml` and `.ellipsis/environments/<name>.yaml` need both ([Ellipsis](@/docs/targets/ellipsis.md#keep-the-files-in-git)).
- A file that only the config or an [overlay](@/docs/configuration-reference.md#watched-inputs) produces belongs to no kind and stays ignored.

</details>

Prefix a kind with a target to commit it for that target only:

```yaml
gitignore:
  enabled: true
  commit: [cursor:reviews, cursor:environments]
```

This keeps `.cursor/environment.json`, `.cursor/worktrees.json`, and every `BUGBOT.md` in Git, and ignores `.claude/launch.json` and `.codex/environments/environment.toml`. `lint` warns (LINT017) when the target is not in `targets`.

### Commit what cloud agents read {#commit-cloud}

A cloud agent starts from a clone, so it reads only committed files. `cloud` keeps every file the configured cloud agents read in Git:

```yaml
gitignore:
  enabled: true
  commit: [cloud]
```

It expands to these kinds for each configured target. Targets missing here get nothing from it, and listing a kind beside it adds that kind as usual.

| Target | Cloud agent | `cloud` commits |
|---|---|---|
| `claude` | Claude Code on the web | `claude:instructions`, `claude:environments`, `claude:hooks` |
| `codex` | Codex Cloud | `codex:instructions` |
| `copilot` | Copilot cloud agent | `copilot:instructions`, `copilot:environments` |
| `cursor` | Cursor cloud agents | `cursor:instructions`, `cursor:environments` |
| `amp` | Amp orbs | `amp:instructions`, `amp:environments` |
| `openhands` | OpenHands | `openhands:instructions`, `openhands:environments` |
| `jules` | Jules | `jules:instructions` |
| `ellipsis` | Ellipsis | `ellipsis:environments` |

`instructions` covers the root entry file (`AGENTS.md`, `CLAUDE.md`, `.github/copilot-instructions.md`) and the rule outputs each tool loads. `environments` and `hooks` cover the setup files that [`doctor environment`](@/docs/cli-reference/doctor.md#doctor-environment) lists. Codex Cloud takes setup from its web UI and gets instructions only. The Jules selector covers its root instruction file. Review files stay ignored; add `ellipsis:reviews` or `cursor:reviews` to commit them.

`cloud` takes no target prefix. Without managed ignores, `doctor environment` prints the `.gitignore` lines that make the setup files trackable.

The block sits between `# >>> agnostic-ai (managed) >>>` and `# <<< agnostic-ai (managed) <<<`. Lines outside it stay.

### Committed files hold shared specs only {#commit-local}

Sync builds every committed file from the shared sources: built-ins, packs, and the project's own specs. Your [local overrides](@/docs/local-overrides.md) never reach a committed file, so a sync leaves `git status` clean:

- A local spec of a committed kind is left out of that target's committed files. A local spec that changes a shared one leaves the shared version there.
- A local spec that would add a new committed file, such as `.claude/rules/<name>.md`, is skipped. Sync does not write that file.
- `.agnostic-ai/local/AGNOSTIC_AI.md` stays out of a committed entry file.
- A local spec of another kind that writes into a committed file, such as a settings spec in `.claude/settings.json` beside committed hooks, is left out of that file too.
- Ignored outputs still get your local specs. A path only your local specs add is ignored through `.git/info/exclude`, so the committed `.gitignore` does not change.
- Claude's project settings and permission ownership record follow this rule when only local permissions add them. Their backup paths follow the same rule.

Sync prints one line naming each local spec it kept out, and `doctor` lists them. `sync --check` compares committed files with the shared build, so your local specs never fail CI or a pre-commit check.

Committed files also ship in package archives (`git archive`, a Composer dist, `npm pack`). To keep them out, mark them `export-ignore` in `.gitattributes`:

```text
/AGENTS.md export-ignore
/CLAUDE.md export-ignore
/.claude/ export-ignore
```

### Claude Code worktrees

A new Claude Code worktree has no gitignored files. Claude Code copies the ones that [`.worktreeinclude`](https://code.claude.com/docs/en/worktrees#copy-gitignored-files-into-worktrees) lists.

With `claude` in `targets`, sync keeps the block in `.worktreeinclude` too, minus `.sync-state`, `.command-lock`, Claude worktree directories, and the task lock. Your local files and packs come along, so the worktree renders what the main checkout does.

<details>
<summary>Worktree include options</summary>

- Set `gitignore.ignore-worktree-include: true` to keep the managed file out of Git by listing it in the managed ignore block. It requires `worktree-include: true` and `claude` in `targets`. If the file is already tracked, run `agnostic-ai sync --untrack` to remove it from the index and keep the file.
- Set `gitignore.worktree-include: false` to manage the file yourself. Sync then removes only its own block.

</details>

A fresh clone or `git worktree` lacks these paths until `sync` runs. See [checkout and merge hooks](@/docs/git-hooks.md#regenerate-on-checkout).

### Block contents

<details>
<summary>What the managed block lists</summary>

- Entries are root-anchored (`/AGENTS.md`), so nested same-named files are not ignored.
- Files collapse to their generated subdirectory (`/.claude/rules/`), never higher, so siblings such as `.claude/settings.json` stay visible. A per-kind dir such as `outputs.<target>.rules-dir` collapses at the dir itself.
- Output under a rule or review `scope` stays one line per file (`/services/api/AGENTS.md`).
- The block always holds `agnostic-ai.local.yaml`, `/.agnostic-ai/.command-lock`, `/.agnostic-ai/.sync-state`, `/.agnostic-ai/packs/`, and `/.agnostic-ai/local/`. `init` seeds them even with `gitignore.enabled: false`.
- A leftover file from a deleted spec stays ignored until you remove it.
- A target can add entries of its own, such as [Claude Code](@/docs/targets/claude.md)'s local settings.
- The block uses Windows line endings (CRLF) when most lines of the file do, so a checkout with CRLF endings stays clean in Git.
- Built-ins come from `agnostic-ai.yaml` alone. A `builtins` list in `agnostic-ai.local.yaml` leaves the block and `.worktreeinclude` unchanged.
- Outputs only the local list adds go in an `agnostic-ai (personal)` block in `.git/info/exclude`. Sync removes those lines when the local list stops adding them.
- Outputs the local list turns off stay in the block.
- A linked worktree shares `.git/info/exclude` with every checkout. There, sync leaves those outputs untracked and names them in a warning.

</details>
