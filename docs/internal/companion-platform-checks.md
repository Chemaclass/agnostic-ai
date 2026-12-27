# Companion platform checks

These runs record what worked on virtual displays and in virtual machines. Runs on a physical Windows desktop are tracked in [#3221](https://github.com/Chemaclass/agnostic-ai/issues/3221). No run on a physical Linux desktop is planned: [#3222](https://github.com/Chemaclass/agnostic-ai/issues/3222) closed with the virtual machine results below. See [Companion signing and updates](companion-signing.md#first-live-update) for update checks.

## Linux

### GNOME and KDE Plasma

On 2026-12-24 the checks of [#3222](https://github.com/Chemaclass/agnostic-ai/issues/3222) ran in four desktop sessions: GNOME 48.7 and KDE Plasma 6.3.6, each on X11 and on Wayland. They ran in a virtual machine with Debian 13 (arm64), GTK 4.18.6 and WebKitGTK 2.54.5. A script moved the pointer and typed, and stand-in programs played Claude Code, Codex, Cursor and the cloud list. The issue holds the messages of each run.

Later that day the companion moved to XWayland on both Wayland desktops ([#5481](https://github.com/Chemaclass/agnostic-ai/issues/5481)). The rows on places, windows, the keyboard and copied text ran again there. The other rows of the Wayland column are from the native run before.

| Check | X11 | Wayland |
|-------|-----|---------|
| The circle is round with a see-through background, and one click opens the list | Pass | Pass |
| The list opens beside the circle, and a hidden circle comes back where it was | Pass, also at 200% scaling and on a second monitor | Pass, also at 150% and 200%, and at 125% on Plasma |
| The circle stays over a maximized window, and the app in front keeps the keyboard at start and after **Hide** | Pass | Pass |
| A dragged circle is in its place after a restart | Pass | Pass |
| Text copied in a terminal shows in the list with `Ctrl+Alt+V` | Pass on Plasma | Pass |
| Text copied in the list pastes into a terminal | Not run | Pass |
| The monitor with the circle is unplugged | Pass: the circle is on the remaining one | Pass |
| `Ctrl+Alt+Space` brings back a hidden companion, and typed text goes to the search | Pass | Pass, on GNOME after you choose **Add** in its question |
| New shortcut keys work at once and after a restart | Pass | Pass, GNOME asks again first |
| Keys another app holds | Pass: the menu says they are not active | Pass on Plasma. GNOME accepts keys it uses itself and does not pass them on. |
| **Start at login** across a sign-out and sign-in | Pass | Pass |
| Chats list as working and as waiting | Pass | Pass |
| A click on a running chat selects its tab | Pass: Konsole 25.04.2 on Plasma, kitty 0.41.1 and tmux 3.5a on GNOME | Pass: the same |
| A click on an ended chat resumes it in its folder, and a side conversation starts | Pass | Pass |
| A cloud chat opens in Firefox, closed before | Pass | Pass |
| `companion install` over a running companion, **Hide**, `stop` and `uninstall`, with and without a session bus | Pass | Pass |
| **App > Updates** in v0.105.0: **Copy command** and **Release page**, no **Update and restart** | Pass | Pass |

### Containers

Every run below used containers on an Apple silicon Mac (Docker Desktop, `linux/arm64`), with no monitor, keyboard or login. WebKitGTK needs its sandbox, so the containers ran with `--privileged`.

| Check | Where | Result |
|-------|-------|--------|
| `companion install` names each missing package | Ubuntu 24.04, Fedora 43 | Pass: one `sudo apt install ...` or `sudo dnf install ...` line |
| `companion install` builds with exactly those packages | Ubuntu 24.04, Fedora 43 | Pass |
| The Arch package names exist and hold the `.pc` files | Arch Linux (`pacman -Si`, `pacman -F`), no build | Pass |
| The circle is round with a see-through background | Ubuntu 24.04: Xvfb with Openbox and picom (X11); Sway headless (Wayland) | Pass |
| The circle stays over other windows | Xvfb with Openbox | Pass |
| `Ctrl+Alt+Space` brings back a hidden companion with its list | Xvfb with Openbox, keys sent by `xdotool` | Pass |
| A second start brings back the running one | X11 and Wayland | Pass: same process |
| **Hide** from the right-click menu | Xvfb with Openbox | Pass: windows off the screen, server keeps reading |
| The list opens beside the circle | Xvfb with Openbox | Pass |
| `companion stop`, and `stop` when nothing runs | X11 and Wayland | Pass |
| `companion install` over a running companion | X11 and Wayland | Pass: new file, new process |
| Before the rename, **Start at login** wrote an entry under `~/.config/autostart/` | X11 and Wayland | Pass |
| `companion uninstall` leaves no process, autostart entry or program | X11 and Wayland | Pass |
| `stop` and `uninstall` with no session bus | X11 and Wayland | Pass: stop reports the missing bus. Uninstall warns and removes the files. |
| A Claude Code chat lists | X11 and Wayland, one session file | Pass |
| A click on an ended chat resumes it in a new terminal window | Xvfb with Openbox, `x-terminal-emulator` set to `xterm` | Pass |
| The Claude Code cloud sign-in is read from `~/.claude/.credentials.json` | Ubuntu 24.04, a fake token | Pass: the API refused it, as it should |

### Limits and desktop behavior

- Not run: a physical computer and screen; real Claude Code, Codex and Cursor chats and sign-ins; a real cloud session; GNOME 49 or later; Plasma 6.4 or later; Hyprland.
- On GNOME and Plasma under Wayland the companion runs through XWayland. A live change of the display scale leaves its text blurry until a restart.
- On GNOME through XWayland, a press of the shortcut opens the list when its keys come up, or after 0.3 seconds. Hold the keys longer and let go of `Space` first, and the first space you then type is lost: GNOME hides that release from XWayland.
- GNOME reports no release when `Ctrl` or `Alt` comes up before `Space`. A second press then counts once the keyboard's repeat delay plus 0.25 seconds have passed, so after 0.75 seconds with GNOME's defaults. Sooner, it looks the same as a held key. A native Wayland window does not know the delay and waits 2 seconds.
- A native Wayland window, as on Sway, without XWayland or with `GDK_BACKEND=wayland`, is placed by the desktop, not the program. GNOME, Plasma and Sway show the circle in the middle of the screen at each start, GNOME and Plasma also each time it comes back. Under Sway it was a floating window with a title bar. This Sway rule puts it back in a corner without the title bar: `for_window [app_id="org.wails.agnostic-ai_companion"] border none, sticky enable, move position 1170 690`.
- Wayland has no standard way to keep a window over the others. Under Sway a floating window stays over tiled ones. GNOME's **Always on Top** and Plasma's **Keep Above Others** keep the circle in front until it is hidden.
- GNOME and Plasma give the keyboard to each native Wayland window that shows, so a hidden circle that comes back for a waiting chat takes it from the app in front.
- On X11, keys that another app or the desktop holds cannot be recorded in the menu. Pressing them closes the open list, as a click on another window does.
- A running chat's tab is selected in WezTerm, kitty, and `tmux` inside them, on X11 and under Sway (kitty only: WezTerm 20240203 opened no window under headless Sway). Containers with stand-in sessions covered four actions: selecting the tab, naming it, resuming an ended chat in a new tab, and `conversations start`. Other terminals are named, as GNOME Terminal and Alacritty were. agnostic-ai does not bring the window forward on Linux, so the reply says it may be behind.

## Windows

Every run below used a GitHub Actions `windows-latest` runner: Windows Server 2025 (x64) with WebView2 157, signed in as an administrator, with a 1024x768 screen and no person at it. Clicks and keys came from a script.

| Check | Result |
|-------|--------|
| `companion install` without Go names it and builds nothing | Pass |
| `companion install` builds with Go alone | Pass |
| The circle shows, round, over other windows, with no console window of its own | Pass |
| A second start brings back the running one | Pass: same process |
| The right-click menu, and **Hide** from it | Pass: windows hidden, server keeps reading |
| `Ctrl+Alt+Space` brings back a hidden companion with its list | Pass |
| A Claude Code chat lists | Pass |
| The list says Codex chats are missing without `sqlite3` | Pass |
| `winget install SQLite.SQLite` puts `sqlite3` on `PATH` | Pass: SQLite 3.54.1 |
| A click on an ended chat resumes it in a new PowerShell window, in the chat's folder | Pass |
| A running Claude Code chat (`claude.exe` 2.1.330) and Codex thread (0.171.0) show as open, and a click starts no second copy | Pass |
| Once ended, each shows as closed, and a click starts its resume command in a new PowerShell window | Pass |
| Deleting a running chat is blocked. Deleting an archived, ended chat works. | Pass |
| A `codex://` link opens the app registered for it | Pass, with a stand-in app |
| The Claude Code cloud sign-in is read from `~/.claude/.credentials.json` | Pass with a fake token: the API refused it, as it should |
| **Start at login** writes its `Run` value | Pass |
| `companion install` over a running companion | Pass: new file, new process |
| `companion uninstall` leaves no process, `Run` value, program or companion folder | Pass |

### Limits and desktop behavior

- Not run: Windows 11 or any desktop a person uses; a standard (not administrator) account; **Start at login** across a real login; a new shortcut; more than one screen; Cursor chats; working and waiting states; a real Claude Code or Codex sign-in; a cloud session opened in the browser.
- `agnostic-ai serve`, which the companion starts, has a console window of its own, hidden.
- A chat that still runs in a terminal shows as open, but the server cannot bring its window forward on Windows.
