+++
title = "Companion"
description = "Install, start, and update the floating list of AI conversations that need your attention."
weight = 44

[extra]
group = "Reference"

[extra.moved]
waiting = "@/docs/cli-reference/companion-list.md"
chats-archived-in-their-app = "@/docs/cli-reference/companion-list.md"
delete-an-archived-chat = "@/docs/cli-reference/companion-list.md"
+++

# Companion

Agnostic Companion is a floating circle that counts chats waiting for your input or permission. When none are waiting, it counts unread replies. Click the circle to [search and open conversations](@/docs/cli-reference/companion-list.md) from Claude Code, Codex, and Cursor. Choose **Open the dashboard** in the list to open the web interface.

## Install and start {#install}

### macOS disk image

The disk image requires macOS 13 Ventura or later and includes the app, CLI, and web dashboard.

1. In **Apple menu > About This Mac**, check whether you have an Apple chip or an Intel processor.
2. From the [latest stable release](https://github.com/Chemaclass/agnostic-ai/releases/latest), download `agnostic-companion_darwin_arm64.dmg` for Apple silicon or `agnostic-companion_darwin_amd64.dmg` for Intel.
3. Open the disk image, drag **Agnostic Companion** into **Applications**, and eject the image.
4. Open **Agnostic Companion** from **Applications**, then click the circle.

{% <details summary="First launch, macOS permissions, and the bundled CLI"> %}
If macOS says it cannot verify the app, [verify the download](@/docs/verify-a-release.md). Click **Done**, then open **System Settings > Privacy & Security**, choose **Open Anyway**, confirm it, and enter an administrator's password. The app uses the project's signing certificate and is not notarized. Installing from the terminal avoids this alert.

macOS may ask for Automation when you [open a terminal chat](@/docs/cli-reference/companion-list.md#open-a-chat), or for control of your Mac when you [send copied text to one](@/docs/cli-reference/companion-list.md#send-copied-text).

To use the bundled CLI in a terminal, right-click the circle and choose **App > Install command line tool**. The app links its CLI into `/usr/local/bin` or `~/.local/bin` and leaves existing commands in place. Add the reported folder to your `PATH` if needed. Move the app to **Applications** first and keep it there: the link points into the app. If you move the app later, choose the entry again.
{% </details> %}

### Install from the terminal {#install-from-terminal}

With [agnostic-ai installed](@/docs/installation.md), run:

```sh
agnostic-ai companion install
agnostic-ai companion
```

On macOS, the CLI downloads and verifies the build for your Mac when the release provides one. Otherwise it builds from source. A build needs Go, plus Xcode Command Line Tools on macOS. On Linux it also needs a C compiler, `pkg-config`, and the GTK 4, WebKitGTK 6.0, and X11 development packages. The installer names missing tools and prints package commands for supported Linux distributions.

#### Linux {#linux-runs}

The circle appears at startup. Click it or use the global shortcut to open the conversation list. On X11, and on Wayland with GNOME or KDE Plasma, the circle keeps its position between launches, including moves made with your window manager. It stays over other windows, shows on every workspace and has no entry in the task bar.

On GNOME and Plasma under Wayland, the companion runs through XWayland, the part of the desktop that runs X11 apps, because Wayland allows its own apps none of that. After you change the display scale or the text size, restart the companion: until then its text can be blurry or its windows the wrong size.

Tested with GNOME 48 and KDE Plasma 6.3 on X11 and Wayland, in a virtual machine. Not tested: a physical desktop, or real sign-ins to Claude Code, Codex, Cursor and a cloud session. [Report a problem](https://github.com/Chemaclass/agnostic-ai/issues) if one fails for you.

On another Wayland desktop, without XWayland, or when you start the companion with `GDK_BACKEND=wayland`, the desktop places the circle and decides which app gets the keyboard. On GNOME and Plasma that means:

- The circle shows in the middle of the screen, also each time it comes back after **Hide**. Drag it where you want it.
- Other windows can cover it. To keep it in front until you hide it, choose **Always on Top** in GNOME's window menu (hold `Super` and right-click the circle), or right-click its entry in Plasma's task bar and choose **More > Keep Above Others**.
- It takes the keyboard when it shows, also when a hidden circle comes back because a chat started to wait.

Under Wayland, the desktop also decides about the companion's [shortcuts](#menus):

| Desktop | What happens |
|---|---|
| GNOME 48 or later | It asks whether to add the shortcuts. Choose **Add**. After **Cancel** neither shortcut works, and it asks again when the companion next starts. |
| KDE Plasma 6 | It adds them. Plasma 6.3 also opens **System Settings > Shortcuts** when it adds one. Since Plasma 6.4 it asks first. |
| Hyprland | It leaves the keys to you. List the shortcuts with `hyprctl globalshortcuts` and bind them with the `global` dispatcher. After each start, the companion's menu calls a shortcut inactive until you press its keys once. |
| Sway, or GNOME before 48 (Ubuntu 24.04) | It gives apps no shortcuts. In the desktop's own settings, add one that runs `agnostic-ai companion`: it opens the list. |

On GNOME and Plasma, change the keys in the companion's menu. GNOME accepts keys it uses itself but does not pass them on, so choose others. If you change the keys in the desktop's settings instead, the companion's menu keeps showing the old ones. On GNOME 48, also sign out and in again after a change in **Settings > Apps > Agnostic Companion**: until then the companion's shortcuts do not work.

#### Windows {#windows-runs}

Tested on a Windows Server 2025 CI runner. [Windows 11 desktop verification](https://github.com/Chemaclass/agnostic-ai/issues/3221) is open.

See the [platform test results](https://github.com/Chemaclass/agnostic-ai/blob/main/docs/internal/companion-platform-checks.md) for the environments tested. Local Codex and Cursor chats need [`sqlite3` on `PATH`](@/docs/cli-reference/serve-conversations.md).

## Commands {#commands}

| Command | What it does |
|---|---|
| `agnostic-ai companion install` | Installs or replaces the terminal-installed app. On Linux, it also adds the app to your app menu. Use `--source <path>` to build from the `companion` folder of a checkout. |
| `agnostic-ai companion` | Starts the app or opens the running app's list. |
| `agnostic-ai companion stop` | Stops a terminal-installed companion and its server. For the disk-image app, choose **Quit Agnostic Companion**. |
| `agnostic-ai companion uninstall` | Stops and removes a terminal-installed companion and its app menu entry, disables start at login, and removes the app settings. Keeps conversation marks. |
| `agnostic-ai companion update-status --json` | Prints the installed and latest stable releases, install method, and available upgrade command. Add `--refresh` to check GitHub now. |

{% <details summary="Commands for the macOS disk-image app"> %}
```sh
agnostic-ai companion install-command --app "/Applications/Agnostic Companion.app"
agnostic-ai companion update-app --app "/Applications/Agnostic Companion.app" --version X.Y.Z
```

The first command links the bundled CLI into a command folder. The second replaces the app and bundled CLI with the specified stable release, then restarts the app.

To remove a disk-image install, turn off **App > Start at login**, quit the app, remove any CLI link you installed, and move the app to Trash.
{% </details> %}

## Upgrade the companion {#upgrade-the-companion}

The footer next to **All**, **Local** and **Cloud** shows the running Companion version. A build that is not a published release shows **dev** under the version, and names its commit, when known, on hover. Builds without a release version show only **dev**.

In either menu, choose **App > Updates > Check for updates**. Automatic checks run at startup and once a day while the app runs. You can check manually with automatic checks off.

| How you installed | How to update |
|---|---|
| macOS disk image | Choose **Update to vX.Y.Z**, then **Update and restart**. This updates the app and its bundled CLI together. |
| Terminal | Run [`agnostic-ai upgrade`](@/docs/cli-reference/upgrades.md), or use **Update and restart** when offered. |
| Windows install script | Choose **Copy command** and run it in PowerShell. It installs the new CLI and then the companion. |
| CLI updated directly through Homebrew or npm | Run `agnostic-ai companion install` with the updated CLI to match versions. |

If the menu offers a manual update, use **Release page** or **Copy command** where available. If npm is missing from the app's `PATH`, run the copied command in a terminal where npm works. If the app cannot verify the npm installation, update through your package manager, then run `agnostic-ai companion install`.

{% <details summary="Update failures and macOS signing"> %}
Move the disk-image app to a writable location such as **Applications** before updating. If your account cannot change **Applications**, an administrator has to install the new disk image. The updater verifies the release and requires the same signer as the installed app. If the signer changes, install the new disk image by hand.

macOS then still lists the companion as allowed but blocks pasting. The same happens after you switch between a disk-image install and a terminal install, or uninstall the companion and install it again from the terminal. [Remove it from the list and add it again](@/docs/cli-reference/companion-list.md#send-copied-text).

If a macOS replacement fails to start, the updater tries to restore the previous app. When the previous app reopens, the update list shows the recorded failure and the log path. The disk-image updater writes to `~/Library/Application Support/agnostic-ai/companion-update.log`. If a terminal update upgrades the CLI but fails to replace the companion, fix the reported error and run `agnostic-ai companion install` again.

Older disk images can update through v1.0.0 and for at least 30 days after the first renamed release, whichever is later. If an older app stops offering updates, replace it with the current disk image. Keep the app at the same path if you use its bundled CLI link.
{% </details> %}

## Menus and shortcuts {#menus}

Right-click the circle or open **⋯** in the list.

| Menu | What you can change |
|---|---|
| **Appearance** | Turn animation on or off, dim the circle when idle, or make it smaller. |
| **Shortcuts** | Change **Open from anywhere** (default **Ctrl+Alt+Space**, **⌃⌥Space** on macOS) or [**Send copied text**](@/docs/cli-reference/companion-list.md#send-copied-text) (default **Ctrl+Alt+V**, **Ctrl+Alt+Shift+V** on Windows). Find **Keyboard shortcuts** in the list menu. |
| **Permissions** | Change [tool approvals](#approvals) and [approval for agent messages](@/docs/mailbox.md#approve-agent-messages). Available in the list menu. |
| **App** | Start at login, check for updates, hide, or quit. |

In the list, **Page Up** and **Page Down** move the selection by the chats that fit. **Cmd+↑** and **Cmd+↓** (**Ctrl+Home** and **Ctrl+End** elsewhere) select the first or last chat. **Home** and **End** move the cursor in search.

### Hide and quit {#hide-and-quit}

**Hide Agnostic Companion** clears the screen while the app keeps watching for chats. The shortcut or opening the app again brings back the list; for a terminal install, so does `agnostic-ai companion`. A newly waiting chat brings back just the faded circle.

**Quit Agnostic Companion** asks for confirmation and stops the app and its server. Open the app again, or run `agnostic-ai companion` for a terminal install, to use the shortcut again. The **Start at login** setting stays as you set it.

## Send one prompt to several chats {#send-one-prompt}

1. Click **Select** beside the ⋯ menu at the bottom of the list.
2. Check the chats you want. Search by title or folder without losing your selection.
3. Click **Write prompt** and type a message such as “Summarize your progress and flag anything that needs my attention.” Enter adds a line. **Edit chats** keeps your draft.
4. Review the recipients and click **Send to 3 chats**. The button shows your actual count.

Companion checks each chat again before sending. You can select idle and working chats. Chats waiting for your answer or approval stay unavailable.

- **Codex** needs a local CLI chat loaded in the Codex daemon. Companion starts a turn in an idle chat. For a working chat, it sends a follow-up to the current turn. If that turn changes, Companion never retries the prompt as a new turn.
- **Claude Code** needs a foreground chat in Ghostty on macOS. Claude Code queues input while it works. Clear any draft there first. Companion pastes the prompt and presses Enter, which also submits text already in the input.

**Sent** means Codex accepted the turn or Ghostty received the keystrokes. **Retry** sends only to chats marked **Not sent**. If delivery is uncertain, **Check chat** means you should look in the chat before sending again.

### `POST /api/conversations/prompt`

Only the Companion that started the server can submit a prompt. Its list marks eligible rows with `promptReady: true`. Each request names one chat with `tool`, `id` and `text` (up to 256 KiB). The server checks the chat again before submitting.

The response includes `sent` and `message`. When `uncertain` is true or the response is lost, check the chat before retrying.

## Approvals {#approvals}

The shield beside Home shows the most permissive mode across tools and projects. Orange means **YOLO**, blue means **Review** and gray means **Ask**. Hover for details or click to open **Permissions**.

Requests that need a decision appear under **Needs you**. Expand **N approved for you** on a chat to see recent approvals made by the hook. Run `agnostic-ai approvals status` to check the mode for each tool.

To answer supported Claude Code and Codex requests in the list, enable [**Answer permission requests from the companion**](@/docs/approvals.md#answer-from-the-companion). To switch future requests back to manual approval, choose **Supervised**. See [turn approvals off](@/docs/approvals.md#turn-it-off-fast) for running sessions and reviewer settings.

## How it reads conversations {#how-it-reads}

The app starts a local [`agnostic-ai serve`](@/docs/cli-reference/serve.md) process with user scope and checks for list changes every five seconds. It uses your [user-level configuration](@/docs/global-configuration.md). A Finder launch uses the default configuration folder unless its environment sets `AGNOSTIC_AI_HOME`.

### Agent CPU use {#agent-cpu}

When the server knows a working chat's local process, its row shows the share of the whole machine it uses, such as `CPU 28%`. Tests and other processes the chat starts count toward its row, including work for its subagents. Hover the figure for the cores in use, split between the agent and the commands it started: `2.8 of 10 cores. Agent 0.1, commands it started 2.7.` The footer shows the total for all working chats in the same unit, such as `agents CPU 62%`. Other programs on the machine are not counted. Search results show no CPU figures, and the File claims button takes precedence in the footer.

### Tokens used today {#tokens-today}

A Claude Code or Codex row that ran a turn today shows the tokens it used since midnight, such as `12.4M tokens`. Hover the figure for new input, cache reads, cache writes and output. When a row has no room for the figure, such as a working row with CPU use and a file claim, the figure stays in the tooltip of the row's details line.

Above the footer, `1.1B tokens today · 98% from cache · 2M output` means that cache reads account for 98% of all tokens across Claude Code and Codex since local midnight. The total includes new input, cache reads, cache writes and output. As space narrows, the output count disappears first, then the cache share. Hover over the total for the full breakdown.

Cursor, chat app and cloud rows record no tokens and show none. Search results show no token figures. The web interface uses the same counts. Companion also shows the cache share. [The list API](@/docs/cli-reference/conversations-api.md) says what is counted. No price is shown.

## Cloud sessions {#claude-code-cloud-sessions}

Companion includes Claude Code sessions from claude.ai/code and Codex cloud threads when you are signed in. For a standalone web dashboard, run `agnostic-ai serve --scope user --cloud-sessions`.

| Session | Opens in | Sign-in |
|---|---|---|
| Claude Code cloud | Browser. Use **Copy resume command** in the row menu to resume in a terminal. | Claude Code's claude.ai login, stored in the macOS Keychain or `.credentials.json` on Linux and Windows. |
| Codex cloud | Codex app | Codex's ChatGPT login, stored in `auth.json`. |

The server fetches titles, status, and timestamps from each cloud service. Local conversations stay available if a cloud service fails.

### Claude Code Remote Control {#remote-control}

A local Claude Code session shared with claude.ai appears once, marked **Shared**, under both Local and Cloud. Select the row to open it locally, or choose **Open on claude.ai** for the cloud page. See [how shared rows behave after the session closes](@/docs/cli-reference/companion-list.md#remote-control).

### Claude chats, Cowork tasks, and ChatGPT chats {#other-chats}

Companion reads chats and tasks stored by the Claude and ChatGPT desktop apps. Claude chats and Cowork tasks open in Claude. ChatGPT chats open on chatgpt.com once they have synced to the desktop app.
