+++
title = "Conversations commands"
description = "Start a linked terminal conversation, count the tokens each session used today, or list saved OpenCode chats in the current directory."
weight = 45

[extra]
group = "Reference"
+++

# Conversations commands

For actions on a listed conversation, see the [Conversations API](@/docs/cli-reference/conversations-api.md) and learn how to [stop a forgotten shell](@/docs/cli-reference/companion-shells.md).

## conversations catalog

Start `agnostic-ai serve --opencode-catalog` to see **Saved OpenCode sessions** on the Conversations page. A project server asks for that project's root directory only, so sessions from the project's other Git worktrees do not appear. A user server omits the directory filter. OpenCode 1.19.6 still uses its current project. Start a project server in another repository to list its sessions. The list shows the last read and starts a new one in the background when that read is more than five minutes old, so a slow agent never holds the page. An unavailable agent leaves the other chats usable.

Run `agnostic-ai conversations catalog --opencode` in a project to print a JSON array of its OpenCode sessions. Each row has a session ID and working directory. The last update time appears when OpenCode supplies it. The catalog withholds titles that may contain a credential.

This opt-in prototype starts the installed `opencode --pure acp`, asks which operations it supports and follows the cursors returned by `session/list`. It closes the agent after listing. Cancellation or the ten-second timeout stops the process. The command reports an error if OpenCode is missing or cannot list sessions.

OpenCode 1.19.6 returned the latest 100 sessions without a cursor in a project with 500. Listing left the sessions and messages intact and updated OpenCode's project timestamp. The command does not open conversations, send prompts or infer activity.

## conversations stats

```text
agnostic-ai conversations stats [--json]
```

Prints the tokens each Claude Code and Codex session on this computer used since local midnight, most first, and their total. The counts are the ones the Conversations page shows, from the same code: new input, cache reads, cache writes and output, read from the tools' own records. It shows no price: most people who run these tools locally pay a flat subscription. A session that used no tokens today is left out. Other tools record no tokens.

```text
Tokens since 2026-11-07T00:00:00Z
TOOL   TOKENS  FOLDER            TITLE
codex    9.7K  api               Ship the release
claude   3.7K  shop              Fix the parser
total   13.4K
```

A line holds at most 80 characters: the table shows the last name of the folder and shortens a long title. Wide characters, such as Japanese, take two columns each in a terminal, so such a line can be wider. `--json` prints one object with `tokensSince`, `tokensTodayTotal`, `sessions`, `tools` and, when the marks file could not be read, `marksNote`. Each session has `tool`, `id`, `title`, `folder` and `tokensToday`, with the field names of the [Conversations API](@/docs/cli-reference/conversations-api.md#get-api-views-conversations). With no session today, `sessions` is an empty list and the command exits 0.

A Codex subagent thread listed as its own row counts in its row and in its parent's row, but once in the total, so the rows can add up to more than the total. A hidden session is left out, as on the Conversations page.

When a store could not be read, such as the Codex thread index without the `sqlite3` command, the command still exits 0. It names the store on standard error, and `tools` has that store's `note` and `needs`, so a script can tell a total that leaves a store out.

The command reads the marks file for hidden sessions and chosen names, and writes no file. It keeps no read position between runs, so each run reads today's files in full. Run it again to see newer counts.

## conversations start

Start a second conversation from a running session. It opens in a new terminal tab in the same folder, with your brief as its first prompt. The original session keeps running. The [`side-conversation` skill](@/docs/side-conversation.md) tells the agent when to start another conversation.

The [Conversations API](@/docs/cli-reference/conversations-api.md) names the session it came from as the new row's `parent`.

```bash
agnostic-ai conversations start <<'BRIEF'
Write the release notes for the parser change.

## Context
Branch main. The change is in internal/parser/.

## Report back
The draft, and any change you were unsure about.
BRIEF
```

Run from Claude Code in a Ghostty tab, it prints one line:

```text
Started Claude Code in a new Ghostty tab in /Users/me/shop, linked to claude:2f0c1e9a-5b7d-4c3e-9a1f-6d8e2b4c7a90.
```

| Flag | Description |
|------|-------------|
| `--tool <name>` | Start the new conversation in `claude`, `codex` or `cursor` (Cursor's terminal agent, `cursor-agent`). Without it, the new conversation uses the tool the command runs in. |
| `--brief-file <path>` | Read the brief from a file instead of standard input. |

The brief must not be empty and must fit in 4096 bytes. Start it with the goal as one plain sentence: it becomes the new conversation's title.

On macOS and Linux, the Companion withholds the resume command when the chat folder cannot be quoted safely. It can still focus an existing tab. `conversations start` checks the working folder and CLI path before writing the brief.

### Where it runs

It works from Claude Code, Codex, and Cursor's terminal agent (`cursor-agent`). A Cursor editor chat is refused.

From Claude Code, a new Claude Code conversation gets the session's own `CLAUDE_CONFIG_DIR`, or none when the session has none, so it opens in the same account, such as a second one. The new tab's shell settings do not change that.

{% <details summary="Which sessions can start one"> %}

| Your session runs in | The new conversation opens in |
|---|---|
| Claude Code | Works. The command finds the session from its parent processes. |
| Codex | Works when Codex sets `CODEX_THREAD_ID` for commands. Without it, it works only when the Codex process that runs the command holds one thread. |
| Cursor's terminal agent (`cursor-agent`) | Works. `cursor-agent` sets `CURSOR_CONVERSATION_ID` for the commands it runs. Without it, it works only when the `cursor-agent` process that runs the command has one chat open. |
| A Cursor editor chat | Refused: an editor chat does not run in a terminal tab. Run the command from `cursor-agent`, Claude Code or Codex. |

{% </details> %}

| Terminal | New conversation |
|---|---|
| Ghostty | A new tab in the front window |
| iTerm | A new tab in the front window |
| WezTerm, on macOS or Linux | A new tab in the window the command ran in |
| kitty, with remote control on, on macOS or Linux | A new tab in the active window |
| Konsole, with [sent commands allowed](#konsole-on-linux) | A new tab in its first window |
| Terminal, macOS 26 or later | A new tab |
| Terminal, older macOS | A new window |
| Warp, an editor's terminal, or another app | A new Terminal window |
| Another Linux terminal, with `x-terminal-emulator` (Debian, Ubuntu) | A new window of that terminal |
| Windows | A new Windows PowerShell window. From WezTerm, refused, with the line to run yourself. |
| Other Linux | Refused. The message gives the line to run in a terminal yourself. |

The first time, macOS may ask whether the terminal that runs the command may control Terminal, Ghostty or iTerm.

On Windows, the tool must be a `.exe` on `PATH`. A `.cmd` or `.bat` shim, which an npm install creates, cannot take the brief safely, so `conversations start` refuses it and opens nothing. Put a native `.exe` of the tool first on `PATH`. If the window's `PATH` finds a shim instead, it starts nothing and keeps the brief.

#### kitty remote control

kitty takes commands from other programs only with remote control on. Add these two lines to `kitty.conf`, then restart kitty:

```
allow_remote_control socket-only
listen_on unix:/tmp/kitty-{kitty_pid}
```

Then any program you run can control kitty through that socket, not only agnostic-ai. Without them, the message gives these lines. On macOS the app also comes forward. agnostic-ai never edits `kitty.conf`. The same lines work on Linux. A socket kitty names with `@`, such as `unix:@kitty`, is not found.

#### Konsole on Linux {#konsole-on-linux}

agnostic-ai reaches Konsole over D-Bus with `dbus-send`. It selects and names a tab with no setup. Konsole 26.04 refuses typed text and commands in a new tab until you turn on **Enable the security sensitive parts of the DBus API** in its settings, under **General**. While it is off, the reply names it, the text stays on the clipboard to paste, and a resumed chat gets a new tab in its folder and the command to run there. Konsole 23.08 and 25.04 allowed both with no change in our tests. Konsole 25.04 then shows its own **Konsole D-Bus Warning**, once each time it runs.

#### Linux desktop checks

We checked WezTerm on X11 with Openbox, and kitty and tmux on X11 and Wayland with Openbox and headless Sway. In KDE Plasma 6.3.6 on X11, kitty 0.51.1 selected the right tab and resumed an ended chat in its folder. tmux 3.5a selected the right pane and its outer kitty tab. The API named GNOME Terminal 3.56.2 and returned `opened: false`.

Konsole 25.04.2 on Debian 13 passed tab selection and renaming in KDE Plasma 6.3.6 on X11. Typing and resuming in a new tab passed, with the D-Bus command setting enabled and with the default settings. While Konsole was in the background, the API selected the tab and returned `opened: false`. When we brought Konsole forward, the requested tab was selected. The Plasma checks used Xvfb and stand-in chat metadata. Earlier X11 checks covered Konsole 23.08 and the fallback with the D-Bus setting off in 26.04.

On 2026-12-24, on X11 and on Wayland, a click selected the chat's tab in kitty 0.41.1 and tmux 3.5a on GNOME 48.7, and in Konsole 25.04.2 on Plasma 6.3.6. See the [platform test results](https://github.com/Chemaclass/agnostic-ai/blob/main/docs/internal/companion-platform-checks.md).

### When it refuses

<details>
<summary>All the cases where it refuses</summary>

It exits with code 1 and starts nothing when:

- It cannot tell which session it runs in: no Claude Code, Codex or `cursor-agent` session is among its parent processes, the nearest tool among them cannot be resolved, or the Codex or `cursor-agent` process holds several threads or chats and does not say which.
- It runs inside the Cursor editor with no session it can name in between, such as from a Cursor editor chat: an editor chat does not run in a terminal tab.
- The tool is not installed: its command is not on `PATH`.
- The tool cannot take the brief: on Windows, its command is not a `.exe`; on a system other than macOS, Linux or Windows, always.
- The brief is empty, longer than 4096 bytes, holds a null byte or text that is not UTF-8, or standard input is a terminal and no `--brief-file` was given.
- The folder or the path of `agnostic-ai` holds a control character (C0, DEL or C1) or text that is not UTF-8, which a terminal would act on as it is typed.
- No tab or window can be opened. The message then gives the line that starts it by hand.

</details>

### Limits

{% <details summary="Claude Code process detection"> %}

- A Claude Code process is recognised by its session file, or by the name `claude`. An install that runs as `node` and has no session file is not recognised. Started inside a Codex session, the command then names the Codex thread as the parent, not that Claude Code session.

{% </details> %}

### The link line

The new conversation's first prompt starts with one line that names the session it came from, then a blank line, then your brief:

```text
Continues claude:2f0c1e9a-5b7d-4c3e-9a1f-6d8e2b4c7a90

Write the release notes for the parser change.
```

<details>
<summary>How the link line is read and shown</summary>

- The line is `Continues <tool>:<id>`, where `<tool>` is `claude`, `codex` or `cursor`, and `<id>` has that tool's id form. It must be the whole first line of what was typed, with one space after `Continues` and nothing after the id. Text a tool adds around the prompt, such as a reminder block before it, does not count. Anything else is plain text: spaces before the line, two spaces, a tab, or words after the id.
- The Conversations list reads it as the [`parent`](@/docs/cli-reference/conversations-api.md#get-api-views-conversations) of the row, and cuts it from the title, the opening and the latest prompt.
- The Conversations page and the companion draw the new conversation under its parent while both sit in the same group, such as **Working**. A child in **Needs you** stays there even if its parent is in **Archived**. A child also stands on its own if its parent is on a week not loaded yet, filtered out, hidden or deleted. A conversation started from a child sits under the same parent, one level deep.
- You can type the line yourself at the start of a new conversation. It only decides where the row is shown.
- The tool's own history still shows the line.
- Hiding, archiving, renaming or deleting the parent never changes the new conversation.

</details>

### What runs where

<details>
<summary>How the brief reaches the new tab</summary>

The brief never becomes part of a shell or AppleScript string. The command saves it to a one-time file in agnostic-ai's own settings folder (`conversation-briefs/`, readable by you only, under a random name; on Windows, that rests on the access rules of your profile folder). The new tab runs a fixed line, `cd '<folder>' && '<agnostic-ai>' conversations run <id>`. On Windows, the line is for PowerShell: `Set-Location -LiteralPath '<folder>' -ErrorAction Stop; & '<agnostic-ai>' conversations run <id>`. The command reads the brief, finds the tool, removes the file, and starts the tool with the brief as its one argument. On Windows, it waits for the tool and exits with the tool's exit code. From Claude Code, the file also holds the session's `CLAUDE_CONFIG_DIR`, which the new Claude Code conversation alone receives. Running the line a second time starts nothing. When the tool is missing from that tab's `PATH`, the brief is kept, so the line works once the tool is there. On Windows, the brief is also kept when the tool is not a `.exe` or fails to start. A brief no tab ran is removed after a day.

</details>
