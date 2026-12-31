+++
title = "Shared memory"
description = "Save project facts and personal preferences for your coding tools to read next session."
weight = 72

[extra]
group = "Workflows"
+++

# Shared memory

Save a project fact once and every coding tool reads it next session. Facts are Markdown files, so your team reviews them in Git.

## Turn it on

Add `memory` to `agnostic-ai.yaml`, then sync once:

```yaml
requires: ">=0.92.0"
builtins: [memory]
```

```bash
agnostic-ai sync
agnostic-ai memory index
```

`memory index` creates the empty project list, `.agnostic-ai/memory/MEMORY.md` (`init --memory` creates it too). Commit it. Saving a fact needs no further sync.

- To enable it for all projects, use [user configuration](@/docs/global-configuration.md) instead. Pick one, or facts can load twice.
- Claude Code needs a project sync either way.

## Two memories

| | Project memory | Personal memory |
| --- | --- | --- |
| Folder | `.agnostic-ai/memory/` | `.agnostic-ai/local/memory/` |
| In Git | Yes, shared with the team | No, stays on your machine |
| Holds | Team facts: conventions, decisions, known problems | Your preferences and corrections |
| Tools save | After you confirm | Without asking |

Each folder holds one file per fact and a `MEMORY.md` list. Tools read the list at session start and open a fact when needed.

```
.agnostic-ai/memory/
  MEMORY.md        # - [CI runs on Ubuntu](ci-ubuntu.md): PR CI skips macOS and Windows
  ci-ubuntu.md
```

## Save and recall a fact

1. Tell your tool: “Remember that this project's integration tests need the local database running.”
2. It proposes the team fact. You approve it. (A personal preference, such as shorter answers, saves without asking.)
3. Start another tool and ask what it knows about integration tests.

- Keep your tool's own memory on. Shared memory adds to it ([Gemini CLI](@/docs/targets/gemini.md#shared-memory) keeps both).
- Your request wins over saved facts.
- Ask for the `shared-memory` skill to recall a topic or clean up stale facts. Cleanup needs your confirmation.

## Check and repair

`agnostic-ai lint` and `doctor` flag:

- a missing project list, which the generated `CLAUDE.md` imports. `agnostic-ai memory index` creates it; commit it.
- lists over 100 lines each or 6,000 bytes combined
- broken links and unlisted facts
- possible secrets and hidden characters

They skip personal memory when its folder is missing, as in CI. `agnostic-ai memory lint` runs only these checks. `agnostic-ai memory index` rebuilds each `MEMORY.md` after a merge conflict ([memory commands](@/docs/cli-reference/memory.md#memory)).

<details>
<summary>Write or review a memory fact by hand</summary>

A fact file:

```markdown
---
name: ci-ubuntu
description: PR CI runs on Ubuntu alone
metadata:
  type: project
---

PR CI runs on Ubuntu alone.

**Why:** the full OS matrix costs too much to run on every push.

**How to apply:** run the full matrix before merging a change to file paths.
```

`type` is `user`, `feedback`, `project`, or `reference`. The `sources:` setting does not move these folders.

The `shared-memory-policy` rule tells tools to save facts missing from the code, history, and rules. Update an existing fact in place. Check that the files and commands it names still exist, and keep secrets out of memory. Review changes to shared memory because every tool reads them.

</details>

<details>
<summary>How each tool loads memory and keeps its own notes</summary>

## How each tool loads it {#how-each-tool-loads-it}

| Tool | How |
| --- | --- |
| Claude Code | `CLAUDE.md` imports the project list, and [Claude Code's own memory](#claude-code-s-own-memory) loads the personal list |
| Codex, Copilot, Gemini CLI, Qoder, Factory | A command runs when a session starts and adds both lists |
| Devin CLI (`windsurf`) | A SessionStart command adds both lists through tagged context; the rule remains a fallback |
| Cursor local sessions and self-hosted workers | A command runs when a session starts and adds both lists |
| Trae with project hooks enabled | A command runs when a session starts and adds both lists |
| Cline VS Code | A project TaskStart hook returns both lists through `contextModification`; the shared rule remains the fallback |
| Auggie CLI (macOS, Linux, Windows WSL) | Documented 0.x behavior: a `SessionStart` script adds both lists. In 1.x, use the memory rule fallback ([details](@/docs/targets/augment-reference.md#shared-memory)) |
| OpenCode, Kilo Code | The config lists both files |
| Kiro | A steering file includes project memory and, in checkout mode, personal memory |
| Antigravity | An always-on rule includes project memory and, in checkout mode, personal memory |
| Every other tool | A rule tells the tool to read both lists before a task |

- Kiro shows a marker for an included list that has no file yet. The marker goes away once a tool saves a fact there.
- If you added the include to a steering file by hand, remove it.
- With `memory.personal: repo`, Kiro and Antigravity include only the project list. They find personal memory with `agnostic-ai memory path`.
- With `sync --scope user`, both get only the rule, because a home file cannot name a project's lists.
- See [Kiro](@/docs/targets/kiro.md#native-mappings) and [Antigravity shared memory](@/docs/targets/antigravity.md#shared-memory) (rule size limits).

Aider gets only the rule, because a missing file shows an error. Once both `MEMORY.md` files exist, add them yourself in `.aider.conf.yml`: `read: [.agnostic-ai/local/memory/MEMORY.md, .agnostic-ai/memory/MEMORY.md]`

### When a session starts {#load-at-session-start}

On Codex, Copilot, Cursor, Gemini CLI, Qoder, Factory, Trae, and Devin CLI, sync adds a hook that runs [`agnostic-ai hook memory`](@/docs/cli-reference/maintain.md#hook-memory) when a session starts. In Trae, enable project hooks in Settings > Hooks first.

Auggie documents startup context injection in 0.x. Its 1.x docs say `SessionStart` runs in the background without adding output to context, so use the memory rule that tells the agent to read both lists. Sync still emits the hook; see [Augment shared memory](@/docs/targets/augment-reference.md#shared-memory).

- Looking upward from the folder the tool starts in, the hook runs the first `node_modules/.bin/agnostic-ai` it finds up to the project's config. Otherwise it runs the `agnostic-ai` on your PATH. Trae runs the PATH one only.
- [`agnostic-ai project`](@/docs/cli-reference/project.md) then finds the project and runs its pinned version.
- The hook finds the project by the nearest config, which can be the checkout around a worktree: [how built-in hooks find the project](@/docs/cli-reference/maintain.md#hook-project-search).
- Keep the one it picks up to date with [`agnostic-ai upgrade`](@/docs/cli-reference/upgrades.md#upgrade). An older one prints an upgrade message. With none found, nothing loads.
- Cline, Codex, Cursor, Gemini CLI, and Qoder run it only in a folder you trust.
- On Windows, Cursor and Gemini CLI need `sh` on PATH, for example from Git Bash. The Claude Code subagent hook needs it too.
- On Windows, the Factory hook works in WSL only. Factory runs hooks through `cmd.exe` by default, which cannot read the command, even with Git Bash installed. The memory rule still tells the agent to read both lists.
- Hooks you wrote yourself stay.
- It keeps the first 6,000 bytes, after dropping hidden characters. Facts past the cut never load on these tools, and `memory lint` names them (the first 10). Every other tool loads both lists whole, hidden characters included, so `memory lint` also warns there once they pass 6,000 bytes. Remove the hidden characters it reports.

Cline VS Code gets a project-only `memory-cline-task-start` hook, which needs Cline for VS Code 4.1.20 or later with hooks enabled. User-level sync leaves it out, because the Cline SDK and CLI ignore TaskStart hook replies. See [Cline VS Code memory startup](@/docs/targets/cline.md#vs-code-memory-startup).

Devin CLI uses the `memory-windsurf-session-start` hook with an explicit POSIX `sh` launcher and a 10-second timeout. It starts from `DEVIN_PROJECT_DIR` even when its process runs elsewhere. Native Windows hook execution is undocumented.

Cursor's hosted cloud agents do not run `sessionStart` hooks or user-level hooks. They read the project index through the shared memory policy and skill. Local sessions and self-hosted workers run the hook. See [Cursor's cloud hook support](https://cursor.com/docs/hooks#cloud-agent-support).

### Claude Code's own memory {#claude-code-s-own-memory}

Claude Code also saves facts by itself. Sync points that memory at your personal memory folder (`autoMemoryDirectory` in `.claude/settings.local.json`), so its saves land where every other tool reads them. Sync keeps a value you set yourself, and Git never commits the file. Claude Code uses the setting once you trust the folder.

Claude Code then loads your personal list as its own memory: the first 200 lines or 25KB, with hidden characters cleaned out.

- `CLAUDE.md` imports only the project list.
- Claude Code's own memory never reaches a subagent. So a `SubagentStart` hook runs [`agnostic-ai hook memory`](@/docs/cli-reference/maintain.md#hook-memory) to add the personal list.
- In a linked worktree that uses the main checkout's personal folder, the hook reads that same folder.

`CLAUDE.md` imports both lists, and the hook adds nothing, in these cases:

- Auto memory is off (`autoMemoryEnabled: false` in a settings file, or `CLAUDE_CODE_DISABLE_AUTO_MEMORY=1` in your shell or a settings `env` block).
- Your own `autoMemoryDirectory` points to another folder.
- A settings file sets `permissions.blockReadsOutsideWorkingDirectories: true` and the folder comes from repository-supplied settings (for example, a tracked local file or a local file outside Git).
- `sync.unmanaged` prevents sync from setting the folder.

Run `agnostic-ai sync` after you change these settings.

Facts Claude Code saved before come along. When personal memory is still empty, the first sync that points Claude at it copies them from Claude's own folder (`~/.claude/projects/<project>/memory/`) and leaves that folder as it is. Otherwise `agnostic-ai lint` names the folder and how many of its facts no longer load (LINT043), and this copies them over:

```bash
agnostic-ai memory import --from claude --dry-run
agnostic-ai memory import --from claude
```

Every tool reads personal memory, so the dry run lists each fact with its description first; `--only <file>` copies just the ones you pick. To clear LINT043 for the rest, decline them with `--skip <file>` or `--skip-rest`. `--path` copies from any folder with the same layout, such as Gemini CLI's `~/.gemini/tmp/<project>/memory/` or Qoder's `~/.qoder/projects/<project>/memory/`. See [memory import](@/docs/cli-reference/maintain.md#memory).

### Each tool's own memory {#each-tools-own-memory}

To share something a tool learned, ask it to save the fact in shared memory. Claude Code's own saves land there already, unless you set `autoMemoryDirectory` yourself.

| Tool | Its own memory | Default |
| --- | --- | --- |
| Claude Code | Auto memory: notes for each repository, on your machine | On (`autoMemoryEnabled`); sync points it at your personal memory folder |
| Codex | Memories: notes built from past sessions, one store for the machine | Off (`memories` under `[features]`) |
| Gemini CLI | Edits its own Markdown memory files: `GEMINI.md` files and private notes for each project. Auto Memory proposes notes from past sessions. Sync generates the project's `GEMINI.md`, so the `gemini-memory-tiers` rule sends Gemini's team facts to shared memory instead, and has it copy private facts there too | Editing is always on, with no setting. Auto Memory is off (`experimental.autoMemory`) |
| Copilot | Copilot Memory, hosted: repository facts and your preferences, dropped after 28 days unused. The VS Code memory tool: notes on your machine | Copilot Memory is on for individual plans; organization admins enable it first. CLI: `/memory on` or `/memory off`. The VS Code tool is built in |
| Qoder | CLI Auto-Memory: notes the agent keeps on your machine. The IDE has a separate memory | CLI: off (`autoMemoryEnabled`). IDE: not documented |
| Kilo Code | Kilo Memory: project notes outside the repository, no personal memory | Off (Settings > Context, or `/memory on`) |
| Kiro | Memory: learned notes stored per user account, shared by the IDE and CLI | IDE 1.4.236+: open **Memories** and use the gear in the title bar. Earlier IDE versions use the **Kiro Agent: Memory** user setting. The default is **Don't use**, called **Off** before 1.4.215. In a local CLI V3 session, run `/memories` and choose `config`. [Kiro memory settings](https://kiro.dev/docs/memory/) |
| Augment | Agent Memories in the IDE, which you approve one by one | Not documented |
| Trae | Memories, user-level and per project, as local Markdown files | Not documented |
| Goose | Memory extension: files in `.goose/memory/` and `~/.config/goose/memory/` | Not documented (Extensions) |
| Windsurf (Devin) | Devin Local keeps none. Cloud Devin has its own Memory | Cloud Devin Memory is on; whether it reaches Devin Desktop, Local, or the CLI is not documented |
| Cursor | None documented | Not applicable |

</details>

<details>
<summary>Share personal memory across linked worktrees</summary>

## Share personal memory across worktrees {#one-store-per-repository}

By default each checkout has its own personal memory, so deleting a worktree deletes what it learned. A worktree Claude Code creates starts with a copy when sync manages `.worktreeinclude`; any other starts empty. In a worktree, Claude Code reads the main checkout's `.claude/settings.local.json`, so its own memory uses the main checkout's personal memory once sync has run there.

To keep one personal memory for every worktree of a repository, add this to `agnostic-ai.local.yaml` and sync:

```yaml
memory:
  personal: repo
```

For a new Git project, `agnostic-ai init --memory` enables shared memory and starts personal memory in this repo mode when managed ignores are on. It keeps an existing `agnostic-ai.local.yaml`. Without Git or with `--gitignore=off`, it enables memory in checkout mode. In checkout mode, sync names this option when linked worktrees exist.

A linked worktree without its own `agnostic-ai.local.yaml` follows the main checkout's `memory.personal` setting; its own local file takes precedence. Other settings stay local to each checkout, and each teammate chooses their own mode.

Personal memory then lives in `~/.agnostic-ai/local/memory/<repository name>-<hash>/` (under `$AGNOSTIC_AI_HOME` when set). Sync creates it, readable only by you, and it works when `~/.agnostic-ai` is a link to another folder. Moving or recloning the repository starts a new folder. To see it:

```
$ agnostic-ai memory path
project   ~/code/app/.agnostic-ai/memory
personal  ~/.agnostic-ai/local/memory/app-fbcd84e8
```

When you change the mode:

- The first sync copies facts into the new store if it holds no Markdown file, and prints the count. The old store stays unchanged.
- If the new store already has facts, `agnostic-ai lint` names the ones left behind. `agnostic-ai memory import --from checkout` copies them over (`--from repo` when you switch back).
- Dry runs, checks, and previews never copy facts.
- Later syncs keep imported facts you deleted out of the store. An explicit `memory import` can bring them back.

Some tools need the store's full path in their config, because it is outside the project.

- Sync writes the path only to files Git ignores. That needs the [`.gitignore` block](@/docs/sync-settings.md#gitignore) (`gitignore.enabled: true`, which `agnostic-ai init` sets).
- The block lists those files, such as `.codex/config.toml`, whenever their tool and the `memory` built-in are on. So the committed `.gitignore` and `.worktreeinclude` stay the same for teammates without the setting, and a new Claude Code worktree copies them.
- If one of those files is already in Git, run `agnostic-ai sync --untrack`.
- To commit one instead, such as a hand-written `.codex/config.toml`, add its path to [`gitignore.allow`](@/docs/sync-settings.md#gitignore).
- A file kept in Git through `gitignore.commit` or `gitignore.allow` never gets the path, so that tool works as without the block. `sync --gitignore off` does the same for one run.
- A committed kind that never writes the file leaves the path in place: `gitignore.commit: [codex:instructions]` keeps `.codex/config.toml` ignored, so it still gets the path, while `codex:settings` commits it and drops the path. OpenCode also drops it for `opencode:agents`, because a restricted agent file repeats the project permission.

What each tool does with personal memory in this mode (project memory loads the same way in both columns):

| Tool | Without the `.gitignore` block | With it |
| --- | --- | --- |
| Claude Code | Loads and saves | Same |
| Copilot, Factory | Loads | Loads |
| Codex, Gemini CLI, Qoder | Loads | Loads and saves |
| Cursor | Loads | Loads; the CLI saves, the editor asks first |
| OpenCode | Nothing | Loads and saves |
| Windsurf | Finds it with `agnostic-ai memory path` | Same; Devin CLI saves without asking |
| Kilo Code, Kiro, every other tool | Finds it with `agnostic-ai memory path` | Same |

- **Saving outside the project.** Codex, Gemini CLI, Qoder, OpenCode, the Cursor CLI, and Devin CLI write only inside the project without asking. So sync gives them the folder:
  - Codex: `writable_roots` (read in `workspace-write` mode, in a trusted project).
  - Gemini CLI: `context.includeDirectories`.
  - Qoder: `permissions.additionalDirectories`.
  - OpenCode: `permission.external_directory` in `opencode.json`.
  - Cursor CLI and Devin CLI: a `Write(<folder>/**)` rule in `.cursor/cli.json` and in `permissions.allow` of `.devin/config.json`.
  - Every tool but Codex keeps your own entries. If your Codex overlay sets `[sandbox_workspace_write]`, sync leaves it alone; add the folder there yourself.
- **Kilo Code** ignores project config entries outside the project. To load personal memory every session, add its `MEMORY.md` to `instructions` in `~/.config/kilo/kilo.jsonc`.
- **Tools with only the rule** need `agnostic-ai` on PATH, and may ask before they read or write outside the project.
- **Cloud agents** start from a fresh clone, so they never see personal memory.

</details>
