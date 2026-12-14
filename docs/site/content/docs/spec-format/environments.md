+++
title = "Environments"
description = "environments/: how an agent sets up a worktree or sandbox, starts dev servers, and cleans up."
weight = 90

[extra]
group = "Reference"
+++

# Environments

`environments/` defines project setup for a new Git worktree (a separate checkout of the same repository), cloud sandbox, or preview. Use it to install dependencies, copy local config, start a dev server, and stop it afterwards. Sync writes each tool's native file, such as `.cursor/worktrees.json`, `.codex/environments/environment.toml`, or `.claude/launch.json`.

## Write one

```bash
agnostic-ai new environment development
```

The command creates `.agnostic-ai/environments/development.yaml` with no commands. Add reviewed commands and create the scripts they call before syncing.

```yaml
name: dev
setup: bash scripts/setup-worktree.bash
cleanup: bash scripts/stop-preview.bash
dev-commands:
  - name: Docs
    command: [pnpm, dev:mintlify]
    cwd: apps/docs
    port: 3000
    auto-port: true
```

A sandbox that runs an install step and keeps a terminal open (Cursor, Amp). OpenHands takes only `install`, as a setup script it does not reliably run. Cursor runs `install` when it creates a Build and reuses the prepared disk. Amp can rerun the script when it refreshes a snapshot. Make install commands safe to repeat.

```yaml
install: go mod download
terminals:
  - name: dev
    command: go run ./cmd/agnostic-ai
```

## Fields

- `setup`: the commands a tool runs in a new worktree (one command or a list). `setup-windows` replaces it on Windows.
- `cleanup`: the commands a tool runs when it removes the worktree.
- `install` and `terminals`: a sandbox's install step and its long-running processes.
- `variables`: variable and secret names for the cloud setup checklist. Each item has a unique `name`, an optional `description`, and an optional `secret: true`.
- `allowed-domains`: domains a cloud environment needs to reach. Use a hostname such as `logs.example.com` or a wildcard such as `*.example.com`.
- `dev-commands`: dev servers a tool can start and preview. Each entry needs a unique `name` and a `command` (a string or a list of words). `cwd` (relative to the project root), `port`, `auto-port`, `env`, `url`, and `icon` (the Codex button icon, `run` by default) are optional. An entry with a `url` and no `command` tells Claude Code to open a server you already run instead of starting one; Codex has no such action, so sync skips the entry there with a note.

<details>
<summary>Shell, merging and lint rules</summary>

- A string command with shell syntax (pipe, several lines, `VAR=value`, a builtin like `cd`) runs through `sh -c`, which on Windows needs a POSIX shell such as Git Bash on the `PATH`. A list runs with no shell. `env` values are written as text.
- Specs merge by top-level key, and the last value wins. A field that no enabled tool uses gets a no-effect note.
- `lint` reports a dev command with no `name`, with neither `command` nor `url`, a repeated name, an unknown key, or a value of the wrong type (LINT016). It also reports a `url` entry with no `command` that reaches Codex, and names the target. Give Codex its own list without that entry under `x-codex.dev-commands`.

</details>

## Cloud requirements {#cloud-requirements}

Record which settings a teammate needs to enter before they start a cloud agent.

```yaml
variables:
  - name: LOGS_API_TOKEN
    description: Read-only token for the log search API
    secret: true
  - name: APP_ENV
allowed-domains:
  - logs.example.com
```

Run `agnostic-ai doctor environment` for each tool's setup steps. Enter variable values in the tool's UI. Names start with a letter or underscore and use letters, digits, and underscores. Keep names unique within a list. [LINT066](@/docs/cli-reference/lint-codes.md) reports malformed requirements by field and position.

Cursor receives `allowed-domains` as `egressAllowlist` unless the spec already sets the native key. Variable names stay in the checklist. In Cursor, a wildcard rule also reaches the parent domain. See [Cursor Cloud Agent release notes](https://cursor.com/docs/release-notes/cloud-agents).

## Support by target

Fields a tool does not use get a no-effect note. Other tools report the spec as unsupported. Each tool's page has the key mapping.

| Target | Uses | Writes |
|---|---|---|
| [Cursor](@/docs/targets/cursor.md) | `setup`, `setup-windows`, `allowed-domains` (as `egressAllowlist`), and native Cursor keys | `.cursor/worktrees.json`, `.cursor/environment.json` |
| [Codex](@/docs/targets/codex.md) | `setup`, `setup-windows`, `cleanup`, `dev-commands` (as scripts and action buttons) | `.codex/environments/environment.toml` |
| [Claude Code](@/docs/targets/claude.md) | `setup` ([worktree setup](#claude-code-worktree-setup)), `install` ([cloud sessions](#cloud-sessions)), `dev-commands` (a relative `cwd` reads from the project root) | `.claude/hooks/agnostic-ai-worktree-setup.sh`, `.claude/hooks/agnostic-ai-cloud-install.sh`, `.claude/settings.json`, `.claude/launch.json` |
| [GitHub Copilot](@/docs/targets/copilot.md) | `install` with [`x-copilot.setup-steps`](@/docs/targets/copilot-reference.md#cloud-setup-steps) | `.github/workflows/copilot-setup-steps.yml` |
| [OpenHands](@/docs/targets/openhands.md) | `install` (a setup script) | `.openhands/setup.sh` |
| [Amp](@/docs/targets/amp.md) | `install` (a setup script), `terminals` (services) | `.agents/setup`, `.amp/services.yaml` |
| [Ellipsis](@/docs/targets/ellipsis.md) | `install` as `hooks.build_base`, `setup` as `hooks.after_checkout`, each after `cd /sandbox/<repository>`, only for the environment `x-ellipsis.environment` selects | `.ellipsis/environments/<name>.yaml` |

`import cursor`, `import codex`, and `import ellipsis` read their files back. After installation and sync, run the [project readiness checks](@/docs/cli-reference/project.md#project-readiness) before starting a cached environment. Installation alone does not check generated files.

## Cloud sessions {#cloud-sessions}

[Test a cloud setup from a fresh clone](@/docs/cloud-consumer.md) with a small Python project before assigning it to Claude Code or Codex.

A cloud session starts from a clone. Commit the generated files it needs. If sync manages your `.gitignore`, set [`gitignore.commit: [cloud]`](@/docs/sync-settings.md#commit-cloud) to keep the instructions and setup files every configured cloud agent reads in Git. If you write `.gitignore` yourself, `doctor environment` prints the lines to change.

Run [`agnostic-ai doctor environment`](@/docs/cli-reference/doctor.md#doctor-environment) to see which setup files Git can send to your enabled cloud tools and which settings you need to enter in their UIs.

| Tool | Reads from the repository | Set in the tool's UI |
|---|---|---|
| [Claude Code](https://code.claude.com/docs/en/cloud-environments) | `.claude/settings.json` and the install script it calls. Anthropic-hosted sessions read the hook for one repository outside a project's cloud threads. | Cached setup script, environment variables, network secrets, allowed domains |
| [Cursor](https://cursor.com/docs/cloud-agent/setup) | `.cursor/environment.json`, including `egressAllowlist`, in Cursor-hosted single-repo runs. A saved environment must point at the file. | Saved environments, environment variables and secrets |
| [GitHub Copilot](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/customize-the-agent-environment) | `.github/workflows/copilot-setup-steps.yml` on the default branch for sessions on Actions. Sync writes it when [`x-copilot.setup-steps`](@/docs/targets/copilot-reference.md#cloud-setup-steps) is enabled. | Agents secrets and variables, firewall |
| [Codex Cloud](https://learn.chatgpt.com/docs/environments/cloud-environments) | None for environment setup. The Codex app reads `.codex/environments/environment.toml` for local worktrees. | Install script, environment variables, HTTP secrets, additional allowed domains |
| [OpenHands](https://docs.openhands.dev/openhands/usage/customization/repository) | `.openhands/setup.sh` | Secrets |
| [Amp](https://ampcode.com/docs/orbs/customizing) | `.agents/setup` in the primary repository, plus `.amp/services.yaml` for services | Secrets and environment variables, optional pre-setup script |
| [Ellipsis](https://www.ellipsis.dev/docs/environments) | `.ellipsis/environments/<name>.yaml` on the default branch | Secrets |

### Claude Code cloud install {#claude-code-cloud-install}

Sync writes `install` to `.claude/hooks/agnostic-ai-cloud-install.sh` and registers a `SessionStart` hook in `.claude/settings.json`. In a cloud session the script runs from the repository root. It records a successful install in the Git directory and retries on the next start or resume if the commands changed or the last run failed. If only the dependencies changed in a running session, rerun the install commands yourself.

With managed ignores enabled, set `gitignore.commit: [cloud]`, or `[claude:environments, claude:hooks]` for these files alone, and commit the generated files. If a hook calls a separate script, commit that script too. Remove any hand-written hook that runs the same install because Claude Code runs matching hooks in parallel.

Claude Code gives command hooks 600 seconds by default. Each start and resume runs the hook, outside the environment cache. Allow network access to the package registries the hook needs. On a self-hosted runner, make sure `flock` or `lockf` is available. Use the cached setup script in the web UI for toolchains and slow installs. See [Claude Code's cloud hook limits](https://code.claude.com/docs/en/cloud-environments#limitations-in-cloud-sessions).

Use `x-claude.install: false` to switch off this hook and keep the shared install for other tools. Local Claude Code worktrees use `setup`.

## Claude Code worktree setup {#claude-code-worktree-setup}

Claude Code has no setup step for a worktree it creates ([worktrees](https://code.claude.com/docs/en/worktrees#set-up-the-worktree-environment)), so sync writes `setup` into `.claude/hooks/agnostic-ai-worktree-setup.sh` and runs it from three hooks in `.claude/settings.json`:

- `SessionStart` with matcher `startup`, for `claude --worktree` and Desktop worktree sessions.
- `SubagentStart`, for a subagent with `isolation: worktree`. `SessionStart` does not fire for a subagent.
- `PostToolUse` with matcher `EnterWorktree`, for a worktree Claude enters during a session.

Each hook sets `shell: bash`, so on Windows the script needs Git Bash, or setup does not run. A checkout without the script, such as a worktree created before the first sync, skips the hook. Claude Code runs matching hooks in parallel, so delete a hand-written `SessionStart` hook that installs the same dependencies.

<details>
<summary>How the setup script runs</summary>

- It takes the worktree from the `cwd` in the hook's event data, because `$CLAUDE_PROJECT_DIR` stays at the directory the session started in.
- It runs `setup` from the worktree root through `sh`, only in a linked Git worktree, never in the main checkout.
- A successful run leaves a marker in the worktree's own Git directory, so later sessions there skip setup. A failed run, or a worktree made before the first sync with `setup`, has no marker, so the next session, subagent, or worktree entry runs it.
- Claude Code stops a command hook after 600 seconds by default, so a longer setup fails and runs again next time.
- Setup output goes to stderr, because Claude Code adds a `SessionStart` hook's stdout to the session context.
- The script exits when `AGNOSTIC_AI_TARGET` is not `claude`. A tool that also reads the hooks in `.claude/settings.json`, such as Cursor, then does not run setup a second time.

</details>

### Refresh an existing worktree

After changing setup or dependencies, sync one worktree and rerun its Claude setup:

```bash
agnostic-ai hook worktree-refresh --repo /path/to/main --worktree "/path/to/linked worktree"
```

It resets only that linked worktree's marker and runs setup again; a failure leaves no marker. See [worktree refresh](@/docs/cli-reference/maintain.md#hook-worktree-refresh) for what it checks and refuses.

### Include setup in new worktrees

A new worktree needs `.claude/settings.json` and the script.

- With `gitignore.enabled`, both are ignored. `.worktreeinclude`, which sync keeps when `claude` is a target, copies them into each worktree Claude Code creates (see [gitignore](@/docs/sync-settings.md#gitignore)).
- Without it, both files are committed, so the checkout has them.

To keep `setup` for the other tools and set up Claude Code another way, turn the hooks off:

```yaml
setup: composer install
x-claude:
  setup: false
```

### Claude cleanup limits

`cleanup` has no Claude Code equivalent. Claude Code documents `WorktreeRemove` as the removal step for a worktree a `WorktreeCreate` hook made. `SessionEnd` runs at the end of every session with a 1.5-second budget.

## Import

When several tools keep their own environment file, `import` limits each spec to its tool with `targets: [<tool>]`, so the next sync writes every file back as it was. Remove the line to share a spec. A project with one tool's environment file gets one shared spec.
