### Highlights

- `sync --scope user` writes to every Claude Code folder in `claude-config-dirs`, and Conversations lists their sessions, for several accounts (#5379, #5386).
- On Wayland, the companion's shortcuts work on GNOME and keep working on KDE Plasma after a login (#5457).
- The companion's circle starts where you left it on macOS and Windows (#5411, #5446).
- Screen readers read the held command or edit with its buttons, and say when a chat waits for you (#5407, #5418).

### General

- On Windows, `conversations start` starts the tool with the brief. It needs the tool's `.exe` and refuses a `.cmd` shim, such as an npm install (#5391).
- On macOS, a session in an editor or JetBrains IDE terminal names the app on its button and brings its window forward (#5380, #5389).
- `packs add` and `packs update` leave your repository alone when a Git hook runs them, and lock the pack's own commit (#5397).
- `sync --scope user` keeps an `mcpServers` map you wrote, even an empty one, when it removes its last server there (#5394).
- `upgrade` no longer tells you to remove npm's own launcher after an npm install (#5445).

#### Companion

- Screen readers read a held request with its buttons, announce waiting chats and sent answers, and keep their place on refresh (#5407, #5408, #5418).
- A new shortcut uses the letter you press on any keyboard layout: Z on a German keyboard is Z, not Y (#5414).
- Text you type into a list opened right after the start lands in the search (#5452).
- The companion and the web interface mark a build that is not a published release as `dev`, with its commit on hover (#5460).
- **Keyboard shortcuts** no longer draws a dark square around the list (#5467).

#### Companion installation and updates

- An update on a busy computer no longer stops halfway, and a start during an update says that one is running (#5418).
- A failed update or check names its cause, such as a missing administrator, and a newer release is offered once it is out (#5415, #5416, #5418).
- `companion stop`, `install` and `uninstall` no longer freeze the companion on macOS and Windows while its server starts (#5412).
- **Install command line tool** finds an agnostic-ai you already have, replaces a dead link, and asks you to leave the disk image first (#5417, #5418).
- The disk image app says to open it again after Quit or Hide, and finds Homebrew's GitHub CLI to check where an update was built (#5418).

#### Companion on macOS

- When macOS blocks a paste into Terminal, the message names the setting to change and the steps to fix it (#5418, #5420, #5453, #5483).
- A late answer to the System Events question no longer pastes into another app (#5440).
- Tab reaches every button in the list, and closing the list returns the keyboard to the app in front (#5406, #5441).
- The circle starts where you left it, and opening the running companion again shows the list beside it (#5446, #5450).
- The list always shows ⌃⌥ keys, accepts Cmd+Shift+V, and refuses Cmd+C as a shortcut (#5421).

#### Companion on Linux

- On Wayland, shortcuts work on GNOME and last past a login on KDE Plasma; the menu says why when the desktop refuses them (#5457).
- Under X11, the circle shows on every workspace, keeps its place on every screen, and leaves the keyboard to your app (#5459, #5461, #5464, #5468).
- Under X11, the list opens beside the circle on the first click or shortcut press and takes what you type (#5459, #5462, #5463, #5464, #5465).
- `companion install` adds the companion to your app menu, and **Start at login** follows the desktop's startup settings (#5457, #5469).
- Opening a cloud chat while the browser is closed no longer fails with "did not answer in time" (#5458).

#### Companion on Windows

- The send shortcut is now Ctrl+Alt+Shift+V, so AltGr+V types @ on Czech and Hungarian keyboards. A shortcut you chose stays (#5413).
- The circle opens where you left it and gives the keyboard back to the app you were in (#5411, #5443).
- **Copy command** gives a line that updates an `install.ps1` install, also while the companion runs (#5410).
- **Start at login** follows the switch in Windows Settings (#5418).

### By tool

#### Claude Code

- `sync --scope user` writes to every folder in the home config's `claude-config-dirs`, and cleans up a folder that leaves the list (#5386).
- Conversations lists the sessions of every `claude-config-dirs` folder, and resumes, attaches and starts linked chats in the same account (#5379, #5387).
- A waiting mailbox message shows the delivery setup of the receiving session's own account (#5386).
- On Linux, Conversations no longer offers to resume or delete a running session, and `mailbox` commands work inside it (#5409).
- `cloud-handoff` stops at Claude Code's folder trust question with a command to finish, and says what is lost without the GitHub App (#5401, #5402).
