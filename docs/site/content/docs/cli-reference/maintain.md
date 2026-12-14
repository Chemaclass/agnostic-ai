+++
title = "Maintain and set up"
description = "Revert or clean generated files, share packs, and set up hooks, completion, and updates."
weight = 50

[extra]
group = "Reference"

[extra.moved]
memory = "@/docs/cli-reference/memory.md#memory"
project = "@/docs/cli-reference/project.md#project"
project-readiness = "@/docs/cli-reference/project.md#project-readiness"
upgrade = "@/docs/cli-reference/upgrades.md#upgrade"
automatic-upgrade-offers = "@/docs/cli-reference/upgrades.md#automatic-upgrade-offers"
upgrade-options = "@/docs/cli-reference/upgrades.md#upgrade-options"
migrate = "@/docs/cli-reference/upgrades.md#migrate"
+++

# Maintain and set up

## Memory {#memory .legacy-anchor}

## Project {#project .legacy-anchor}

## Project readiness {#project-readiness .legacy-anchor}

## Upgrade {#upgrade .legacy-anchor}

## Automatic upgrade offers {#automatic-upgrade-offers .legacy-anchor}

## Upgrade options {#upgrade-options .legacy-anchor}

## Migrate {#migrate .legacy-anchor}


Use these commands to list handoffs, recover generated files, manage packs and hooks, and set up completion or the language server. See also [project CLI and readiness](@/docs/cli-reference/project.md), [upgrade and migrate](@/docs/cli-reference/upgrades.md), and [memory](@/docs/cli-reference/memory.md).

## handoff list

List saved [task handoffs](@/docs/handoff.md) across the repository's worktrees. Each branch gets one row.

```bash
agnostic-ai handoff list
agnostic-ai handoff list --json
```

| Column | Value |
|--------|-------|
| Worktree | Live path, or `removed` when no live worktree has the branch checked out |
| Saved HEAD | Commit (first 12 characters) and date, or `-` when the note gives none |
| Working changes | `clean`, `dirty`, or `unknown` when the worktree is removed or Git could not report |
| Task status | From the handoff, or `-` |
| PR | `-` when missing |
| Handoff file | Path |

Paths inside the project print relative to its root, so `.` is the project itself. Other paths under your home folder start with `~/`. A detached task shows as `detached-` and the first 12 characters of its commit, in its name and in the name of its note file. Use `--json` for the full file name.

`--json` prints the rows as an array with the full commit and absolute paths. Each row has `branch`, `worktree`, `head`, `dirty`, `date`, `status`, `pr`, and `file`, all strings. With no handoff it prints `[]`. It leaves out the removal hints.

Notes come from `.agnostic-ai/local/handoffs/*.md`, `.agnostic-ai/local/HANDOFF.md`, and `.agnostic-ai/local/HANDOFF.auto.md`. A note that Git tracks or does not ignore is skipped.

{% <details summary="Details: which note wins, and removal hints"> %}
- The newest manual note wins over automatic snapshots.
- It reads only note headers, from the stores the [handoff skill](@/docs/handoff.md#limits-and-overrides) uses.
- It suggests removal only when local Git ancestry proves the branch merged and no working changes are pending. Squash merges need your review.
- It never fetches or deletes files.
{% </details> %}

## revert

Undo a `sync --backup`. For each generated file and tool instruction file (`CLAUDE.md`, `AGENTS.md`, `GEMINI.md`, `CONVENTIONS.md`), it restores `<path>.bak` and removes the backup. It prints how many files it restored, removed, and kept for each target that has any, then one closing line for the run:

```text
← revert claude
    2 files removed
← revert entry-points
    1 file restored from .bak
reverted: 1 restored, 2 removed, 0 kept
```

With nothing to undo, it prints `nothing to revert`. Under `--dry-run` the closing line ends in `(dry-run)`. A restored backup of an output that sync removed is listed under `removed outputs`. `revert` takes no arguments, and a `-t` name that matches no adapter fails before any file changes.

| Flag | Description |
|------|-------------|
| `-t`, `--only`, `--except` | Select targets, as in [`sync`](@/docs/cli-reference/sync.md#sync). |
| `--dry-run` | Show what it would do and change nothing. |
| `--force` | Also delete generated files that have no `.bak`, including generated tool instruction files and your own files at the same paths. |
| `--json` | Same format as `sync --json`. Actions: `"restore"`, `"remove"`, `"preserve"` (no `.bak`, no `--force`), `"keep"` (in the source tree), `"skip"` (already gone). With `--dry-run` the report has `"dry_run": true`. The exit code is 1 when `errors` is not empty. |

{% <details summary="Details: what revert restores and skips"> %}
- Restored files keep their permissions, never wider than the file's.
- A nested `CLAUDE.md` that sync deleted comes back too.
- An unfiltered `revert` also restores intact recorded backups of removed outputs, including those from dropped targets.
- Paths under [`sync.unmanaged`](@/docs/sync-settings.md#syncunmanaged) are never touched.
- Files in `.agnostic-ai/` and in the spec folders `sources` sets, your note `AGNOSTIC_AI.md` included, are what you write, so `revert` never restores or deletes them, even with `--force` and even when an `outputs` path or a link points there. A spec folder set to the project root does not count.
- A shared `AGENTS.md` is handled once.
- `--force` also removes each folder it emptied, up to the project root. A folder that still holds a file stays.
- `revert` takes the project lock, so it stops while another command writes. `--dry-run` does not.
{% </details> %}

## cleanup

Remove the `<path>.bak` backups that `sync --backup` wrote, and no other `.bak` files. That includes the backup of an output sync has since removed.

```bash
agnostic-ai cleanup
agnostic-ai cleanup --dry-run   # preview deletions
```

## packs

Add, update, and remove collections of shared specs. See the [packs](@/docs/packs.md) guide.

```bash
agnostic-ai packs add github.com/obra/superpowers@v6.4.2
agnostic-ai packs add github.com/acme/lib//agents/pack@v1.2.0 --name acme   # one folder of a repository
agnostic-ai packs add ./path/to/pack
agnostic-ai packs apply ./path/to/pack --targets claude,codex,cursor
agnostic-ai packs apply github.com/acme/lib//agents/pack@v1.2.0 --targets claude   # one folder of a repository
agnostic-ai packs new ./path/to/pack       # scaffold a pack, no project needed
agnostic-ai packs check ./path/to/pack     # validate it and list what each tool gets
agnostic-ai packs discover                 # packs your Composer and npm dependencies ship
agnostic-ai packs discover --add acme/lib  # install one, recording its package and version
agnostic-ai packs list
agnostic-ai packs update [name]            # at the commit in agnostic.packs.lock
agnostic-ai packs update --latest [name]   # move to the newest commit of the ref
agnostic-ai packs remove superpowers
```

`add` and `remove` change the installed packs only: run `agnostic-ai sync` afterwards to write or remove the files in your tools. Both fail in a folder with no config. `--quiet` drops the success line of `add`, `remove` and `update`. `packs update <name>` exits 1 when that pack is not installed. Each subcommand's `--help` lists the source forms and examples.

`discover` reads `vendor/composer/installed.json` and `node_modules/.package-lock.json` and lists each declared pack with its version, folder, kinds, server commands, and what its hooks, environments and settings run. It installs nothing without `--add`, which refuses a pack holding those specs unless `--allow-hooks` is given. `--json` prints the report. It exits 1 when an install record cannot be read. [Packs from your dependencies](@/docs/packs.md#packs-from-your-dependencies)

`apply` adds a pack's MCP servers and skills to project tool files when the project has no agnostic-ai config. `--dry-run` previews the native changes and server commands. `--remove` removes entries that still match the record for the pack. `--json` groups files and entries by target. [Apply a pack](@/docs/packs.md#apply-to-a-project-without-agnostic-ai)

`new` creates a pack folder with a skill, an MCP server and a README, and refuses a folder that holds files. `check` works in a folder with no config: it lints the pack, lists per tool the specs it gets or leaves out with the reason, exits 1 on an error finding or a link leaving the folder, and writes nothing. `--targets` limits the tools and `--json` prints the same data. [Write and check a pack](@/docs/packs.md#write-and-check-a-pack)

## hook paths

Run inside an edit hook to print the files the edit leaves on disk, one per line. [Edited paths](@/docs/spec-format/hook-reference.md#edited-paths) explains the input, tool detection, and exit codes.

```bash
files=$(agnostic-ai hook paths) || exit 1
printf '%s\n' "$files" | grep '\.go$' | while IFS= read -r f; do gofmt -w "$f"; done
```

Capture the output first, as above. Piping it straight into the loop hides failures and lets the hook exit 0.

| Flag | Description |
|------|-------------|
| `-t`, `--target <name>` | Tool that sent the event. Defaults to `AGNOSTIC_AI_TARGET`. |
| `--action` | Print each change as `<action><TAB><path>` (`add`, `update`, `delete`, `move`), including deleted files and move sources. |
| `--json` | Print each change as a JSON array of `{action, path, from}`. Not with `--action`. |

## hook worktree-remove

Remove one clean Git worktree from a Claude Code [`WorktreeRemove`](https://code.claude.com/docs/en/hooks#worktreeremove) event on stdin. Pair it with your `WorktreeCreate` hook. It does not change cleanup for worktrees the host creates without one.

```bash
agnostic-ai hook worktree-remove --repo "/path/to/repository" --allowed-root "/path/to/disposable worktrees"
```

| Flag | Description |
|------|-------------|
| `--repo <path>` | Required. A surviving checkout of the repository, outside the disposable worktrees. |
| `--allowed-root <path>` | Required. Only descendants of this directory may be removed. |

{% <details summary="Details: what worktree-remove refuses, and its results"> %}
- After checking Git's worktree registration and repository metadata, it runs `git worktree remove` without force, keeping the branch.
- It refuses the main checkout, the allowed root itself, other repositories, unregistered directories, traversal, symlinks below the allowed root, and locked worktrees.
- It refuses worktrees with changed, untracked, or ignored files. Ignored dependencies count; remove them first.
- It refuses indexes with `assume-unchanged` or `skip-worktree` entries, sparse checkouts included, because those can hide changed contents.

| Result | Output | Exit |
|--------|--------|------|
| Removed | `removed: <path>` | 0 |
| Already gone below the allowed root (also on a repeat call); nothing deleted or pruned | `already absent: <path>` | 0 |
| Unsafe input, event data over 1 MiB, or a failed Git operation | error | 1 |

Claude Code runs this event instead of its own cleanup, while the directory still exists. A non-zero exit keeps the directory, with no Git fallback.
{% </details> %}

## How built-in hooks find the project {#hook-project-search}

`hook autosync`, `hook memory`, `hook guard` and `handoff list` use the nearest project config at or above the folder they start in. Their search does not stop at the root of a Git checkout. In a linked worktree, nested clone or submodule without its own config, they use the checkout around it. [`agnostic-ai project`](@/docs/cli-reference/project.md) does not use the config of a checkout around it, and fails there instead.

- `hook autosync` starts in the host's project-directory variable (`CLAUDE_PROJECT_DIR` for Claude Code, and the variable of Gemini CLI, Cursor, Qoder, Factory, Devin and Trae), else the working directory. It never takes the user specs folder as the project. With no config it does nothing. It never falls back to the Git root.
- `hook memory` starts in the same variable, except that Claude Code has none for it, else the working directory. It never takes the user specs folder as the project. With no config it uses the Git root of that folder.
- `hook guard` starts in the working directory and reads no variable. With no config it does nothing.
- `handoff list` starts in the working directory. With no config it uses the Git root, like `hook memory`.
- The [handoff hooks](@/docs/handoff.md#add-automatic-git-snapshots) are scripts with their own search. They start in the event's working directory. Inside a Git checkout they stop at its root, so they do not leave it. With no config there they use that root, unless it is the user specs folder.

So the session-start `hook autosync` can sync the checkout around a worktree that has no config of its own. A worktree with its own config uses that one.

## hook guard

Run inside an `after-edit` or `stop` hook, as the [spec guard hooks](@/docs/spec-format/hook-reference.md#spec-guard) do. It exits 2 with a short report for the agent on a problem, else 0 with no output.

```bash
command -v agnostic-ai >/dev/null 2>&1 || exit 0; agnostic-ai hook guard after-edit
command -v agnostic-ai >/dev/null 2>&1 || exit 0; agnostic-ai hook guard stop
```

| Event | What it reports |
|-------|-----------------|
| `after-edit` | Lint errors in the specs the edit touched. Reads event data on stdin, like [`hook paths`](#hook-paths). |
| `stop` | Specs changed without a sync. It passes when the agent already continued from a stop hook, so the notice cannot loop. |

It uses the nearest `agnostic-ai.yaml` at or above the current directory. It exits 0 when it cannot read the event data or config. A name other than `after-edit` or `stop` prints `unknown guard` on stderr. It exits 1 in a project and 0 outside one.

| Flag | Description |
|------|-------------|
| `-t`, `--target <name>` | Tool that sent an `after-edit` event. Defaults to `AGNOSTIC_AI_TARGET`. |

## hook memory

Print the `MEMORY.md` fact lists, personal first, for a `session-start` hook to add to the model's context. The [`memory` built-in](@/docs/memory.md#load-at-session-start) sets this up, and also runs it on Claude Code when a subagent starts.

```bash
agnostic-ai hook memory --target codex
```

| Flag | Description |
|------|-------------|
| `-t`, `--target <name>` | Tool that runs the hook. Defaults to `AGNOSTIC_AI_TARGET`. |

{% <details summary="Details: output format per tool, size limit, and project lookup"> %}
| Tool | Output |
|------|--------|
| Codex, Factory | Plain text |
| Cursor | `{"additional_context": ...}` |
| Gemini CLI, Qoder | `{"hookSpecificOutput": {"hookEventName": "SessionStart", "additionalContext": ...}}` |
| Copilot | That object for VS Code, plus a top-level `additionalContext` for Copilot CLI |
| Claude Code | `{"hookSpecificOutput": {"hookEventName": "SubagentStart", "additionalContext": ...}}` with personal memory only, since `CLAUDE.md` gives subagents the project list. Nothing when `CLAUDE.md` imports the personal list too. |

- Output stays under 6,000 bytes, cut at a line end with a note naming the full index.
- Hidden characters are dropped first (see [session start](@/docs/memory.md#load-at-session-start)), except a zero-width joiner or non-joiner between two non-ASCII characters, as in an emoji or a Persian word.
- With no project, it prints nothing.
- With `memory.personal: repo`, it names the personal folder even before an index exists. In checkout mode, no index means no output.
- It finds the project as the `shared-memory` skill does.
{% </details> %}

## hook autosync

Sync the project from a `session-start` hook, keeping files edited since the last sync. The [`autosync` built-in](@/docs/autosync.md) sets this up for every tool with a session-start event.

```bash
agnostic-ai project -- hook autosync --target codex
```

| Flag | Description |
|------|-------------|
| `-t`, `--target <name>` | Tool that runs the hook. Defaults to `AGNOSTIC_AI_TARGET`. |

{% <details summary="Details: output, exit code and project lookup"> %}
- It runs `sync --keep-edits --quiet` in the nearest folder with a project config, never the user specs folder. With no project, it does nothing.
- It always exits 0. Stdout stays empty. Stderr names each kept file, or holds a short note when the sync fails. While another sync holds the project lock, it prints nothing.
- In a Claude Code cloud session, it first waits up to 90 seconds for the [cloud install hook](@/docs/spec-format/environments.md#claude-code-cloud-install).
{% </details> %}

## hook mailbox

Print the mailbox messages waiting for a session, for a prompt or session-start hook to add to the model's context. The [`mailbox` built-in](@/docs/mailbox.md#deliver-with-the-next-prompt) sets this up for Claude Code and Codex.

```bash
agnostic-ai hook mailbox --target codex
```

| Flag | Description |
|------|-------------|
| `-t`, `--target <name>` | Tool that runs the hook: `claude` or `codex`. Defaults to `AGNOSTIC_AI_TARGET`. |

{% <details summary="Details: input, output and limits"> %}
It reads `session_id`, `hook_event_name` and `source` from the hook's JSON on stdin. It runs on `UserPromptSubmit`, and on `SessionStart` only when `source` is `startup` or `resume`.

| Tool | Output |
|------|--------|
| Claude Code | The `<agnostic-ai-mailbox>` block as plain text |
| Codex | `{"hookSpecificOutput": {"hookEventName": ..., "additionalContext": ...}}` with the same block |

- The block stays under 6,000 bytes. Messages that do not fit wait for the next run.
- It reads at most 64 KB of stdin, waits at most 500 ms for the mailbox lock and finishes within 2 seconds.
- It marks printed messages delivered. A failed or short write leaves them waiting.
- With nothing to deliver, or on any failure, it prints nothing and exits 0.
{% </details> %}

## hook approve

Answer a permission prompt from inside a `PermissionRequest` hook. The [`approvals` built-in](@/docs/approvals.md) sets this up for Claude Code, Codex, Kiro, Qwen Code and Qoder through `sync --scope user`.

```bash
command -v agnostic-ai >/dev/null 2>&1 || exit 0; agnostic-ai hook approve --target claude
```

When the approvals mode for the tool and the session's folder is `yolo` and [no rule of yours](@/docs/approvals.md#what-still-asks) matches, it prints the tool's allow reply, which allows that one call: `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` for Claude Code, Codex and Qoder, and the same without `hookEventName` for Kiro and Qwen Code. For a Claude Code `AskUserQuestion` call the allow carries `updatedInput` with each question's first option in `answers`, and for `ExitPlanMode` it carries the plan back unchanged. In every other case it prints nothing and the tool shows its prompt. It always exits 0, never denies, and writes nothing to stderr. In `yolo` it adds a line per request to the [decision log](@/docs/approvals.md#the-decision-log); when that write fails, it asks.

| Flag | Description |
|------|-------------|
| `-t`, `--target <name>` | Tool that runs the hook: `claude`, `codex`, `kiro`, `qwen` or `qoder`. Defaults to `AGNOSTIC_AI_TARGET`. |

## hook worktree-refresh

Rerun Claude Code's configured environment setup in one registered linked worktree.

```bash
agnostic-ai hook worktree-refresh --repo /path/to/main --worktree "/path/to/linked worktree"
```

`--repo` is a checkout of the owning repository and `--worktree` the linked checkout. The helper checks that the worktree is registered to that repository and refuses the main checkout.

When setup changes, run `agnostic-ai sync` in that worktree first. Sync resets the completion marker only when the generated setup script matches current source, including output-path overrides such as `outputs.claude.dir`. See [refresh an existing worktree](@/docs/spec-format/environments.md#refresh-an-existing-worktree) for how markers work.

{% <details summary="Details: limits of worktree-refresh"> %}
- Setup runs from the worktree with a 600-second limit. Output and failures pass through.
- Cancellation stops the setup processes it owns. A successful setup can leave background services running.
- Other worktrees keep their markers.
- On Windows it needs Git Bash, from `CLAUDE_CODE_GIT_BASH_PATH` or the Git for Windows install, never a `bash` launcher from PATH.
- It installs dependencies only if your setup command does.
- It does not check application health or change other tools' setup. Normal Claude setup hooks still run once per worktree.
{% </details> %}

## hook run

Test a synced hook spec without starting a session. See [test a hook](@/docs/cli-reference/hook-diagnostics.md#hook-run) for the sample events, results, and exit codes.

```bash
agnostic-ai hook run protect-files --edit .github/workflows/tests.yml --expect block
```

{% <details summary="Flags: choose the event, the tools, and the expected result"> %}
| Flag | Description |
|------|-------------|
| `-t`, `--target <names>` | Test only these tools. Defaults to every configured tool the hook applies to. |
| `--edit <path>` | Send a `PreToolUse` or `PostToolUse` event that edits this file. |
| `--bash <command>` | Send a `PreToolUse` or `PostToolUse` event that runs this shell command. |
| `--prompt <text>` | Prompt text for `UserPromptSubmit`. |
| `--runtime vscode` | With `--target cline`, model Cline VS Code TaskStart on Unix instead of the SDK. Windows launcher selection is not modeled. |
| `--payload <file>` | Send this JSON file to every tool, for events the flags above do not cover. |
| `--expect allow\|block` | Fail unless every tool gives this result. |
| `--include-assumed` | Count [assumed results](@/docs/cli-reference/hook-diagnostics.md#assumed-results) toward `--expect` and the comparison between tools. |
| `--format text\|json` | `json` prints one report with a `targets` array; see the [JSON fields](@/docs/cli-reference/hook-diagnostics.md#json-output). Defaults to `text`. |
{% </details> %}

## install-hook

Install git hooks; see the [git hooks](@/docs/git-hooks.md) guide. By default it installs a pre-commit hook that runs `project --check --against index`, so a commit fails if regenerated files are not staged. Project hooks prefer the installed local binary over `PATH`.

```bash
agnostic-ai install-hook            # writes .git/hooks/pre-commit (local)
agnostic-ai install-hook --shared   # writes .githooks/ and sets core.hooksPath
agnostic-ai install-hook --scope user   # checks user specs before committing

agnostic-ai install-hook --post-checkout            # writes .git/hooks/post-checkout, post-merge and post-rewrite
agnostic-ai install-hook --post-checkout --shared   # writes the three hooks in .githooks/
agnostic-ai install-hook --post-checkout --force    # writes them even when a hook manager is in use
```

{% <details summary="Details: existing hooks and each option"> %}
- Run it in the folder that holds `agnostic-ai.yaml`. The hooks run in that folder, also when it sits below the root of the git repository. From a folder inside a project at the root, they run at the root.
- With no config in the working folder or at the repository root, it stops and writes nothing, since that pre-commit hook would refuse every commit. `--post-checkout` still installs there and warns: those hooks do nothing until a config exists.
- A hook already installed for another folder of the same repository is left alone, since every worktree shares the hooks. The command prints the line to change, and `--force` changes it for you.
- An existing hook keeps its content, and the checks go at its end. The hook file is executable afterwards.
- A hook, or a hooks folder, that is a link leading out of the repository is left untouched. The command prints the lines to add by hand.
- It checks every hook before it writes the first, so a refusal leaves all of them as they were.
- `-q` prints nothing on success. Warnings and refusals still print.
- A hook that would stop before them is left alone, and the command prints the lines to add by hand. That means its first line does not select `sh` or `bash`, or it has an `exec` or an unindented `exit`.
- `--shared` writes `.githooks/<hook>` at the root of the main working tree, even from a linked worktree. It stops if `core.hooksPath` already points elsewhere. It lists the hooks in `.git/hooks` that git no longer runs, one per line, and the command that moves the ones `install-hook` wrote.
- `--scope user` is for the user specs folder, which must be the root of its own git repository. The hook runs `lint --scope user --strict`, `validate --scope user`, and `sync --scope user --check` (skipped in a linked worktree). With an `agnostic-ai` on `PATH` from before `--scope`, the hook passes `--global` instead.
- `--scope user` is not allowed with `--shared` or `--post-checkout`. It stops when `core.hooksPath` points elsewhere or the hook already runs the project `sync --check`.
- `--post-checkout` installs `post-checkout`, `post-merge` and `post-rewrite`. They run `agnostic-ai project` in the project folder after a branch or worktree checkout (not a single file), a merge (pull included) or a rebase (not an amend). See [regenerate on checkout](@/docs/git-hooks.md#regenerate-on-checkout).
- With `lefthook.yml`, `.husky/` or `.pre-commit-config.yaml` at the worktree root, it writes no hook and prints the lines to add to that tool's config, since the tool replaces or skips hooks in `.git/hooks`. `--force` writes the plain hooks anyway. For a project below the worktree root, the printed lines run in its folder. See [hook managers](@/docs/git-hooks.md#hook-managers).
- To undo an install, open each hook and delete the lines that start at its `# agnostic-ai install-hook` comment, or delete the file when it holds nothing else. After `--shared`, also run `git config --unset core.hooksPath`.
{% </details> %}

## completion

Generate a shell completion script.

```bash
agnostic-ai completion bash > ~/.local/share/bash-completion/completions/agnostic-ai  # or /etc/bash_completion.d/
agnostic-ai completion zsh > "${fpath[1]}/_agnostic-ai"
agnostic-ai completion fish > ~/.config/fish/completions/agnostic-ai.fish
agnostic-ai completion powershell | Out-String | Invoke-Expression
```

Restart your shell or `source` the file. Completing `--target` reads `agnostic-ai.yaml` in the current directory, or offers every target if there is none.

## lsp

Start the language server on stdin and stdout. The [VS Code extension](https://github.com/Chemaclass/agnostic-ai/tree/main/editors/vscode) starts it for a configured workspace, using `agnostic-ai.binaryPath`. Other editors can launch `agnostic-ai lsp` for Markdown and YAML files. A client that adds `--stdio` works too: the flag is accepted and changes nothing.

It lints the project's configured sources when you open or save a file. The project is the root the editor names: `rootUri`, then the first `workspaceFolders` entry, then `rootPath`. When it names none, the project is the nearest folder with a config at or above the working directory, up to the root of the Git repository.

{% <details summary="Details: what gets linted and when diagnostics clear"> %}
- Custom and absolute source directories are linted too. Unsaved edits are not.
- Config and spec load failures appear on the source file, with the parser location when known, or as a workspace error.
- A lint finding underlines the line of the key it is about when the check knows it, and the first line of the file otherwise.
- A successful check clears resolved diagnostics from every affected file, deleted sources included.
- After a failed load, earlier diagnostics stay until you fix the problem and save a project file.
{% </details> %}
