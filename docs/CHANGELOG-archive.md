# Changelog archive

Releases before v0.100.0. Everything from v0.100.0 on lives in [CHANGELOG.md](../CHANGELOG.md). Releases up to v0.72.0 group entries as Added, Changed, Fixed, and Removed.

## v0.99.0 - 2026-11-24

### Highlights

- Copy the terminal command that resumes a Claude Code cloud session from the companion or web Conversations (#3978).
- The companion brings the right Codex terminal forward more often and never offers a resume that competes with a running thread (#3957, #3969, #3981).
- The companion explains its chat menu, permission setup and mailbox actions, and its empty and disabled states say what they mean (#3954, #3984).
- Web Conversations says when cloud chats could not be loaded and keeps the local resume command on shared chats (#3968, #3975).

### General

- The web Conversations page says when cloud chats could not be loaded (#3975).
- Opening a shared chat on claude.ai leaves its local resume command available in the web Conversations view (#3968).

### By tool

#### Codex

- The companion finds a Codex tab after a delayed first prompt and brings a lone candidate forward as a guess (#3957).
- It suggests the terminal for a later Codex chat when that chat is the only live one in the project and one terminal can show it (#3969).
- Opening a thread the Codex background service still holds never offers a resume command that would compete with it (#3981).
- Opening or renaming a Codex chat leaves the old terminal tab alone after its client exits (#3965).
- Codex terminals are found even when the prompt mentions `app-server` (#3966).

#### Companion

- The chat menu and permission setup explain themselves, and mailbox threads show one main action with the rest under More (#3954).
- Closing "Also give claimed files" clears its paths, so a handoff never keeps paths it will not send (#3984).
- A Send button that cannot send looks disabled, and an empty Local or Cloud filter names that place (#3984).
- A slow subagent switch keeps its instructions, and a detached tmux pane offers its attach command (#3967).

#### Claude Code

- The companion and web Conversations copy the `claude --teleport` command that resumes a cloud session (#3978, #3984).

### Site

- The home page links the companion disk images for Apple silicon and Intel Macs and offers the terminal install (#3953, #3956).

## v0.98.0 - 2026-11-23

### Highlights

- Start a task handoff from the companion by picking a receiver, with an optional message and file claims (#3944, #3946).
- Send a task handoff with `mailbox send` and include the source worktree, branch, commit and any saved note (#3944, #3945).
- Clear the Working badge for subagents whose Claude Code teammate was removed (#3947).

## v0.97.0 - 2026-11-23

### Highlights

- **Breaking:** layer names changed and scripts can no longer send text to chats through the local server (#3856, #3930).
- Send questions, reviews and file handoffs between Claude Code and Codex sessions from the companion or from the agents themselves (#3832, #3836).
- Approve or deny a Claude Code or Codex permission request from its companion row (#3906, #3908, #3909, #3911).
- Companion updates verify the signer, show progress and try to restore the earlier app if the new one fails to start (#3850, #3888).
- Open or resume chats on Windows and Linux, and switch to the exact iTerm2, WezTerm, kitty, tmux or Konsole tab (#3221, #3222, #3843).

### General

- **Breaking:** `project-user` is now `local`, `global` is `user` and `global-local` is `user-local`. Update scripts that read layer names (#3856).
- **Breaking:** chat send, terminal resume, delete, stop and cloud rename need the companion or an unlocked tab opened by `view` (#3930, #3938, #3941).
- **Deprecated:** use `--scope user` for `--global`, `new rule --dir` for folder scopes and `doctor --checks` for `doctor --scope` (#3856).
- Send, review and hand off files between sessions, with messages from agents held for you to approve (#3832-#3837, #3872, #3891, #3898, #3915).
- **Apply to my tools** previews the effective hook and MCP commands with credentials masked, and settings saves protect other edits (#3938, #3940).

### By tool

#### Companion

- Updates verify the signer and can restore the earlier app, and the companion requires a matching CLI (#3601, #3850, #3874, #3888, #3938, #3939).
- Open and resume chats on Windows and Linux and bring supported terminal tabs to the front (#3221, #3222, #3843-#3848, #3870, #3900, #3904).
- Set approvals and companion options in the list menu or the web dashboard, and scroll the menu in short windows (#3913, #3916, #3922, #3934, #3935, #3942).
- Both chats in a file claim conflict show under Needs you, and you can release claims for sessions that have gone (#3914, #3919, #3920).
- Rename a chat by clicking its title and see why a row needs you, with known passwords masked in shell commands (#3912, #3917, #3921, #3923, #3924).

#### Claude Code

- With `approvals.companion: true`, answer permission requests from the companion row with **Approve** or **Deny** (#3906, #3908, #3911).
- The companion lists agent teammates with subagents and can switch to their tmux panes (#3905, #3907, #3911).
- Set a hook's `timeout` and `statusMessage` in `x-claude` and sync to apply them (#3906, #3909).

#### Codex

- With `approvals.companion: true`, answer a request from its row within 60 seconds or choose **Answer in terminal** (#3909, #3911).
- Trust the changed approvals hook once in Codex's `/hooks` after `sync --scope user` to keep hook approvals (#3909).
- Set a hook's `timeout` and `statusMessage` in `x-codex` and sync to apply them (#3906, #3909).

#### Kiro

- With approvals in `review`, `sync --scope user` adds the `approve-for-me` preset and keeps your permission rules (#3809).

#### Qwen Code

- With `yolo`, `approvals status` recognizes `auto-edit` and other spellings Qwen Code reads in `tools.approvalMode` (#3861).

#### Pi

- `approvals status` reports that Pi has no local permission prompt (#3862).

### Site

- The companion docs explain where an app opened from Finder looks for Homebrew and npm (#3850).
- The new [Scopes](https://agnostic-ai.org/docs/scopes/) page explains project, local and user settings, and which one wins (#3856).

## v0.96.0 - 2026-11-20

### Highlights

- Set `approvals` to keep prompts, use a tool's reviewer, or let trusted hooks answer routine prompts in five tools on macOS and Linux (#3700).
- The companion lists cached Claude app chats and Cowork tasks with coding sessions, plus cached ChatGPT chats when `sqlite3` is available (#3511).
- On macOS, Ctrl+Alt+V opens the send picker or pastes into the only eligible Claude Code or Codex chat shown in Terminal or Ghostty (#3522, #3550).
- On macOS 13+, `companion install` can download the matching app when the release includes a prebuilt archive (#3516).
- `sync` stops when a locked pack is missing or an output path points into a source folder (#3712, #3740).

The v0.96.0 macOS companion archives were unavailable at publication. `companion install` builds this version locally using Go and Xcode Command Line Tools.

### General

- `import` updates existing single-file skills by name without creating a duplicate after `sync` (#3797).
- Fresh `init --demo` projects pass `lint` and need no spec migration (#3798).
- The web interface explains how to open it when a link from another site is refused (#3799).

#### Approvals

- Set `approvals` modes and tool or folder overrides in home config, with `always-ask` rules for `yolo` and only `ask` allowed in project config (#3700).
- When settings allow, `sync --global` enables `review` for Claude Code, Codex, `cursor-agent`, Devin CLI, CodeBuddy, Vibe, Qoder and Qwen Code (#3700).
- On macOS and Linux, use `sync --global` with the `approvals` built-in and trust its hooks to use `yolo` in Claude Code or Codex (#3700).
- `approvals status` shows how each configured tool handles prompts, and `approvals log` prints the hook's decisions with `--since` and `--json` (#3700, #3808).
- The companion counts prompts approved by the hook, shows known reasons for waits, and sets home approvals to `ask` with **Ask me** (#3700).

#### Approval safeguards

- `approvals ask` stops hook answers. Run `sync --global` to clear reviewer settings it wrote, then switch modes in running sessions (#3700).
- In `yolo`, edits to agent specs, moved agent, hook, MCP or settings folders, and legacy `agnostic.config.yaml` ask for approval (#3700, #3790).
- In `yolo`, a `Read` or `Edit` ask rule with a path covers shell commands, `rtk` matches `Bash` ask rules, and path rules follow links and ignore case (#3808).
- In `yolo`, home-folder sessions, edits to tool, login-agent and home `bin` folders, reads of `.git` or Git config, and links to credential files ask (#3808).
- With `AGNOSTIC_AI_APPROVALS=ask`, Claude Code logs `asked` for each prompt, so the companion shows it at once, not after 10 seconds (#3808).

#### Approvals in the interface

- The chat list shows the approvals mode in use and keeps the **Needs you** count consistent during searches (#3799).
- The companion keeps keyboard focus on toggles and shows expanded approvals inside their chat row (#3799).
- Permission previews show which shared ask or deny rules a personal list leaves out (#3799).
- The web interface suggests a settings file when the defaults file already holds permission rules (#3799).
- `approvals ask` and **Ask me** explain how to change approvals by hand when YAML aliases or merges prevent an edit (#3799).

#### Sync safety

- `sync` stops on an invalid `agnostic.packs.lock` or missing locked packs, keeping their generated files (#3712).
- `sync`, `status` and `validate` reject any `outputs` path that points into `.agnostic-ai/` or another spec folder (#3740).
- `doctor --fix` backs up edits to whole generated files, and both it and `sync` back up edits through links into the project (#3707, #3736).
- `revert --force` keeps files in `.agnostic-ai/` and configured spec folders, and `revert` reports how many files it restores or removes (#3701).
- When tools write different content to one file, `sync` applies the strictest of their `outputs.<target>.collision-policy` settings (#3631).

#### Sync checks and previews

- `sync` refuses to replace a hand-written MCP file if settings would be lost. Use `--backup` when the `.bak` path is free (#3702).
- `sync --plan` previews `.gitignore` and `.worktreeinclude` changes, and `init --dry-run` previews `.gitignore` (#3714).
- `sync --check`, `doctor --fix`, `use` and `upgrade --requires` stop on missing locked packs or an invalid `agnostic.packs.lock` (#3712).
- `sync` spends less time writing output, including Kilo Code projects with many wildcard permissions (#3634).
- `sync` starts fewer Git processes when you run it outside a Git repository (#3694).

#### Import

- `import` keeps tool-specific model choices on their own targets, so another tool no longer gets a model it cannot use (#3703).
- Gemini CLI and Qwen Code keep command names like `git:commit`, while other tools get `git-commit` with a number if needed (#3704).
- `import` and `doctor` flag legacy OpenCode agent and command files or Copilot prompts that can load twice after sync (#3749).
- After `sync`, `import` keeps an unchanged literal such as `$${NAME}` escaped in the MCP spec when the tool writes it as `${NAME}` (#3741).
- `import` says when no specs changed and shows next steps once for multiple sources, with fewer directory scans on large projects (#3619, #3663, #3704).

#### Import details

- `import claude` uses Codex-specific files to detect Codex, so `.agents/` from Goose or OpenHands no longer limits shared imports to Claude (#3749).
- `import codex` puts a shared settings model in the portable `model.codex` field (#3749).
- Re-importing an edited `git-commit` command keeps its `git:commit` spec name and the Gemini CLI or Qwen Code command it feeds (#3704).
- `import` shows project-relative paths for spec folders whose names start with two dots (#3621).

#### Checks and commands

- `doctor` names hand-written instructions or MCP files that block `sync`, and `doctor --fix` stops before writing when it finds one (#3749).
- `validate` rejects duplicate spec names of the same kind in one layer and outputs that differ only by case on case-insensitive disks (#3705, #3733).
- From a subfolder, `status`, `doctor`, `import`, `packs list` and `packs update` name the project root, and `init` refuses to nest a project (#3706).
- With `AGENTS.md` current or user-owned, `sync -t claude` keeps the same `CLAUDE.md` as a full sync (#3714).
- `explain` finds specs by path, `sync` rejects negative `--jobs`, and `sync --watch` prints one startup summary (#3709, #3749).

#### Command output

- `new` warns when no enabled tool reads a spec kind, and `validate` offers `--fix` only for issues it can fix (#3705).
- `validate` notes unused ignore specs without failing, and `packs` rejects unknown subcommands (#3749).
- `migrate` names kept aliases, `memory lint` names the repo's personal store, and shell completion suggests sources after `import` (#3709).
- `packs add` says when it reinstalls a pack, and `packs list` omits `@HEAD` for a local folder (#3709).
- `status`, `sync --watch` and the web editor handle project folders whose names start with two dots (#3676).

#### Diagnostics

- `explain --context` and `explain --file` run faster in projects with many rules (#3663).
- `doctor` skips Codex hook trust checks when the project has no Codex hooks file (#3707).
- The first sync tells you where tools read rules and skills even when they have no dedicated folder (#3709).

#### Hooks and built-ins

- `hook run` follows Claude Code 2.1.328 for `Bash(...)` matching for quotes, substitutions and wrappers such as `timeout` (#3681, #3698, #3742).
- Enable `cloud-handoff` to push work to a branch and continue it with the signed-in Claude Code or Codex CLI (#3666).
- Automatic Claude Code cloud launch uses `script`, while starting a Codex cloud task requires an environment ID (#3666).
- Built-in session skills point to `cloud-handoff`, which stops if it cannot commit or push your work (#3690, #3692).

#### Web interface

- On the Conversations page, working Claude Code subagents open their parent chat and working Codex subagents open their own thread (#3667).
- Copying a hook between project and global setups brings its shared scripts, and **Add hook** skips tools missing the chosen stage (#3719).
- The web interface blocks detected credentials in new hooks, and pages from `agnostic-ai serve` reject other sites in `?source=` (#3710).
- **Undo last change** groups review notes, and the sidebar shows **Setup health** errors and warnings separately (#3728).
- **Collapse all** on Lifecycle hides the stages without hooks again (#3529).

#### Web editing and API

- The web editor keeps existing permission rules on separate lines when the list stays nonempty and shows hooks with an `=` in the Windows command (#3719).
- `/api/switch` rejects unknown fields, `/api/global/create` requires `git`, and applying edits requires the preview value (#3728).
- The web editor points to the right YAML error line when a list or map is left open (#3730).
- Turn on the `cloud-handoff` built-in from the web interface and see its skill on the Context page (#3691).
- The conversations API lists `chatgpt` among the accepted tools when a request names an unknown tool (#3622).

#### Companion app

- Companion downloads check the checksum and verify build provenance with supported, signed-in `gh` when verification is enabled (#3516, #3520).
- On macOS, the disk image app comes with the CLI and can update itself, and the installed companion uses its own permissions (#3516, #3601).
- `companion install` stops on macOS before 13, `companion uninstall` removes unrunnable builds, and `upgrade` names lagging install sources (#3591).
- The companion restarts `serve` after three list timeouts if its health check fails or a scan has run for two minutes (#3591, #3601).
- For experimental builds, `companion uninstall` clears Windows login and web data, and `companion stop` reports missing Linux D-Bus (#3221, #3222).

#### Companion installation and updates

- On macOS, **Install command line tool** links the disk image app's bundled CLI when you have no existing install (#3611).
- On Apple silicon, `companion install` picks the native download even when the CLI runs under Rosetta (#3594).
- Canceling `companion install` clears its temporary build folder and leaves an existing app alone before replacement starts (#3594).
- `upgrade` refreshes a companion built for an older release even if the CLI is already current (#3594).
- `companion update-app` explains its restart and version rules, and it and `companion install-command` show usage examples (#3716).

#### Chat list

- Unread replies in cached Claude chats, Cowork tasks and ChatGPT chats appear under **Needs you**, with `sqlite3` required for ChatGPT (#3511).
- Rename Claude Code, local Codex and Cursor chats in their own tools, plus ChatGPT chats with a ChatGPT sign-in in Codex (#3512).
- Expand a chat to see working Claude Code and Codex subagents, with each Claude Code subagent's latest available message (#3518, #3667).
- **Needs you** puts permission requests first and shows details when available, and the circle shows a lock when a chat is blocked (#3526, #3533).
- On macOS and Linux, terminal chats from Claude Code, Codex and `cursor-agent` move to **Archived** once known closed, even unread (#3527, #3596).

#### Chat menu

- The companion chat menu lets you mark a chat complete, undo completion, or hide an archived chat (#3800, #3804).
- **Stop chat…** in the macOS companion asks before ending a live Claude Code terminal session and keeps its transcript (#3805, #3806).
- The companion and web dashboard flag forgotten Claude Code background shells and let you choose one to stop (#3792).
- The list marks a chat that waits for your permission, an answer or a forgotten shell with the circle's lock, apart from unread replies (#3807).

#### Chat history and actions

- Codex, Cursor editor and Cowork archives show under **Archived**, along with Claude app chats the running server saw leave the sidebar (#3524).
- You can delete an eligible closed Claude Code chat without reading its last reply first (#3596).
- Claude chats and Cowork tasks open in the Claude app, and ChatGPT chats open on chatgpt.com (#3511).
- A Claude Code subagent row opens its parent chat and names the subagent, while a Codex row opens its own thread (#3667).
- After you mark, rename or delete a chat, the companion waits for the updated list before the action finishes (#3603).

#### Companion fixes

- Companion search shows recent matches first, skips refreshes while closed, and limits pasted queries to 200 characters (#3606, #3607, #3708).
- Enter on a focused companion button only runs that button, and shortcut setup rejects common shortcuts such as Cmd+C (#3708).
- **Mark all complete** skips chats that changed in the latest list, and screen readers announce the selected chat (#3591).
- A closed Claude Code Remote Control session and its cloud copy stay under **Shared** while the running server still links them (#3541).
- On macOS, dragging keeps the companion list open, resizing keeps its side, and the circle shows its whole shadow (#3513, #3597).

#### Companion reliability

- The companion starts with defaults after invalid JSON in `companion.json` and suggests an update when an older CLI cannot start its server (#3591).
- A failed shortcut change keeps the old keys, and the companion can start before macOS detects a screen (#3593).
- Companion error notices have a red border and are announced by screen readers (#3531).
- The companion list skips named pipes in Claude Code transcripts, live session files and background job files (#3601).
- Working chats and subagents have animated markers that keep moving smoothly when the list redraws (#3513, #3544).

#### Saved chat marks

- Deleted Claude Code, Codex and `cursor-agent` chats lose saved marks once full reads have missed them regularly for at least 30 days (#3540).

#### Sending copied text

- On macOS, Ctrl+Alt+V opens the picker or pastes into the only eligible chat shown, while Cmd+Shift+V in the list opens the picker (#3522, #3550).
- On macOS, the picker fills eligible live Claude Code or idle Codex inputs in Terminal or Ghostty and leaves Enter to you (#3521).
- On macOS, copied web text can paste as Markdown when HTML adds structure, matches the copied words, and fits within the send limit (#3517).
- The send picker hides archived chats, explains what Enter does, and sends copied text to the parent chat when you click a subagent (#3550, #3591).
- If a send loses its connection or times out after 60 seconds, the companion tells you to check the chat before sending again (#3591).

#### Send fallback and permissions

- Pasting into Terminal needs macOS Accessibility access, and copied plain text ending in whitespace stays for manual paste (#3517, #3525).
- The companion tries to open other chats for manual paste and asks you to resume an ended terminal chat first (#3517).
- The companion warns when it cannot read the clipboard, and Enter waits for a picker search to finish before it can send (#3550).

#### Opening chats

- On macOS, `claude --bg` rows use `claude attach` in Terminal or Ghostty, with a copyable command when available (#3515).
- With a recent list, running terminal or cloud chats can open during a refresh, and the panel stays hidden on success or after 60 seconds (#3530, #3548).
- Concurrent clicks share one chat open, and late failures show why, with a resume command when available (#3537, #3685).
- Closed terminal chats offer **Resume in Terminal** or **Resume in Ghostty**, and a detached `tmux` chat can offer a command to run after it ends (#3527).
- When the companion cannot reach `agnostic-ai`, it says so in plain words instead of a Go error (#3530).

### By tool

#### Goose

- **Removed:** Goose review output after Goose 1.60 dropped `goose review`, with the old root `.agents/REVIEW.md` still importable (#3403).

#### Mistral Vibe

- `sync` and `sync --global` write Vibe 3.1.3 `pre_llm` and `post_llm` hooks and keep `x-vibe.strict` when set (#3766).
- `lint` accepts `matcher` on Vibe tool, agent and session hooks (#3558).
- Vibe skill descriptions can use up to 1,024 Unicode characters, counted as code points (#3570).

#### Copilot

- `import copilot` reads `.github/prompts/*.prompt.md` as commands when no matching spec exists (#3702).
- `import copilot` keeps the first copy of a project skill from `.github/skills`, `.agents/skills` or `.claude/skills`, in CLI order (#3557).
- For Copilot CLI agents, `sync` points to `x-copilot.reasoningEffort` when portable `effort` cannot set it (#3563).

#### OpenCode

- `import opencode` reads project files in `.opencode/agent/` and `.opencode/command/` and keeps MCP servers' explicit `enabled: true` on sync (#3702).
- For the same scope, `import opencode` keeps the first copy from `.opencode/skills`, `.agents/skills` or `.claude/skills`, in that order (#3567).

#### Codex

- For Codex, `sync --global` points `commandWindows` at the copied script when its path starts with `$CLAUDE_PROJECT_DIR/.agnostic-ai/scripts/` (#3749).
- `import codex` uses a free full-folder name for a hand-written nested rule if the short name belongs to another folder, and names skipped files (#3704).

#### Factory

- A Factory hook matcher of exactly `Bash`, `Write` or `WebFetch` no longer gets a false note that it does nothing (#3571).
- For Factory, `hook run` explains its Windows and shell limits and says it uses the project root (#3573, #3592).

#### Kiro

- Project import and sync keep remote MCP `oauth.mode` for Kiro IDE 1.4.236+ and CLI 3.5.0+ V3 sessions (#3767).
- `validate` and `sync` accept `PermissionRequest` command hooks for V3 sessions in Kiro CLI 3.4.0 and later (#3554).
- With the `approvals` built-in, `sync --global` adds a `yolo` hook for routine prompts in Kiro CLI 3.4.0+ V3 sessions (#3700, #3788).

#### OpenHands

- `sync` writes OpenHands path rules as flat Markdown files in its skills folder, keeping their triggers and avoiding Codex skill warnings (#3768).
- `import openhands` keeps a generated path rule and a same-named skill as separate specs (#3768).

#### Cursor

- `import cursor` reads `.cursor/mcp.json` and `.cursorrules`, and `doctor` reports hand-written files without matching specs (#3702).

#### Windsurf / Devin Desktop

- With Devin enabled and default rule paths, `import windsurf` prints a cleanup notice for hand-written `.windsurf/rules/` files (#3704).

#### Qwen Code

- Project and user settings round-trip supported `effort` values through `model.reasoningEffort` in Qwen Code 0.28.0 and later (#3556).
- In `yolo`, `sync --global` adds a hook for safe shell, read, edit and write calls. Set `tools.approvalMode` to `default` or `auto_edit` (#3700, #3789).
- A `permissions.ask` rule or a `.env` or `env` block that moves the hook's policy turns the Qwen Code hook off; `approvals status` says so (#3700, #3808).

#### Junie

- A Junie agent name may start with a digit, such as `7review` (#3555).

#### Qoder

- Project and user import and sync keep a Qoder MCP server's explicit `protocolVersion` (#3769).
- In `yolo`, `sync --global` adds a Qoder hook for safe `Bash`, `Read`, `Edit` and `Write` calls in `default` and `accept_edits` mode (#3700, #3791).
- A `permissions.ask` rule in Qoder user or project settings turns its hook off, and `approvals status` says so (#3700, #3791).

#### Kilo Code

- `sync` drops invalid MCP timeouts from Kilo Code's project config so Kilo uses its default and still loads the servers (#3765).

#### Cline

- `sync` warns when a hook in `.clinerules/hooks` uses `TaskResume`, `TaskError` or `SessionShutdown`, which Cline for VS Code skips (#3723, #3749).

#### Trae

- `hook run` marks successful Trae hook output as model context on supported events, including plain text at session start or prompt submission (#3569).

#### Grok Build

- Project and user import and sync keep `x-grok.headers_helper` for dynamic MCP headers in Grok Build 1.0.88 and later (#3568).

### Site

- The docs lead with common tasks and move long tables to reference pages, and the home page is shorter on desktop and phones (#3552).
- New guides explain approvals modes and how to hand off work to Claude Code or Codex in the cloud (#3689, #3700).
- Authority notes and the tool comparison table link directly to reference sections for settings and opt-ins (#3553).

#### Target guides

- Guides cover Claude MCP hooks, Kiro Memories, OpenCode V1 and skill names, Crush prompts and Junie ACP versions (#3770, #3771, #3772, #3773, #3774, #3775).
- Guides clarify Goose hook data, Auggie 1.x memory, Cline VS Code hook replies and Factory hook output and launchers (#3572, #3573, #3574, #3577, #3578).
- Guides explain Kiro OAuth scopes, protected paths, Devin ignores, OpenCode V2 Claude flags and Junie ACP support (#3559, #3560, #3561, #3575, #3576).
- The Grok and Augment guides link to vendor documentation for `StopCancelled` and terminal shell rule matching (#3745, #3746).

## v0.95.0 - 2026-11-15

### Highlights

- `import` keeps native settings under `x-<target>` for seven tools, so `sync` no longer drops them (#3380, #3390, #3391, #3393, #3394, #3395, #3479).
- `import kiro` reads `.json` agent profiles and agents in subfolders of `.kiro/agents/`, which it used to skip (#3462).
- `hook run` reads Factory 1.11 and Crush 0.101 replies the way those tools do, and sets Crush's `CLAUDE_PROJECT_DIR` (#3477, #3478, #3489).
- Re-importing an agent with a per-target `effort` or `model` map changes only the imported tool's value (#3466, #3470).
- A chat closed in its terminal moves to Archived as soon as you have seen its last reply, and the companion offers a smaller circle (#3447, #3457).

### General

- Re-importing an agent whose `effort` or `model` is a map per target changes only that tool's entry and keeps the others (#3466, #3470).
- A Claude Code, Codex or `cursor-agent` chat closed in its terminal moves to Archived once you have seen its last reply, not a day later (#3457).
- Both companion menus offer Small companion, a 40px circle in a smaller window instead of the 60px one (#3447).
- Agent-as-skill output uses neutral inline instructions, and import still recognizes agent skills generated before (#3436).
- Target audits can run in an isolated worktree, save each result in one checked write, and keep idle reviewers busy (#3369, #3370, #3371, #3372).

### By tool

#### OpenHands

- Agent import keeps native tools, permissions, color, hooks, MCP servers and run settings, including MCP deletions (#3380, #3408, #3443).
- Agent MCP import refuses literal credentials and keeps environment references (#3450).
- Fresh hook imports keep each command's timeout, async mode and order through sync (#3496).
- `hook run` reports added context from SDK 1.62.0 `SessionStart` replies that hold `additionalContext` (#3382).
- Folder skill import keeps native keyword triggers through sync (#3381).

#### OpenCode

- `import opencode` keeps MCP keys such as `oauth: false` and `{env:NAME}` OAuth secrets under `x-opencode`; literal secrets are refused (#3479, #3493).
- The web editor keeps `oauth: false` under `x-opencode` when it adds an MCP server, so sync keeps OAuth off (#3491).
- `import opencode` keeps a command's native `subagent` flag, including `false`, so `sync` no longer drops it (#3383).
- `explain` reports the permission keys `sync` writes for an agent's `tools`, and reads an `x-opencode.permission` override (#3407, #3425).

#### Factory

- `hook run` reads Factory 1.11 replies: `ask` allows, top-level `decision: "block"` denies, and JSON applies on any exit but 2 (#3477).
- Hooks write `onFailure: "block"` from `failClosed` and `preserveRiskLevel` from `x-factory`, and import reads both back (#3476).
- `import factory` keeps each hook command's own timeout and the command order through sync (#3490, #3492).
- `import factory` keeps a group's `commandRegex` as `x-factory.commandRegex`, and `sync` writes it back on that group (#3397).

#### Antigravity

- `import antigravity` keeps an agent's `tools`, `mcpServers`, `skills` and other native keys under `x-antigravity`; inline credentials are left out (#3393).
- `hook run --target antigravity` adds `lastUserInput`, `hookEventName`, `cwd` and `toolCall.id` to the payload (#3453).
- `hook run` reads a successful Stop reply of `{}` as `allow`, matching the released backend (#3402).
- `sync` keeps the `flash_lite` model tier in Antigravity plugin agents (#3429).

#### Copilot

- `import copilot` keeps an agent's `tools: []` and moves `user-invocable`, `disable-model-invocation` and `hooks` under `x-copilot` (#3391).
- `sync` and global import keep Copilot-only MCP keys, such as `oauthClientId`, `cwd` and `oidc`, out of `.vscode/mcp.json` (#3430, #3442).
- `import copilot` reads a hook's `timeout` alias and prefers an explicit `bash` entry over `command` (#3392).

#### Crush

- `hook run` reads Crush 0.101 replies: `decision: "block"` blocks, `continue: false` halts, and JSON applies on any exit but 2 and 49 (#3478).
- `hook run --target crush` sets `CLAUDE_PROJECT_DIR` to the project root, matching Crush 0.101.0 (#3489).
- `lint` no longer tells you to drop the matcher from a `PermissionResult` hook, since Crush filters it by tool name (#3385).

#### Goose

- `sync --global` writes hooks to the user plugin `~/.agents/plugins/agnostic-ai-global/`, which Goose loads for every project (#3389).
- `import goose` skips plugins in `disabledPlugins`, so `sync` no longer turns their hooks and skills on (#3398).
- `import goose` keeps each hook's own `timeout` and `on_failure`, and warns about a `$PLUGIN_ROOT` command (#3399).

#### Kiro

- `import kiro` reads `.json` agent profiles and agents in subfolders, and notes the original to remove after sync (#3454, #3462).
- `import kiro` keeps an agent's `excludedTools`, `resources`, `permissions`, `hooks` and other native keys under `x-kiro` (#3394).
- `lint` no longer warns (LINT005) about a `matcher` on the `PostFileCreate`, `PostFileSave` and `PostFileDelete` events (#3455).

#### Mistral Vibe

- A portable `Grep` tool maps to Vibe's native `grep`, so a `Grep`-only agent no longer fails `sync` (#3379).
- `import vibe` keeps native skill `allowed-tools` under `x-vibe`, so names such as `read_file` no longer block sync or lint (#3434).
- `explain` reports a Vibe agent's `x-vibe.enabled_tools` override instead of the portable mapping it replaces (#3407).

#### Augment

- An agent's `effort` becomes the Auggie 1.x `thinking` key, and `import augment` reads `.augment/agents/` back into `effort` (#3451).
- `import augment` reads `.augment/settings.json` with comments and trailing commas, as Auggie does (#3384).
- The Augment guide and the agent `tools` sync note name both the 0.x and 1.x tool names (#3387).

#### Codex

- `hook run` uses Codex's 1s default and 3s maximum for `SessionEnd` and `Interrupt` (#3432).
- `hook run` treats Codex `SessionEnd` handlers as synchronous, even with `async: true` (#3433).

#### Amp

- The note for a portable `model` and the target page point to Amp's model selector, which replaced the Dial (#3386).
- The target page says a shared orb snapshot keeps only the `PATH` additions setup makes to shell profiles (#3444).

#### Windsurf / Devin Desktop

- `import windsurf` keeps nested rules' native globs and placement, so `sync` no longer adds a wider root rule (#3396).
- `import windsurf` keeps an agent's native `max-nesting` under `x-windsurf`, so `sync` no longer drops it (#3395).

#### Zed

- `import zed` keeps `enabled: false` and moves `timeout`, `oauth` and `remote` under `x-zed`; an `oauth` client secret is left out (#3390).
- The target page says a `WorktreeCreate` task runs only in a trusted project; Zed skips it in restricted mode (#3485).

#### Qwen Code

- `readonly: true` writes `disallowedTools: [write_file, edit, notebook_edit]` instead of a sync note, and import reads it back (#3452).

#### CodeBuddy Code

- Sub-agents can restrict tools to one MCP server with `mcp__docs` or `mcp__docs__*` on CodeBuddy 2.181.0 or later (#3486).

#### Cline

- `sync` and `doctor` warn when a global skill, including one in `~/.agents/skills`, hides a project skill of the same name (#3400, #3424).

#### Pi

- `sync --global` and `import --global pi` keep MCP `auth.provider` without turning it on in project files (#3431).

#### Grok

- `import grok` keeps a `{{session_id}}` template in an MCP header or env value, which Grok fills in, instead of a variable (#3480).

#### Trae

- Fresh hook imports keep each command's timeout and order through sync, with the group's loop limit (#3496).

#### Kilo

- The agent `effort` note points to `x-kilo.variant`, and setting that override hides the note (#3484).

#### Jules

- The target page says Jules is read-only since November 12, 2026, and drops the step that needs a new Jules task (#3388).

#### Continue

- The `assistants-dir` note says Continue loads it as a local profile at `.continue/assistants`, `agents` or `configs` (#3401).

### Site

- The Factory guide shows how to adopt a changed native hook order through a clean import and a reviewed spec swap (#3499).
- Junie lists `WebFetch` as supported, and Zed's guidance describes automatic worktree tasks (#3435, #3437).

## v0.94.0 - 2026-11-12

### Highlights

- **Breaking:** `validate` fails a hook scoped with `targets:` to a tool that does not know its event; `sync` used to drop it silently (#3354).
- `sync` no longer loses a target's rules because of `outputs.<target>.rules-file`, and stops with AAI-102 where it would (#3301, #3318, #3343).
- Delete an archived Claude Code chat for good from the companion, including one that went quiet on its own (#3289, #3294).
- `agnostic-ai conversations start` opens a linked conversation in a new terminal tab, from inside Claude Code, Codex or `cursor-agent` (#3304, #3312, #3342).
- The companion and the web interface show the agent's latest reply or question under each chat's title (#3296, #3333, #3349).

### General

#### Settings and hooks

- **Breaking:** `validate` fails a hook scoped with `targets:` to a tool without its event. Use that tool's event name or an `x-<target>` event (#3354).
- The new `wrap-up` built-in adds a skill that ends a session with what changed, what is still open and a note to share; `handoff` points to it (#3293).
- A model tier takes an optional `description` of when to use it; `sync` and `sync --global` list the described tiers in each tool's instructions file (#3291).
- `memory import --skip <file>` and `--skip-rest` decline facts you do not want, and LINT043 stops counting them (#3235).
- The web interface's Built-ins tab says what each built-in does when on, and links RTK and Caveman to their pages (#3261).

#### The rules-file setting

- `sync` ignores `outputs.<target>.rules-file` on a target that writes no merged rules file, such as Cline or Kiro, and `lint` warns with LINT062 (#3301).
- `sync` stops with AAI-102, which `validate` reports, when a `rules-file` would lose another target's rules; point it elsewhere (#3318).
- When the other tool's file already has the rules, as with Amp, `sync` keeps it; `lint` warns with LINT063 (#3318, #3343).
- A `rules-file` of `./AGENTS.md` beside Amp no longer saves a `.bak` each sync; a project stuck on `AGENTS.md` heals on the next `sync` (#3337, #3345).
- Cursor and Windsurf load each always-on rule once, from `AGENTS.md`; Trae opts in with `rules-mode: entry-point`, and LINT061 flags an ignored value (#3243).

#### Sync safety

- `sync` and `status` stop with AAI-102 when a file output sits on a `.bak` that sync saved, ignoring letter case (#3345, #3359).
- `sync`, `status` and `validate` stop with AAI-102 when two outputs differ only in letter case, such as `agents.md` and `AGENTS.md` (#3359).
- `sync`, `doctor --fix` and `revert` stop on a `.sync-state` from a newer agnostic-ai; upgrade every copy that syncs a project (#3345).
- `revert` takes the project lock, and `revert --force` no longer deletes a shared rules-file it just restored (#3359).

#### Companion menus and app

- Both companion menus offer Animate, Dim when idle, Start at login, the shortcut, Hide and Quit (#3237, #3246, #3303, #3317).
- Rename a chat from the pencil button on its row or with F2, not only from the right-click menu (#3368).
- Hide takes the companion off the screen until the shortcut or a waiting chat brings it back, and names `agnostic-ai companion` while the shortcut does not work; Quit asks first and offers Hide (#3306, #3351, #3356, #3366).
- `upgrade` also updates an installed companion and restarts it if it was running (#3247).
- On macOS, `companion install` makes an app with the agnostic-ai icon that still starts at login (#3238).

#### Chat list

- Mark a chat as read from its right-click menu; **Mark all as read** on Needs you clears every unread or waiting chat, of any age (#3270, #3305, #3341).
- The companion's buttons read "Mark complete" and "Mark all complete", and a chat marked complete shows a green tick for a moment (#3273).
- Rows no longer repeat their group as "New reply" or "Working", and same-named folders such as `shop/api` and `billing/api` are told apart (#3305, #3269).
- A silent local Codex chat shows "No activity for 7m", not "Waiting for you", and the API sets `quietSince` (#3267).
- The companion and the web interface show a Claude Code session with Remote Control on as one row, marked Shared, instead of a local row and a Cloud row. A click opens it here; Open on claude.ai opens its web page (#3363).

#### Chat names, replies and states

- Rename a chat from the companion's right-click menu; the web interface and a running chat's Terminal or Ghostty tab show the new name (#3236, #3258).
- Chat titles show what you typed, without the tags tools add, and skip a background task's report as a first prompt (#3241, #3335, #3339, #3352).
- Local Claude Code, Codex and Cursor chats show the agent's question or last message as a reply line, held in the API's `reply` field (#3296, #3333, #3349).
- An archived or hidden chat that starts working again moves back to Working (#3239).

#### Opening and resuming chats

- A running session opens in its Terminal or Ghostty tab; an ended session resumes in a new tab (#3242, #3249).
- When the companion cannot open a chat, the reason stays until you dismiss it, and a chat that could not resume offers **Copy resume command** (#3271).
- No resume command is offered for a chat that still runs, since it would start a second copy (#3271, #3276).

#### Linked conversations

- `agnostic-ai conversations start`, run inside Claude Code or Codex, opens a chat in a new tab of the same folder, with a brief as its first prompt (#3304).
- The new chat shows indented under the one it came from in the web interface and the companion, and its row has a `parent` in the API (#3304, #3312).
- The new `side-conversation` built-in adds a skill that tells the agent when to start one and how to write the brief (#3304).

#### Deleting archived chats

- Delete an archived Claude Code chat for good from the companion's right-click menu, with its transcripts, tool output and backups (#3289).
- A Claude Code chat that went quiet on its own under Archived can be deleted too, unless it was written to since you last looked (#3294).
- Other tools say why their chats cannot be deleted; close a Codex thread before running `codex delete <id>` (#3289, #3292).

#### Security

- A folder or program path with control characters can no longer type a command into a terminal tab; start and resume refuse it (#3304).
- Builds use Go 1.27.4 to fix the `net/http` vulnerability [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859) (#3244).

### By tool

#### Augment

- `hook run` expands `${VAR}` and `${VAR:-default}` in a hook's command and `args` as Auggie 1.x does, so a default that blocks now reports block (#3358).
- `hook run` builds `PromptSubmit`, `Stop`, `SessionEnd` and `Notification` payloads without `--payload`, and reads a background block as allow (#3338, #3350).
- `hook run --bash` and `--edit` send Auggie 1.x tool names (`bash`, `edit`, `write`), and the next `sync` rewrites portable hook matchers to fit (#3353).
- `sync` writes hooks with `args` and `PromptSubmit` or `Notification` events, and skips one on an event Auggie never fires, with a note (#3281, #3314, #3354).
- Settings `permissions.ask` writes `ask-user` rules, and `model` and `effort` set Auggie's defaults; `import` reads them (#3280, #3282).

#### Cursor

- `cursor-agent` chats are listed with their folder even without an editor chat index; a running one shows as open and opens its terminal (#3279, #3342).
- `conversations start` works from Cursor's terminal agent, and `--tool cursor` starts a `cursor-agent` chat; Cursor editor chats are refused (#3342).
- Cursor chats show what you typed as the title and the right prompt and reply, and a chat written twice in one second is reread (#3241, #3349, #3357).
- A `cursor-agent` chat whose folder is unknown offers no resume command, since `cursor-agent` resumes a chat only from its own folder (#3349).

#### Qwen Code

- A command hook `timeout` of 1000 seconds or more is written in milliseconds; `timeout: 1200` gave a 1.2 second limit (#3316).
- `lint` no longer raises LINT005 for a `matcher` on a `FileChanged` hook, which names the files to watch (#3277).

#### Copilot

- Project and global settings accept the effort values `none`, `minimal` and `max`; per-agent effort keeps `low`, `medium`, `high` and `xhigh` (#3315).

### Site

- `serve`, the local API, `companion`, `doctor`, `import`, and the `sync` and `gitignore` settings have their own reference pages; old links redirect.
- The companion page says Windows and Linux are not supported and links the issues.
- The Augment guide calls Auggie 1.x stable from 1.2.0, not a prerelease (#3313).
- The Qwen page says a `FileChanged` hook can also replace or clear the paths registered through `watchPaths` (#3278).

## v0.93.0 - 2026-11-10

### Highlights

- The desktop companion shows chats that need you and opens them where they live (#3213).
- Conversations can list Claude Code and Codex cloud sessions and search your full local history (#3213).
- Mistral Vibe sync supports all seven native hook events from Vibe 3.1.1 (#3219).

### General

- `agnostic-ai companion` adds a floating chat list with unread counts, archive actions and a shortcut (#3213).
- `companion stop` ends the companion, `companion uninstall` removes it, and `companion install` restarts one that runs (#3223).
- `serve --global --cloud-sessions` lists Claude Code and Codex cloud chats using your existing sign-ins (#3213).
- Conversations searches all local chats, shows new replies and archives, and refreshes faster (#3213).
- Automatic upgrades use the new CLI to update `requires` and report stopped steps, starting with this release (#3196, #3198).
- A new grid logo appears across the site, web interface, playground, READMEs and editor extensions (#3212).

### By tool

#### Claude Code

- Handoff hooks call generated scripts, keeping completion messages short after compaction (#3205).
- `lint` and `explain --context` exclude manual-only skill descriptions from Claude's startup word count (#3199).

#### Mistral Vibe

- Project and global sync support all seven Vibe 3.1.1 hook events and reject strict mode where Vibe does not support it (#3217, #3219).

#### Windsurf / Devin Desktop

- MCP sync keeps `disabledTools` on every server and `oauthScopes` on remote servers (#3210).

#### Grok

- An ignored-rule error names the ignore file and pattern and explains how to remove Grok from the targets (#3198).

### Site

- Guides use shorter explanations, current examples and model aliases, and name the `ui` command (#3200, #3195).
- The Amp guides explain that setup repeats on snapshot refresh and has a shared 20-minute limit (#3208, #3209).
- The Windsurf guide separates Devin Local's lazy rule discovery from legacy Cascade (#3219).

## v0.92.0 - 2026-11-08

### Highlights

- **Breaking:** Sync stops on an MCP `roots` item that is not a `{uri, name}` mapping, and Pi MCP `timeout` is now milliseconds (#3016, #3002).
- The web interface takes the Mineral look, with a rail that names each page over its live counts and a phone top bar (#3120, #3121).
- The web interface opens on **Conversations**, with recent Claude Code, Codex and Cursor chats that reopen where they live (#3109).
- **Setup health** lists gaps with fix prompts, rechecks everything, and copies one prompt for ticked findings (#3070, #3071, #3127).
- `sync --dry-run`, `--plan` and `--check` now match what a real sync does, with `--diff` support for project and global sync (#2991, #2996, #3000).

### General

#### Sync and configuration

- **Breaking:** Sync stops on an MCP `roots` item without a `uri` mapping; `lint` (LINT060) flags it. Write `- uri: file:///path` (#3016).
- `sync --dry-run` and `--plan` accept `--diff`, also with `--global`, and `sync --global --plan --check` fails on drift (#2991, #2996, #2986).
- Sync previews name the files `--allow-empty-targets` removes and show a settings file that keeps your keys as an update (#2995, #3000, #3142).
- Sync notes when a target drops an agent's `hooks` or `permissionMode`, and `sync --global` notes dropped fields such as `maxTurns` (#3052, #3073).
- Built-in memory hooks write a shorter command, and `agnostic-ai project` finds the project and its pinned version (#3173).

#### Checks and reports

- `lint` warns (LINT059) when an MCP `timeout` under 1000 reaches Crush, Pi or Junie, because it most likely holds seconds (#3008).
- `graph` and `hook run` accept `--json`, the same as `--format json`; `--json` with a different `--format` fails (#2993).
- `hook run` rejects a `--payload` file that is not a JSON object, and `--format json` still prints its result when a target cannot be set up (#2994).
- `doctor` describes shared settings updates as removing unchanged managed keys and keeping yours, with JSON action `stale` (#3009).
- Previews withhold prose that labels a credential with a value, such as a `password:` line or a `token` table cell (#3062).

#### Commands and install

- `agnostic-ai --help` ends with "Made by Chemaclass", `--version` only in a terminal; the web tooltip and console greeting say "by Chemaclass" (#3185, #3186).
- Check, warning and cross marks print no color codes when `TERM=dumb` (#3190).
- The install scripts retry the latest release lookup twice when GitHub times out or answers 429 or a server error (#3188).

#### Web interface

- **Removed:** Context drops **Bytes**, **Show the largest source**, **Copy all prompts** and **Next** steps; Conversations drops **Not found** (#3180, #3181).
- The web interface takes the Mineral look: bone paper, a slate rail, Fraunces headings and ink pill buttons, also in search and the inspector (#3120, #3132).
- The rail names each page over its live counts, lists **Setup health** first, and says "Update needed" only for a newer required version (#3120, #3034, #3167).
- Phones get a top bar with the finding count, Search and **Menu** over one row of page links; search and the inspector open full screen (#3120).
- Each page opens with a short verdict and a facts line ending in **Tool support** and **Docs**; findings are cards (#3120, #3121, #3143, #3177).

#### Web interface details

- Labels use plain words, such as **Preferences**; Project or Global and Local replace Shared and Personal, and API values stay the same (#3033, #3123).
- Dropdowns open as a panel in every browser, and row actions such as **Open** show on hover or focus, behind a ⋯ menu on phones (#3168, #3170, #3177).
- **Open global settings** and **Open project** sit at the foot of the rail, with links to the agnostic-ai and project repositories (#3035, #3111).
- Following a link to an entry you already opened scrolls to it and focuses it again (#3076, #3080).
- `/api/health` adds `version`, `requires`, `requiresMet`; the overview adds `repository`, `health.gaps` and `health.improvements` (#2974, #3034, #3070, #3111).

#### Conversations

- The web interface opens on **Conversations**: recent Claude Code, Codex and Cursor chats, open ones first, each reopened where it lives (#3109, #3120, #3121).
- The list shows at once when you return and refreshes in the background, three times faster (#3166).
- Rows are calmer: one meta line, a one-line last prompt, a status chip only while the agent works or waits, and **Open in Terminal** on hover (#3163, #3181).
- It lists Codex and Cursor chats on Windows, handles a symlinked `~/.codex`, and withholds a prompt with `curl -u user:password` (#3119, #3133).
- Opening a Codex thread that a running `codex` holds switches to its terminal; an editor chat brings forward its workspace window (#3134, #3147).

#### Setup health

- **Setup health** opens with one sentence; errors list under **Fix first** and the rest under **Worth a look** (#3120, #3183).
- **Recheck** runs the checks for every section and says how many findings remain (#3071, #3086).
- It shows **7 of 9 improvements applied** and lists unused features your tools support under **You could add** (#3079, #3070, #3087, #3088).
- Tick findings and suggestions, then **Copy prompt** at the foot copies one prompt; **Copy all fixes** shows for two or more (#3127, #3032, #3160, #3183).
- In a project it includes `lint --global` findings labelled **global**; `view --json` marks them `"layer": "global"` (#3069, #3081).

#### Context and Lifecycle

- **Context** says how many words agents read at session start, with a budget bar and tables of what loads at start and on demand (#3120, #3121, #3128, #3180).
- **Show content** on a Context row shows the file's frontmatter as chips, and Context size no longer scrolls sideways on a phone (#3025, #3059, #3063, #3110).
- **Lifecycle** shows a timeline of stages that have hooks, with **Show all stages** for the rest, and a turned-off hook as off (#3120, #3145, #3154, #3179).
- Each hook says what it does and where it comes from; a built-in shows only its agnostic-ai call (#3038, #3062, #3065, #3172, #3179).

#### Tools, Settings and Authority

- **Authority** shows every allow, ask and block rule in one table, blocked first, with Edit and Remove on each row (#3120, #3151, #3182).
- **Tools** shows each server found in your tools as one row with a button that makes it a spec, and turned-off servers as off (#3120, #3146, #3148, #3178).
- **Settings** shows each built-in as a name, one line and a switch, and previews changes as a diff card (#3120, #3121, #3156, #3178).

#### Editing in the web interface

- **Add hook** on Lifecycle previews and writes a new hook spec, then asks you to run `agnostic-ai sync` (#3037, #3061).
- **Copy to global** (**Copy to project** in global view) moves a spec across levels; **Replace it** overwrites (#3027, #3090).
- **View and edit** (Project or Local) shows once, beside the filter, on **Authority** and **Settings** (#3121, #3162).
- Authority edits protected paths and, globally, the default permission mode; **Reset to project paths** clears a local `protected: null` (#3039, #3072, #3084).

### By tool

#### Kiro

- `import kiro` keeps an agent's inline `mcpServers`: ones in `.kiro/settings/mcp.json` become spec names, others move to `x-kiro.mcpServers` (#3051, #3075).
- `import kiro` replaces literal credentials with `${NAME}` references and leaves out a server whose `oauth` holds a credential, with a note (#3067, #3074).
- Agent files write an MCP server's `x-kiro.timeout` and `x-kiro.requestTimeout`; a portable `timeout` is left out with a note naming both keys (#3041).
- `validate` accepts the `PreCompact` and `PostCompact` hook triggers from Kiro CLI 3.1.0 (#3136).

#### Qwen Code

- Skills keep `disable-model-invocation`, `user-invocable` and `paths`, so a manual-only skill stays out of the model's reach; import reads them back (#3042).
- Agents keep `background` and `hooks`, and a shared `Stop` hook becomes `SubagentStop`; agent hooks used to be dropped with no note (#3043).
- Hooks with `event: FileChanged` reach `.qwen/settings.json` and run when a watched file such as `.envrc` changes, on Qwen Code 0.27.0 (#3189, #3193).

#### Codex

- **Deprecated:** MCP `experimental_environment`, which Codex ignores; sync and import write `environment_id`. Run `agnostic-ai migrate --only mcps` (#2976).
- MCP servers no longer get `description` or `roots` in `.codex/config.toml` or `~/.codex/config.toml`, which Codex ignored; sync and import note it (#2999).

#### Pi

- **Breaking:** MCP `timeout` is milliseconds for Pi; sync and import convert it. Multiply a `timeout` in seconds by 1000, so `1800` becomes `1800000` (#3002).

#### Crush

- MCP `timeout` reaches `crush.json` in seconds, and import converts it to milliseconds (#2997). Multiply a `timeout` held in seconds by 1000.

#### Junie

- `lint` (LINT059) and sync warn when an MCP `timeout` or `x-junie.timeout` above 3600000 reaches Junie, which ignores it and uses 60 seconds (#3014).

#### CodeBuddy Code

- An agent with `x-codebuddy.tools: []` gets `tools: []`, read as no tools by CodeBuddy 2.179.0 and later; sync used to write `tools: ""`, every tool (#2983).

#### Kimi Code CLI

- Sync and import keep a stdio MCP server's `x-kimi.environment_id`, which Kimi Code 2.5.0 reads in place of `runtime_id` (#2980).

#### Grok

- Project and global import keep MCP servers with an ignored `description`; global sync preserves the native file (#3006).

#### Ellipsis

- Sync and import accept `compute.idle` in an environment; it used to stop sync from writing the environment file (#2998).

#### Copilot

- The sync note for an agent's `hooks` names `x-copilot.hooks`, which Copilot CLI reads (#3137).

### Site

- Target pages note Qwen Code hook folder trust, Qoder IDE rule order, and the Trae Build step for clients before October 22, 2026 (#2978, #3015, #2984, #3044).

## v0.91.0 - 2026-11-01

### Highlights

- **Breaking:** An empty `targets` list keeps generated files. Run `agnostic-ai sync --allow-empty-targets` to remove them (#2963).
- Context size is the first tab: it shows what each tool loads at startup and on demand, with a fix and a copyable agent prompt per source (#2924).
- Settings turns coding tools on and off per project and picks the editor that file links open (#2930, #2933).
- Authority edits and removes permission rules with a preview; Tools saves a native-only MCP server as a spec (#2922, #2634).
- Sync never overwrites unreadable files, keeps `.gitignore` and Claude settings entries, and fixes remote MCP servers (#2887, #2884, #2877, #2886).

### General

#### Sync and configuration

- **Breaking:** An empty `targets` list no longer removes generated files. Run `agnostic-ai sync --allow-empty-targets` to remove them (#2963).
- `sync --watch` without `--target`, `--only` or `--except` follows `targets`, and an empty list keeps files from the first pass (#2932, #2963).
- A repeated key in a nested map, such as `permissions.deny` or an MCP `env` entry, is a parse error with its line, not a silently dropped field (#2890).
- An empty local key or model tier keeps the shared value, `{}` clears a group but not a tier, and lint names what an empty key replaces (#2891).
- `init` sets minimums; `upgrade --requires` keeps minimum/exact pins or makes ranges minimums; `init`, `use` and AAI-005 explain exact pins (#2841, #2849).

#### Checks and reports

- `explain <spec>` and `graph` skip tools outside `targets` that cannot render the project, so an unselected Grok no longer fails them (#2934).
- `compare` leaves out specs neither tool reads and points a built-in spec at `builtins` in `agnostic-ai.yaml`, not a cache file (#2938).
- Lint, doctor and sync warn (LINT057), naming the file that holds it, when a `sync.unmanaged` entry uses `**`, which acts like `*` (#2937, #2956).
- A `sync.unmanaged` glob that ends in `/`, such as `.claude/skills/legacy-*/`, now keeps sync out of every folder it matches (#2957).

#### Specs, import and editors

- The unknown capability error no longer shows a stray colon after the list name, as in `for permissions.allow` and `for can` (#2922).
- Markdown specs keep an opening `---` block of prose or a list as body text, and `lint` reports it as LINT056 (#2892).
- A kept opening block of only headings stays in the body; generated files write an empty frontmatter block before it, with the header below (#2892).
- The language server answers malformed JSON with a parse error and keeps running, and rejects message sizes above 64 MiB instead of crashing (#2889, #2908).
- Import keeps an imported `effort` when the only other settings spec that sets one targets a different tool (#2796).

#### Safe writes

- Sync writes `.gitignore`, `.git/info/exclude` and `.worktreeinclude` whole, keeps `.gitignore` entries, and asks for a cut block's end marker (#2884, #2875).
- Sync stops with an error instead of overwriting a JSON settings file it cannot read, or when it cannot record written files in its state file (#2887, #2883).
- Git queries use the requested repository when sync runs from a Git hook (#2882).
- Failed pack fetches keep installed content, and partial updates record each successful commit (#2880).
- Claude settings keep user entries in configured objects and warn before replacing an entry (#2877).

#### MCP and hooks

- MCP tool listing stops at its timeout when a detached child keeps stderr open (#2888).
- Hook commands keep home, variable and absolute paths such as `~/.claude/hooks/x.sh`; only project hook paths move to the target tool's folder (#2885).
- MCP `type: local`, `streamable-http` and `remote` now write a working server instead of an empty one, and `lint` reports any other unknown `type` (#2886).
- Hook runs report Windows timeouts correctly, so Copilot lets the action proceed (#2878).

#### Global settings and memory

- Memory indexing keeps nested and external links and avoids duplicate entries for filenames with spaces (#2881).
- Global voice settings round-trip native keys; Qwen, Gemini, Grok and Vibe join support, with notes for unsupported fields (#2833, #2834).
- Global instruction updates keep private modes and stop if the file changes during sync (#2857).
- `explain --global` lists native hook files and copied scripts for Cline, Grok and Kiro, including custom tool roots (#2863).
- **Open global settings** offers to create the global folder, with a short explanation and an optional `git init` (#2953).

#### Security

- Global sync ignores relative platform roots and excludes relative paths from ownership roots (#2879).
- Concurrent updates keep all private Git exclusion entries (#2876).
- Import rejects writes outside the project and configured source directories; invalid Codex and Warp agent names use their file names (#2873).
- `packs add` refuses packs folders that link outside the project (#2874).
- Editor and vendor dependencies receive security patches; the scoped audit exception expires on November 14 (#2844).

#### Context size

- Context opens on Context size, now its first tab, for a project with a coding tool, with a startup check against `lint.instructions-words` (#2924, #2929).
- Context size explains each source with what to change and a copyable agent prompt, and keeps the tool and file in the page address (#2924).
- Context size keeps its report in place with placeholders while a tool loads, groups tool and file controls, and highlights load totals (#2894, #2872).
- On wide screens, Context size puts the Startup and On demand figures beside the startup check instead of below it (#2955).

#### Settings

- Settings has a Coding tools tab: a switch per tool saves shared or personal targets for the next sync, with a docs link and a found in project badge (#2930).
- Settings has an Editor tab: Cursor, VS Code, VS Code Insiders, VSCodium, Zed, or a custom link with `{path}` and `{line}`; the header drops it (#2933).
- File links show Open and explain how to recover when no editor opens.
- Global Settings edits shared or personal voice values; project settings stay read-only (#2835).
- Config files shows merged values once below the source links.

#### Tools and previews

- Tools previews and saves a native-only MCP server as a shared or personal spec for the next sync (#2634).
- Built-in previews group notes by tool, fold long lists, and keep Apply and Cancel at the top.
- Authority, Settings and native server imports keep a compact Shared or Personal choice, and Settings shows the selected values.

#### Authority

- Authority lists each saved permission rule with Edit, which opens the editor on that line, and Remove, which shows a preview before saving (#2922).
- The permission rules box is four lines tall, shows example rules, and puts a readable message under it when a rule is rejected (#2922).
- Authority previews and saves shared or personal permission rules, compares personal overrides with Shared, and leaves applying them to sync.

#### Page layout

- The header shows the project name, its folder path and a Project label, as for Global, even when the project is named agnostic-ai (#2923).
- Section warnings show once, as a count under the page title with Review, instead of a banner on every tab; errors stay above the tabs.
- Section headings link to the matching docs in a new tab, even when nothing is configured; the Lifecycle Docs link opens the session timeline section.
- All five pages fit narrow screens: phone headers keep the configuration control on its own row and Settings tabs fit their labels and counts.
- Select controls use a shared, theme-aware chevron with room for labels and keyboard navigation (#2894).

### By tool

#### Antigravity

- MCP import accepts Windows project links that already work in previews (#2850).
- Import previews follow project links and Windows short paths, rejecting outside MCP files even through source aliases (#2831).
- Plugin MCP files get manifests; `mcp.json` gets a note naming the documented `mcp_config.json` path (#2826, #2967).
- Import reads the configured MCP file, including absolute in-project paths, so plugin servers round-trip (#2829).
- Sync keeps existing plugin manifests it did not write and prints a note.

#### Claude Code

- Home voice settings enable dictation, select hold or tap, and restore previous values when removed.
- `import claude` no longer warns that `CLAUDE.md` differs right after a clean sync when `AGNOSTIC_AI.md` has a `::target claude` block (#2935).
- `sync --check` and `status` stop reporting a Claude-only project's imported `AGENTS.md` as a leftover, and `doctor --fix` no longer deletes it (#2959).
- `import claude` names the edited file (`AGENTS.md`, `CLAUDE.md` or both) in its warning and says "seeded from AGENTS.md and CLAUDE.md" for a pair (#2958).
- `revert` restores and `cleanup` removes `AGENTS.md.bak` in a Claude-only project whose `CLAUDE.md` imports `AGENTS.md` (#2965).

#### Kiro

- Global sync and import use `~/.kiro` when `KIRO_HOME` is relative, a filesystem root, the home directory, or a home ancestor (#2860).
- Global sync sets voice language in `settings/cli.json`, keeps other settings, and restores the prior language on removal (#2837).
- Sync writes a settings spec `model` to `chat.defaultModel` in `.kiro/settings/cli.json` and keeps the file's other keys (#2960).

#### Crush

- Sync and import preserve all 13 native hook events and reject matchers on events without tools (#2807).
- Import keeps personal lifecycle commands out of shared specs and preserves handlers with distinct native names or timeouts (#2807, #2827).

#### Zed

- Global instructions use the native macOS and Flatpak roots, moving recorded blocks without changing personal text (#2866).
- Windows global instructions use `%APPDATA%\Zed\AGENTS.md`, keeping personal text while retiring recorded old output (#2857).

#### Goose

- Detection no longer treats Antigravity plugins in `.agents/plugins/` as a Goose project (#2830).
- Sync keeps existing plugin manifests it did not write and prints a note.

#### Qwen Code

- Import reads `.agents/skills/` as well as `.qwen/skills/`, and sync keeps agents-as-skills off that shared folder (#2931).
- Agents written as skills by Amp, Crush, Warp or Zed stop when Qwen is on; set `outputs.<tool>.skills-dir` to a separate folder to keep them (#2931).

#### Kimi Code CLI

- Sync and import reject MCP executors other than `local`, including removed `kaos`; `runtime_id` remains supported (#2808).

#### Mistral Vibe

- Global MCP sync keeps different sampling values; missing means false, and removing owned true needs `x-vibe.sampling_enabled` or sync stops (#2817).

#### Copilot

- Import keeps `enabledPlugins` and `extraKnownMarketplaces` when only another target's settings spec sets those keys (#2799).

#### Gemini CLI

- Import and sync keep MCP OAuth options, including private-network opt-in, without putting literal credentials in specs (#2809).

#### Warp

- Global sync writes voice enabled and language choices to the platform settings file, preserving the activation shortcut (#2836).

#### Cline

- Import keeps native agent settings through sync (#2967).

#### OpenHands

- Import keeps native agent skills through sync (#2967).

#### Cursor

- `explain --context`, the Context size view and LINT011 count the root `AGENTS.md` that Cursor reads when another tool writes it (#2936).

### Site

- Tool docs update retirement dates, Codex history values, Antigravity plugin MCP names, and Qoder and Zed skill paths (#2810, #2811, #2812, #2814, #2818).
- Docs cover hook session flow and target guidance for Continue, Claude, and OpenHands (#2858, #2815, #2813, #2967).
- The home page leads with your OS install command, tool count and playground link, then setup steps before the source explorer.
- The docs landing page lists guides once in Start here; explorer model aliases and capability names link to their matching docs.
- Explorer shows config beside specs, fast-tier tool models, and a user-only skill with Codex metadata and Gemini's dropped flag.

## v0.90.0 - 2026-10-29

### General

#### Sync and configuration

- **Breaking:** Sync rejects `.git` specs and output paths outside the project or inside `.git`, except `.git/info/exclude` (#2701).
- `sync` keeps files and shared skill links when a target's external adapter is missing from PATH (#2657, #2702).
- Sync backs up edited files before removal, keeps backups private and out of Git, and preserves case-only renames (#2639, #2640, #2654, #2704).
- Sync recovers invalid state with a warning, skips unsafe entries, and writes state without partial files (#2665, #2701).
- Config errors show the file, line, key, and expected format; unsupported versions and line breaks in `sync.unmanaged` fail (#2648, #2664, #2701).

#### Security

- **Breaking:** `packs update` uses locked commits and pack commands reject unsafe names and sources. Use `--latest` to update (#2638, #2690).
- **Breaking:** Claude Code and Codex imports omit literal credentials; Grok import accepts safe paths, booleans, and token references (#2716).
- Credential checks catch passphrases and commands inside permission rules and hook filters (#2731, #2737).
- Sync blocks writes and removals through links outside the project or into `.git`; `compare` hides credentials (#2706, #2650).
- Installers and `upgrade` verify build provenance when `gh` is logged in; installers reject versions that are not releases (#2655).

#### Windows

- Import rejects spec names containing colons; global import skips them with a warning naming the source file (#2748).
- `sync --check --against` ignores checkout line endings; plain checks explain line-ending drift and links checked out as files (#2773).
- `init --dry-run` avoids listing an existing global note as new when the project path uses a short name or link (#2760).

#### Performance

- Sync runs about 25% faster on a 500-spec project, with fewer repeated renders and external adapter warnings (#2667).

#### Global sync and settings

- `sync --global` preserves your text outside its instructions block and comments in JSON settings with hooks (#2658, #2644).
- `sync --global --check` passes when only ownership records are missing or stale (#2647).
- Personal per-tool `model` and `effort` maps keep shared defaults for tools they leave out (#2602).

#### Commands

- Version mismatch errors offer fixes or a tool session; `upgrade` explains any remaining project version pin (#2726).
- `doctor` reports unknown targets and JSON findings, rejects `--json --fix`, and checks config like sync (#2659, #2660).
- `lint` and editors flag specs a selected tool cannot sync and hooks with nothing to run (#2642, #2645).
- Commands reject unexpected arguments; `new --dry-run` rejects existing specs; import previews handle aliased folders (#2661, #2662, #2675).
- `sync --json` seeds personal memory and lists all project notes; `why` ignores errors from unselected tools (#2663, #2641).

#### Web interface

- **Deprecated:** Edit requests use `audience: shared` or `personal`; `scope` works until the next minor release (#2602, #2615).
- Set per-tool `model` and `effort` and preview sync; **Tools** lists native-only MCP servers to import (#2614, #2619, #2620, #2622, #2624, #2636, #2633).
- Global settings open in their own tab with a link back to the project; `serve` stops promptly on Ctrl-C (#2607, #2616, #2627).
- Lifecycle stages start collapsed with counts and search; the authority view loads faster (#2610, #2631, #2632).
- The sidebar drops the configured tools card and supports page scrolling; search, focus, mobile fields, and empty states improve (#2733, #2729, #2740).

### By tool

#### Claude Code

- `import claude` omits credentials in settings and hooks and rejects old overlays containing them. Use `--overwrite` to replace them (#2649, #2668, #2669).
- With `blockReadsOutsideWorkingDirectories` on, tracked case or look-alike settings cannot enable repository auto memory (#2769, #2772).
- With `blockReadsOutsideWorkingDirectories` on, personal auto memory keeps loading on short or linked project paths (#2760).
- URL-only `dev-commands` attach previews to running servers through `.claude/launch.json` (#2579).
- Sync warns about ignored `x-claude` keys, hooks that cannot run, and models unaffected by global `effort` (#2582, #2583, #2581).

#### OpenCode

- `import opencode` preserves provider settings through sync and warns instead of importing a provider with literal credentials (#2755).
- Agents with V2 fields keep their `temperature` as `request.body.temperature` (#2584).
- `import all` and `init` recognize projects with only a root `opencode.json` (#2765).

#### CodeBuddy Code

- Sync and import support prompt hooks on `Stop`, `UserPromptSubmit`, and `PreToolUse` (#2578).
- Sync preserves `x-codebuddy.permissions` rules when no portable permission sets the same list (#2667).
- `import codebuddy` keeps native `reasoningEffort` when another settings spec sets `effort` (#2789).

#### Mistral Vibe

- Sync rejects the reserved agent name `main` in any letter case; import warns about it (#2575).
- `post_agent` hooks accept `match` and `matcher` to run after a specific agent (#2577).
- Hook errors and docs name Vibe 3.0.3 as the required version for subagent `active_model` (#2585).

#### Copilot

- Import preserves `enabledPlugins` and `extraKnownMarketplaces` through sync for Copilot CLI and cloud (#2756).
- `import all` and `init` recognize projects with only `.github/copilot/settings.json` (#2765).

#### Grok Build

- `sync --check` checks Git ignore rules once, so adding rules no longer slows it down (#2646).
- `init` with a managed `.gitignore` sets `gitignore.commit: [grok:instructions]` (#2642).

#### OpenHands

- **Breaking:** Global sync removes servers from `~/.openhands/mcp.json`. Add them in Agent Canvas, **Customize > MCP Servers** (#2576).

#### Codex

- `import codex` omits credentials from committed overlays and rejects old overlays containing them. Use `--overwrite` to replace them (#2669).

#### Cursor

- Import keeps rules without activation keys off. Set `alwaysApply: false` in previously imported rules without those keys (#2643).

#### Qwen Code

- Commands such as `git:commit` load and sync on Windows; sync rejects output filenames containing colons (#2744).

#### Gemini CLI

- Commands such as `git:commit` sync as nested TOML files and import with their original names, including on Windows (#2747).

#### Junie

- Sync writes `effort` to `.junie/config.json`, replacing any hand-written value; import reads it back (#2782).

### Site

- The Warp guide explains how to copy global MCP servers from the app to the Warp Agent CLI (#2580).
- The Antigravity guide explains that the CLI cannot load `manual` rules through mentions (#2783).

## v0.89.0 - 2026-10-27

### General

- **Breaking:** Web edit and built-in preview requests must send `scope` (`team` or `local`).

#### Web interface

- Find duplicate startup passages and copy a prompt to review global instructions (#2572, #2567).
- Edit and preview team or personal settings, and see which values each tool receives (#2511, #2553, #2476, #2526, #2512, #2527).
- Search, recheck, and open findings in an editor; see which generated files match their source (#2514, #2515, #2513, #2510, #2519).
- Toggle built-ins in unsynced projects; stale saves keep drafts and cancelled previews stay cancelled (#2484, #2486, #2518, #2542, #2520).
- `ui` reuses servers; lifecycle stages show when they run; `serve --no-installed` skips installed comparisons (#2477, #2492, #2568, #2528).

#### Sync and configuration

- **Breaking:** Global ownership state moves to version 9; older releases cannot read it (#2529).
- Global sync preserves empty objects, guards changed symlink targets, and backs up removed files with `--backup` (#2529, #2517, #2516).
- `sync -v` highlights changes, `sync -vv` shows every target, and parallel sync keeps shared Copilot commands (#2570, #2561).
- Global settings honor target filters, and global rule validation rejects scoped rules in target blocks (#2525, #2508).
- Personal built-ins stay out of the committed `.gitignore`; `init` creates a shared placeholder note (#2494, #2534).

#### Built-ins

- The `caveman` built-in and example pack ship only `SKILL.md`; sync removes generated extras and keeps edited files.
- Edited `caveman` extras remain unowned. Delete them, run `doctor --fix`, or list them in `sync.unmanaged`.

#### Performance and benchmarks

- `compare` finishes in about a second at 500 specs instead of several minutes, with the same report (#2498).
- Command benchmarks can retain paired raw samples and compare fixture, binary, and machine metadata (#2459).

### By tool

#### Codex

- The `terra` model alias now resolves to `gpt-6.1-terra`.

#### Qwen Code

- Rules with `globs` go to `.qwen/rules/<name>.md` with `paths:`, so Qwen loads them only for matching files; import reads them back (#2502).

### Site

- The README and guides give new users a clearer path from installation to project setup (#2522).

## v0.88.0 - 2026-10-25

### General

- **Removed:** `view authority` and `view overview`; use `view` for project or user configuration, or `view --json` for the overview (#2466).
- CLI help groups tasks; the browser adds search and built-in apply/undo (#2319, #2453, #2454, #2460, #2461, #2462, #2465, #2467, #2468).
- `verify --record` saves private command outcomes; `verify compare` reports outcome and elapsed-time changes for matching evaluations (#2455, #2473).
- Vendor watch filters counter-only changes, labels archive additions, and detects edited release notes (#2456, #2472).
- Global import respects existing MCP names regardless of case, and project checks skip built-in hooks for unselected tools (#2434, #2438).

### By tool

#### Grok Build

- Sync and import native project and user configuration with opt-in `grok` (#2434). Set `gitignore.commit: [grok:instructions]`.
- Agent restrictions block unrequested MCP bridge tools; import keeps plugins and rejects credentials in agent metadata and hooks (#2434).
- Sync validates skill and command names and rejects Windows hook paths that need an explicit shell wrapper (#2434).

#### Kimi Code CLI

- Sync and import instructions, agents, skills, MCP, user hooks, and settings with the opt-in `kimi` target (#2436).
- Import rejects credentials in project and user hooks, including command wrappers (#2436).

#### Qwen Code

- Sync and import instructions, agents, skills, commands, MCP, hooks, settings, and ignore files (#2431).
- Import rejects credentials in native metadata and preserves supported settings references (#2431).

#### CodeBuddy Code

- Sync and import native configuration with the opt-in `codebuddy` target (#2433).

#### Mistral Vibe

- Sync and import project and user instructions, subagents, skills, model settings, MCP servers, and hooks (#2429).

#### Pi

- Sync and import instructions, skills, prompt commands, MCP servers, and model settings (#2425).

#### OpenCode

- V2 agent fields keep tool restrictions and ordered permission rules through sync and import (#2432).

#### Codex

- Validation accepts `PreModelRequest` and `PostModelRequest` observer hooks (#2415).

#### Junie

- MCP request timeouts survive sync and import in milliseconds (#2415).

#### Crush

- Skills shared with Goose sync without collisions; commands require a separate Crush skill folder (#2415).

#### Goose

- Skills shared with Crush keep invocation fields that both tools accept and sync without collisions (#2415).

#### Kilo

- Global sync accepts inline shell placeholders in trusted user skills and checks argument placeholders and Claude code blocks (#2415).

### Site

- Target guides clarify global hooks, OpenCode timeouts, Antigravity MCP URLs, Trae context names, and Amp tool names (#2416, #2435, #2444).
- Landing examples show the selected source's output and label excerpts from shared files (#2408).
- Guides explain shared configuration and Composer setup for its Claude Code and Codex providers (#2409, #2426).
- Caveman maintenance research records pinning, ownership, and global setup limits (#2458, #2471).
- Docs add a browser walkthrough, derive tool counts, and correct installation claims, audit dates, and the Go plugin example (#2451, #2464).

## v0.87.0 - 2026-10-22

### General

- Builds use Go 1.27.3 to fix certificate verification vulnerability GO-2026-6809 (#2354).
- `sync` and `lint` flag overlay files no tool reads; `lint --strict` fails on them (#2367, #2368).
- Commands become user-run skills on Codex, Copilot, Zed, Windsurf, and Crush; custom Codex command paths stay in use (#2382, #2386, #2389, #2400).

### By tool

#### Claude Code

- `doctor` finds skills hidden or disabled by `skillOverrides` across settings files; `doctor --fix` offers to re-enable them (#2357, #2359, #2370, #2374).
- `explain <skill>` shows `skillOverrides` by settings file, and `doctor` reports invalid JSON and rejected values (#2371, #2381).
- `doctor --fix` explains when a rejected value leaves a lower settings file's skill override uncertain (#2383, #2384).
- MCP server permissions keep their scope when a server name contains `__` or ends in `_` (#2391, #2397).
- `lint` accepts a matcher on `SessionEnd` hooks (#2392, #2396).

#### Windsurf

- Skills keep user-only invocation in a dedicated skill folder (#2389, #2400).
- Importing a dedicated skill folder after removing `triggers` lifts the restriction for Windsurf (#2402, #2404).

#### Copilot

- Skills keep `argument-hint` and `disable-model-invocation` for VS Code (#2382, #2386).

#### Codex

- `lint` accepts a matcher on `SessionEnd` hooks (#2392, #2396).

#### Zed

- Skills keep user-only invocation unless another tool shares the skill folder (#2389, #2400).

#### Crush

- Skills keep user-only invocation unless another tool shares the skill folder (#2389, #2400).

#### Ellipsis

- Reviews support Gemini, and environment files reject reserved `GEMINI_` and `GOOGLE_` names (#2385, #2398).

### Site

- The home page shows agent setup, native model choices, and consistent tool examples (#2361, #2362, #2365, #2366, #2369, #2372, #2373, #2378).
- Opt-in matrix cells open the setting to configure, and target pages name agent output keys (#2390, #2399).
- Reference pages clarify configuration, specs, hooks, MCP, errors, and user-only sandbox settings (#2375, #2376, #2377, #2379, #2395).
- Memory docs clarify Kiro defaults, and Amp docs explain workspace MCP approval (#2353, #2354, #2356, #2358).
- The playground serves locally and keeps its footer clear; update titles and release examples are readable (#2364, #2380).

## v0.86.0 - 2026-10-20

### General

- `import` keeps tool-specific keys and comments under `x-<target>` across spec kinds (#2340, #2341, #2342, #2343).
- Agents support `maxTurns`, `background`, and agent-only MCP servers (#2327, #2339, #2328, #2334).
- `lint` flags MCP secrets, sync notes suggest fixes, and upgrade prompts are shorter (#2335, #2337, #2329, #2331, #2265, #2266).
- `explain --layers` shows which source files replace or extend a project spec, in text or JSON (#2350, #2352).
- Target audits resume research and verify coverage, claims and metrics (#2280, #2287, #2278, #2286, #2275, #2282, #2277, #2285, #2279, #2284, #2276, #2283).

### By tool

#### Claude Code

- **Breaking:** scoped agent tools become plain tools, so command limits broaden (#2333, #2336); restrict commands with `PreToolUse` or settings deny rules.
- Agents get required names and descriptions; agents with no usable tools are skipped with a note (#2332).
- `lint` names native agent fields and warns when combined descriptions exceed Claude Code's startup budget (#2326, #2330).
- `import --global claude` copies user permission rules into the home, and `sync --global` merges home rules into user settings (#2259).

#### OpenCode

- Native agent permission rules keep their order through import and sync, so overlapping `deny` and `ask` rules stay effective (#2269, #2270).
- Restricted agents keep native V2 project permission limits from `opencode.json`, including ordered deny and ask rules (#2267, #2273).

#### Factory

- MCP `x-factory.enabledTools` survives sync and native import, including empty lists and names also listed in `disabledTools` (#2291, #2297).

#### Ellipsis

- `x-ellipsis.environment.hooks.validate` is written after `before_start` and imported back, so an environment that sets it is kept (#2320, #2323).

### Site

- The homepage shows how one source syncs to each tool, with a comparison to hand-edited files and an explanation of native rule placement (#2317).
- Setup and reference docs use focused pages, shorter navigation, and a safer agent setup checklist (#2289, #2296).
- Claude Code docs explain loaded context, agent triggers, inline MCP, permissions, and memory requirements (#2326, #2330).
- Docs clarify Kiro global ignores and memory defaults, plus shared skill-name precedence (#2349, #2351, #2321, #2292, #2298).
- OpenCode docs distinguish V1 and V2 outside-project access defaults and show a native V2 rule that requests approval (#2293, #2299).

## v0.85.0 - 2026-10-15

### General

- A rule's `paths` scopes it like `globs` on every tool, so Copilot and Cursor stop loading it everywhere; `validate` rejects a mismatch (#2243).
- A rule with `globs` that sync inlines into a root file now says `Applies to:`; run `sync` and commit the one-time diff (#2244).
- `sync --keep-edits` no longer keeps a skill file shared by Codex and Amp as a hand edit after a branch switch, so `sync --check` stays clean (#2245).
- With `sync.collision-policy: prefer-spec`, a file several tools write differently gets the last target's version, and `sync --check` expects it (#2257).
- With `sync.collision-policy: prefer-spec`, sync notes which tool's version wins each shared file and which tools it overrides (#2263).

- Root `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, and `copilot-instructions.md` skip the header when every reader sets `provenance-header: false` (#2256).
- `project --bootstrap` installs bun projects with `bun install --frozen-lockfile`, and names the install to run when it cannot help (#2246).

### By tool

#### Copilot

- Set `chat.useAgentsMdFile: false` in `.vscode/settings.json` when another target writes `AGENTS.md`, so VS Code's local chat loads them once (#2247).
- Write a stdio server's `sandbox` (write paths, denied paths, network domains) to `.vscode/mcp.json`, and keep it through `import copilot` (#2212).
- Read an MCP server's VS Code fields (`cwd`, `envFile`, `sandboxEnabled`, `sandbox`, `oauth`, `dev`) from `x-copilot` too (#2224).

#### OpenCode

- A `deny` or `ask` now wins over a narrower `allow`, as on Claude Code, so a broad `ask` also asks for the commands it allows (#2211).
- An agent's `can` or `tools` list becomes its `permission` map and denies unlisted tools; names with no OpenCode key print a note (#2236).

#### Kilo

- A restricted agent gets the stricter of the project's rules and its own tool list, so a project `ask` or `deny` is never loosened (#2242).
- A bare `Bash` in an agent's tool list now asks, and outside paths and `doom_loop` stay at `ask` instead of being denied (#2239, #2242).
- `Write` rules land under `edit`, the permission Kilo's write tool checks (#2242).

#### Claude Code

- Remove the handoff grant from `.claude/settings.local.json` in one sync after turning handoff off, and the file when it held nothing else (#2222).
- `lint` warns (LINT047) when a skill or command name holds a character Claude Code refuses, such as a zero-width space or `<`, so it would never load (#2217).

#### Factory

- Allow writes to the shared handoff store from linked worktrees when Factory's sandbox is on (#2215).
- The dropped `disable-model-invocation` note names `outputs.factory.skills-dir: .factory/skills`, needed for `x-factory` beside `.agents/skills` (#2213).

#### Windsurf / Devin

- Accept `PreCompact` and `PostCompact` hooks with `manual` and `auto` matchers, as in Devin CLI v3000.11.92; `hook run` takes them from `--payload` (#2237).

#### Codex

- Report an agent `service_tier` that Codex ignores; Codex follows the root session's tier (#2216).

#### Ellipsis

- `import ellipsis` keeps a reviewer without an `environment` in the basic sandbox; `x-ellipsis.reviewer.environment: null` does it by hand (#2214).

#### Crush

- The dropped `disable-model-invocation` note names `outputs.crush.skills-dir: .crush/skills`, needed for `x-crush` beside `.agents/skills` (#2213).

#### Qoder

- Remove the handoff grant from `.qoder/settings.json` in one sync after turning handoff off, and the file when it held nothing else (#2222).

## v0.84.0 - 2026-10-14

### General

- Share personal memory across worktrees (`init --memory`), keep facts Claude Code saved, and flag hidden characters in memory (#2104, #2109, #2100, #2105).
- Keep private handoffs and Git snapshots across worktrees, and list every saved task with `handoff list` (#2117, #2203).
- The first sync in a fresh clone is several times faster, and the change summary counts only the targets each change reaches (#2205, #2183, #2204).
- `import --dry-run` matches the real import, `import` keeps frontmatter that parses the same, and `lint` flags a repeated key (#2181, #2182, #2202).
- Set one personal session age limit for Claude Code, Gemini CLI, and Qoder CLI with `session-retention-days` (#2127).

### By tool

#### Codex

- Keep `x-codex.features` switches and `skills.config` entries in agent files, and name any `x-codex` value TOML cannot hold (#2165).
- Report agent approval policies, model providers, and MCP servers that Codex ignores; configure them in the parent session (#2156).
- `import codex` leaves the personal memory and shared handoff stores out of `codex.config.toml` (#2186).
- The "hook is untrusted" note is short and names each hook the way `doctor --json` does (#2183).
- Accept `fork` as a session-start source in hook diagnostics (#2158).

#### Windsurf / Devin

- Rules you add by hand to `allow`, `deny`, or `ask` in `.devin/config.json` stay next to the rules your specs write (#2184).
- Load shared memory through a Devin CLI session-start hook, and allow writes to the shared handoff store from linked worktrees (#2106, #2155).
- Handoff grants you add by hand stay, and `import windsurf` leaves the memory and handoff rules sync wrote out of the spec (#2176, #2186).
- A personal memory folder path with pattern characters gets no `Write` rule, and sync says so (#2171).
- Explain how Devin discovers shared agent profiles without promising that target scoping prevents it (#2084).

#### OpenCode

- Keep `permission` keys you wrote by hand next to spec keys; a spec that starts setting one of yours saves `opencode.json.bak` first (#2175).
- Allow writes to the shared handoff store from linked worktrees (#2155).
- A `deny` or `ask` on the memory folder or handoff store stays, and handoff grants you add by hand survive (#2155, #2176).
- A personal memory folder path with `*` or `?` gets no `external_directory` entry, and sync says so (#2171).

#### Ellipsis

- Add the opt-in `ellipsis` target to write `.ellipsis/code-review.yaml` from review specs and settings, and import a hand-written file (#2196).
- Write the selected Ellipsis environment from environment and MCP specs, and have the review use it; `import ellipsis` reads it back (#2188).

#### Antigravity

- Load project and checkout personal memory through an always-on include rule, and warn when it passes 24,000 bytes once expanded (#2108, #2157).
- Sync writes `SessionStart` hooks, and `hook run` accepts `auto_approve` replies and skips policy-dependent `allow` ones (#2124, #2125).

#### Cline

- Add a project memory TaskStart hook for VS Code, native Windows scripts, and explicit Unix VS Code diagnostics (#2106).
- Write global hook event scripts for the SDK and CLI under `~/.cline/hooks/`; the VS Code extension keeps its own folder (#2126).

#### Claude Code

- Claude Code loads personal memory natively; subagents read the same store, with an import fallback when native loading is off (#2116).
- On Windows, hooks find Git Bash when Git for Windows keeps `git` under `ucrt64` instead of `mingw64` (#2199).

#### Cursor

- A personal memory folder path with pattern characters gets no `Write` rule in `cli.json`, and sync says so (#2171).
- `import cursor` keeps a skill's `workspaces` when it matches the native copies; for a key 0.83.0 repeated, remove the extra line (#2202).

#### Copilot

- Send the shared memory index under the reply key VS Code agent sessions read, as well as the one Copilot CLI reads (#2101).

#### Gemini CLI

- With the `memory` built-in, Gemini CLI saves team facts to `.agnostic-ai/memory/` instead of the generated `GEMINI.md` (#2103).

#### Kiro

- Kiro loads project and checkout personal memory through a steering include, so you no longer add it by hand (#2108).

#### Augment

- Auggie CLI on Unix loads shared memory through an executable session-start script; the IDE keeps the memory rule (#2106).

#### Qoder

- Import project MCP servers from `.qoder/settings.json`, including JSONC, so fresh checkouts can recreate them (#2087).

#### Trae

- Load the shared memory index when a project session starts and project hooks are enabled (#2106).

#### Crush

- Preserve MCP channel opt-in and automatic direct and group replies through import and sync (#2086).

### Site

- Use the current Antigravity app name and explain that OpenCode V2 no longer reads the Claude instructions fallback (#2159).
- The memory docs list each tool's own memory and default, and the shared rule says a tool's own memory can stay on (#2102).
- Clarify setup, daily use, tool support, and contributor guides; include every user guide in the plain-text docs for coding agents (#2083).

## v0.83.0 - 2026-10-11

### General

- Rank startup context and compare hooks, MCP servers and permissions across tools (#2017, #1985, #1986, #1987).
- Run hooks with the project binary, use locked installs, and explain failed checks and timeouts (#2012, #2046, #2018).
- Scaffold all ten spec kinds, plan imported skill changes, and check project targets and text skill links (#1990, #2013, #2011, #2060).
- Hide credentials in previews and permissions; verify build downloads and npm releases, and update unsafe dependencies (#2021, #2044, #2022, #2016).
- Keep sync JSON valid, skip unchanged skill links, and reduce staged-check time and typo-check memory (#2079, #2080, #2020, #2055).

### By tool

#### Claude Code

- Handoff hooks use the active checkout; refresh setup in linked worktrees and safely remove clean ones (#2068, #2014, #2054).
- Preview RTK command rewrites and declared approval changes with `doctor rtk --command` (#2015).
- Explain instructions for a file with `explain --file <path> --target claude`, including scoped rules and session limits (#1988).
- Explain when a home skill takes precedence over a project skill with the same name, even when sync warnings are silenced (#2069).

#### OpenCode

- Import V2 MCP servers, disabled states and separate timeouts without losing servers added by hand (#2063).
- Run opt-in V2 tool hooks on macOS and Linux; Windows requires V1; set `x-opencode.plugin-api: v2` per hook (#2062).
- Preserve manual-only skills and native invocation metadata through sync and import; V2 enforces the policy (#2064).

#### Copilot

- Sync and import user hooks across projects; keep handwritten handlers without duplicate execution (#2065).

#### Codex

- Explain instructions for a file with `explain --file <path> --target codex`, including planned outputs and launch directory limits (#1989).

#### Amp

- Explain when a home skill takes precedence over a project skill with the same name, even when sync warnings are silenced (#2069).

#### VS Code

- Editors report source and load errors, clear fixed diagnostics, explain failed checks, and keep checks current (#1981, #1982, #1983, #1984).

#### Cline

- Keep tool names in hook overrides as literal data, including quotes and newlines, so they cannot add shell commands (#2019).

### Site

- Check binaries, generated output and skill links before starting a cached environment with the project readiness checklist (#2052).

## v0.82.0 - 2026-10-10

### General

- Interactive commands offer upgrades with Yes as the default, release notes, project migrations, and sync checks (#1952).
- Enable RTK and Caveman independently with `builtins`; both stay off by default and no programs are installed (#1964).
- Sync preserves JSON, hooks and ignore files; import avoids text loss; memory notes shrink and warnings name tools (#1889, #1923, #1943, #1934, #1935, #1937).
- Commands run faster at 500 specs, `graph --target` shows only that tool, and `doctor` lists tools in name order (#1905, #1913, #1914, #1953, #1956).
- Release builds avoid an HTTP/2 crash and omit the build machine's source paths (#1912, #1926).

### By tool

#### Claude Code

- Block supported hook failures with `failClosed: true`; sync names stop, completion, and background hooks where it has no effect (#1918, #1975).
- `import claude` preserves each hook's settings and `onFailure` values, so sync no longer adds duplicate hook groups (#1921, #1929).
- `doctor` names hook specs that cause duplicate runs; delete the named spec, then run `sync` and `import claude` (#1924, #1925).

#### Codex

- **Breaking:** Codex applies and validates `outputs.codex.config.sandbox`; set `read-only`, `workspace-write`, or `danger-full-access` (#1884).
- Sync shows how to give Codex access to repo memory when you keep a hand-written config (#1949).
- `import codex` keeps manual skill sources intact when their generated files are imported again (#1948).

#### Kiro

- `sync --global` writes CLI V3 hooks to `~/.kiro/hooks/`; `import --global kiro` adopts hook files a spec can preserve (#1976).
- Portable `on: before-tool` hooks select built-in tool IDs or one MCP server; other portable events remain unmapped (#1980).
- Test CLI V3 prompt and Stop exits, category tags, wildcards, and supported MCP selectors with `hook run` (#1974).

#### OpenCode

- OpenCode saves personal memory without asking each time with `memory.personal: repo` (#1884).
- Moving `AGNOSTIC_AI_HOME` removes the old personal memory path from OpenCode's instructions (#1888).

#### Trae

- Empty agent tool lists disable all tools, including after import and sync (#1954).
- `import trae` reads shared `.agents/skills/` folders and assets; `.trae/skills/` takes priority for matching names (#1955).

#### Windsurf / Devin CLI

- Let Devin CLI save personal memory without asking each time with `memory.personal: repo` (#1884).

#### Kilo Code

- A command named `goal` is accepted with a warning that Kilo offers it as `/goal:command` (#1917).

#### Warp

- `sync --global` writes MCP servers to `~/.warp/.mcp.json`; `import --global warp` reads them back (#1978).

#### Antigravity

- `sync --global` writes MCP servers to `~/.gemini/config/mcp_config.json`; `import --global antigravity` reads them back (#1977).

### Site

- RTK and Caveman guides separate cost, speed and style; setup, approvals and measured results retain failed checks (#1963, #1959, #1960, #1961).
- Memory and project setup guides use plain words and explain when tools load shared memory (#1933, #1951).
- Kiro docs name current tool categories and mark `keyboardShortcut` as CLI 2.x only (#1979).

## v0.81.0 - 2026-10-07

### General

- **Breaking:** `lint` and `sync` stop on a plain MCP `env` or `headers` value not marked `!literal`; run `agnostic-ai migrate --only secrets` (#1794).
- New `memory` built-in: one memory every tool loads at session start and saves to, for the team and for you (#1844, #1845, #1850, #1851, #1852).
- `memory.personal: repo` shares one personal memory across every worktree, also when `~/.agnostic-ai` is a link (#1859, #1869, #1877).
- New `memory lint`, `index`, `list`, and `path` commands check, rebuild, list, and locate memory; `doctor` flags broken links and secrets (#1847, #1877).
- Sync keeps hooks you wrote by hand when it adds its own, on Claude Code, Codex, Cursor, Gemini CLI, Qoder, and Factory (#1858).

### By tool

#### Claude Code

- **Breaking:** sync stops on an agent name that starts with `-` or contains `:`, which Claude Code would skip; rename the agent (#1870).
- With `memory`, Claude Code's own memory saves into the shared personal memory, so other tools see it (#1846).
- `lint` counts the `AGENTS.md` that `CLAUDE.md` imports in Claude Code's word total, which it used to leave out.

#### Cursor

- `.cursor/cli.json` always has both `allow` and `deny`; the Cursor CLI refused a file with only one, so its rules never loaded.
- In repo mode, the Cursor CLI can save personal memory: sync allows writes to its folder in `.cursor/cli.json`.
- Turning off the last Cursor hook removes `.cursor/hooks.json` instead of leaving `{"version": 1}` behind.

#### Copilot

- A hook with a Windows command now runs on Windows: sync writes separate `bash` and `powershell` commands (#1856).

#### Qoder

- In repo mode, Qoder saves personal memory without asking for approval each time (#1872).

#### Kilo Code

- In repo mode, Kilo finds personal memory through the rule; sync no longer lists a file Kilo ignores (#1871).

#### Augment

- `hook run` now shows that a `SessionStart` hook's output reaches the model (#1853).

#### OpenHands

- `hook run` no longer claims a `SessionStart` hook's output reaches the model; OpenHands only logs it (#1853).

### Site

- Docs rewritten in plain words and trimmed, with a new shared memory guide.

## v0.80.0 - 2026-10-06

### General

- Opt-in `handoff` built-ins carry a task between tools, save approved rules, and add Git snapshots with resume notices (#1829, #1830, #1831).
- Built-in text can change with a release and show as `sync --check` drift. Run `sync` after upgrading (#1829).
- With no changed files, `sync` and `sync --check` run 2 to 5x faster; `sync --check --against` is about 5x faster at 20k+ files (#1819, #1821).
- `@path` lines inside a code fence stay as written, and a one-line code span no longer hides the lines after it (#1823, #1828).

### By tool

#### Kiro

- Commands sync to and import from `.kiro/prompts/` for CLI V3 slash commands, with native argument templates intact (#1822).

### Site

- The Amp page drops the services `agent` key, which Amp no longer documents (#1835, #1839).

## v0.79.0 - 2026-10-05

### General

- Agents, skills, and permissions take neutral capabilities; bare allow/ask warns on broad access (#1754, #1796, #1803, #1807, #1809, #1814, #1815).
- Hooks share events, matchers, args, and JSON decisions; runs show failures (#1728, #1752, #1755, #1768, #1780, #1788, #1790, #1797, #1806, #1810, #1811).
- MCP imports protect secrets and doctor checks references; literals need `!literal`; global migration works (#1729, #1736, #1742, #1753, #1804, #1805).
- Bodies render native calls and shared paths; agents can sync as skills on tools without subagents (#1772, #1773, #1779, #1787, #1789, #1800).
- Demo hooks guard force pushes, lint and drift; new spec templates omit models and flag TODOs (#1732, #1738, #1739, #1774, #1785).

### By tool

#### Cursor

- Portable hooks cover session events, prompts, and `before-tool`; unmapped events raise coverage notes (#1806).
- A portable hook synced to Claude Code and Cursor runs once on Cursor; global hooks get wrappers under `~/.cursor/hooks/` (#1806).

#### Cline

- Hooks land in `.clinerules/hooks/` for the CLI and VS Code extension, with exit 2 blocking and portable tool-kind matching (#1722, #1723, #1752, #1783).
- `hook run` runs scripts with bash and checks stdout for `{"cancel": true}`, as the Cline CLI does (#1678, #1726).

#### Codex

- Exact allows that would grant extra arguments are skipped; to allow a prefix, use `Bash(git push:*)` (#1808, #1815).
- Windows hook commands keep project-root paths, grouped matchers work, and hooks sharing a command merge correctly (#1743, #1744).

#### JetBrains

- Projects using `agnostic-ai.yaml` get root detection, schema validation, and drift status (#1757).
- Render pickers honor `agnostic-ai.local.yaml` targets and YAML flow lists (#1761).

#### Kiro

- Agent MCP tools map to `@server` or `@server/tool`; access widening raises a note or fails with `on-unsupported: error` (#1815).
- `hook run` uses an assumed shell and refuses `--bash` and `--edit` (#1566, #1725).

#### Claude Code

- `hook run` uses Git Bash for Claude Code hooks on Windows (#1746, #1751).

#### Copilot

- Portable `before-tool` hooks block on exit 2 with stderr as the reason; exit 1 still denies the call (#1783).

#### Kilo Code

- Edit deny/ask rules also restrict writes, and overlapping permission patterns let deny and ask win over allow (#1808, #1815).

#### VS Code

- Render pickers honor `agnostic-ai.local.yaml` targets and YAML flow lists (#1761).

#### Windsurf

- `hook run` uses an assumed shell for Devin CLI hooks and refuses `--edit` (#1724).

### Site

- MCP recipes and pack guides use practical examples and public repositories (#1740, #1741).
- The Why page distinguishes betagouv/agnostic-ai, and Factory links point to its current docs (#1737, #1763).

## v0.78.0 - 2026-10-03

### General

- `hook run` adds Crush, Cursor, Copilot, Factory, Qoder, and Antigravity; assumed results count only with `--include-assumed` (#1566, #1678, #1694).
- `init` pre-ticks the tools the project uses, else the CLIs on `PATH`, and in a terminal offers to import existing tool config (#1610).
- MCP `url` and `args` take `${NAME}` in each tool's own form; `$${NAME}` stays literal, and `lint` warns (LINT028) on a wrong form (#1633, #1667, #1666).
- `--json` adds warnings, notes and `/` paths; shared files show once; `explain` covers lint codes (#1607, #1608, #1648, #1675, #1680, #1683).
- `sync.allow-global-names` or `global-name-clash: ignore` silence shared-name warnings; watch keeps late edits (#1707, #1708, #1641, #1644, #1650, #1651).

### By tool

#### Gemini CLI

- `lint` warns (LINT030) on a hook command holding a bare `$GEMINI_PROJECT_DIR` or another variable Gemini replaces; write `"${NAME}"` instead (#1697).
- MCP `headers` keep `${NAME}` references and every field keeps `${NAME:-default}`, since Gemini expands all settings strings (#1668).
- Project import reads `httpUrl` and SSE `url` MCP servers back with their transport (#1665).

#### Kiro

- **Breaking:** `sync` removes steering copies of `AGENTS.md` rules kept for `x-kiro.resources`; with inheritance off, list `file://AGENTS.md` (#1643).
- Import skips `manual` and `auto` steering files with a note instead of making them always-on rules (#1656).

#### Qoder

- `hook paths` reads Qoder `Write` event data, and `hook run` treats `asyncRewake` hooks as async, since Qoder runs them in the background (#1716, #1717).

#### Claude Code

- `hook run` treats `asyncRewake` hooks as async, since Claude Code runs them in the background (#1716).

#### Copilot

- A hook with `cwd` gets its synced script path written relative to that directory, so it starts; import restores the repository path (#1699, #1706).

#### Crush

- Synced hook scripts start with `./`, so Crush runs them and a guard hook blocks on every OS (#1695, #1698).

### Site

- The last five release briefings give concise upgrade and feature guidance, with readable code blocks, copy controls and tables (#1652, #1653).

## v0.77.0 - 2026-10-02

### General

- **Breaking:** Narrow `globs` load rules on matching files and bad config stops sync; set `alwaysApply: true` and fix named keys (#1597, #1589).
- **Breaking:** Release binaries need macOS 13+; on macOS 12, run `go install` with Go 1.26.8+ and `GOTOOLCHAIN=local`.
- Import, sync, watch and validation honor absolute sources; previews name them; sync keeps edits (#1611, #1590, #1595, #1630, #1640, #1639, #1645).
- `use` starts tools; init shows output costs; sync lists read files; imports guard specs; MCPs use env refs (#1613, #1615, #1614, #1594, #1619, #1620, #1622).
- Writes take a lock; checks catch drift and typos; models get notes; JSON and profiles keep error data (#1618, #1592, #1593, #1591, #1571, #1574, #1567).

### By tool

#### Claude Code

- MCP import and sync keep explicit `alwaysLoad` and `bareElicitationCapability` values (#1642, #1647).

#### Codex

- `sol`, `luna` and `astra` resolve to current model ids; `explain` shows them and sync notes alias changes after upgrades (#1572, #1578).

#### Continue

- MCP import replaces credentials with references; sync writes `${{ secrets.NAME }}` for Continue's `.env` files (#1619).

#### Kiro

- Hook validation accepts `SessionEnd` and names `SessionStart` for the `AgentSpawn` or `agentSpawn` alias (#1576, #1580).

### Site

- README, landing and getting started share one install, import, preview and sync quickstart (#1609).
- Errors, hook coverage, imports and Codex options match the CLI and vendor docs (#1628).
- [Why agnostic-ai](https://agnostic-ai.org/docs/why-agnostic-ai/) compares copies, one `AGENTS.md` and scripts; the old symlinks URL redirects.
- Cursor and Kiro docs explain shared skill roots and custom agent resource inheritance (#1635, #1643, #1646).

## v0.76.0 - 2026-10-01

### General

- **Breaking:** `scope`, `globs` and `paths` form a union; folders scope existing directories. For filters only, remove both scopes (#1472, #1477, #1481).
- Sync keeps user keys and files on failures, restores merged outputs and drops stale keys (#1500, #1503, #1509, #1551, #1557, #1558, #1559, #1560, #1563).
- Name `models:` tiers and protect paths across tools; accept coverage notes and see global name clashes (#1514, #1520, #1526, #1528, #1537, #1543, #1544).
- Hooks share scripts, `hook paths` reads edited files, and `hook run` tests seven tools' event data and matchers (#1512, #1515, #1531, #1546, #1553, #1568).
- Init seeds editable text; imports keep whole files; doctor checks lint and packaging; invalid MCP JSON fails (#1442, #1448, #1468, #1492, #1501, #1564).

### By tool

#### Claude Code

- An environment spec's `setup` runs once in each new Claude Code worktree, unless `x-claude.setup: false`. Delete a hand-written setup hook (#1521).
- Sync removes permission rules it no longer writes and keeps yours, and `sync --dry-run` previews the settings overlay (#1524, #1540).
- `.worktreeinclude` skips Claude runtime paths, and `gitignore.ignore-worktree-include: true` keeps the file out of Git (#1473, #1484).
- Frontmatter drops translated `readonly` and `scope`, comma `globs` become `paths` entries, and `CLAUDE.md` keeps `@AGENTS.md` with only Claude (#1470, #1488).
- `import claude` turns nested `CLAUDE.md` into scoped rules and agent models into `model.claude`, and drops `hooks: null` (#1455, #1459, #1471, #1504).

#### Codex

- Exact subtree rules write nested `AGENTS.md`; filename filters stay inline with a note. Set `nested-glob-rules: false` to opt out (#1490).
- `exec-policies-from-permissions: true` turns Bash permissions into exec policies, and `sync --dry-run` previews them (#1506, #1525).
- A project `config.toml` skips keys Codex ignores there, such as `notify`, with a note, and `environment.toml` always has `[setup]` (#1513).
- Notes name Bash `allow` rules Codex widens and agent `readonly` or `sandbox_mode` it ignores, and stop once moot (#1437, #1507, #1516, #1522).
- Sync names inactive hooks, `doctor` shows hook trust, and `import codex` strips skill headers and keeps agent models (#1482, #1485, #1486, #1502).

#### Copilot

- Agents and skills are written back where they live, such as `.github/agents/<name>.md` or `.agents/skills/`, instead of as duplicates.
- A rule's `description` goes to `.instructions.md` opening settings, and a rule with `alwaysApply: false` and no globs stays on demand.

#### Gemini CLI

- Agents with inline MCP servers load: sync writes `mcp_servers` and renames `x-gemini.mcpServers` with a note (#1538).
- `import gemini` decodes command TOML strings, so an escaped `\\(` in a prompt no longer doubles; other keys import under `x-gemini`.

#### Cursor

- Portable `allow` and `deny` rules become Cursor CLI rules in `.cursor/cli.json`; multi-word commands, `ask`, and unmapped rules get a note (#1547).

#### Aider

- Changing `rules-file` removes the old path's sync-owned `read:` entry from `.aider.conf.yml`; entries you added stay (#1562, #1565).

#### Continue

- A comma-separated `globs` string becomes one `globs` entry per pattern, so the rule loads on those files (#1470).

### Site

- The [spec format](https://agnostic-ai.org/docs/spec-format/) reference has one page per `.agnostic-ai/` folder; old links redirect.
- The [CI page](https://agnostic-ai.org/docs/ci/) installs with npm or a pinned `install.sh`; Targets covers tools with no target, such as pi (#1467, #1480).
- Target pages note Kiro CLI V3 blocking `.kiroignore` reads and VS Code 1.140 deprecating `.vscode/mcp.json` (#1539, #1545).

## v0.75.0 - 2026-09-29

### General

- Release binaries build with Go 1.26.8 instead of 1.26.0, which fixes 18 Go standard-library vulnerabilities `govulncheck` found reachable in 0.74.0 and earlier, mostly in `crypto/x509`, which `upgrade` uses over HTTPS. CI now fails on any reachable vulnerability (#1415).
- Releases carry a signed record of how each file was built and a software component list in SPDX format (an SBOM) for every archive: `gh attestation verify <archive> --repo Chemaclass/agnostic-ai` checks one, and `agnostic-ai.intoto.jsonl` on the release page holds the same attestation. `install.sh` and `install.ps1` stop instead of installing when they cannot verify the checksum, and check those build records too with `AGNOSTIC_AI_VERIFY_ATTESTATION=1` or `-VerifyAttestation` (#1414, #1417).
- `gitignore.commit` takes `<target>:<kind>`, such as `cursor:environments`, to commit a kind for one target only; `lint` warns when that target is not configured (LINT017) (#1418).
- `sync --check --against` fails on hand-written config Git tracks inside a folder the managed block ignores, such as a skill an old branch adds under `.cursor/skills/`, and names the `import` that adopts it (#1420, #1421).
- `import` scopes each environment spec to its tool with `targets: [<tool>]` when several tools keep their own environment file, so the next sync reproduces each file instead of merging one tool's dev commands or setup into the others (#1419).
- Skills keep their Agent Skills `license` on every target that writes the standard `SKILL.md` (#1419).
- The "files to commit" hint no longer lists an output you are untracking with `git rm --cached` (#1418).

### By tool

#### Claude Code

- The root `CLAUDE.md` is `@AGENTS.md` plus only your `::target claude` blocks when another target writes the root `AGENTS.md`, so Cursor, which loads both files, reads the instructions once (#1423).
- With `gitignore.enabled`, sync keeps the managed block in `.worktreeinclude` too, so a CLI, subagent, or Desktop worktree starts with the generated files and the local layer; `gitignore.worktree-include: false` opts out (#1418).

#### Cursor

- A skill's `workspaces: [apps/platforma]` also writes it under `apps/platforma/.cursor/skills/`, since Cursor loads skills only from the workspace it opens; `import cursor` sets it when a root skill links into a project directory. `lint` warns on a `scope:` key in a skill, which has no effect (LINT018) (#1423).

### Site

- A [Verify a release](https://agnostic-ai.org/docs/verify-a-release/) page shows how to check checksums, signed build records, software component lists (SBOMs), npm build records, and signed tags (#1414).
- The git hooks guide covers the first pull in a Node monorepo, before any checkout hook is installed (#1421).

## v0.74.0 - 2026-09-29

### General

- `requires` takes an exact release (`"0.73.0"`) or a range (`">=0.73.0 <0.74.0"`), so a newer binary stops with AAI-005 before it rewrites committed outputs. AAI-005 names the package manager's install, such as `pnpm install`, when the binary sits in the project's `node_modules`, and a candidate built with `-X github.com/chemaclass/agnostic-ai/internal/cli.candidateVersion=X.Y.Z` is checked as that release (#1399, #1411).
- `sync --check --against index` or `--against HEAD` compares the staged specs or the last commit with the outputs Git tracks, for pre-commit hooks and CI. It also fails on a tracked output no spec produces anymore, header or not, such as a deleted environment spec's `.claude/launch.json`; in CI, check out with `fetch-depth: 2` (#1398, #1411).
- `explain --inputs` lists every file whose change can change an output, including files a review inlines with `@path`, for a hook's trigger glob (#1411).
- With no `.sync-state`, `doctor` and `sync --check` find a headerless leftover such as `.claude/launch.json` when it still holds what the last commit's specs rendered, or what the commit that last changed it rendered. `doctor` names a leftover it cannot remove and says to delete it by hand or list it under `sync.unmanaged` (#1392).
- `sync.output-manifest: true` writes `.agnostic-ai/outputs.lock`, the committed list of generated paths and their sums. With no `.sync-state`, a tracked file it lists that no spec produces, unedited since, is a leftover `doctor --fix` removes.
- `sync --keep-edits` keeps an uncommitted edit to a tracked output when there is no `.sync-state`, such as in a new linked worktree (#1397).
- A review spec line holding only `@path` inlines that file, so a folder's `README.md` can be its review without a symlinked `BUGBOT.md` (#1395).
- One environment spec shared by several tools prints a no-effect note only for a field no enabled tool reads (#1411).

### By tool

#### Claude Code

- `import claude` turns a `launch.json` `cwd` of `${workspaceFolder}/apps/docs` into the portable `cwd: apps/docs`, and drops a bare `${workspaceFolder}` (#1400).
- `outputs.claude.settings.taskOutputMaxChars` is no longer written, since every release channel dropped it; sync removes it and says so (#1381).

#### Codex

- Environment specs write `.codex/environments/environment.toml`: `setup`, the new `cleanup`, and `setup-windows` become worktree scripts, and `dev-commands` become action buttons with an optional `icon`. A dev command's `cwd` becomes a `cd <cwd> &&` before its command, since Codex runs actions from the project root. `import codex` reads the file back (#1393, #1411).
- `lint` warns when the `AGENTS.md` chain Codex reads in one scope passes 32 KiB; `lint.codex-chain-bytes` moves the limit (#1396).
- `import codex` keeps a hand-written `## Conventions`, `## Rules`, `## Skills`, or `## Agents` section as a rule, and skips only the listings sync writes (#1391, #1411).

#### Cursor

- `import cursor` reads `.cursor/environment.json` into `environments/cursor.yaml` and keeps its `//` comments as YAML comments (#1394).

### Site

- The Claude Code page notes that Bedrock and telemetry-disabled sessions need v2.1.281 for the `AGENTS.md` fallback (#1382).

## v0.73.0 - 2026-09-28

### General

- With no `.sync-state`, `sync`, `sync --check`, and `doctor` name each leftover output and how to remove it (#1334, #1354, #1362).
- `gitignore.commit: [instructions, hooks]` keeps those kinds in Git for every target, and the block marks `allow` lines committed (#1332, #1335).
- `sync --untrack` untracks ignored outputs, `install-hook --post-checkout` syncs after checkout, and `sync --keep-edits -q` reports kept files (#1330, #1333).
- `init` pins its schema URL per release, skips default `sources:`, and creates only seeded folders; `lint` accepts bodyless environments (#1331, #1339).
- Imports point at `.agnostic-ai/` sources and add no rules on rerun; `doctor --check-references` resolves repo-root links (#1326, #1338, #1342, #1349).

### By tool

#### Claude Code

- Environment `dev-commands` write `.claude/launch.json` preview servers, and `import claude` reads them back; `lint` checks each entry (#1340).
- A fresh `import claude` syncs and lints cleanly, keeps Codex-ready hooks unpinned, and names `.claude/` files to delete (#1327, #1328, #1329, #1336).

#### Codex

- Review specs reach the root and scoped `AGENTS.md` as a `## Code Review Rules` section, and `import codex` reads it back (#1341).
- `import codex` names nested section rules after their scope, such as `api-tests.md`, not `tests-2.md` (#1337).

#### Copilot

- Hook notes say what each camelCase event's `matcher` tests, such as the agent name on `subagentStart`, and flag an invalid regex (#1377).

#### Cursor

- Environment specs take `setup` and `setup-windows` for new worktrees, written to `.cursor/worktrees.json`; `import cursor` reads it back (#1339).

#### Gemini CLI

- `import gemini` names nested section rules after their scope, such as `api-tests.md`, not `tests-2.md` (#1337).

### Site

- A compare page shows two or three targets side by side: each spec kind's state, file format, and the paths a real sync writes, in a shareable URL (#1355).
- The Factory page notes that its three command lists are deprecated in favor of `permissionRules`, which `x-factory.permissionRules` reaches (#1376).

## v0.72.0 - 2026-09-28

### Added

- Global settings `permissions.default-mode` sets Claude Code's user permission mode for matching spec targets (#1245).
- `sync --keep-edits` preserves and reports outputs edited since the last sync, including when run from a git hook (#1271).

### Changed

- `import` skips all `node_modules` directories, including scoped rules and skills for Windsurf and Antigravity (#1307).
- OpenHands `sync --global` carries remote MCP `api_key` as a Bearer header and reports unsupported `timeout` (#1306).
- Imported ignore specs target their source tool, avoiding unsupported warnings from other targets (#1274).

### Fixed

- Scoped imports keep Codex and Gemini text without duplicates, and sync adopts nested instructions (#1267, #1268, #1269, #1292, #1302, #1314).
- Import skips excluded dirs and reads in-project skill links; validation rejects `node_modules` scopes (#1265, #1266, #1273, #1321).
- Scoped output keeps its parent directories visible in Git, and ignore patterns survive Prettier (#1264, #1275, #1304).
- Previews list files, sync honors JSON, drift reports separate edits, and Cursor reviews import and appear in doctor (#1270, #1272, #1276, #1280, #1305).
- Codex settings stay outside overlay tables, and Gemini copies hook scripts stored under other tools (#1303).

### Removed

- Project sync removes legacy OpenHands `config.toml` MCP output, which current releases ignore. Use `sync --global` (#1259).

### Site

- The landing explorer pairs source specs with native Claude Code, Codex, and Gemini files; shared links show a new preview image.
- Guides cover OS-specific installation, upgrades, version pinning, and git hooks for Node monorepos and worktrees.
- Docs code blocks use the full content width and larger text.

## v0.71.0 - 2026-09-28

### Added

- `import --global` turns the model, effort, and MCP servers your tools hold into home specs that the next `sync --global` adopts unchanged (#1243).
- `sync --global` installs MCP servers from `mcps/` for eight tools, and hooks and `x-augment` keys in `~/.augment/settings.json` (#1242, #1246, #1252, #1253).
- `sync --global` sets the default `model` and `effort` for five tools from `settings/`; `lint --global` flags a rejected effort (LINT014) (#1240, #1242).
- An `x-<target>` block in a global settings spec sets that tool's own user keys, such as `x-codex.model_reasoning_summary` (#1242).
- `sync --global` takes `--plan` and `--json`, and `explain --global` shows where any global spec lands, down to the key (#1240, #1242, #1244).

### Changed

- OpenHands `config.toml` `[mcp]` output is deprecated: current releases ignore it and the next release drops it. Use `sync --global` (#1252, #1259).
- Settings `model` takes a per-target map with an optional `default`, like agent `model`, so Codex and Claude can get different models (#1240).
- `sync --global` writes through a symlinked user file such as a `CLAUDE.md` kept in dotfiles, and keeps the link (#1242).

### Fixed

- `sync --global` keeps the key order of hooks you wrote when it rewrites a hooks file such as `~/.claude/settings.json` (#1260).
- `sync --global --check` no longer fails right after a sync that removed a target's last file, and a user file sync created goes once empty (#1248, #1256).
- `lint` no longer warns that every settings spec is empty (LINT001) (#1240).

## v0.70.0 - 2026-09-27

### Added

- Hooks see `AGNOSTIC_AI_TARGET`, so one shared script knows which tool ran it (#1226).
- `requires: ">=0.70.0"` in `agnostic-ai.yaml` stops an older binary before it writes anything (AAI-005) (#1214).
- The global home reads `targets` from its own `agnostic-ai.yaml`, and `install-hook --global` gates its commits (#1210, #1213, #1223).
- `lint` warns when a target loads too many words per session or a description runs long (LINT011, LINT012), and on typos like `glob:` (LINT007) (#1205, #1225).
- `readonly: true` restricts Claude Code agents, and `disable-model-invocation` keeps a Codex skill manual-only (#1211, #1212).

### Changed

- Cline, Kiro, Qoder, Kilo Code and Augment no longer load always-on rules twice via `AGENTS.md`. Run `agnostic-ai sync` to drop old copies (#1235).
- `sync` ends with what it changed, and warnings repeated from the last run collapse into one line; `-v` shows them (#1194, #1196).
- Errors print their fix, and `why` traces every entry point to `.agnostic-ai/AGNOSTIC_AI.md` (#1206, #1207).
- `sync --global` stops on a hand-written hook with a source hook's matcher and command but other settings. Remove it or match the source (#1215).
- A Codex skill whose bundled `agents/openai.yaml` is not a YAML mapping fails `sync`. Fix that file (#1212).

### Fixed

- Exec-form hooks on Codex, Gemini, and Cursor ran a bare interpreter that read the event JSON as code. `args` now go into the command, quoted (#1229, #1230).
- A `globs` list now scopes a rule on every target, and a brace set like `*.{ts,tsx}` stays one pattern (#1238).
- `sync --global` keeps hook `args` for Claude Code and Qoder, and writes Gemini hook timeouts in milliseconds (#1229, #1231).
- `sync --global` recovers from a lost state file or a deleted hooks file, and refuses state recorded under another `HOME` (#1208, #1215).
- `install-hook --shared`, a mistyped `sync -t`, and shared skill folders with bundled files work as documented (#1195, #1197, #1223).

### Site

- The landing page plays the one-minute explainer video on click, and the header has the new hub logo and a GitHub button (#1221, #1233, #1237).
- The `why` guide moved to `/docs/trace/`; the old URL redirects (#1191).

---

## v0.69.0 - 2026-09-26

### Added

- Project specs in `.agnostic-ai/local/` override shared ones, its `AGNOSTIC_AI.md` extends every entry point, and it stays gitignored (#1172).
- A local spec edits one field of a shared spec and keeps the rest; a `::parent` line in its body extends the shared body (#1177).
- Agents map `readonly: true` to Factory's `tools: read-only` and no inherited MCP servers, overriding a portable tools list (#1162).
- OpenHands: a shttp MCP server's `oauth` field (or `auth: oauth`) writes `auth = "oauth"` in `config.toml`, and import reads it back (#1157).

### Changed

- Specs in `~/.agnostic-ai/local/` merge into shared ones instead of replacing them. Set a field to `null` to drop it. (#1177)

### Fixed

- `import` keeps `.agnostic-ai/local/` specs, hooks, and scripts out of the shared source, and leaves shared specs and settings untouched (#1174, #1185).
- `sync --watch` sees config, overlays, `AGNOSTIC_AI.md`, and source dirs created or recreated mid-session, and polls when events drop (#1179, #1184, #1188).
- `.junie/AGENTS.md` honors `sync.resolve-imports`, legacy `rules-file` entry points get local instructions, and `sync --watch` sees a new local layer (#1172).
- Global sync writes the Codex skill policy file and warns when a manual-only skill stays model-invocable on a target (#1156).

## v0.68.1 - 2026-09-25

### Fixed

- Global sync respects target filters on hooks and skills, and removes managed hooks when their target is excluded (#1148).
- Global sync renders skill metadata per target, keeps shared skill directories neutral, and preserves bundled assets (#1150).

### Added

- Agents map `readonly: true` to Codex's read-only sandbox and report a coverage note on targets that drop `readonly` (#1149).
- Global sync loads personal overrides from `local/`; `list --global` shows each effective spec's layer (#1153).

### Site

- Target reference pages explain current behavior more directly and correct the Factory settings merge key list.

## v0.68.0 - 2026-09-25

### Changed

- Noninteractive `init` enables detected tools or the default set. Pass `--all` to enable every target (#1136).
- Unsupported-kind warnings suggest removing unused `targets:` before suppressing them with `on-unsupported: silent` (#1135).

### Added

- Cursor: `sync` warns when generated `BUGBOT.md` files exceed Bugbot's 30,000-character file cap or 100,000-character review budget (#1125, #1126).

### Fixed

- `init` and `import all` detect a root `CLAUDE.md` or `GEMINI.md` as an existing project (#1137).
- `import all` and `--dry-run` skip entry files linked outside the project and report them as skipped (#1138, #1139, #1141, #1142).

### Project

- Vendor watch filters page chrome and labels meaningful vendor docs changes in its daily issue (#1127).

### Site

- The README leads with setup and daily commands; the hook guide has a runnable Claude and Codex example.

## v0.67.0 - 2026-09-24

### Added

- Antigravity: a `scope`d rule writes to `<scope>/.agents/rules/<name>.md` instead of being skipped (#1114).
- Kilo: hook specs write as `.kilo/plugin/<name>.ts` modules Kilo loads at startup (#1105).
- A daily `vendor-watch` workflow opens one issue listing targets whose vendor docs moved, with no AI or API key (#1119).

### Changed

- Antigravity: the entry point moves to `.agents/AGENTS.md`; the old `.agent/AGENTS.md` is kept as `.bak`. Run `agnostic-ai sync` and commit the move (#1114).

### Fixed

- Antigravity: every rule carries the `trigger` opening settings Antigravity requires. Without it, Antigravity discarded every rule sync wrote (#1113).
- Antigravity: `manual` and unknown triggers survive `import` and sync, and the size note uses the documented 24,000-byte cap (#1113, #1114).
- OpenCode, Kilo: plugin hooks run commands unchanged, match tool names exactly, block only on exit 2, and skip disabled hooks (#1110).
- Import: Windsurf finds scoped rules under any directory and honors `outputs.windsurf.rules-dir`; an unreadable folder no longer half-imports (#1123).
- Target audits hash vendor pages the same on macOS and Linux, ignore fetch noise and site chrome, and read cross-target notes again (#1119, #1122).

### Site

- The playground is simpler: edit a spec and watch five tools' output as you type. Settings specs render, and samples show per-target model and effort.
- Docs: the sidebar lists every target, the matrix drops two rarely read columns, and the Windsurf page calls `.windsurfignore` legacy (#1116).
- The landing hero keeps its rail labels inside the hero on wide screens and on one row on narrow ones.

## v0.66.0 - 2026-09-23

### Added

- Settings `effort`: one repository default reasoning effort for Claude, Copilot, Codex, and Factory, filled by `import` (#1069, #1089).
- Global sync writes native agents for 18 targets, including a Copilot agent's `effort` (#1033, #1073).
- Previews: `sync --global --check --diff`, `import --dry-run --diff`, `compare <a> <b>`, and `explain --file` (#1034, #1035, #1036, #1083).
- Import: `import openhands` and `import factory` read files each tool reads back (#1055).
- Debugging: `doctor --check-references` finds broken skill links, and VS Code opens a file's source spec (#1037, #1038).

### Changed

- Continue skills move to `.continue/skills/<name>/`. Run `agnostic-ai sync` and commit the move (#1043).
- `import` writes each tool's settings to `settings/<target>.yaml`. Delete an old `settings/imported.yaml` after re-importing (#1096).
- Global sync honors root variables such as `CLAUDE_CONFIG_DIR` and skips a target it cannot write. Delete files under the old root (#1033).
- Target audits hash JSON with sorted keys and read Kiro's Powers pages (#1092, #1093).

### Fixed

- Global sync stops before it overwrites a hand edit or drops `~/.copilot/settings.json` comments; `--backup` keeps a copy (#1082, #1098).
- Global sync leaves unchanged settings files alone, keeps key order, and names files it would remove (#1084, #1090, #1091).
- Import: `--dry-run` writes nothing, `import all` skips tools without an importer, and a single-file `.clinerules` imports (#1046, #1052, #1057, #1060, #1064).
- Coverage notes: sync reports every dropped agent `effort` or `mcpServers`, and a hook `once` that Claude or Qoder ignore (#1066, #1072, #1078).
- Adapters: Qoder rules keep activation, Factory keeps `mcpServers: []`, `why` follows symlinks, VS Code reads `agnostic-ai.yaml` (#1029, #1047, #1049, #1075).

### Site

- Target pages for Amp, Kiro, Devin, Cursor, and Copilot document new vendor behavior (#1030, #1067, #1068, #1079).
- Docs code blocks have a Copy button, and the agent setup prompt is readable in light mode.
- The home diagram is shorter and shows `effort`; the updates archive shows six editions per page.

## v0.65.0 - 2026-09-22

### Added

- Codex agents map the portable `effort` to `model_reasoning_effort`; an integer budget raises a coverage note (#1016).

### Changed

- The Amp target page and adapter doc note that Amp also loads skills from Claude Code's directories by default, and name the settings that change it (#1023).
- Target audits fetch each vendor page once and hash it against `scripts/target-audit/sources.lock`, so auditors read only pages that moved (#1017).

### Fixed

- Windsurf (Devin) agents and permission rules granting only `Write` now use `write`, not `edit`, so they no longer also grant edit capability (#1022).
- A sync then `import` no longer deletes opening settings a target cannot store, such as `argument-hint`, `allowed-tools`, `tools`, or `effort`.
- `sync` prints the Devin shared `.agents/agents/` coverage note once and stops repeating it while it is unchanged (#1014).
- The Amp docs drop a settings-schema property count that goes stale; the Kilo and Copilot citations point at pages that still carry those sections (#1024).
- npm releases allow about 20 minutes for publish-time scanning before reporting a package missing (#1013).

### Site

- The home page uses its full width: the source spec runs across the top, with each target's generated file beside the target list.
- Code blocks, generated files, and the closing call to action share a dark background that distinguishes them from the surrounding prose.
- The header reads Home, Docs, Targets, Updates, Playground, underlines the current section, and moves the version badge and GitHub button to the footer.
- The docs sidebar marks the current guide, the guide index reads as cards, and an `x-<target>` heading no longer breaks the table of contents (#1015).
- The targets page leads with the capability matrix, the README links each install channel, and releases before v0.50.0 move to `docs/CHANGELOG-archive.md`.

## v0.64.1 - 2026-09-21

### Changed

- npm platform packages use the project's `@agnostic-ai/<os>-<cpu>` organization scope instead of the maintainer's personal scope.

## v0.64.0 - 2026-09-21

### Changed

- `npm install agnostic-ai` downloads nothing, so it works offline and under `--ignore-scripts`. Pin with `agnostic-ai@0.62.0`; repair a global copy with `npm install -g agnostic-ai --force --include=optional` (#942).
- A release publishes the six platform packages before their parent, so a partial publish fails instead of tagging a prerelease as npm's `latest` (#942).
- The Homebrew tap pushes the cask itself every half hour, so this repository no longer needs a tap secret (#920, #943).
- Target audits reuse one issue index, load vendor references by target, and fit available worker slots.

### Added

- `agnostic-ai lint` warns (LINT009) on an allowed `Bash(...)` rule with a mid-command `*`, such as `Bash(git * main)`, which also approves inserted options.
- Gemini writes and imports default-model settings, and Qoder writes HTTP and prompt hooks (#998, #1005).
- This repository now uses the three spec kinds it previously left unused: `ignore`, `review`, and `environment` (#980).

### Fixed

- Claude rejects disabled project MCP servers and preserves manual rejection entries when re-enabled (#997).
- Import preserves Cline and Continue rule conditions, both Cline rule roots, and compatible Junie, Warp, and OpenCode skills (#999, #1000, #1001, #1002).
- Factory keeps scoped skills in their project areas, and Trae rejects invalid native agent names (#1004, #1006).

### Site

- The site builds on Zola 0.23.6: templates moved to Tera 2 components, and three site tests that silently skipped on a mismatched local Zola now run (#970).
- The playground's kind picker, landing page, and README explain each of the ten spec kinds and link to its definition (#980).
- The landing says the same things in fewer words and drops two installers it never rendered (#977, #991).
- The targets index records Cursor's default-on compatibility hooks and required `type: stdio` field (#1007).

## v0.63.0 - 2026-09-20

### Added

- An agent's `effort` takes a per-target map like `model` does: `effort: {claude: xhigh, qoder: 8000, default: high}` (#968).
- Settings specs take an `x-<target>` block, so a key such as `x-factory.sandbox` reaches that target's settings file (#949).
- Amp accepts settings specs: `x-amp` keys merge into `.amp/settings.json`, and each portable field reports why Amp has nowhere to put it (#950).
- Factory gets the portable permission policy: `ask` still prompts, and `deny` cannot be approved (#948).
- Qoder gets an agent's `memory` scope, `import kiro` reads `.kiro/hooks/*.json`, and the npm package ships a signed record of how the package was built (#937, #952, #953).

### Changed

- The release mints its Homebrew token per run from a GitHub App scoped to the tap, falling back to the stored `HOMEBREW_TAP_TOKEN` until the App exists (#943).
- The npm package points its homepage at agnostic-ai.org and widens its keywords from nine to twenty (#937).

### Fixed

- An `x-<target>` settings key merges with the translated policy instead of deleting it; a structure that cannot merge produces a coverage note (#966, #974).
- An `x-<target>` hooks block merges with the generated one event by event; a permission key with an invalid structure produces a coverage note (#976).
- OpenCode and Devin permission rules use vendor names: `mcp__<server>__<tool>` becomes `<server>_<tool>`, and `WebSearch` becomes `web_search` (#947, #951).
- Installing the latest release no longer fails with HTTP 403 on a shared IP: the install scripts and `upgrade` skip the rate-limited GitHub API (#940).
- The npm wrapper handles four previously failing download cases and exits `128 + signal` when killed (#936).
- An integer `effort` raises Factory's coverage note, `brew` drops a cask deprecation, and `update` reports only the PATH copy that wins (#933, #937, #968).

### Site

- The hero shows one agent spec and the five files each tool reads a real `sync` produces from it, and stays still under `prefers-reduced-motion` (#967).
- The landing reads lighter on a phone: the six-column matrix collapses to five chips, and the nav keeps only this site's pages.
- The spec-format page covers per-target `model` and `effort` in one section, and `spec.schema.json` types `model` as a map or a string (#968).
- Four target pages drop claims their vendors do not make, on Copilot, Claude, Cursor, and MCP `roots` (#955, #956, #957, #959).
- Installation lists the two package managers that work today, the talk demo moves to `/docs/#demo`, and the release shows beside the wordmark (#920).

## v0.62.0 - 2026-09-19

### Added

- OpenCode and Kilo Code get your portable permission policy, Kilo also gets agent `tools` lists, and `import` reads them back (#890, #922).
- Hook specs reach OpenCode as plugin modules in `.opencode/plugins/` and Cline as one script per event in `.cline/hooks/` (#889, #892).
- `import goose` reads everything sync writes, `import trae` reads `.trae/hooks.json`, and `import cline` reads `.agents/skills/` (#889, #894).
- Copilot gets `disabledMcpServers`, hook `cwd` and `env`, and a per-server MCP `tools` allowlist on Copilot CLI (#888).
- A settings `model` reaches Factory at `<project>/.factory/settings.json`, the documented project tier (#891).
- `agnostic-ai import all` detects a Goose project from `.agents/plugins/` or `.agents/REVIEW.md`, not only `.goosehints` (#906).

### Fixed

- Cline agents load again: they write as `.cline/agents/<name>.yml` with the opening settings Cline requires, and `import` reads both that and the old `.md` (#886).
- Sync always writes `CLAUDE.md`, so Claude Code never falls back to codex's `AGENTS.md`; `import claude` reads the files Claude Code loads (#885, #893).
- An exact `Bash(cmd)` in a `deny` list now blocks the command on Windsurf instead of being dropped and leaving it unblocked (#887).
- `import augment` reads your permission policy again instead of skipping every rule (#912).
- `sync` no longer fails on Windows when two targets write the same shared directory (#918).
- Copilot, Junie, and Codex report a coverage note naming where each keeps permission rules, instead of dropping the policy in silence (#917, #923).
- Cursor stdio MCP entries carry the required `"type": "stdio"`, and `validate` flags the undocumented copilot hook `SubagentStart` (#888, #895).
- Antigravity: `sync --global` writes skills to `~/.gemini/config/skills/`, and a rule over the 12,000-character cap reports a coverage note (#896).
- `agnostic-ai import antigravity codex` no longer rejects a source the error message calls supported (#905).
- `validate` flags a kiro hook spelled `AgentSpawn`, which Kiro CLI 3.0 documents nowhere, and accepts `Manual`, which it does (#907).
- A release checks that Homebrew and npm serve the new tag, instead of reporting success when a missing token skipped the push (#920).

### Site

- Site search ranks a page ahead of its own sections, matches text anywhere on a page, folds plurals, and caps one page at three of ten results.
- Target pages drop stale claims about Cline, Trae, Junie, aider, and goose (#897).
- The Claude Code plugin has a README, and the settings spec page names the right targets for `permissions` and `model`.

## v0.61.0 - 2026-09-18

### Added

- Portable permission lists reach Windsurf's `.devin/config.json` and Augment's `.augment/settings.json`, and `import` reads them back (#856, #872).
- Point a per-kind output key into `.agents/plugins/<name>/` and Antigravity ships a workspace plugin, manifest included (#810).

### Fixed

- Cline rules reach the model again: they write to `.clinerules/`, the only path Cline reads, not the unread `.cline/rules/` (#853).
- A moved Claude Code directory round-trips: `import`, `doctor`, and the per-kind `agents-dir` and `skills-dir` keys all follow `outputs.claude.dir` (#852).
- Copilot's `{{rules_dir}}` resolves from `outputs.copilot.instructions-dir`, the key it reads, so a spec body names the directory sync writes to.
- Copilot and Cursor import every project skill directory their vendors document, so a repo on the shared `.agents/skills` layout keeps its skills (#854).
- MCP entries match vendor docs: no `ws` server on Augment or Qoder, no `disabled` on Junie, and `args` on every Warp stdio entry (#855, #858, #859).
- Qoder and Factory get per-agent `effort` and `mcpServers`, and Qoder also gets `permissionMode` and scoped `hooks` (#812, #824, #825, #826).
- `outputs.kilo.skills-dir` is registered in `skills.paths`, and a Goose skills-only bundle gets its manifest (#861, #862).
- Windsurf ignore specs also write `.windsurfignore` for agent file access, and sync reports the agent profile Devin would load twice (#863).
- `disable-model-invocation`, `color`, and Antigravity rule activation report a coverage note where a target cannot honor them (#811, #864, #865).
- Sync refuses an OpenCode skill or Junie agent name the vendor's regex rejects, instead of writing a file the tool never loads (#857).
- Cursor hooks filtering `beforeTabFileRead` or `afterTabFileEdit` no longer raise LINT005, since the vendor's matcher table documents both (#860).
- Two fork pull requests on branches with the same name no longer cancel each other's CI run (#850).

### Site

- Cursor runs `.claude/settings.json` hooks by default now that both settings needed to enable them are gone, so a repo syncing claude and cursor runs every hook twice (#865).
- The `/updates/` target filter closes on an outside click, on Escape, and when focus leaves it.
- The docs drop throat-clearing and repeated facts, and the Antigravity page moves to the vendor's current URLs (#865).

## v0.60.0 - 2026-09-18

### Added

- `agnostic-ai init --demo` seeds a `memory-curator` skill for Claude Code and Qoder that proposes memory merges and deletions for you to confirm (#842, #843).

### Fixed

- The managed `.gitignore` block ignores Claude Code's machine-local `agent-memory-local/`, not the shareable `agent-memory/` (#841).
- A nested `outputs.<target>.dir` such as `vendor/.claude` no longer ignores that whole directory in the managed `.gitignore` block (#846).
- `outputs.claude.dir` now moves rules, commands, and the `{{rules_dir}}` path variables with the rest of the tool directory (#849).
- `import crush` no longer writes a hook spec outside the hooks directory when a hook is named `../escape` (#831).

### Site

- Search across every guide, target page, and update, on Cmd/Ctrl+K or `/`.
- The targets reference is one page per target at `/docs/targets/<id>/`, with the capability matrix on the index and old deep links redirecting.
- The spec format, CLI, and configuration references are half their former length, and agent memory and the memory boundary are documented.
- The landing page states the four principles, answers "why not just symlink one file?", and plays the talk demo behind a click-to-play poster.
- Layout fixes: a readable measure, no sideways scroll from long inline code, 32px tap targets, the full sitemap, and search against a local `zola serve`.

## v0.59.0 - 2026-09-16

### Added

- `agnostic-ai verify` fails CI on stale generated output and fingerprints the harness for a project-owned verifier (#834).
- Portable model settings round-trip through Codex, Copilot, OpenCode, Junie, Qoder, and Kilo, plus allow, deny, and ask permissions on Qoder (#806, #827).
- Goose and OpenHands write project agents to `.agents/agents/<name>.md`, and Goose hooks write an Open Plugins package across 12 events (#631, #629).
- Amp environment specs write `.agents/setup` scripts and supervised `.amp/services.yaml` services (#637).
- Augment and Factory write commands, Augment writes `.augmentignore`, and scoped skills stay scoped on Codex, Cursor, Warp, and OpenCode (#630, #808, #805).

### Changed

- Antigravity agents move to the documented `.agents/agents/<name>/agent.md` layout, and sync migrates managed legacy flat files (#717).

### Fixed

- Codex imports package-style MCP server names containing `/` without splitting them across files (#711).
- Amp, Cline, and Windsurf import every documented skill path, with bundled assets, file modes, and Windsurf `triggers` preserved (#821, #823).
- Hooks keep their native handlers: Claude `continueOnBlock`, Copilot HTTP and `sessionStart`, and Zed `create_worktree` (#804, #629, #817).
- Factory and Windsurf skip unsupported WebSocket MCP entries instead of writing invalid tool-specific configuration (#809, #816).
- Kiro keeps an `x-kiro.name` display name alongside the standard filename, and Amp and Copilot audits track their current vendor sources (#807, #822).

### Site

- `agnostic-ai.org` is the main site, built with Zola 0.22.0 from shared templates, with legacy URLs and feed identifiers stable.
- User guides live at `/docs/` from the same Markdown as the repository and `llms-full.txt`, and `/agent-setup.txt` gives a coding agent a safe setup path.
- The landing page leads with a copy-ready install command, a three-step activation path, and a ten-target comparison.
- The capability matrix filters and shares comparisons by URL; the playground covers all ten spec kinds; CI checks both against adapter declarations.
- Each release ships a briefing kept apart from verified upstream news, and the updates archive filters editions by target and search term.

## v0.58.0 - 2026-09-14

### Added

- `agnostic-ai upgrade --version v0.56.1` installs one named release instead of the latest, downgrades included, for standalone binary installs (#800).
- Hook specs reach Antigravity's `.agents/hooks.json`, keyed by definition name, and `validate` checks its five event names (#629).
- `agnostic-ai update` is an alias for `upgrade`, with the same `--run` and `--check` flags.
- The `agent-context` skill works globally without project agents and guides root setup and context reviews (#793).

### Changed

- `make tools` installs the golangci-lint version CI runs, and `make lint` names a stale binary instead of failing with a decode error (#749).

### Fixed

- `agnostic-ai upgrade` and `update` install the latest release by default, checksum-verified and replaced in place; `--check` stays read-only.

## v0.57.0 - 2026-09-14

### Added

- `sync.unmanaged` lists user-owned output paths that sync, `doctor`, the ledger, the `.gitignore` block, and `revert` all leave alone (#781).
- `::target` fences work in `.agnostic-ai/AGNOSTIC_AI.md`, so a fenced paragraph reaches only the entry-point files a listed target reads (#781).
- Claude writes and imports HTTP, MCP-tool, and prompt hooks; Cursor writes native prompt hooks (#767, #768).
- Ignore specs reach Crush's `.crushignore` and Kilo's `.kilocodeignore`, and review specs reach Goose's `.agents/REVIEW.md` (#770, #773, #771).
- Continue imports JSONC MCP maps, and Zed, Warp, and Antigravity import native skill folders with bundled assets (#764, #765).

### Fixed

- Hook scripts from `.agnostic-ai/scripts/` go through the sync session, so a failed sync rolls them back and deleting the hook sweeps the script (#789).
- Deleting a skill removes its bundled files from every target, and sync stops leaving stale output or flagging every prior output as an orphan (#781, #785).
- `::target` fences survive `import`, pass `validate` with external adapters, and leave no blank line when dropped (#781, #790).
- Sync keeps what it does not own: VS Code `inputs` and `sandbox`, extra MCP options, and hand-authored ignore file order (#757, #769, #763, #774, #775, #761).
- Native output matches what each tool loads, on Gemini hooks, Zed skill names, and Kiro timeouts and actions (#762, #766, #772).

## v0.56.1 - 2026-09-12

### Fixed

- `curl -fsSL ... | bash` installs again, and a run piped into `/bin/sh` no longer exits 0 having installed nothing.

## v0.56.0 - 2026-09-12

### Upgrade notes

Three changes make a previously green repo fail. All three are deliberate.

- `lint` now errors on an MCP spec missing `command:` or `url:` (LINT008). The entry was dead on every target and nothing said so.
- `sync` now fails with `AAI-103` rather than overwriting a hand-authored ignore file. Run `agnostic-ai import <target>`, then sync again.
- Gemini agents move to `.gemini/agents/`. Set `outputs.gemini.emit-agents-as-commands: true` to keep typing `/name`.

### Added

- Hook specs reach five more targets: Copilot (`.github/hooks/agnostic-ai.json`, 14 events), Factory, Trae, Crush (`PreToolUse` only), and Augment (#629).
- Hook specs accept `args` to run in exec form, so a path with a space or `$` runs as written on Claude Code, Qoder, and Copilot (#732, #746, #755).
- Ignore specs reach Kiro (`.kiroignore`), Trae (`.trae/.ignore`), and Junie (`.aiignore`) instead of skipping with a warning (#728).
- Gemini agents write as native subagents at `.gemini/agents/<name>.md`, invokable with `@name` and listed by `/agents` (#733).
- `lint` reports an MCP server missing the field its transport requires, which targets wrote as a dead entry or dropped (LINT008, #747).

### Changed

- Gemini agents stop writing `.gemini/commands/<name>.toml` and sweep old copies; set `outputs.gemini.emit-agents-as-commands: true` to keep `/name` (#733).
- Qoder hook events sort in the vendor's own order, so `.qoder/settings.json` changes bytes once for a project mixing documented and custom event names (#744).

### Fixed

- `sync` fails with `AAI-103` instead of overwriting a hand-authored ignore file on seven targets; run `import <target>` to read it into an ignore spec (#754).
- `sync` no longer deletes every user-authored key in a JSONC config such as `kilo.jsonc`, credentials and permission settings included (#725).
- `import gemini` reads `.gemini/commands/*.toml` again, after #748 made one subagent in a project hide every command (#750).
- Continue MCP servers match its schema: `streamable-http` for `type: http`, `headers` under `requestOptions`, and a coverage note for `ws` (#726, #730, #739).
- Warp skips an MCP entry with nothing to launch, Crush accepts each documented event spelling, and Codex round-trips `startup_timeout_ms` (#731, #735, #753).
- `sync -t amp` stops writing Agent specs to the directory Amp's own migration tells users to delete, and sweeps what a previous sync left there (#727).
- `validate` accepts Qoder's documented hook events and Cursor's matchers, and a Kilo command named `goal` raises a coverage note (#734, #736, #744).
- Docs fix stale vendor claims and warn that `claude` plus `copilot` can run a hook twice through `.claude/settings.json` (#737, #745, #755, #756).

## v0.55.0 - 2026-09-10

### Added

- Windsurf hooks write to `.devin/hooks.v1.json` across eight events, `type: prompt` included, and `import windsurf` reads them back (#629).
- Qoder hooks write to `.qoder/settings.json` across 23 events, matching Claude Code's tool-name matcher vocabulary (#629).
- Kilo Code and Qoder commands write natively, with the `description` opening settings each vendor requires; both previously skipped with a warning (#630).
- Trae rule opening settings merges `x-trae` custom keys such as `scene: git_message`, which never reached a rule file before (#635).

### Fixed

- Kiro skills write natively to `.kiro/skills/<name>/SKILL.md` with bundled assets, and a stale flattened copy in steering is swept (#642).
- `import codex` reads inline hooks in the vendor's documented nested shape, which previously imported as zero hooks (#669).
- Docs list every target that writes hooks and commands natively, after both enumerations drifted behind the adapters (#629, #630).
- Amp, Junie, Trae, Kiro, Warp, and Cursor docs drop stale vendor citations and add vendor-confirmed fields (#647).

## v0.54.0 - 2026-09-10

### Added

- `new rule --scope` adds directory-specific rules with native scoped output for 19 targets, kept out of root instructions (#704).
- The site and playground move onto a single amber accent on ink, with every foreground/background pair checked against WCAG AA.

### Changed

- Docs start with a first-rule tutorial and dedicated installation, migration, and troubleshooting guides, plus a runnable scoped-context walkthrough.

### Fixed

- Codex: an MCP server name with a package-style character no longer writes a TOML header that breaks every server in the file (#706).
- Windsurf: `outputs.windsurf.workflows-dir` warns instead of writing files nothing reads, since Devin removed the only agent that ever read a Workflow (#707).
- Junie docs name `allowPromptArgument` as vendor-documented, and the Kiro MCP comment drops an implied confirmation it never had (#708).

## v0.53.0 - 2026-09-09

### Added

- OpenHands hooks write to `.openhands/hooks.json` across six events; a matcher copied from a Claude spec raises a coverage note (#629).
- Codex and Copilot MCP entries keep documented keys they dropped before, including Codex `oauth` and VS Code `envFile` and `sandboxEnabled` (#692).
- Codex hooks gain `type: mcp_tool`, which calls a connected server's tool instead of running a shell command (#693).
- The site is findable: canonical URL, Open Graph and Twitter cards, structured data, `llms.txt`, `sitemap.xml`, and `robots.txt`.

### Fixed

- `sync --jobs` no longer fails intermittently with `invalid argument` on macOS when two targets share a directory (#701).
- Warp: sync warns when a hand-authored `WARP.md` sits beside the generated `AGENTS.md`, since Warp reads `WARP.md` first and ignores synced rules (#691).
- Cursor skills accept `icon` and `color` directly; previously, those documented fields required `x-cursor` (#694).
- The generated entry-point body offers `.geminiignore` instead of the `.aiexclude` this tool stopped writing in #625 (#651).

## v0.52.1 - 2026-09-07

### Changed

- The npm publish gates on the release archives, not on every package-manager push, and skips a version already on the registry, so a re-run is safe.

## v0.52.0 - 2026-09-07

### Added

- `sync --global` installs user-level instructions, rules, hooks, and skills from `$AGNOSTIC_AI_HOME` at the documented path of 22 of 25 targets (#680).
- Codex MCP servers write per-tool sub-tables from a `tools` map, covering `output_token_limit` and the per-tool approval override (#678).
- `outputs.claude.settings.bashOutputMaxChars` and `.taskOutputMaxChars` raise how much output Claude Code keeps inline, up to 128K characters (#679).

### Changed

- Ordinary project sync no longer loads `~/.agnostic-ai/` as a low-precedence spec layer; it is now the explicit global source for `sync --global` (#680).
- Crush docs record that `crush.json` is the vendor's deprecated legacy format, merged with `crushrc`; generated output is unchanged (#674).

### Fixed

- `sync --global` removes a hooks file left with nothing in it instead of writing `{"hooks": {}}`; a file holding other keys is kept (#680).
- `sync --jobs` no longer fails intermittently on a directory two adapters share.
- Kiro and Antigravity docs record a conflict between two vendor pages and drop a stale "stays unconfirmed" note (#675).

## v0.51.0 - 2026-09-04

### Added

- MCP servers stop dropping vendor-documented fields on ten targets, such as Claude Code `timeout` and Kiro `oauth` (#634, #641, #661).
- Augment MCP servers merge into `.augment/settings.json` under `mcpServers`, keeping the file's other settings (#633).
- Copilot MCP servers also write to `.github/mcp.json`, the file Copilot CLI reads; override with `outputs.copilot.cli-mcp-file` (#646).
- Agents reach the subagent loader on Windsurf, Trae, and Antigravity with `model` and `tools`; stale `agent-<name>.md` rules are swept (#638).
- Windsurf maps an agent's `tools` onto Devin's own names under `allowed-tools`; on Antigravity, set `x-antigravity.tools` (#638).
- Windsurf writes the shared root `AGENTS.md` that Devin CLI reads, so unscoped rules reach a windsurf-only repo (#645).
- Factory and Goose write skills to the shared `.agents/skills/` tree; neither could write skills before (#632).
- OpenHands writes a scoped rule as a path-triggered `.agents/skills/<name>/SKILL.md`, so it loads only for matching files, not always from `AGENTS.md` (#643).
- OpenHands writes an environment spec's `install` field as `.openhands/setup.sh`, the vendor's repository setup script (#662).
- Codex hooks accept `async: true` to run in the background, and `import codex` reads it back (#636).

### Changed

- Qoder MCP servers move from `.mcp.json` to `.qoder/settings.json`. In a Qoder-only project, delete the leftover `.mcp.json`, which still outranks it (#641).
- Warp MCP servers stop writing `description`, `disabled`, and `roots`, which Warp ignores; use `x-warp` to keep one (#641).
- Codex's sweep of its old `.agents/agents/` tree only removes `.toml`, so it no longer deletes Antigravity subagents in the same directory (#638).

### Fixed

- Scoped Cline and Continue rules stop loading on every request, using Cline's `paths` and Continue's `globs`; `x-continue.regex` reaches the file too (#639).
- `validate` accepts the `PreModelSwitch`, `PostModelSwitch`, `Interrupt`, and `AgentSpawn` hook events, which already generated correctly but failed CI (#660).
- Warp's skills doc names `WARP_SKILL_DIRS` for Cloud agents, not the `SKILLS_DIRS` it claimed before, which did nothing (#663).
- Kilo Code's docs note that `.kilo/kilo.jsonc` outranks the root `kilo.jsonc` this adapter writes when both exist (#644).

## v0.50.0 - 2026-08-28

### Added

- `outputs.copilot.root-mcp-file` opts in to writing Copilot MCP servers to a root `.mcp.json`, the file Copilot CLI and VS Code's Agent Host read (#610, #622).
- Spec bodies expand path variables such as `{{$SKILLS_DIR}}` and `{{$MCP_FILE}}` to each target's own location, honoring `outputs.<target>` overrides (#616).
- `lint` warns on opening settings keys that near-miss one agnostic-ai owns, such as `allowed_tools`, which parse but leave the agent unrestricted (#617).

### Changed

- `validate` exits 1 when it reports any issue, and `doctor --check-globs` exits 1 when a rule's globs match no files, so CI can gate on both (#617).

### Fixed

- Zed rules reach Zed again: sync writes its entry point to `.rules`, so enabling copilot beside zed no longer hides every rule (#624).
- OpenCode's entry point moves from `.opencode/AGENTS.md` to the root `AGENTS.md`, the file OpenCode reads; a managed file at the old path is swept (#623).
- Windsurf scoped rules land at `<scope>/.devin/rules/<name>.md`, where Devin finds them, and `alwaysApply: false` rules carry a matching `trigger` (#628).
- Gemini ignore specs write as `.geminiignore`, the file Gemini CLI reads, and a managed `.aiexclude` is removed (#625).
- Kiro hook files write `"version": "v1"` as the schema documents instead of the number `1`, which a validating parser rejects (#626).
- Factory droids translate `tools` onto Droid CLI's own IDs, so a droid no longer fails to load on Claude-style names (#627).

## v0.49.0 - 2026-08-13

### Added

- Junie subagents write at `.junie/agents/<name>.md`, so `tools`, `model`, and `mcpServers` reach Junie. Override with `outputs.junie.agents-dir` (#604).
- Junie slash commands write at `.junie/commands/<name>.md`. Command specs targeting junie previously had no emission path at all (#605).
- Windsurf MCP servers write to `.devin/mcp_config.json`, the project file Devin Local reads, instead of skipping every MCP spec (#587).
- Trae rules and agents carry `description`, `globs`, and `alwaysApply` opening settings, so a glob-scoped or manual rule works on Trae (#607).
- With the `outputs.goose.rules-file` opt-in, a Goose rule scoped to a subdirectory writes a nested `<scope>/.goosehints` (#608).
- Antigravity and OpenCode MCP servers pass through extra `x-antigravity` and `x-opencode` fields, such as their `oauth` settings (#588).
- `import antigravity` reads `.agents/mcp_config.json` back into MCP specs, so a synced setup round-trips (#589).
- OpenHands streamable-HTTP MCP servers write `timeout`; an `sse_servers` entry that sets it gets a coverage note (#588).
- Qoder agents write `color`, matching Augment and Kilo Code (#588).

### Fixed

- Crush writes a `type: sse` MCP entry as `"type": "sse"` instead of `"http"`, so an SSE-only server connects (#586).
- Warp MCP stdio entries write `working_directory` from a spec's `cwd` instead of dropping it, and no longer carry the undocumented `type` field (#592, #606).
- The `sync --watch` tests no longer flake on Windows CI: they wait for the watcher to arm before editing a file (#585).
- Capability tables drop duplicate `trae` and `qoder` rows, a test rejects duplicates, and the MCP and `disabled` target lists are corrected (#597).
- `docs/user/spec-format.md` adds a `color` table by target: Augment, Kilo Code, and Qoder share the key but not its values (#609).
- Targets docs cover `x-zed.disable-model-invocation`, mark windsurf's local MCP file won't-fix, and merge two Skills bullets (#557, #558, #590, #609).
- Amp skills scope their own MCP servers through `x-amp.mcpServers`, which the passthrough already generated; this is now documented (#591).
- Warp's workflow doc link, its skill-scan directory count, Junie's lookup-order note, and five dead `sources.md` citations are corrected (#590).

### Changed

- The `target-audit` skill records four lessons from the 2026-08-09 run, such as addressing agents by spawn ID.

## v0.48.1 - 2026-08-09

### Changed

- `golang.org/x/sync` moves to 0.19.0, not Dependabot's 0.22.0 (#514), which would raise the minimum Go for `go install` to 1.25.

### Fixed

- The install docs, landing page, and contributing guide say Go 1.24+, matching `go.mod`.

## v0.48.0 - 2026-08-09

### Added

- `lint` fails on a spec whose opening settings opens with `---` and never closes (LINT006), which every target otherwise wrote out as a broken file.
- `scripts/e2e_test.sh` drives the built binary through scaffold, sync, import, and revert on a throwaway project, and runs in CI via `make test-shell`.

### Fixed

- `lint` reports two specs of the same kind with the same `name` (LINT003), which the loader silently collapsed into one (#582).
- `lint` no longer flags hooks that share an event and matcher, since they all run; LINT002 is retired and CI now runs `lint` (#171, #582).
- The LSP reports the same lint findings as `lint`.
- The first `sync` in a fresh project no longer gitignores `.agnostic-ai/AGNOSTIC_AI.md`, so the first commit includes the shared instruction body (#580).
- The install docs mark `npx`, `winget`, and `scoop` as unpublished, and the landing's Windows tab points at the PowerShell install script.

## v0.47.1 - 2026-08-09

### Fixed

- A `tools` list on a Cursor agent raises a coverage note instead of vanishing, and `docs/user/spec-format.md` gains a per-target `tools` table.

## v0.47.0 - 2026-08-08

### Added

- Kilo Code agents write `color` and `mode`; `disable`, `hidden`, `steps`, `temperature`, and `top_p` stay reachable through `x-kilo` (#562).
- Qoder skills write to `.qoder/skills/<name>/SKILL.md` instead of skipping with a warning, and `import qoder` reads them back (#558).
- Kiro agents translate a spec's `tools` list onto Kiro's `read`, `write`, `shell`, and `web` tags; other names raise a coverage note (#559).
- `sync -t warp` writes skills to `.agents/skills/<name>/SKILL.md`, the shared tree Warp's docs recommend, instead of a coverage note (#557).

### Changed

- The `target-audit` skill and auditor agent record two weeks of lessons, such as trusting `gh pr checks` over the stale `statusCheckRollup`.

### Fixed

- The test comparing the supported-kind lists also catches a target that drops a kind but stays in the map.
- The release workflow now skips optional npm publishing when `NPM_TOKEN` is absent instead of attempting to publish with `setup-node`'s placeholder credential.
- `import zed` reads every MCP server shape the `.zed/settings.json` it writes can hold, including string `command` and remote `url` entries (#546).
- `sync -t junie` inlines rule and agent bodies into `.junie/AGENTS.md`, the file Junie reads, instead of `.junie/rules/`; `import junie` reads both (#552).
- OpenCode MCP servers write `"enabled": false` for a `disabled: true` spec, so OpenCode no longer runs a disabled server (#555).
- `sync -t amp` no longer writes Command specs to `.agents/commands/`, which Amp never reads; they skip with a warning (#553).
- Antigravity MCP servers write `headers` on remote entries, `cwd` on stdio entries, and `disabled` on both (#556).
- `sync -t openhands` writes `{ url, api_key }` for an sse or shttp MCP entry with `api_key`; a `headers`-only credential raises a coverage note (#554).
- `sync -t factory` skips an agent spec with an empty body with a coverage note instead of writing a file Droid rejects (#561).
- `sync -t trae` writes MCP servers to `.trae/mcp.json`, the project registry Trae documents, instead of skipping every MCP spec (#560).
- Vendor doc citations and stale target claims are refreshed from the 2026-08-08 audit, including Codex links moving to `learn.chatgpt.com` (#563).

## v0.46.0 - 2026-08-07

### Added

- `scripts/install.sh` (macOS, Linux) and `scripts/install.ps1` (Windows) install the latest release without a package manager and verify its checksum.
- Windows package managers: `winget install Chemaclass.agnostic-ai` and `scoop install agnostic-ai` from the `Chemaclass/scoop-bucket` bucket.
- npm wrapper: `npx agnostic-ai <command>` with no install, or `npm install -g agnostic-ai`; it downloads and verifies the platform binary.
- Claude Code plugin with four skills: `/plugin marketplace add Chemaclass/agnostic-ai`, then `/plugin install agnostic-ai@chemaclass`.
- `upgrade` recognizes Scoop, winget, and npm installs and prints their update command instead of falling back to a manual download.

### Fixed

- `sync` no longer fails at random with `mkdir <dir>: invalid argument` when two targets create the first children of a shared directory (#526).

## v0.45.0 - 2026-08-02

### Added

- MCP servers reach `factory` (`.factory/mcp.json`), `qoder` (`.mcp.json`, shared with Claude Code), and `openhands` (`config.toml`), now 17 of 25 targets.
- The `target-audit` skill audits every adapter against vendor docs and files issues; `--fix` spawns `adapter-fixer` agents that open PRs but never merge.
- MCP servers accept `type: ws`, generated with the remote shape (`url`, `headers`, `type`) instead of a malformed entry.
- Seven new targets (#479): `qoder`, `openhands`, `factory`, and `kilo` join the default set, while `jules`, `goose`, and `augment` stay opt-in.
- Antigravity MCP servers land in `.agents/mcp_config.json`, with `serverUrl` for remote entries as Antigravity requires.
- Augment gets native rules, agents, and skills under `.augment/rules/`, `.augment/agents/`, and `.agents/skills/`; restrict tools with `x-augment.tools`.
- Trae skills write as folders that keep bundled assets, commands write at `.trae/commands/<name>.md`, and `import trae` reads both.
- Kiro agents write at `.kiro/agents/<name>.md`, where Kiro's agent picker reads them; set tools with `x-kiro.tools`, since a generic `tools` list raises a note.
- Kiro hooks land in `.kiro/hooks/<name>.json`, one file per hook; `disabled: true` writes `"enabled": false`.
- Kilo Code skills write into the shared `.agents/skills/<name>/SKILL.md` tree, which Kilo loads by default, instead of a second copy under `.kilo/skills/`.
- Qoder agents write at `.qoder/agents/<name>.md` with `model`, `tools`, `skills`, and `mcpServers`, and `import qoder` reads them back (#529).
- Windsurf ignore specs merge into `.devinignore`, gitignore syntax under a generated-file header, matching the shape Aider, Cursor, and Gemini already use (#530).
- Crush MCP http and sse entries accept `oauth` settings (#531), and `x-crush.user-invocable: true` adds a skill to the command palette (#540).
- Codex and Gemini MCP stdio servers accept `cwd`, Codex http servers accept `auth` (#532), and Codex hooks accept `additionalContextLimit` (#533).
- Warp workflows and Zed Tasks accept `x-warp` and `x-zed` passthrough for their documented fields, and `import` reads them back (#538, #539).
- Kilo Code rules also write at `.kilo/rules/<name>.md`, listed in `kilo.jsonc` `instructions`, which Kilo ranks above AGENTS.md (#535).

### Fixed

- Claude hooks accept `DirectoryAdded`, and Claude settings support `attribution`, `statusLine.refreshInterval`, and `statusLine.hideVimModeIndicator`.
- Codex MCP servers write and import `env_vars` and `env_http_headers`, and `import codex` keeps hook `commandWindows` and prefers `.codex/agents` (#532, #547).
- Codex agents no longer write a Claude-style `tools` array that Codex rejects; it raises a coverage note, and `x-codex.tools` writes native `[tools]`.
- Concurrent sync no longer fails at random with `mkdir .agents/...` errors when Codex legacy cleanup races other targets.
- Kilo Code MCP servers write the `mcp` key Kilo reads, with `type`, one `command` array, `environment`, and `"enabled": false` for a disabled spec.
- Kilo Code agents drop the `name` and `tools` opening settings Kilo ignores; a `tools` allowlist raises a coverage note.
- `docs/user/targets.md` corrects Warp's MCP `type` field, Codex's `SessionEnd` event and Starlark policies, Gemini's hook list, and Amp's commands path.
- Ten stale vendor doc URLs in the target-audit sources are refreshed, including Codex's move to `learn.chatgpt.com` and Kilo's to `kilo.ai`.
- Codex exec-policy `decision` takes `allow`, `forbidden`, or `prompt`; the old `ask` wrote a rule Codex ignored.
- `outputs.claude.settings.enabledPlugins` maps `plugin-id@marketplace-id` to a boolean, matching the format Claude Code uses to enable plugins.
- MCP `disabled: true` maps to Codex's `enabled = false`; Claude Code, Cursor, and Copilot get a coverage note, since they cannot pre-disable a project server.
- Cline and Windsurf skills write as a folder per skill that each tool loads, and `import cline` and `import windsurf` read both the new and old forms.
- Cline rules and agents default to `.cline/rules` and `.cline/agents`; keep `.clinerules` with `outputs.cline.rules-dir` (#534).
- Antigravity rules and skills default to `.agents/rules` and `.agents/skills`, where tools share one copy of each skill; stale `.agent/` copies are swept.
- `validate` and `sync --watch` no longer call specs dead weight or skip `antigravity`, `factory`, `qoder`, `openhands`, and `augment`.
- Junie skills write as `.junie/skills/<name>/SKILL.md` with their assets, and `import junie` reads both the new and old flat forms.
- Junie also writes `.junie/AGENTS.md`, which it reads before the root `AGENTS.md`.
- Cursor rules with `alwaysApply: false` and no `globs` stay relevance-selected or manual instead of attaching to every file (#536).
- `validate` recognizes all 11 documented Gemini hook events instead of 4 (#537).
## v0.44.0 - 2026-07-24

### Added

- `new --dry-run` previews a spec scaffold without writing it, and `init` points at `agnostic-ai completion <shell>` for tab completion (#495).
- `import kiro` and `import crush` read their rules, skills, and MCP back, so all 18 generated targets now import (#494).
- `--profile <file>` writes a CPU profile, and `sync --verbose` shows per-target wall time, so a slow sync points at one adapter (#491).
- `sync --check --diff` prints a diff per drifted file, `--format=github` writes PR annotations, and a failing check prints the fix command (#488).
- `sync --jobs <n>` writes targets in parallel, one worker per CPU by default; `1` forces serial (#487).

### Changed

- `sync --watch` re-syncs only the targets that write the changed spec's kind; config edits, deletes, and renames still re-sync everything (#490).

## v0.43.0 - 2026-07-20

### Changed

- Gemini skills write natively as `.gemini/skills/<name>/SKILL.md` folders with bundled assets; `emit-skills-as-commands` now only adds the command form (#439).
- Zed reads the shared `AGENTS.md` and gets native skills under `.agents/skills/`; the merged `.rules` file is opt-in via `outputs.zed.rules-file` (#439).
- OpenCode agents write natively as subagents under `.opencode/agents/` and skills under `.opencode/skills/`, no longer flattened to commands (#439).
- Copilot agents write natively as `.github/agents/<name>.agent.md` and skills under `.github/skills/`, replacing flattened `.instructions.md` copies (#439).
- Cline joins the shared root `AGENTS.md` entry-point, which current Cline reads as cross-tool project instructions (#439).
- All SKILL.md emitters share one renderer, so shared `.agents/skills` trees stay byte-identical; Antigravity SKILL.md gains `x-antigravity` passthrough (#439).
- Windsurf rules move to `.devin/rules/`, where Devin Desktop looks; keep the old path with `outputs.windsurf.rules-dir: .windsurf/rules` (#473).

- Codex skills move from `.codex/skills`, which Codex never read, to `.agents/skills`, the directory it scans; Amp writes the same tree.
- Codex reads prompts only from `~/.codex/prompts`, so commands no longer write to `.codex/prompts`; set `outputs.codex.commands-dir` to keep them.
- Cursor writes natively: skills under `.cursor/skills/`, subagents under `.cursor/agents/`, and commands to `.cursor/commands/` by default (#430, #439).
- Cursor Bugbot files move to where Bugbot reads them: `.cursor/BUGBOT.md` at the root and `<scope>/.cursor/BUGBOT.md` per scope.
- Claude rules drop the Cursor-only `alwaysApply` opening settings on write; Claude's rule schema defines only `paths` and an unscoped rule is always-on already.
- Targets writing byte-identical content to one path are written once instead of causing an error; only divergent content collides.
- Docs stop calling `.claude/rules/` inert: current Claude Code loads it, so `outputs.claude.rules-mode: import` only matters on older versions.

### Added

- Four new default targets, all reading the root `AGENTS.md`: `junie`, `kiro`, `crush`, and `trae`; `import junie` and `import trae` read their rules (#474).
- Claude rules take `globs`: it writes as `paths:` in `.claude/rules/*.md`, and `paths` maps back to Cursor `globs`, so one spec scopes both tools.
- Hook specs pass through current per-tool fields, such as Claude's `async` and `if`, Codex's `commandWindows`, and Cursor's `failClosed`.
- `validate` knows every documented Claude Code hook event and Codex's `SubagentStart`, `SubagentStop`, and `PermissionRequest`.
- `import cursor` captures native `.cursor/agents/*.md`, `.cursor/skills/<name>/` folders (full tree), and `.cursor/commands/*.md` alongside rules.
- `sync.shared-skills` opt-in symlinks byte-identical skill folders across targets to one copy, preferring `.agents/skills/<name>` (#437).
- Import reads the new native trees: `.gemini/skills/`, `.opencode/agents/` and `.opencode/skills/`, `.github/agents/*.agent.md`, and `.github/skills/` (#439).

## v0.42.0 - 2026-07-03

### Changed

- The managed `.gitignore` header warns that listed paths are not committed, so a fresh clone or worktree needs `agnostic-ai sync`.

### Added

- "Why not symlinks" doc explaining how agnostic-ai compares to symlinks, manual copies, and shared-file `@`-includes, plus when a simpler option suffices.
- The managed `.gitignore` block ignores Claude Code's `/.claude/agent-memory/` and `/.claude/settings.local.json` when `claude` is enabled. (#469)

## v0.41.0 - 2026-06-19

### Added

- `sync.dropped-summary` opt-in prints, per target, what it could not fully write and the key that would carry it. (#441)

### Fixed

- `doctor --fix` keeps your own keys in merged files such as `opencode.json`, and `doctor` and `sync --check` stop reporting false drift there. (#215, #465)
- An `x-<target>` block adding several new opening settings keys writes them in stable order, so `sync --check` stops flagging false drift.
- A spec `name:` with path separators or `..` is rejected, and `sync` refuses any path outside the project root, closing a path traversal.
- Gemini TOML honors an `x-gemini.description` override instead of always using the top-level description.

## v0.40.0 - 2026-06-17

### Added

- `settings` kind (`.agnostic-ai/settings/*.yaml`): single-source `permissions` and default `model`. Claude maps them into `.claude/settings.json`. (#432)
- `review` kind (`.agnostic-ai/reviews/*.md`): Cursor writes scope-located `BUGBOT.md` files. (#433)
- `environment` kind (`.agnostic-ai/environments/*.yaml`): Cursor writes `.cursor/environment.json`. (#434)
- `ignore` kind (`.agnostic-ai/ignore/*.md`): one list writes Cursor `.cursorignore`, Gemini `.aiexclude`, Aider `.aiderignore`. (#435)
- `command` kind writes natively to Gemini (`.gemini/commands/*.toml`), OpenCode, and Amp, and to Cursor when `commands-dir` is set. (#436)
- Cursor hooks: `hook` kind writes `.cursor/hooks.json`. Override via `outputs.cursor.hooks-file`. (#438)
- `doctor`: "Unmanaged config" block lists agentic files on disk not generated from `.agnostic-ai/`, each with the `import` to adopt it. (#440)
- `validate`: warns for each declared `sources.<kind>` whose directory is missing. (#444)

### Fixed

- Cursor `.mdc` write preserves your opening settings, so adopting agnostic-ai on existing Cursor rules diffs clean. (#443)
- `validate` / `lint` stop flagging `command` specs as orphaned when only Gemini, OpenCode, Amp, or Cursor are enabled. (#436)
- `import` strips the generated-file header when seeding `.agnostic-ai/AGNOSTIC_AI.md`, so import→sync stays byte-stable. (#429)
- `import cursor` drops the catch-all `globs` and empty `description`, so always-apply rules round-trip stable. (#429)
- `sync` warns when a skill bundles files Cursor cannot represent (flattened to one `.mdc`). Previously dropped silently. (#430)
- Extra markdown inside a folder skill (e.g. `skills/<name>/examples.md`) is a bundled asset, not a phantom skill. (#431)

## v0.39.0 - 2026-06-16

### Added

- `outputs.claude.rules-mode: import` adds `@`-imports for `.claude/rules/*.md` to the `CLAUDE.md` pointer, so Claude Code loads them. (#424)
- `sync.resolve-imports` (`passthrough`, `strip`, `inline`) sets how `@path` import lines reach targets that cannot resolve them. (#425)

### Changed

- `scripts/release.sh` drops empty `### ` subsections from `[Unreleased]` before promoting it, so a release never ships scaffolding headings with no entries.

## v0.38.0 - 2026-06-16

### Fixed

- `import` walks rule directories recursively for cursor, claude, and copilot, preserving nested subdirectories instead of dropping them. (#411)
- Nested rule, agent, and skill specs write under the tool's rules directory (`.cursor/rules/backend/auth.mdc`), not a stray `<scope>/` tree at the root. (#412)
- `import` quotes `description` opening settings containing `: `, quotes, or surrounding whitespace, so imported specs pass `validate`. (#413)
- Managed `.gitignore` ignores generated subdirectories such as `/.claude/rules/` instead of all of `/.claude/`, so hand-written siblings stay tracked. (#414)
- `import` warns when another target's entry-point holds unique content the next `sync` would overwrite. (#415)

## v0.37.0 - 2026-06-14

### Added

- `sync` prints a `note:` line when a target supports a kind but writes it only behind an opt-in key, so skipped content is visible. (#404)

### Fixed

- `init` now offers Antigravity in the target prompt and enables it with `--all`. It was absent before.
- `lint --help` now states the real exit code (`1`, not `2`).
- `explain` and `why` now credit rules inlined into entry-point files (`AGENTS.md`, `GEMINI.md`, ...) instead of omitting them. (#405)
- `copilot` always-on rules now write as `applyTo:"**"` instruction files instead of being dropped. (#403)

## v0.36.0 - 2026-06-12

### Changed

- `.gitignore`: the local-override config, sync-state file, and packs dir move into the managed block, without duplicates and relative to the project root. (#401)

### Fixed

- `codex`, `amp`, `warp`, `gemini`, `aider`, and `opencode` now inline rule bodies into their entry-point file instead of dropping them. (#399)

## v0.35.0 - 2026-06-09

### Added

- `sync.target-overview` opt-in appends to each entry-point file a list of where that tool's generated files live; `import` strips it again. (#397)

## v0.34.0 - 2026-06-06

### Changed

- The `sources:` block is optional; an omitted kind defaults to `.agnostic-ai/<kind>`, the tree `init` scaffolds.

### Fixed

- Docs state that `sync` enables 12 targets by default, with Amp and Warp opt-in, instead of implying all 14.

## v0.33.0 - 2026-06-05

### Added

- `gitignore.allow` re-allows patterns at the end of the managed `.gitignore` block, so a tracked file such as a fixture `AGENTS.md` stays tracked. Closes #388.

### Changed

- `init` writes `gitignore.enabled: true` by default, so generated outputs stay out of git; pass `init --gitignore=false` to commit them.

### Fixed

- `cleanup` removes only the `.bak` backups `sync --backup` wrote, not every `*.bak` in the project. Closes #390.
- `revert` restores entry-point files such as `CLAUDE.md` and `AGENTS.md` from `.bak`, and `revert --force` deletes the generated ones. Closes #389.
- Flat-file skills no longer copy sibling skills' bodies into each generated skill folder on claude, codex, amp, and antigravity. Closes #387.

## v0.32.1 - 2026-06-04

### Changed

- Docs: README capability matrix shows per-kind support depth (native / bundled / opt-in / none) instead of a 3-state glyph.

### Fixed

- Docs: README, targets.md, configuration.md, and spec-format.md match adapter behavior, including hook paths, `AGENTS.md` dedupe, and every `outputs.*` key.

## v0.32.0 - 2026-06-03

### Added

- Antigravity writes skills natively as `.agent/skills/<name>/SKILL.md`. Configurable via `outputs.antigravity.skills-dir`. Closes #371.
- Amp writes skills natively as `.agents/skills/<name>/SKILL.md`. Configurable via `outputs.amp.skills-dir`. (#377)

### Changed

- Amp skills move from `.agents/commands/` to native `.agents/skills/<name>/SKILL.md`; `outputs.amp.emit-skills-as-commands` no longer affects Amp. (#377)
- Docs: Codex hooks write to `.codex/hooks.json`, not `config.toml`. (#377)

### Fixed

- Antigravity skills no longer warn as unsupported. (#371)
- Zed MCP uses the current `context_servers` schema: flat `command`/`args`/`env` for stdio, native `url`/`headers` for remote. Closes #373.
- Continue MCP files use the required `mcpServers:` block wrapper; flat single-server files did not load. Closes #374.
- Remote (HTTP/SSE) MCP servers carry an explicit `type` in `.mcp.json`, `.cursor/mcp.json`, and `.warp/.mcp.json`. Closes #375.
- Gemini SSE MCP servers use `url`, not `httpUrl`. Closes #376.

## v0.31.0 - 2026-06-03

### Added

- `x-<target>` keys reach every target with opening settings or TOML to hold them, stay scoped to that target, and write in sorted order. Closes #367 (#368, #369).

### Changed

- Docs: `README.md` and every `docs/` page say the same facts in fewer words; `CHANGELOG.md` gains an entry-style line.

## v0.30.0 - 2026-06-02

### Changed

- The managed `.gitignore` block ignores each generated directory with one rule such as `/.claude/` instead of listing every file in it.

## v0.29.0 - 2026-06-02

### Added

- Docs: recommend gitignoring generated outputs via `gitignore.enabled`.

### Changed

- Docs: `configuration.md` fixes the default target set (12 of 14; omits `amp`, `warp`) and links `targets.md` instead of duplicating the entry-point list.

### Fixed

- Restored overlay helper files such as `.claude/README.md` land in the managed `.gitignore` block and the output ledger instead of showing up untracked.
- `sync --only` and `--except` no longer delete the files of targets they skip; cleanup waits for the next full sync.
- Managed `.gitignore` entries are root-anchored (`/AGENTS.md`), so a generated path no longer ignores a same-named file nested elsewhere. (#362)
- `import claude` propagates a nested `.claude/CLAUDE.md`'s instructions to every target, not just the claude overlay. (#361)
- Playground: optional source reads treat a missing `js/wasm` filesystem as absent instead of failing with `ENOSYS`.
- Playground renders each target's root entry-point file (CLAUDE.md, AGENTS.md, ...) alongside per-spec artifacts.

## v0.28.0 - 2026-06-01

### Added

- Per-target models: `model:` accepts a map such as `{claude: opus, codex: gpt-5.5}`, with an optional `default`; a bare string applies to every target.

## v0.27.0 - 2026-05-29

### Added

- `import antigravity` and `import continue` (rules + MCP yaml) close the sync -> import -> sync round-trip for both targets.
- `.agnostic-ai/AGNOSTIC_AI.md` is now the main project instruction file, tracked in git.
- `sync` ledger at `.agnostic-ai/.sync-state` sweeps orphan generated files on the next run.

### Changed

- Every generated file carries the generated-file header with a "do not edit" hint.

### Fixed

- Every adapter passes checks for golden output, consistent capability claims, headers identifying generated files, and byte-equal sync -> import -> sync where supported.
- Cursor `.mdc` opening settings double-quotes `globs:` so `**/*` parses as a YAML string instead of an anchor reference.
- Import unwraps `## Rules`, `## Agents`, and `## Skills` wrappers and provenance comments, so legacy concatenated rules files round-trip byte-equal.
- `import codex` reads `outputs.codex.rules-file` and more MCP fields; sync removes an empty `.codex/config.toml` and legacy `.agents/` trees.
- Shared MCP JSON importer synthesizes `type: http` from url-bearing entries so claude/amp/opencode pick the http transport branch on write.
- Per-adapter `testdata/kitsink/` trees ship in git even when the underlying patterns are gitignored.

## v0.26.1 - 2026-05-27

### Changed

- `agnostic-ai upgrade` and the install docs print `brew upgrade --cask Chemaclass/tap/agnostic-ai`, which avoids ambiguity with the formula namespace.

### Fixed

- `upgrade --run` stops before a doomed `brew upgrade --cask` when `<brew>/bin/agnostic-ai` is a stray file, and prints a `rm + brew install --cask` hint.

## v0.26.0 - 2026-05-25

### Added

- `import.codex.shred: false` keeps each `AGENTS.md` as a single rule spec instead of splitting by `##` heading. Closes #248.
- Hook opening settings accepts `target: <name>` or `targets: [a, b]` to scope a hook to specific CLIs. Closes #249.
- `agnostic-ai doctor` flags divergent hook script bodies across tools and suggests consolidating to `.agnostic-ai/scripts/<basename>`. Closes #251.
- `outputs.codex.exec-policies` / `outputs.codex.exec-policies-file` render Codex CLI's `prefix_rule(...)` DSL into `.codex/rules/default.rules`. Closes #254.
- Codex hooks write into `.codex/hooks.json` with duplicate removal that respects matchers, `timeout`, and `statusMessage`; override with `outputs.codex.hooks-file`. Closes #255.
- `target:`, `targets:`, and their `-exclude` forms scope every spec kind, not only hooks. Closes #292.
- Per-target body fences: wrap prose in `::target codex` / `::end` markers to write that block only to the named target. Closes #293.
- `import claude` / `import codex` auto-set `target: <tool>` on agents/skills present in only one tool's tree. Closes #299.
- `import codex` auto-fences divergent agent and skill bodies: shared prose stays plain, each tool's own section goes in a `::target` block. Closes #300.

### Changed

- `import <tool>` auto-sets `target: <tool>` on imported hooks so codex-specific scripts no longer leak into claude `settings.json`. Closes #257.
- Codex `agents-dir` default changed from `.agents/agents` to `.codex/agents`. Override via `outputs.codex.agents-dir`. Closes #252.
- Codex `skills-dir` defaults to `.codex/skills`, and `shared-subagents` defaults to `true` whether or not claude is enabled. Closes #253.

### Fixed

- Hook path rewriting now covers shell-expansion forms like `"$(git rev-parse --show-toplevel)/.codex/hooks/x.sh"`. Closes #250.
- `import codex` captures `.codex/rules/default.rules` into an overlay so exec-policies survive import → sync round-trips. Closes #265.
- `import claude/codex` captures helper files (CLAUDE.md, README.md, scripts) into overlays with file mode preserved. Closes #267.
- `.claude/settings.json` round-trip preserves source indent and hook event order. Closes #268.
- `outputs.<target>.provenance-header: false` suppresses the `Generated by agnostic-ai` comment. Closes #269, #276.
- `import codex` captures inline `justification` and `match` kwargs from `prefix_rule(...)` calls so they survive round-trips. Closes #277.
- `import codex` lifts a file-level comment block above the first `prefix_rule(...)` into a sidecar overlay so it re-renders on sync. Closes #283.
- `import codex` preserves claude-conventional opening settings key order when merging agent specs. Closes #282, #284.
- Codex exec-policy emitter writes `justification` and `match` as inline kwargs for byte-stable import → sync round-trips. Closes #280, #281.
- `import codex` after `import claude` no longer overwrites claude-specific skill opening settings (`argument-hint`, `allowed-tools`, etc.). Closes #286, #287.
- Claude skill write skips `agents/openai.yaml` (codex-only metadata) from the source skill folder. Closes #288, #289.
- `.codex/hooks.json` writes events in lifecycle order (`PreToolUse` before `PostToolUse`). Closes #290, #291.
- Codex agent TOML writes keys in codex-docs convention order for byte-stable round-trips. Closes #294, #295.
- Routing keys (`target`, `targets`, and their `-exclude` forms) no longer leak into generated opening settings. Closes #303.
- Auto-fenced spec bodies no longer contain spurious blank lines between sections. Closes #306.
- `import codex` quotes plain-scalar SKILL.md opening settings values containing `#` so strict YAML no longer truncates descriptions at the first hash. Closes #317.

## v0.25.0 - 2026-05-23

### Added

- `init --gitignore` flag, plus TTY prompt to enable the managed gitignore block.
- `.agnostic-ai/scripts/<tool>/<basename>` stashes hook script bodies; sync rebuilds `.<target>/hooks/` on every run so `.<tool>/` can stay gitignored.
- Codex import reads `.codex/hooks.json` alongside `config.toml`; previously skipped.
- Sync warns before overwriting hand-authored entry-point files (no agnostic-ai header).

### Changed

- The `sync` footer counts only changed files.
- Hook command paths rewrite `.<sibling>/hooks/` → `.<target>/hooks/` per target.
- Codex agent filenames canonicalise to dash-case; underscore form preserved via `x-codex.name`. Claude + codex variants merge onto one spec.
- Codex overlay capture preserves multi-line TOML literals and key order (text-level strip instead of decode/encode).

### Fixed

- Codex write: multi-command hook arrays now write one `[[hooks.<event>]]` block per command (was dropping `command` entirely).
- Claude settings.json: `timeout` and `statusMessage` round-trip.
- Claude import prints "AGNOSTIC_AI.md seeded" only when it writes the mirrored file.
- Codex AGENTS.md shred skips rules that already exist from a prior import.

## v0.24.0 - 2026-05-19

### Added

- `sync` prints success footer: `✓ synced N targets · M files · Xms`. Suppressed by `--quiet` and `--json`.

### Changed

- Capability warnings group by kind across targets in one line, such as `! 5 hooks unsupported by cursor, copilot, aider, ...`, with one suppression hint.
- `sync -v` prints per-target `created / updated / unchanged` counts, and the footer counts only files that changed.
- Status symbols are colorized on tty (`✓` green, `!` yellow, `✗` red). Honors `NO_COLOR=1`. Pipes and redirects stay plain.
- The `sync --watch` banner shows the path count and backend, and each re-sync starts with a timestamped `[HH:MM:SS] change · <path>` line.
- Unchanged capability warnings shrink to a one-line reminder on repeat runs. Delete `.agnostic-ai/.sync-state` to show the full block again.

## v0.23.0 - 2026-05-17

### Added

- `agnostic-ai upgrade` prints the upgrade command for your install method; `--run` runs it and `--check` flags `PATH`-shadowed copies.
- Integration tests: `sync --check` and `doctor --fix` are zero-drift no-ops after `import claude` / `import codex` / both. Closes #232.
- README: `brew upgrade` line + releases page link.
- Docs cover the v0.22 import changes: `import codex` reads `.codex/prompts/` and `.codex/config.toml`, and `import claude` reads `.mcp.json`.
- Import summary prints `→ <overlay> seeded from <native>` for `import claude` and `import codex` when overlay file written. Closes #231.
- `sync --watch` re-writes when you edit `.agnostic-ai/overlays/`, such as `claude.settings.json` or `codex.config.toml`. Closes #234.
- Integration tests cover six round-trip edge cases, such as MCP `env` and `headers`, folded YAML scalars, and skill assets keeping exec bits. Closes #233.

## v0.22.0 - 2026-05-17

### Added

- Integration tests chain `claude → import → sync codex → import → sync claude` and the inverse, checking that every shared kind survives.
- `import codex` reads `.codex/prompts/*.md` into commands, so Codex slash prompts are no longer dropped and overwritten on the next sync.
- `import codex` saves other `.codex/config.toml` keys, such as `model`, to `.agnostic-ai/overlays/codex.config.toml`, and sync writes them back.
- `import claude` reads `.mcp.json`, one MCP spec per server, so Claude Code MCP servers reach other targets instead of being dropped.

### Changed

- Codex agent TOML keeps nested tables under `x-codex`, such as an agent-scoped `[mcp_servers.<name>]`, instead of dropping them on the next sync.
- `.claude/settings.json` writes hooks in lifecycle order with `{matcher, hooks}` and `{type, command}` key order, even on a first sync.

### Fixed

- Frontmatter keeps each scalar's source quoting: a plain `argument-hint: <ver>` stays plain and a double-quoted value stays double-quoted.

## v0.21.0 - 2026-05-16

### Changed

- Releases publish a Homebrew cask (`Casks/agnostic-ai.rb`) that clears macOS quarantine; `Formula/agnostic-ai.rb` stops getting updates. Closes #225.

### Removed

- `autoSync`, `sync --auto-sync`, the first-run auto-sync prompt, and the `auto-sync` rule. Existing `autoSync:` keys are ignored.

## v0.20.0 - 2026-05-16

### Fixed

- Frontmatter write no longer force-quotes plain `description:` scalars, so long descriptions stay on one line. Closes #226.

## v0.19.0 - 2026-05-16

### Added

- `revert --force`: delete adapter-generated files without a `.bak` (restores pre-#217 behavior). Closes #217.

### Changed

- `cleanup` defaults to .bak removal; `--backups` kept as alias. Closes #219.
- `revert` preserves files without a `.bak` (helpers next to `SKILL.md`, propagated templates). Pass `--force` to delete. Closes #217.
- `outputs.codex.shared-subagents` defaults to `false` when `claude` is enabled (avoids duplicating `.claude/skills/`), `true` when codex is alone. Closes #216.

### Fixed

- `doctor --fix` keeps `enabledPlugins` and `statusLine`, a clean sync reports no drift, and import keeps overlay key order. Closes #215.
- Frontmatter scalars containing `<`/`>` keep their quotes; long descriptions no longer wrap at 80 cols. Closes #218.

## v0.18.0 - 2026-05-16

### Added

- `doctor --check-globs`: opt-in flag rules whose `globs:` matches no path in the working tree. Closes #208.
- `cleanup --backups`: removes `*.bak` left by `sync --backup`. Closes #197.
- `outputs.codex.shared-subagents` (default `true`): set `false` in claude+codex setups to drop the duplicate `.agents/skills/` tree. Closes #194.
- `spec.Entry.MetaKeys` exposes source opening settings key order; external adapters receive it as `meta_keys` (additive, no protocol bump).

### Changed

- Frontmatter write preserves source key order, uses 2-space sequence indent, prefers double quotes. Closes #190, #191, #193.
- `.claude/settings.json` keeps overlay key order and writes hook keys and events in documented order; codex and opencode JSON match. Closes #192.
- Capability warnings collapse to one line per target and kind, with a count and an `on-unsupported: silent` hint. Closes #204.
- `import --dry-run` lists paths + count instead of dumping file bodies. Matches `sync --plan`. Closes #205.
- `doctor` drift splits into "missing" vs "stale (edited locally since last sync)". Closes #207.

### Fixed

- write: normalize trailing newlines to exactly one `\n`. Closes #195.
- `doctor` no longer reports false drift on `.claude/settings.json` after sync (OrderedJSON round-trip is now byte-stable). Closes #200.

### Docs

- README clarifies that round-trips preserve content but apply a marker and canonical formatting, replacing the "byte-identical" claim. Closes #201.
- README: target table separates native from convention paths. Closes #202.
- README + getting-started: recommended adoption workflow (split `import` and `sync` into two commits). Closes #196.
- AGNOSTIC_AI.md template: new "Target-specific overlays" section. Closes #203.
- spec-format hooks: render-to-target schema mapping (Claude / Codex / Gemini). Closes #206.
- spec-format skills: nested helper files round-trip verbatim. Closes #211.
- getting-started: import scope boundary + `.agnostic-ai/.sync-state` reference. Closes #209, #210.

### Tests

- claude import: provenance-marker round-trip stays marker-free across sync ↔ import cycles. Closes #198.

## v0.17.0 - 2026-05-15

### Added

- `agnostic-ai lsp`: LSP server on stdio; pushes lint diagnostics on open/change/save. Closes #168.
- `packs add` / `init`: auto-add `.agnostic-ai/packs/` to `.gitignore`. Closes #170.
- `doctor` / `sync --check`: now detect drift in `AGNOSTIC_AI.md` and target entry-point files (`CLAUDE.md`, `AGENTS.md`, etc.).

## v0.16.0 - 2026-05-15

### Changed

- `sync` distributes `AGNOSTIC_AI.md` to `CLAUDE.md`, `AGENTS.md`, and other entry points, seeds it when absent, and keeps content written by `import <target>`.
- `AGNOSTIC_AI.md` is no longer auto-added to `.gitignore`; commit it as a source file.
- The `outputs` key in `agnostic-ai.yaml` is optional and omitted from the JSON sent to external adapters when empty.

## v0.15.1 - 2026-05-15

### Changed

- `scripts/release.sh` refuses to cut a release with no new commits or an empty `[Unreleased]` section.

## v0.14.2 - 2026-05-15

### Added

- `import`: accept multiple sources (`agnostic-ai import claude codex`). `AGNOSTIC_AI.md` mirrors last source (last-wins). `all` stays exclusive.

## v0.14.1 - 2026-05-15

### Added

- `init`: scaffold `commands/` source folder and `sources.commands` entry.

## v0.14.0 - 2026-05-15

### Added

- `sync --plan`: per-target diff summary without writing (#161).
- `sync`: atomic transaction; partial writes roll back on failure (#162).
- `sync.collision-policy`: `prompt`, `prefer-spec`, `fail` (#167).
- `import all`: detect and import every installed CLI (#160).
- `init --from <cli>`, `init --dry-run`, `import --dry-run` (#158, #160).
- `agnostic-ai lint`: LINT001 to LINT005 checks of field meaning, `--strict` (#171, #177).
- `agnostic-ai doctor`: `mcp` / `install` / `config` subcommands, `--json` (#159).
- `agnostic-ai install-hook`: pre-commit `sync --check`, `--shared` for `.githooks/` (#169).
- MCP spec: `description`, `disabled`, `roots` (#177).
- Claude import: `.claude/commands/*.md` round-trips opening settings (#177).
- Codex `outputs.codex.config` supports `notify`, `profiles.<name>`, and `model-providers.<id>` directly (#177).
- Codex `[mcp_servers.<name>]`: `description`, `disabled`, `roots` (#177).
- Codex agents write top-level `tools:` into agent TOML (#177).
- Golden snapshot tests per adapter (#166).

## v0.13.0 - 2026-05-15

### Added

- `AAI-NNN` error codes; `agnostic-ai explain <code>` (#163).
- `agnostic-ai why <file>` traces a file back to adapter/specs/config/timestamp, `--format json` (#164).
- `agnostic-ai graph` spec → target → file. Formats: text, mermaid, dot, json. Filters: `--target`, `--spec`, `--kind` (#172).
- `claude`: `outputs.claude.settings.*` sets keys such as `model` and `outputStyle` over the captured overlay; spec hooks still win for `hooks` (#177).

### Changed

- **BREAKING**: every entry point gets one pointer body, plus `.agnostic-ai/AGNOSTIC_AI.md`. Set `outputs.<target>.rules-file` for the old concat (#153).
- `import` next-steps suggest `sync` + hint other detected CLIs.
- `init` next-steps adapt to context.
- `init` adds `.agnostic-ai/.sync-state` to `.gitignore` (#151).
- Provenance header shortened to `Generated by agnostic-ai`.

## v0.12.0 - 2026-05-14

### Added

- `antigravity` adapter (Google Antigravity IDE). Supports `rule` + `agent`. Emits `.agent/rules/*.md` and `.agent/AGENTS.md`.

### Changed

- `import` writes `AGNOSTIC_AI.md` to `.agnostic-ai/` instead of project root. Delete old root file after upgrading.
- `init` two-step next-steps: `import <target>` then `sync`.
- Adapter outputs now start with `Generated by agnostic-ai. Do not edit by hand.` header. Importers strip on round-trip. Closes #140.

### Fixed

- `spec`: derive skill name from parent directory when opening settings absent.
- `claude`: no leading blank line when opening settings empty (#137).
- `claude`: per-file rules round-trip opening settings, drop synthetic `# <name>` heading (#138).

## v0.11.0 - 2026-05-14

### Added

- New `command` spec kind. `commands/*.md` writes per-target slash commands.
- `claude`: `.claude/commands/<name>.md`. Override via `outputs.claude.commands-dir`.
- `codex`: `.codex/prompts/<name>.md`. Override via `outputs.codex.commands-dir`.
- `sources.commands` config key (default `commands`).
- `emit.CopyTree` for mirroring file trees (honors capture/dry-run/recording/backup).

### Changed

- Spec loader skips kinds whose `sources.<kind>` is empty rather than walking the layer root.
- `init` pre-ticks targets whose marker exists (`.claude/`, `.codex/`, etc.).

### claude

- `import claude` mirrors full skill dirs (helper scripts, fixtures, subdirs) byte-for-byte.
- `sync` propagates skill sibling files into `.claude/skills/<name>/`. Mode bits preserved.

### codex

- `import codex` mirrors full `.agents/skills/<name>/` (including `agents/openai.yaml` + assets).
- `sync` propagates skill sibling files. `x-codex`-derived `agents/openai.yaml` wins over source copy at same path.

## v0.10.0 - 2026-05-14

### claude

- Rules write per-file under `.claude/rules/<name>.md`. `CLAUDE.md` untouched. Set `outputs.claude.rules-file: CLAUDE.md` for legacy concat.
- `.claude/settings.json` keeps user keys: `import claude` saves them to `.agnostic-ai/overlays/claude.settings.json`, and sync adds spec hooks on top.
- Hooks merge by `event` + `matcher`; `command:` accepts string or list.

### codex

- Agents write at `.agents/agents/<name>.toml` (was `.codex/agents/`). Override via `outputs.codex.agents-dir`.
- `import codex` round-trips agents/skills/hooks/MCPs. Unknown TOML keys land under `x-codex`.

### gemini

- `command:` accepts list; each entry writes as separate `{matcher, command}` pair.
- Fix: write no longer drops `command` when spec uses a list.

### all

- Hook spec filenames derive from content hash (`<event>[-<matcher>]-<hash8>.yaml`). Re-imports converge.
- JSON outputs no longer HTML-escape `&`, `<`, `>`.

### Dependencies

- `github.com/BurntSushi/toml` v1.6.0 (codex TOML parsing).

## v0.9.0 - 2026-05-14

### Added

- Playground UX: target chips, per-target file selector, theme toggle, mobile layout.
- Source URL in `--help` / `--version`.
- `import` for **aider, amp, warp, gemini, copilot, opencode, zed** (full kind coverage where supported).
- Every importer mirrors target's main file to `AGNOSTIC_AI.md`. Last import wins.
- `import claude` prefers `.claude/rules/*.md` over slicing `CLAUDE.md`.
- `import copilot` lifts leading italic into `description:`; routes `agent-*` / `skill-*` files to matching source dir.

### Changed

- `init` prompts for targets by default on TTY. Pipe a list, or `--all` / `-a` to skip. `-i` / `--interactive` removed.
- `DefaultTargets()` no longer includes `amp` and `warp` (collide with codex on root `AGENTS.md`).

### Fixed

- `import claude` keeps preamble before first `##`; ignores `##` inside fenced blocks.
- `agnostic-ai.yaml`: only `version` required.
- `sync` / `sync --check` fail fast with `output collision` when two targets write the same path.

## v0.8.0 - 2026-05-13

### Added

- `agnostic-ai.local.yaml` per-machine overrides; deep-merged over base. Auto-gitignored by `init` (#128).

### Changed

- Renamed `agnostic.config.yaml` → `agnostic-ai.yaml`. Legacy still loads with deprecation warning (#128).

## v0.7.0 - 2026-05-13

### Added

- `new <kind> <name>` scaffolds a single spec (#31).
- `render <spec> [--target <t>...]` prints emission to stdout (#31).
- `explain <spec>` lists every output a spec contributes to, `--json` (#40).
- `init --preset <go|ts-react|python>` (#47).
- `sync --watch-poll` forces polling backend (#36).
- VS Code extension `editors/vscode/` (#44); JetBrains plugin `editors/jetbrains/` (#101). Schema validation, render commands, drift status indicator.
- Pre-commit recipes (pre-commit/lefthook/husky) at `docs/user/git-hooks.md` (#39).
- WASM playground at `docs/playground/` (#43).
- `validate` rejects unknown hook `event:` with supported list (#112); warns on hook/MCP with no consumer (#114).
- `doctor` resolves stdio MCP `command:` on PATH; install hints for missing npx/uvx/python/docker (#113).
- Opt-in tool features: Copilot chat modes, Cursor commands, Cline, Windsurf, and Warp workflows, Continue assistants, Zed tasks (#104, #105, #106, #107, #108, #109, #110).

### Changed

- `sync --watch`: file notifications and a 50 ms wait after the last edit (sub-100 ms re-sync, zero idle CPU). Polling kept as fallback (#36).
- Code of Conduct contact: `conduct@chemaclass.dev` → `agnostic-ai@chemaclass.es`.

## v0.6.0 - 2026-05-12

### Changed

- **BREAKING**: Amp default `AGENT.md` → `AGENTS.md` (per Sourcegraph spec). Legacy auto-renamed to `AGENT.md.bak` (#67).
- **BREAKING**: Warp default `WARP.md` → `AGENTS.md` (per Warp Rules / AGENTS.md standard). Legacy auto-renamed to `WARP.md.bak` (#68).
- Go toolchain bumped to 1.24 (#76).

### Added

- Native multi-file emission for ◐ adapters:
  - **Copilot** (#64): `.github/instructions/<name>.instructions.md` per scoped rule.
  - **Gemini** (#65): hierarchical `GEMINI.md` + `.gemini/commands/<name>.toml`.
  - **OpenCode** (#66): `.opencode/commands/<name>.md` per agent.
  - **Amp** (#67): hierarchical `AGENTS.md` + `.agents/commands/<name>.md`.
  - **Warp** (#68): hierarchical `AGENTS.md` (agents inlined).
- Hooks and MCP reach Codex (#78), Gemini (#79), Continue (#80), Amp (#81), Zed (#82), Warp (#83), and OpenCode (#84) config files.
- New `outputs` fields: `instructions-dir`, `commands-dir`, `mcp-dir`, `emit-skills-as-commands`.
- `sync --json`, `sync --check --json`, `revert --json`, `doctor --json` (schema v1).
- `agnostic-ai status`: project name, layers, spec counts, targets, last sync, drift count. `--json`.
- First-sync target picker (#92): interactive multi-select when config still lists every target. Selection persisted.

## v0.5.0 - 2026-05-07

### Added

- `sync --only <targets>` / `sync --except <targets>` filters (mutually exclusive). `revert` gains same flags.
- `agnostic-ai validate --fix` rewrites autofixable specs, such as backfilling a missing `name:`; plain `validate` marks fixable issues with `*`.
- Plugin protocol v1 for external adapters (`agnostic-ai-adapter-<target>` on PATH; JSON over stdin/stdout). Docs at `docs/internal/plugin-protocol.md`.
- `adapters.Resolve(name)`: lookup site with built-in → external fallback.
- `agnostic-ai packs add|remove|update|list`: shareable spec packs from Git URLs. Pinned in `agnostic.packs.lock`. Load as a layer before project specs.
- `docs/user/ci.md`: dedicated CI page + `chemaclass/agnostic-ai-action@v1`.
- `completion bash|zsh|fish|powershell`.
- JSON schemas at `docs/schemas/config.schema.json` (generated) and `spec.schema.json` (hand-authored).
- `init` injects `yaml-language-server` schema hint into generated config.

### Changed

- GitHub Release body built from `CHANGELOG.md` via `scripts/release-notes.sh`. No post-hoc `gh release edit`.
- `promote_changelog` writes `## vX.Y.Z - YYYY-MM-DD` (no brackets). `## [Unreleased]` keeps brackets.
- CI lint upgraded to `golangci-lint v2.6`.

### Fixed

- Spec opening settings parse errors report `path:line:col`. Malformed YAML no longer silently treated as body.
- `extract_changelog_section` accepts both `## [vX.Y.Z]` and `## vX.Y.Z`.

## v0.4.0 - 2026-05-05

### Added

- `sync --watch`: re-write on changes (200 ms poll; Ctrl+C exits). Incompatible with `--check`.
- `sync --auto-sync=yes|no`: first-sync TTY prompt; writes auto-sync rule spec; persists answer to config.
- `init --demo`: seed one example spec per source folder.
- `init -i` / `--interactive`: multi-select target picker.
- `import <source>`: translate existing CLI config into specs. Sources: `claude`, `codex`, `cursor`, `cline`, `windsurf`, `continue`.
- Codex subagents: `.codex/agents/<name>.toml`. `x-codex` opening settings passes through.
- Codex skills: `.agents/skills/<name>/SKILL.md`. `x-codex.interface`/`policy`/`dependencies` add `agents/openai.yaml`.
- `--help` examples on every command.

### Changed

- `init` scaffolds under `.agnostic-ai/` by default. `init .` for legacy root layout.
- `sync` skips empty stub files.
- `list` / `validate` print hint when no specs loaded.
- Codex `AGENTS.md` lists agents as pointers, not inlined bodies.

### Removed

- `init --from <source>` flag. Use `init` then `import <source>`.

## v0.3.0 - 2026-05-04

### Added

- MCP server specs (`mcps/*.yaml`) sync to Claude (`.mcp.json`), Cursor, and Copilot (VS Code format). Other targets warn.
- `sync --backup`: copy each existing file to `<path>.bak`. Opt-in. Skipped on no-op writes.
- `agnostic-ai revert`: restore `.bak` if present, otherwise remove. `--dry-run` to preview.
- Auto-managed `.gitignore` block. `gitignore.enabled: true` (or `sync --gitignore on`); lines outside block preserved.
- Provenance markers: each `###` section in merged docs opens with `<!-- source: <relpath> -->`.
- Nested rule scoping. Subdir specs (`rules/backend/auth.md`) carry implicit scope; per-dir adapters route accordingly.
- New adapters: `amp` (`AGENT.md`), `zed` (`.rules`), `warp` (`WARP.md`), `opencode` (`.opencode/AGENTS.md`).
- `init --from cursor`: import `.cursor/rules/*.mdc` (opening settings passes through).
- `init --from codex`: walk for `AGENTS.md` at any depth; translate each `## section` into a rule with inferred `globs:`.

## v0.2.0 - 2026-05-04

### Added

- Skill emission: rules-dir adapters write per skill file; merged-doc adapters list under `## Skills`.
- Generated-by header on merged-document outputs.
- `internal/testutil` with `Chdir` / `TempCwd`.
- `.github/dependabot.yml` weekly updates.
- `SECURITY.md`.
- Roadmap doc.

### Changed

- README simplified; details moved into `docs/`.
- README aligned with AGENTS.md open standard.
- `internal/cli/import_claude.go` split into per-concern files. No behavior change.
- CI writes coverage profile; uploads to Codecov.
- `make build` adds `-trimpath -ldflags="-s -w"`.
- Makefile gains `lint`, `fmt`, `vet`, `cover`.

### Fixed

- CI Windows runner pinned to `bash`.

## v0.1.0 - 2026-05-04

### Added

- Initial release: adapters for Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Aider, Cline, Windsurf, Continue.
- Commands: `init`, `sync`, `validate`, `list`.
- `init --from claude`: import existing `CLAUDE.md` + `.claude/` config.
- `sync --check` and `doctor` for drift detection.
- `x-<target>` opening settings namespace.
- Docs, examples, integration tests, dogfood specs.
- OSS scaffolding: CONTRIBUTING, COC, GOVERNANCE, issue/PR templates, CI, GoReleaser, golangci-lint, Dockerfile, lefthook, Taskfile, dependabot/renovate.
