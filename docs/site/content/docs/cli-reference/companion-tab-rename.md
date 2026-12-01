+++
title = "Tab renames"
description = "How a name typed on a running chat's terminal tab becomes the chat's name, and which terminals support it on each system."
weight = 47

[extra]
group = "Reference"
+++

# Tab renames

If a chat runs directly in a single-pane tab, rename the tab in WezTerm 20230408 or later, kitty 0.46.2 or later, or Ghostty 1.4 or later. WezTerm and kitty work on macOS and Linux. Ghostty works on macOS. The chat takes that name on the next refresh or the one after. Only the companion and a user-level `serve` do this. A `serve` limited to one project cannot see a chat outside it that may share the tab, so it leaves tab names alone. The name goes through the same steps as a rename in the list: the tool first, then the marks file. So the row, a search and the mailbox show it, and it stays after the session ends.

- Companion reads Ghostty's `name override`, WezTerm's `tab_title` or kitty's `title_overridden` flag and tab title. Titles set by the shell or the tool leave the saved chat name alone.
- From another WezTerm tab, use `wezterm cli list` to find the running chat's `TABID`, then run `wezterm cli set-tab-title --tab-id <tab-id> "name"`. [Command reference](https://wezterm.org/cli/cli/set-tab-title.html)
- A shortcut can call `tab:set_title()`. The example's `initial_value` field requires a nightly build. [Shortcut example](https://wezterm.org/config/lua/keyassignment/PromptInputLine.html)
- If `wezterm.lua` calls `tab:set_title()` for automatic titles, Companion follows those changes too. An automatic title can replace a name you set in Companion.
- Set `allow_remote_control socket-only` and `listen_on unix:/tmp/kitty-{kitty_pid}` in `kitty.conf`, then restart kitty. With the default shortcuts, **Shift+Cmd+I** on macOS or **Ctrl+Shift+Alt+T** on Linux opens the tab rename prompt. [kitty configuration](https://sw.kovidgoyal.net/kitty/conf/#opt-kitty.listen_on) · [Tab title action](https://sw.kovidgoyal.net/kitty/actions/#action-set_tab_title)
- The tab must hold one pane, and only one running chat. A split tab, or a tab Companion cannot match to one chat for sure, changes nothing.
- Clearing the tab's name leaves the saved chat name alone.
- The first time Companion sees a tab that already has a name, it takes that name only when the chat has none of its own, and the name is not one an earlier chat in that tab had. A chat resumed in a new process counts as a first look too.
- A name the tool or the name check refuses (empty, longer than 120 characters, or a possible credential) is not saved. It is tried again only once you type another name. The server log says why, without the name.
- F2 still names the tab. The tab then shows the chat's name, so Companion renames nothing back.
- When a supported terminal has an eligible chat, each refresh takes one tab snapshot per reachable instance. WezTerm uses the instance its CLI can reach. kitty uses its configured sockets owned by your account.
- The first read may make macOS ask whether Companion may control Ghostty, even if you never used F2. The list still works if a read fails. If you leave the question open, the read stops after 3 seconds. If Companion cannot read an app's tabs, it waits 5 minutes before trying that app again.

## Verification by terminal

On macOS 27.2.1, a script drove two scratch tabs in Ghostty 1.4.0 and the conversation server's handler at `34b82c7b6`. Setting one tab's override renamed its chat and left the second chat alone. Search found the name. The request behind F2 then updated the matching tab and saved the new name in the transcript. Shell-set titles, clearing an override and splitting a tab kept the saved chat name. Replacing the fixture's session ID on the same tty kept the replacement chat's title until the tab got a fresh override. [Tested commit](https://github.com/Chemaclass/agnostic-ai/commit/34b82c7b6819c5217c9ef12262ad951f58944f07)

The desktop walkthrough still needs a tab rename typed in Ghostty, F2 in Companion, and a check that the list loads after macOS denies Automation.

On macOS 27.2.1, iTerm2 3.6.11 gave the same `titleOverrideFormat`, `titleOverride` and visible tab title for a name entered through **Edit Tab Title** and the same name set by a profile at launch. Changing the shell title left the menu name in place. Clearing the menu name twice restored the shell title each time. A profile that used `\(currentSession.terminalIconName)` as its tab title followed both shell title changes. The other single-pane tab kept its ID, tty and title throughout. [iTerm2 tab variables](https://iterm2.com/3.5/documentation-variables.html#tab-context)

| OS | Terminal | Title and session evidence | Tab-to-chat sync |
|----|----------|----------------------------|------------------|
| macOS | Ghostty | AppleScript reads the tab's `name override`. The pane's tty identifies the chat. | Implemented. |
| macOS | Terminal.app | Terminal.app 2.15 on macOS 27.2.1 let AppleScript set and read a tab's `custom title`. A shell OSC 0 sequence overwrote it. Each tab has a tty. | Unavailable. Needs a separate signal for an Inspector rename. |
| macOS | iTerm2 | Each session has a tty. iTerm2 3.7.9 rejected an AppleScript write to the tab's `title`. | Unavailable. A profile can produce the same title override as a menu rename. |
| macOS | WezTerm | The GUI and mux in build `20240203-110809-5046fc22` both report the explicit `tab_title` separately from the pane title. A split repeats the tab ID and override with a separate tty per pane. Setting and clearing the override leaves shell-set titles alone. | Implemented. |
| Linux | WezTerm | Build `20240203-110809-5046fc22` on Debian 13 ARM64 with Xvfb. A manual rename reached the list, search and mailbox. The list rename updated the matching tab. The shell title, a cleared name and a split left the chat name alone. | Implemented for chats running directly in a WezTerm pane. |
| Linux | kitty | kitty 0.51.1 on Debian 13 ARM64 with Xvfb. The list, search and mailbox picked up the name from the matching GUI, even though two GUIs reused the same tab and pane IDs. The list rename wrote back to the matching tab. Shell titles, cleared names and splits kept saved names. | Implemented for direct chats using the configured control socket. |
| macOS | kitty | kitty 0.51.1 on macOS 27.2.1 reports the shell PID under `/usr/bin/login` on the same tty. The native rename prompt updated the matching chat, search and mailbox. The list rename updated that tab. Shell titles, cleared names and splits kept saved names. | Implemented for direct chats using the configured control socket. |
| Linux | Konsole | In Konsole 25.04.2 on Debian 13 with Xvfb, Tab Properties and shell OSC 30 both changed `title(1)` and `tabTitleFormat(0)` on D-Bus. The process's service and session identify the tab. | Unavailable. Needs a user-set flag in D-Bus. |
| macOS, Linux | tmux | In a Debian 13 container under tmux 3.5a with `allow-rename` on, `rename-window` and a pane's shell escape yielded the same `window_name`, `automatic-rename` and tty values. The tmux window is separate from the outer terminal tab. | Unavailable. Needs a way to tell the two updates apart. |
| macOS | Warp | Companion has no way to reach Warp's tabs. | Unavailable. |
| Linux | GNOME Terminal, Ptyxis, Alacritty, foot, xterm, Tilix, Xfce Terminal | Companion has no way to reach these terminals' tabs. | Unavailable. |
| Windows | Windows Terminal, classic console | Companion cannot match a running chat to a tab or console on Windows. | Unavailable. |
