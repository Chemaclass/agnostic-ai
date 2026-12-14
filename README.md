<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/site/static/logo-dark.svg">
    <img src="docs/site/static/logo.svg" alt="agnostic-ai logo" width="96" height="96">
  </picture>
</p>

# agnostic-ai

Write project instructions once in Markdown and YAML. Run `agnostic-ai sync` to generate the files Claude Code, Codex, and your other tools read. Sync runs locally and needs no account.

[![CI](https://github.com/Chemaclass/agnostic-ai/actions/workflows/ci.yml/badge.svg)](https://github.com/Chemaclass/agnostic-ai/actions/workflows/ci.yml)
[![npm](https://img.shields.io/npm/v/agnostic-ai?logo=npm&label=npm)](https://www.npmjs.com/package/agnostic-ai)
[![Homebrew](https://img.shields.io/badge/Homebrew-Chemaclass%2Ftap-FBB040?logo=homebrew&logoColor=111)](https://github.com/Chemaclass/homebrew-tap/blob/master/Casks/agnostic-ai.rb)
[![Downloads](https://img.shields.io/github/downloads/Chemaclass/agnostic-ai/total)](https://github.com/Chemaclass/agnostic-ai/releases)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/Chemaclass/agnostic-ai/badge)](https://scorecard.dev/viewer/?uri=github.com/Chemaclass/agnostic-ai)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/15088/badge)](https://www.bestpractices.dev/projects/15088)

[Why share your coding tool setup?](https://agnostic-ai.org/docs/why-agnostic-ai/)

<a id="set-up-manually"></a>
<a id="install"></a>

## Quickstart

From your project root, with Node 18 or newer:

```bash
npm install -g agnostic-ai
agnostic-ai init
```

Select your tools. Accept the import offer to keep instructions from existing files such as `CLAUDE.md` and `AGENTS.md`. For [Pi](https://agnostic-ai.org/docs/targets/pi-reference/#import), import prefers `AGENTS.override.md` in each folder. If the project already has `agnostic-ai.yaml`, run `agnostic-ai sync` directly.

`init` creates `.agnostic-ai/AGNOSTIC_AI.md`. Replace the placeholder comment with a project note, or add one below the imported instructions.

```markdown
Run the project tests before finishing a change.
```

Preview, write, and check the generated files.

```bash
agnostic-ai sync --plan
agnostic-ai sync
agnostic-ai sync --check
```

Sync warns when a project agent, skill, or command exceeds [Claude Code’s frontmatter limit](https://agnostic-ai.org/docs/targets/claude-reference/#agents-skills-and-commands).

On Unix, `sync --check` reports a changed output blocked by a hard link or another user's ownership. See [failed writes and hard links](https://agnostic-ai.org/docs/cli-reference/sync/#stops-leftovers-and-kept-files).

If you selected Claude Code and Codex, `AGENTS.md` contains your note and `CLAUDE.md` points to it. Edit `.agnostic-ai/AGNOSTIC_AI.md` and sync again to update both. Sync saves hand edits in `.bak` files. If `sync --backup` fails to save a backup, rollback leaves an untouched original alone. Use `agnostic-ai revert` to restore backups, or `agnostic-ai sync --keep-edits` to leave edited outputs in place.

Interactive commands check project-dependent flags before offering an upgrade. Run `agnostic-ai upgrade` to update a global npm install in the prefix where it lives. For a standalone binary, `upgrade` keeps an installed version ahead of the latest stable release. See the [installation guide](https://agnostic-ai.org/docs/installation/) for Homebrew, the install script, Windows, and Go.

## Set up with a coding agent

Paste this into your coding agent.

```text
Set up agnostic-ai in this repository. Follow https://agnostic-ai.org/agent-setup.txt exactly. Preserve existing AI tool behavior. Before any sync, check for existing CLAUDE.md, AGENTS.md, and similar files, and ask me what to do with their content. Finish with agnostic-ai sync --check. Summarize the targets selected and every file changed.
```

## Next steps

- [Set up your project](https://agnostic-ai.org/docs/getting-started/) and see what to commit and which commands to run after editing.
- [Import an existing setup](https://agnostic-ai.org/docs/migration/) before the first sync. Afterward, `import` can suggest tools with new or edited files. An equivalent import keeps the existing spec's formatting. Zed settings, Zed tasks, and CodeBuddy settings can include comments and trailing commas. Sync names [OpenCode files](https://agnostic-ai.org/docs/targets/opencode-reference/) that take precedence over its output.
- [Choose what to share](https://agnostic-ai.org/docs/why-agnostic-ai/#what-to-add-and-when). Share rules, skills, agents, hooks, MCP servers, settings, and memory. [Compare target support](https://agnostic-ai.org/docs/compare/), including Factory CI review guidance and opt-in Goose project MCP servers.
- [Share an MCP server across install layouts](https://agnostic-ai.org/docs/spec-format/mcps/#command-candidates). Sync picks its command from the files present in each project. [GitHub Copilot import](https://agnostic-ai.org/docs/targets/copilot-reference/#mcp) keeps disabled server names even when the servers are configured outside the project.
- [Find the packs your dependencies ship](https://agnostic-ai.org/docs/packs/#packs-from-your-dependencies) with `agnostic-ai packs discover`. It reads Composer and npm install records, lists each pack with its hooks and server commands, and installs one with `--add`.
- [Apply a pack to an existing setup](https://agnostic-ai.org/docs/packs/#apply-to-a-project-without-agnostic-ai). Add its MCP servers and skills to local tool files without starting a project config.
- [Kimi import](https://agnostic-ai.org/docs/targets/kimi-reference/#skills) skips duplicate warnings for unchanged skills that sync wrote in `.agents/skills/`.
- [Test a hook](https://agnostic-ai.org/docs/cli-reference/hook-diagnostics/#codex-sample-events) with `agnostic-ai hook run`. For Codex compaction hooks, set the payload’s `trigger` to `manual` or `auto`.
- Preview a spec in VS Code or JetBrains with the render targets from your project and local override. [Editor extensions](editors/)
- [Choose a model by tier](https://agnostic-ai.org/docs/configuration-reference/#models). For Codex, `astra` selects GPT-6.3 Astra. Use an exact model ID to pin a version.
- [See what each tool reads](https://agnostic-ai.org/docs/targets/).
- [Import OpenHands hooks](https://agnostic-ai.org/docs/targets/openhands-reference/#hooks) with their command names. Sync reports [agent files hidden by a generated profile](https://agnostic-ai.org/docs/targets/openhands-reference/#agents).
- [Share dependency setup for cloud agents](https://agnostic-ai.org/docs/spec-format/environments/#cloud-sessions) from one environment spec.
- [Check cloud environment setup](https://agnostic-ai.org/docs/cli-reference/doctor/#doctor-environment) with `agnostic-ai doctor environment`.
- [Install Agnostic Companion](https://agnostic-ai.org/docs/cli-reference/companion/#install) from a Mac disk image that includes the CLI and dashboard, or run `agnostic-ai companion install` with an existing CLI. Browse coding sessions, Claude chats, Cowork tasks, and ChatGPT chats. Press Tab to focus a session and Enter to open it or switch to its running tab in a supported terminal. Open **Keyboard shortcuts** from the list’s ⋯ menu to see the keys and why a global shortcut is inactive. On macOS, renaming a single-pane tab in Ghostty 1.4 or later also renames the running conversation. A successful switch to the only possible Codex tab marks a new reply as read. Reopen the list to see the tab notice. An idle Claude Code chat created by `/clear` starts under **Active**. Use an archived chat’s menu to hide it while keeping the transcript. You can also [stop a forgotten Claude Code shell](https://agnostic-ai.org/docs/cli-reference/companion-list/#stop-a-forgotten-shell). The panel footer shows the installed Companion version. In either menu, open **App → Updates** to check now or change automatic checks. The [update options](https://agnostic-ai.org/docs/cli-reference/companion/#upgrade-the-companion) depend on how you installed the Companion and its CLI. Updates keep saved read and archive marks. If the updater restores the earlier app, the list shows the failure and log path after restart. On Windows, the Companion can save settings while the web interface reads them. On macOS, updates signed by the same signer keep Accessibility access, and automatic checks can show the last verified update offer offline.
- [Use T3 Code](https://agnostic-ai.org/docs/cli-reference/serve/#t3) with `agnostic-ai t3`. Import the printed actions to open the current checkout’s dashboard, validate specs and check generated files for drift. `--worktree-setup` adds an action that syncs generated files in each worktree T3 creates.
- [Open the web interface](https://agnostic-ai.org/docs/cli-reference/serve/#serve) with `agnostic-ai ui` to see context size and edit hooks, MCP servers, and settings. In Conversations, browse **All**, **Local** or **Cloud**. Linux session discovery uses `/proc` when available. Working chats and subagents show how long the current turn has run when its start time is known. Use a chat's menu to rename, mark, hide or delete it. **Pin to top** keeps it above the chats that need you and shares the pin with the Companion.
- [Save a session handoff](https://agnostic-ai.org/docs/handoff/) to switch tools mid-task. The note captures delegate progress before the session stops its background work. Claude and Codex hooks can also save Git snapshots. If Codex shows the handoff count twice, run `agnostic-ai sync --scope user` to remove the old built-in hooks.
- [List saved OpenCode chats](https://agnostic-ai.org/docs/cli-reference/conversations/#conversations-catalog) in Conversations with `agnostic-ai serve --opencode-catalog`, or print their metadata with `agnostic-ai conversations catalog --opencode`.
- [Start a side conversation](https://agnostic-ai.org/docs/side-conversation/) with `agnostic-ai conversations start`. It opens a terminal tab linked to the original session.
- [Find a chat by pull request or branch](https://agnostic-ai.org/docs/cli-reference/companion-search/). Paste a GitHub pull request link in Companion or type `example/shop#42` or `branch:fix/checkout`.
- [Count the tokens each session used today](https://agnostic-ai.org/docs/cli-reference/conversations/#conversations-stats) with `agnostic-ai conversations stats`, as a table or as JSON. [Companion](https://agnostic-ai.org/docs/cli-reference/companion/#tokens-today) shows today’s total, the share read from cache and the output count.
- [Send one prompt to several chats](https://agnostic-ai.org/docs/cli-reference/companion/#send-one-prompt) from Companion. Select idle or working local Codex chats or Claude Code chats in Ghostty on macOS, then review the recipients before sending.
- [See CPU use for working local chats](https://agnostic-ai.org/docs/cli-reference/companion/#agent-cpu), including the processes they start.
- [Message another session](https://agnostic-ai.org/docs/mailbox/) to ask a question, request a review, or hand off work between local Claude Code and Codex sessions. The `mailbox` built-in delivers messages with the next prompt after any required approval. In the Companion, drag one session onto another to fill in a handoff. Waiting threads say who the message is for. Paste it into a running chat or copy it to paste after resuming the chat. `agnostic-ai mailbox stats` reports counts without showing message text.
- [Follow terminal tab names](https://agnostic-ai.org/docs/cli-reference/companion-tab-rename/) in running conversations, including WezTerm and kitty on macOS and Linux.
- [Auto-accept project edits](https://agnostic-ai.org/docs/approvals/#modes) from the Companion shield or set `approvals.mode: edits` in your home config. Other permission requests stay manual.
- [Answer permission prompts for you](https://agnostic-ai.org/docs/approvals/) with `approvals.mode: yolo` in your user setup. A hook approves every call, one at a time, for Claude Code, Codex, Kiro, Qwen Code, and Qoder. Only your own rules still ask. Click the shield beside Home in the companion to open **Permissions**. The web settings use the companion menu's section and setting names.
- [Hand off to the cloud](https://agnostic-ai.org/docs/cloud-handoff/) by saying "send this to a remote agent" in Claude Code or GitHub Copilot. Codex requires a CLI that can select the pushed branch. Claude Code launches from a clean clone of the pushed commit and provides a resume command in the companion and web interface.
- [Trace a generated file](https://agnostic-ai.org/docs/cli-reference/inspect/#why) with `agnostic-ai why CLAUDE.md`.
- [Keep personal settings](https://agnostic-ai.org/docs/global-configuration/) in `~/.agnostic-ai` and apply them with `agnostic-ai sync --scope user`. Sync notes when a target-specific setting of a different shape replaces a portable setting in a JSON user file. Use `--except openhands` to sync other tools when [OpenHands hooks](https://agnostic-ai.org/docs/targets/openhands-reference/#local-sdk-user-hooks) live in a directory your shell no longer sets.
- [Find a missing file or a failed check](https://agnostic-ai.org/docs/troubleshooting/) with `agnostic-ai doctor`.
- [Augment import](https://agnostic-ai.org/docs/targets/augment-reference/#import) names the settings file to edit when a server or hook conflicts with a spec.

## Contribute

See [CONTRIBUTING.md](CONTRIBUTING.md) to build the CLI and choose checks for your change.

[Documentation](https://agnostic-ai.org/docs/) · [Playground](https://agnostic-ai.org/playground/) · [Editor extensions](editors/) · [Claude Code plugin](plugins/agnostic-ai/) · [CLI reference](https://agnostic-ai.org/docs/cli-reference/) · [Changelog](CHANGELOG.md)
