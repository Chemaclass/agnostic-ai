# Changelog

Changes by release, following [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Releases before v0.100.0 are in [docs/CHANGELOG-archive.md](docs/CHANGELOG-archive.md).

## [Unreleased]

## v0.107.0 - 2026-12-27

### Highlights

- **Deprecated:** `jules` now warns (LINT075). Google closes Jules on December 31, 2026, and a later release removes the target (#5510).
- MCP `deny` and `ask` rules now match names with a dot or a space on OpenCode and Kilo Code (#5498).
- `sync --scope user` and Conversations cover every Claude Code folder in `claude-config-dirs`, for several accounts (#5379, #5386).
- On Wayland, the companion's shortcuts work on GNOME and keep working on KDE Plasma after a login (#5457).
- Screen readers read the held command or edit with its buttons, and say when a chat waits for you (#5407, #5418).

### General

- On Windows, `conversations start` starts the tool's `.exe` with the brief, and refuses a `.cmd` shim such as an npm install (#5391).
- On macOS, a session in an editor or JetBrains IDE terminal names the app on its button and brings its window forward (#5380, #5389).
- `packs add` and `packs update` leave your repository alone when a Git hook runs them, and lock the pack's own commit (#5397).
- `sync --scope user` keeps an `mcpServers` map you wrote, even an empty one, when it removes its last server there (#5394).
- `upgrade` no longer tells you to remove npm's own launcher after an npm install (#5445).

#### Companion

- Screen readers read a held request with its buttons, announce waiting chats and sent answers, and keep their place on refresh (#5407, #5408, #5418).
- Enter and Space open the list after a drag or a screen reader move, and text typed right after the start lands in the search (#5452, #5487).
- A new shortcut uses the letter you press on any layout, and **Keyboard shortcuts** no longer draws a dark square (#5414, #5467).
- The circle opens where you left it on macOS and Windows, and gives the keyboard back to your app (#5411, #5443, #5446).
- The companion and the web interface mark a build that is not a published release as `dev`, with its commit on hover (#5460).

#### Companion on Linux

- On Wayland, shortcuts work on GNOME and last past a login on KDE Plasma, and a second press is no longer ignored (#5457, #5488).
- With GNOME or Plasma on Wayland, the circle keeps its place, stays over other windows and leaves the keyboard to your app (#5481).
- Under X11, the circle shows on every workspace and screen, and the list opens beside it on the first click (#5459, #5461, #5462, #5463, #5464, #5465, #5468).
- Windows are named **Agnostic Companion**, grow with display scale and larger text, and `companion install` adds an app menu entry (#5466, #5469, #5481).
- **Start at login** follows the desktop's settings, and opening a cloud chat with the browser closed no longer times out (#5457, #5458).

#### Companion on Windows

- The send shortcut is now Ctrl+Alt+Shift+V, so AltGr+V types @ on Czech and Hungarian keyboards. A shortcut you chose stays (#5413).
- The list stays open when a screen reader moves to one of its buttons, and `Tab` wraps without losing keys (#5491, #5493).
- **Copy command** updates an `install.ps1` install, and **Start at login** follows the switch in Windows Settings (#5410, #5418).

#### Companion installation and updates

- An update on a busy computer no longer stops halfway, and a start during an update says that one is running (#5418).
- A failed update or check names its cause, and a newer release is offered once it is out (#5415, #5416, #5418).
- `companion stop`, `install` and `uninstall` no longer freeze the companion on macOS and Windows while its server starts (#5412).
- **Install command line tool** finds an existing agnostic-ai, replaces a dead link, and asks you to leave the disk image first (#5417, #5418).
- The disk image app says to open it again after Quit or Hide, and finds Homebrew's GitHub CLI to check where an update was built (#5418).

#### Companion on macOS

- When macOS blocks a paste into Terminal, the message names the setting to change and the steps to fix it (#5418, #5420, #5453, #5483).
- A late answer to the System Events question no longer pastes into another app (#5440).
- Tab reaches every button in the list, and closing the list returns the keyboard to the app in front (#5406, #5441).
- Opening the running companion again shows the list beside the circle (#5450).
- The list always shows ⌃⌥ keys, accepts Cmd+Shift+V, and refuses Cmd+C as a shortcut (#5421).

### By tool

#### Claude Code

- `sync --scope user` writes every folder in `claude-config-dirs`, and cleans up one that leaves the list (#5386).
- Conversations lists, resumes and starts linked chats in each account, and mailbox delivery setup follows that account (#5379, #5386, #5387).
- `import claude` reads the rules in a subdirectory's `.claude/rules` and keeps them limited to that directory (#5499).
- On Linux, Conversations no longer offers to resume or delete a running session, and `mailbox` commands work inside it (#5409).
- `cloud-handoff` stops at the folder trust question with a command to finish, and says what is lost without the GitHub App (#5401, #5402).

#### Kilo Code

- `sync` writes MCP permission keys with Kilo's tool names, so rules match and one server's agent no longer gets another's tools (#5498).
- `sync` and `doctor` warn when a personal skill replaces the project skill of the same name (#5507).

#### CodeBuddy

- `sync` treats CodeBuddy as a reader of `.agents/skills`, writes no agent skills there, and notes a command listed twice (#5500).
- `import codebuddy` reads skills from `.agents/skills` as well as `.codebuddy/skills` (#5501).

#### OpenCode

- `sync` writes MCP permission keys with OpenCode's tool names, so `deny` and `ask` match names with a dot or a space (#5498).

#### Codex

- With home `approvals` set, `sync --scope user` writes `approvals_reviewer = "user"`, so Codex 0.180.0+ keeps requests from Auto-review (#5497).

#### Jules

- **Deprecated:** `lint`, `doctor` and `sync` warn (LINT075) when `jules` is selected, and `init --all` leaves it out (#5510).

#### Goose

- `hook run` adds a placeholder `tool_output` to the `PostToolUse` sample payload (#5502).

### Site

- The Ellipsis, Kiro and Windsurf references correct session files, `settings` forms, `oauth.resource`, hook matchers and Devin permissions (#5503).

## v0.106.0 - 2026-12-19

### Highlights

- **Breaking:** Ellipsis reviewers now sync in the new `harness` shape; a spec still using a `claude_code`, `codex`, or `gemini` block writes no file (#5356).
- The Conversations page shows how much of your Codex plan limit is used, such as `Codex plan 43% used` (#5096).
- `sync` writes Kiro `requestTimeout`, `oauth.resource` and `session_type` matchers, and Crush `on_error` on a `PreToolUse` hook (#5357, #5358, #5359, #5360).

### General

- The Conversations page shows the Codex plan limit used, with window and reset on hover; the view API returns it as `planLimit` (#5096).
- `sync` no longer notes `ID$1` as a placeholder; Claude Code keeps it as text, and the note failed `on-unsupported: error` (#5363).

#### Companion

- Choose **Keep until it ends** to stop the companion asking about a stuck shell, such as a dev server, while that process runs (#5355).

### By tool

#### Ellipsis

- **Breaking:** `sync` writes `harness: {type, model}` and a top-level `prompt`; `combine` and `recheck` now need a `harness` (#5356).
- A spec with a `claude_code`, `codex`, or `gemini` block writes no file and prints the new shape; `gemini` becomes `antigravity` (#5356).
- `import ellipsis` reads the new shape and stops on the old one (#5356).

#### Claude Code

- `sync` notes that 13 more global-config or managed-only keys do nothing in project settings, and drops the removed `feedbackDrafts` (#5362, #5365, #5368).
- `sync` writes `discoveryCache` on MCP servers, from the top level or `x-claude`, and keeps an explicit `false`; a non-boolean value gets a note (#5361).

#### Kiro

- `lint` warns (LINT074) when a non-string hook matcher is written to a target other than Kiro, which runs the hook on every event there (#5372).
- `sync` writes `x-kiro.requestTimeout` to MCP servers and keeps `oauth.resource` (a string or `false`) for Entra ID sign-in (#5357, #5358).
- `sync` and `import` keep a `{session_type: [...]}` matcher on `SessionStart` and `SessionEnd` hooks (#5359).

#### Crush

- `sync` writes `x-crush.on_error` (`allow` or `deny`) on a `PreToolUse` hook so a guard can fail closed, and `import` keeps it (#5360).

#### Antigravity

- `hook run` uses `sh -c` on macOS and Linux and `cmd.exe /d /s /c` on Windows, and no longer refuses shell syntax or Windows (#5371).

#### OpenHands, Augment

- `hook run` passes `cmd.exe` on Windows its command line unescaped, so a quoted path with spaces works (#5371).

### Site

- Five target pages say which synced files wait for folder trust, and six pages got fact corrections (#5364, #5365).

## v0.105.0 - 2026-12-15

### Highlights

- The Codex `sol` alias now writes `gpt-6.2-sol`; rerun `sync` to update `.codex/config.toml` (#5304).
- Companion opens running, ended and Codex T3 Code threads in T3 Code, and lists a Claude Code started in a T3 terminal as a terminal row (#5342, #5348, #5351).
- Companion finds chats by pull request or branch, and offers an approval level that auto-accepts project edits (#5265, #5269).
- T3 Code gets worktree actions: `agnostic-ai t3` prints them and `--worktree-setup` syncs each new worktree (#5268, #5310).
- Codex hook trust in a linked worktree is read from the main checkout, so trusted hooks no longer show as untrusted (#5344, #5349).

### General

#### Companion

- Companion opens a T3 Code session or Codex thread in T3 Code, and lists a Claude Code started in a T3 terminal as a terminal chat (#5342, #5348, #5351).
- Find chats by GitHub pull request link, `owner/repo#42` or `branch:fix/checkout`; each result shows why it matched (#5265).
- Choose Auto-accept edits as an approval level; it approves supported project edits and leaves other permission requests to you (#5269).
- Companion shows the share read from cache and the output count beside today's token total (#5262).
- Screen readers reach the buttons inside a chat row, chats are read by title, and Tab stops on one chat at a time (#5352).

#### Project and sync

- `project` in a linked worktree, nested repository or submodule without its own config fails instead of syncing the checkout around it (#5293).
- `project` and `project --bootstrap` name the version mismatch and say to replace the binary when `package.json` has no agnostic-ai (#5294).
- Sync notes each tool that lacks a hook's `event`; accept it in `coverage.accept` (`kind: hooks`, `field: event`) or set `targets:` (#5301, #5321).
- `sync` keeps CRLF line endings in `.gitignore` and `.worktreeinclude`, and removes the blank line and Unix endings older versions left (#5314).
- Settings import for Claude Code, Copilot, Junie, Qwen Code, CodeBuddy, Pi, Factory and Augment leaves out an effort a model tier gives (#5316).

### By tool

#### Codex

- The `sol` alias now writes `gpt-6.2-sol` (#5304).
- In a linked worktree, `doctor` and `sync` check hook trust against the main checkout's `.codex/hooks.json`, or say to run `sync` there (#5344, #5349).
- The `handoff-hook` session-end hook asks for 3 seconds, the maximum, not 1 (#5289). Approve the changed hook in `/hooks`.
- `import codex` keeps a model alias such as `sol`, no longer pins the alias's `model` in the overlay, and notes an overlay line that pins its id (#5302).
- `import codex` leaves a model tier's effort out of the spec and overlay, and notes a `codex.yaml` `effort` line that pins it (#5316).

#### Qoder

- `validate` accepts the `QueryEnd` hook event, and `sync` writes it after the model switch events (#5279).
- `sync` notes a `QueryEnd` hook `timeout` above 15 seconds, and `hook run` stops one at 5 seconds, or at its `timeout` up to 15 (#5313).
- `hook run` does not count a `QueryEnd` reply that carries a decision, and judges an `async` `QueryEnd` hook as usual (#5313).

#### Claude Code

- Sync notes five more settings that Claude Code ignores in project settings (#5306).
- The `handoff-hook` session-end hook asks for 10 seconds instead of 1.5, so a large repository still gets a handoff file (#5289).
- `sync` notes that `x-claude.inferenceIdpOidc` takes effect only in managed settings, and still writes the key (#5337).

#### Antigravity

- `hook run` reads a failed Antigravity hook, or a `PreToolUse` reply with no decision, as `allow`, as Antigravity does (#5281).
- `import antigravity` keeps `excludeDefaultComponents`, `rules`, `agents`, `hooks` from a subagent file; move any key it removed to `x-antigravity` (#5315).

#### T3 Code

- Print T3 Code actions with `agnostic-ai t3` to open a checkout's dashboard, validate specs and check generated files for drift (#5268).
- Add `agnostic-ai t3 --worktree-setup` for an action that syncs generated files in each new worktree before the agent starts (#5310).

#### Qwen Code

- `import qwen` keeps `hooks.disabled` in the settings spec. If you imported before, copy it to `x-qwen.hooks.disabled` by hand (#5309).

#### Grok

- `sync` no longer refuses rule files that only the managed block of a CRLF `.gitignore` ignores (#5314).

#### Ellipsis

- Sync notes `name`, `paths` or `comments` under `x-ellipsis.combine` or `recheck`, and stops under `on-unsupported: error` (#5286).

#### OpenHands

- The `terminals` sync note no longer says `.openhands/setup.sh` runs at repo start. Docs now say when it runs in each product (#5298).

### Site

- The T3 Code page opens with what each Claude Code and Codex thread loads and three setup steps, then covers worktrees, hook trust and MCP (#5341, #5347).
- The Antigravity reference lists `excludeDefaultComponents`, `rules`, `agents` and `hooks` under `x-antigravity` and how their paths resolve (#5297).
- Kiro docs: `oauth.issuer` applies from CLI 3.9.0; `client-credentials` is listed with its limits (3.10.1, HTTP, local V3 session) (#5299).
- Factory docs say regex hook matchers need `<server>___<tool>` and `Agent` aliases `Task`; Warp docs say MCP `args` is optional, default `[]` (#5300, #5339).
- Docs say Codex CLI 0.176.0 and Qwen Code 0.30.1 list skills without descriptions; Qwen Code restores them with `x-qwen.skills.listing: full` (#5338).

## v0.104.0 - 2026-12-12

### Highlights

- **Breaking:** Move `sync.allow-outside-folders` to your user config and use absolute paths (#4837).
- See today's Claude Code and Codex token counts in the web app, Companion or `conversations stats` (#4950, #5093, #5095).
- Codex now uses GPT-6.3 Astra for `astra` (#5249).
- Import and sync preserve more tool settings, including OpenHands hooks and Augment permissions (#5225, #5223).

### General

#### Project boundaries

- **Breaking:** Set `sync.allow-outside-folders` in user config only. Move project entries there as absolute paths (#4837).
- `lint` flags `sync.allow-outside-folders` in a project's local config (LINT072) (#4837).
- Import and its preview refuse configured output file links that lead outside the project, into Git metadata or to Git-ignored files (#4831).
- `cleanup`, `revert`, `migrate` and `upgrade --requires` refuse unapproved outside spec folders before locking (#4860).
- Folders with names like `..cache` count as children in hook, session and source checks (#4966).

#### Conversations and the web app

- The web app and Companion show today's Claude Code and Codex tokens per chat and in total, with a breakdown on hover (#4950, #5093).
- `conversations stats` prints today's token counts as a table or JSON without running `serve` (#5095).
- `GET /api/views/conversations` includes `tokensToday`, `tokensTodayTotal` and `tokensSince` (#4950).
- Conversations shows an unknown tool's own name in file claim conflicts (#4975).
- Web edits wait for the tab to unlock before the app sends them (#4978).

#### Previews and lock files

- Dry runs and `sync --plan` match real lock errors for directories, pipes and unwritable paths when a lock is needed (#4870, #4873, #4881).
- A dry run leaves a file untouched if another process puts it in place of the lock pipe during the check (#4874).
- Previews of `init`, `cleanup` and `revert` refuse broken `.agnostic-ai` links and links to a file (#4875).
- `init --dry-run` refuses an existing project with the real run's message (#4880).
- Previews resolve inline `@../` includes beside the real project, as `sync` does (#4843).

#### User settings and hooks

- User-level commands read `$AGNOSTIC_AI_HOME/commands/`, and sync warns for unsupported targets. Use `new command --scope user` to add one (#4886).
- User sync leaves malformed hooks-only files alone for Cursor, Factory and Trae when it has no hooks to add or remove (#4886).
- User sync reports invalid hook shapes in files it needs to parse and preserves the file (#4886).
- User sync keeps another tool's files and shared hook scripts even inside a synced tool's folder (#4910).
- User sync and its preview report when a native value replaces a differently shaped portable setting in a JSON settings file (#5117).

#### Shared files and sync

- The first sync summary omits skipped scoped rules (#5217).
- `sync --backup` keeps an earlier `.bak` when the current output still matches the last sync (#4951).
- `import` keeps descriptions and `Applies to:` globs for rules inlined in a shared instructions file (#4952).
- Config rewrites keep YAML `<<:` merge keys as written (#4904).
- Markdown link checks and `@path` includes recognize the same fenced code blocks (#4967).

#### Hooks and approvals

- Codex user sync removes stale built-in handoff hooks that caused duplicate startup notices and Git snapshots (#5257).
- On Windows, `hook run` stops leftover subprocesses for command hooks outside Crush's embedded shell (#4963).
- `install-hook`, `import reconcile`, `hook worktree-remove` and `hook worktree-refresh` stop Git and exit 130 on Ctrl-C or `SIGTERM` (#5065).
- `approvals` resolves relative `AGNOSTIC_AI_HOME` and `CODEX_HOME` paths from its working directory (#5084).

#### Companion chats and approvals

- Companion sends one prompt to several idle or working local Codex chats or foreground Claude Code chats in Ghostty on macOS (#5256, #5261).
- The shield beside Home shows the most permissive approval mode and opens **Permissions** (#5258).

#### Companion menus and notices

- Escape or Tab from a chat menu returns focus to the row, and Home and End reach the first and last menu item (#4914).
- Long list errors scroll without hiding Settings, show the first line from `serve` and a hint, and keep the last 2 KiB in the log (#4914).
- The version mismatch notice offers a **Copy install command** button for `agnostic-ai companion install` and selectable text (#4914).
- The Companion accepts chat names up to 120 characters, including emoji, and keeps longer drafts for editing (#4914).

#### Companion settings and updates

- On X11, Companion starts without taking keyboard focus and remembers where the window manager moves the circle (#5216, #5220).
- The Companion counts time asleep toward the day between automatic update checks (#5074).
- The Companion menu shows when an update check or CLI install is running (#5074).
- Saving Companion settings keeps damaged JSON in `companion.json.bad` or a dated backup (#5074).

#### Builds

- Builds use Go 1.27.5 for standard library security fixes (#5142).

### By tool

#### Codex

- Import and sync keep HTTP MCP `http_headers_helper_env_vars`, even when empty, and sync flags project use or relative helper paths (#4888).
- Daily token totals count nested subagents once, and chats still show active subagents when a review lacks a parent chat (#5094, #5103).
- Home sync writes the failure policy for eligible `failClosed: true` command hooks (#4916).
- Cloud handoff checks that the installed CLI can launch on the branch before changing Git state (#5171).
- The `astra` alias now selects GPT-6.3 Astra for agents and project settings. Use `gpt-6-astra` to keep the previous model (#5249).

#### Qwen Code

- Project and home sync write exec-form hook `args` and flag `shell` or spaces in the program name (#4889).
- Sync accepts exec-form hook project paths using `${QWEN_PROJECT_DIR}` or `${CLAUDE_PROJECT_DIR}` (#4889).
- Home sync keeps `failClosed: true` for eligible command hooks (#4916).
- Sync writes plan mode for subagents that request it (#4925).
- Sync keeps argument filters on project command, HTTP, and prompt hooks (#5175).

#### Trae

- Home sync writes `~/.trae/commands/` specs, takes over matching commands and protects other hand-written files (#4886).
- Home sync reports dropped command fields and rejects unsupported Claude Code syntax with `on-unsupported: error` (#4886).
- Home sync adds hooks and scripts, keeps your entries, and rejects an explicit version other than 1 in managed `~/.trae/hooks.json` (#4886).
- Sync skips WebSocket MCP servers with a note (#4892).
- Import keeps module-local rule scopes and nested project command paths (#5211, #5212).

#### Augment

- Sync keeps Auggie 1.x MCP references (`${NAME}` and `${NAME:-default}`) in environment variables, headers, URLs and arguments (#4885, #4939).
- Project sync keeps disabled MCP servers disabled (#4917).
- Project and home sync keep the working directory for stdio MCP servers (#4928).
- Import and sync keep Auggie project permissions in order, including shell denials and native matchers (#5172).
- Import keeps project MCP servers and hooks and explains how to resolve conflicts in `.augment/settings.json` (#5208, #5240).

#### OpenHands

- Import keeps command hook names and sync lists agent files hidden by generated agents (#5236).
- After `OH_PERSISTENCE_DIR` changes, user sync checks the previous hook path only when OpenHands is selected (#5237).
- Import reads both project agent directories and respects native name precedence (#5203).
- OpenHands SDK project hooks keep native prompt and agent handlers through import and sync (#5204).
- User sync manages supported command hooks and their scripts for the local OpenHands SDK while preserving existing hook entries (#5205).

#### Qoder

- Lint warns past 24 KiB for `AGENTS.md`, 8 KiB per rule or 16 KiB for always-on rules together (#4893).
- Home sync, lint and validate reject conditional rules before they can become always-on instructions (#4930).
- Import and sync keep nested project command names and their native display labels (#4931).
- Lint reports generated `AGENTS.md` chains above the Qoder CLI combined limit (#5195).

#### Claude Code

- A non-mapping `x-claude.env` stops sync before settings are written and raises a validate error (#5116).
- Project sync reports when an `x-claude` value replaces a setting of a different shape (#5102).
- Sync warns when frontmatter exceeds 64 KB in an agent, project skill or project command (#5177, #5239).
- `validate` accepts native Claude Code `Interrupt` hooks (#5178).

#### Antigravity

- Sync rounds MCP timeouts up to `timeoutSeconds` and honors native overrides, and lint flags subsecond timeouts without an override (#4887).
- Home sync and import support explicitly targeted IDE hooks and keep their native names (#4924).
- Sync reuses the preferred plugin manifest and removes root duplicates it owns (#5200).

#### Factory

- Home sync adds hooks to `~/.factory/hooks.json` and scripts to `~/.factory/hooks/`, keeping existing entries (#4886).
- Sync writes repository review guidance for Droid CI, which reads it from the target branch (#4920).
- Import preserves the hook disable flag and reads JSONC hook files with a UTF-8 byte order mark (#5182, #5183).

#### Windsurf

- Home sync and import support the Devin CLI user MCP file and retain disabled servers (#4941).
- Devin CLI loads the individual always-on rule files written by sync (#4940).
- Import, validate, and sync accept Devin's native `SessionTitle` hook (#5189).

#### GitHub Copilot

- Import and sync keep MCP refs and escaped literals, with `${NAME}` in CLI fields and `${env:NAME}` in VS Code fields and URLs (#4885, #4932).
- Import keeps disabled MCP server names even without a project definition, and sync preserves names added by hand (#5235).
- Import keeps disabled MCP servers disabled and reads wrapped and bare repository MCP files (#5173, #5181).

#### Crush

- `hook run` runs the final command of a piped Crush shell hook in a subshell, so `cmd | read x` leaves the outer value alone (#4905).
- `hook run` marks results from host substitutes for Crush's Turtle utilities as assumed (#5179).
- `hook run` includes the native event alias and a sample tool call ID for Crush `PreToolUse` hooks (#5180).

#### Kimi Code

- Sync points misplaced MCP files and skills to their respective locations at the Git root (#4915, #5194).
- Import no longer reports duplicate skills in `.agents/skills/` when the shared copy still matches what sync wrote (#5238).
- Import reads both Kimi and shared project skills and skips duplicate names (#5186).

#### OpenCode

- Import names the nested agent and command files it skips (#4927).
- Sync names project files that override settings in `opencode.json` (#5233).
- Import reads JSON and JSONC project config from the root and the OpenCode directory (#5187).

#### Pi

- Import reads `AGENTS.override.md` in each folder and reports skipped root overrides (#5234).
- Import uses the active root override for project instructions (#5190).
- Sync lists overrides that take precedence over generated instructions (#5234).

#### Goose

- Sync sets `on_failure: block` for `failClosed: true` on `PreToolUse` and warns on other events (#4884).
- Set `outputs.goose.mcp-file` to write stdio MCP servers in a Goose project plugin (#4922).

#### Grok Build

- Project import and sync preserve verbose permission rules (#4918).
- Project import and sync preserve native HTTP hooks (#4921).

#### Junie

- Home sync and import support Junie's user MCP file with project server fields, and sync skips disabled servers (#4919).
- Project and home sync name the source when a skill name exceeds Junie's 64-character limit (#4926).

#### Amp

- Import and sync keep remote MCP transport and OAuth settings (#4929).
- Import and sync use the active project settings file, including an existing JSONC file (#5174).

#### CodeBuddy Code

- Import and sync keep nested project commands under the same slash command names (#4944).
- Project hook specs keep HTTP and agent handlers and accept the `UserPromptExpansion` event (#5192, #5193).

#### Continue

- Import reads `.yml` MCP blocks and YAML blocks in nested MCP folders (#4943).
- Sync rejects invalid MCP connection timeouts before writing the server block (#5213).

#### Gemini CLI

- Sync and lint flag agent names Gemini CLI skips, such as `Code.Reviewer` or `_draft` (LINT073) (#4890).
- Sync warns about `SessionStart` hooks whose `compact` matcher never fires (#5201).

#### Zed

- Sync converts portable MCP timeouts to Zed seconds (#4942).
- Import and sync keep native task arguments separate, including arguments that contain spaces, and retain extension-backed MCP settings (#5176, #5199).

#### Cline

- Home sync and import support the Cline CLI MCP file and retain disabled servers (#4923).

#### Warp

- Sync and lint accept `$ARGUMENTS`, `$ARGUMENTS[N]` and `$N` in Warp skills and still flag `` !`command` `` lines (#4891).

#### Jules

- `doctor` skips cloud startup advice for read-only Jules projects (#5215).

#### Aider

- Import reads the configured project ignore file, including paths with spaces and punctuation (#5202).

#### Ellipsis

- Import and sync preserve the optional review recheck block (#5206).

#### Kiro

- Workspace and named-agent MCP output keep the configured OAuth issuer (#5185).

#### Mistral Vibe

- Import reads UTF-16 project TOML files with a byte order mark (#5188).

#### Cursor

- Import and sync preserve the native Cloud Agent environment name (#5191).

### Site

#### Settings and permissions

- The approvals guide shows how to allow trusted reads with `permissions.allow` and notes Qwen Code user-level permission lists (#4949).
- Home sync docs explain how dropping a target removes synced agents and skills, including with `--only`, and keeps instructions and hooks (#4911).
- The Auggie agent color guide lists eight names for 1.x and ANSI names for 0.x (#4901).
- The Trae guide points to **Settings > MCP**, and the Devin guide explains default imports and how to turn them off (#4898, #4897).
- The Kilo guide explains how the two project configs merge, including instructions and MCP servers (#4945).

#### Reviews and hooks

- The Copilot guides cover the code review setup workflow and the default-branch requirement for cloud-agent hooks (#4896, #4900).
- The Ellipsis guide covers earlier requests for changes that remain in force and verdict comments on PRs Ellipsis opened (#4899).
- The Crush guide distinguishes hooks for the main agent from events inside a subagent (#4936).

#### Target guides

- The Junie and Grok Build guides link to current vendor references (#4933, #4934).
- The OpenHands guide limits path-triggered rules to local chats, and the Amp guide notes that Amp also loads `.claude/rules/` (#4935, #4894).
- The Cursor guide covers Terminal UI rules discovery and points to the Grok target (#4895).
- The Warp guide lists supported MCP transports, and the Aider guide explains its working directory for auto-loaded files (#4937, #4938).
- The Zed guide lists `show_summary` and `show_command`, and the CodeBuddy guide records its 2.189.0 verification (#4902, #4903).

## v0.103.0 - 2026-12-06

### Highlights

- **Breaking:** `approvals.mode: yolo` approves every call, deletes and `git push` included; only your own ask rules and protected paths still ask (#4624).
- **Breaking:** Sync and import stop on a folder outside the Git repository, or an untracked file there, unless allowed (#4553, #4807, #4815).
- **Breaking:** Sync stops on a config or spec file linked outside the project, or to a Git-ignored file such as `.env` (#4537, #4546, #4555).
- `import --dry-run`, `use --dry-run` and `init --from --dry-run` stop where the real run stops, with the same message (#4558, #4636, #4657, #4707).
- `packs add` installs one folder of a Git repository, `packs discover` finds packs your dependencies ship, `packs check` tests one (#4395, #4397, #4399).

### General

#### Outside folders and links

- **Breaking:** `sync` stops on a source folder outside the Git repository before writing its lock, unless `sync.allow-outside-folders` lists it (#4553, #4838).
- **Breaking:** Sync reads a file outside the project only when its repository tracks it, so it cannot inline `~/.aws/credentials` (#4580, #4807).
- **Breaking:** Outside any Git repository, an outside folder needs `sync.allow-outside-folders` in your user-level `agnostic-ai.yaml` (#4815).
- **Breaking:** Commands stop on an `agnostic-ai.yaml` or `agnostic-ai.local.yaml` linked outside the project or into `.git`; copy the file in instead (#4555).
- Sync stops on an instructions file, overlay, script, personal spec or `@path` linked out or into Git (#4472, #4537, #4538, #4545, #4552, #4578).

#### Git-ignored files

- **Breaking:** Sync stops on a spec, instructions, overlay, script or config file linked to a file Git ignores, such as `.env` (#4546, #4572, #4583).
- Sync stops on a review or inline `@path` line that names a Git-ignored file, in any letter case the disk opens as that file (#4565, #4573).
- Your own ignore rules win over a committed `!` line, and sync stops when Git cannot answer, as under `safe.directory` (#4579, #4580).
- `lint` reports each linked or ignored file sync stops on as `LINT053`, naming the file and its target, never its text (#4559).
- Sync asks Git once per repository, `serve` rereads Git on each request, and a thousand `@path` imports read in under a second (#4567, #4590, #4754).

#### Previews match the real run

- Previews stop on an outside link, pipe, or unreadable or read-only file only where the real run does (#4558, #4599, #4606, #4616, #4628, #4635, #4636, #4656).
- Previews hold folder links as links, copy nothing behind them, and print no text the run skips (#4575, #4586, #4597, #4598, #4617, #4779, #4809, #4810).
- Previews ask Git with the `.gitignore` the run writes, and list skills and seeded files as written (#4591, #4603, #4604, #4619, #4654, #4670, #4734, #4799).
- Previews take the project lock, plan outside source folders, and word errors as the run (#4667, #4707, #4708, #4744, #4750, #4752, #4805, #4820, #4850).
- Previews keep the built-ins cache clean and check a thousand files in about a second (#4717, #4722, #4723, #4751, #4758, #4759, #4761, #4806, #4813, #4852).

#### Pipes, size limits and disk writes

- Spec loads, `import`, `sync`, `lint`, `doctor` and `check` stop on a pipe, socket or device and name it, instead of waiting (#4621, #4627, #4714, #4749).
- A file over 8 MiB, or `@path` and review includes adding up past it, stops with an error naming the file and the limit (#4637, #4713, #4714, #4755).
- A spec with a large nested mapping or a 110,000-entry permission list loads in about a second instead of tens of seconds (#4638, #4639).
- `sync` saves the files it wrote to disk before it returns on every OS, so a power cut after a sync no longer leaves them empty (#4469, #4550).

#### Terminal output

- Names from packs, configs and targets that hold control characters print quoted in errors and reports (#4613, #4640, #4662, #4694, #4735, #4764).
- `sync --dry-run`, `render`, `import --dry-run --diff`, `migrate` and `sync --scope user` quote lines holding terminal codes (#4659, #4794, #4796).

#### Packs

- `packs add` and `packs apply` take one folder of a Git repository, written `repo//folder@ref`; `packs update` reinstalls that folder (#4395, #4595).
- `packs discover` lists the packs your Composer and npm dependencies ship; `packs update` stops on a new or changed MCP server (#4397, #4614).
- `packs new` scaffolds a pack and `packs check` validates it without a project, listing what `sync` writes for each tool (#4399).
- A Git source's query, fragment or token never reaches the terminal, in refusals, Git errors or traces (#4609, #4641, #4653, #4697).
- `packs add` and `packs update` refuse a local pack holding a pipe or device, and a Git pack with a dangling spec link (#4596, #4611).

#### Import and use

- `import` and `use` refuse a tool file linked outside the project, into `.git` or to an ignored file, before writing anything (#4566, #4669).
- `import` and `use` stop on a `sources` folder or committed tool folder link outside the repository unless it is allowed (#4784, #4811).
- Import and sync leave out `.git` and `node_modules` in skill and rules folders, and restore overlays with a `.git` file (#4668, #4766, #4771, #4776, #4777).
- A failed `import` keeps a link to a missing folder and leaves no lock or `.gitignore` change behind (#4716, #4738, #4812).
- `use` checks `agnostic-ai.local.yaml` first, and an import through a folder link asks for `--overwrite` again (#4743, #4800, #4819, #4854, #4856).

#### Approvals, MCP and install

- **Breaking:** In `yolo`, Claude Code questions get their first option, so brief your agents to put the safe choice first (#4624).
- `yolo` logs a settings ask rule as `tool-settings` and a protected path as `protected-path`, and the hook is faster in `review` (#4632, #4660).
- With **Ask me** and Claude Code's or Qwen Code's mode key unset, the Companion offers **Finish setup…** to write it (#4790).
- `sync` names an MCP server with a `url` and no `type`, asks for `http`, `sse` or `ws`, and no longer writes an empty entry (#4715).
- A Companion CLI older than `requires` points to **Check for updates**, and `project --bootstrap` retries a slow version probe (#4629, #4841).

#### Conversations and Companion

- Rows show the model and effort of each Claude Code and Codex conversation's latest turn, such as `Opus 5.5 · high` (#4536).
- Session CPU reads as a share of the machine, and the orbit dots count every working subagent, `codex exec` runs included (#4539, #4541).
- A background subagent waiting on its own shell stays listed as waiting, and a held permission request stays in Needs you (#4540, #4650).
- The Companion reports a failed update only from the CLI's result file, and removes result files from earlier attempts (#4415, #4453).
- Small buttons take a 24 px click area, Page Up and Page Down move the selection, and a non-JSON server reply shows its words (#4857).

### By tool

#### Claude Code

- `approvals status` knows Claude Code 2.1.283 starts in auto mode, and reports ask when a tool file keeps the reviewer from running (#4630).
- With `ask` in your home config, `sync --scope user` writes `permissions.defaultMode: "default"`, so prompts show instead of auto mode (#4631).
- Sync notes six more managed-only settings keys as having no effect in project and user settings (#4676).
- The user-scope effort note names the models that ignore `effortLevel`: Opus 5.5, Sonnet 5.5, Haiku 5.5, Fable 5.2 and newer (#4685).

#### Mistral Vibe

- `approvals review` writes `default_approval_policy = "smart-approve"`, keeps a different value with a warning, and moves `default_agent` (#4679).
- Sync stops on an agent named exactly `ask`, `accept-edits`, `smart-approve` or `auto-approve`, which Vibe reads as a policy (#4680, #4823).
- `sync` notes `safety`, `bypass_tool_permissions` and `permission = "always"` in an agent's `x-vibe`, which Vibe 3.1.4 ignores (#4684).

#### Codex

- A hook with `failClosed: true` writes `"onFailure": "block"`, and `import codex` reads it back (#4671).
- `approvals status`, the Companion and the web settings say "changed since you trusted it" after a sync changed a trusted entry (#4633).
- With `memory.personal: repo`, a committed kind that skips `.codex/config.toml` keeps the memory and handoff folders writable.

#### Qwen Code

- An explicit `ask` writes `tools.approvalMode: "default"` with `sync --scope user`, so trusted folders stop starting in auto mode (#4631).
- `failClosed: true` writes `"onFailure": "block"` on every event Qwen Code 0.29.4 evaluates, `PostToolUse` included (#4671, #4821).

#### Kimi Code CLI

- `sync` writes a project MCP entry with no command or URL as a partial override, such as `{ "enabled": false }` (#4678).
- `lint` accepts that partial override when Kimi is the only enabled target that reads the spec (#4822).

#### CodeBuddy Code

- Lowering `session-retention-days` warns that `codebuddy cleanup` removes expired sessions, as 2.189.0 no longer deletes them itself (#4687).
- The summary after `sync` names `CODEBUDDY.md` for always-on rules and `.codebuddy/rules/` only for conditional ones (#4826).

#### Grok Build

- A hook with `failClosed: true` writes `"failClosed": true` on `PreToolUse` and `UserPromptSubmit` (#4671).

#### Ellipsis

- Sync writes `x-ellipsis.combine` to `.ellipsis/code-review.yaml`, import keeps it, and `x-ellipsis.output` gets a note (#4677).

#### Junie

- `sync` writes a remote MCP server's `oauth` object with `clientId` and `callbackPort` to `.junie/mcp/mcp.json` (#4674).

#### Kilo

- `sync` writes a local MCP server's `cwd` to `kilo.jsonc`, and notes it on a remote server (#4673).

#### Pi

- Sync writes an MCP server's `protocol` key to `.pi/mcp.json`, and import keeps it under `x-pi` (#4672).

#### Kiro

- `hook run` reads a `UserPromptSubmit` hook that exits 2, or returns `{"decision":"block"}`, as `block` (Kiro CLI 3.7) (#4682).

#### Antigravity

- `hook run --edit` uses `write_file` and `edit_file`, and a matcher for a retired tool name gets a note that it matches nothing (#4681).

#### Amp

- `sync` notes each `x-amp` key Amp ignores in workspace settings, such as `amp.url` and `amp.dangerouslyAllowAll` (#4675).

#### Gemini CLI

- With `memory.personal: repo`, committing `gemini:instructions` no longer drops the memory folder from `context.includeDirectories`.

#### OpenCode

- With `memory.personal: repo`, committing `opencode:instructions` no longer drops the memory and handoff folder rules from `opencode.json`.

#### Qoder

- With `memory.personal: repo`, committing `qoder:instructions` no longer drops the memory and handoff folders from `.qoder/settings.json`.

#### Windsurf

- In a linked worktree, the main checkout's handoff folder stays in `permissions.allow` when committed kinds leave out `settings`.

#### Crush

- The hook matcher note gives the MCP tool name as `mcp__<server>__<tool>`, as Crush v0.105.0 names it (#4683).

#### Factory

- The reference says a `PreCompact` block stops a manual compaction only, never an automatic one (#4688).

#### Warp

- `import warp` also reads skills from `.kiro/skills/`; a skill of the same name in an earlier folder still wins (#4689).

### Site

- The approvals page says which tools answer questions in `yolo`: Claude Code does, and Codex, Kiro, Qwen Code and Qoder do not (#4643).
- The Cursor and Kimi Code pages give the vendor versions their notes were checked against (#4686, #4824).

## v0.102.0 - 2026-12-04

### Highlights

- **Breaking:** `sync` stops on a spec file linking outside the project or into `.git`. Replace it with a file or a link inside the project (#4429, #4441).
- **Breaking:** `sync` refuses to change an output that has another hard link or that another user owns, and names the path (#4272, #4470, #4471).
- `sync`, `sync --scope user`, `install-hook` and `memory index` replace files whole, so a failed write leaves no file cut short (#4272, #4410, #4411, #4412).
- Protected paths hold in `yolo` mode and through symbolic links in the Codex and Gemini CLI protect hooks (#4439, #4440).
- `packs apply` installs a pack's MCP servers and skills into project tool files without adopting agnostic-ai (#4398).

### General

#### Sync and recovery

- `sync` replaces each changed output whole, so a failed write, as on a full disk, no longer leaves an output or `.agnostic-ai/outputs.lock` cut short (#4272).
- A failed `sync --scope user` puts back only the files it changed, keeps a file another tool wrote meanwhile, and names any it could not restore (#4410).
- A failed `memory index` keeps the previous `MEMORY.md`, and the rebuild waits for imports into the same store (#4411).
- `install-hook` replaces an existing Git hook whole, leaves a hard link's other name unchanged, and fails on a read-only hooks folder (#4412).
- Interrupted pack installs keep the installed pack and lockfile, and the next add or update removes incomplete staging folders (#4413).

#### Links and protected paths

- **Breaking:** Spec loads stop on a project or pack spec link outside the project or into `.git`, and `packs add` and `packs update` refuse one (#4429, #4441).
- **Breaking:** `sync` refuses an output with another hard link or owner and names the path; `--dry-run` and `--check` report it (#4272, #4470, #4471).
- `revert` refuses to restore or remove through a link leading outside the project or into `.git`, names the path, and still reverts every other file (#4436).
- `import all` skips a command, agent or rule file or folder that links outside the project, with one `skipped <path>` note each (#4430).
- `new` refuses existing file links and keeps spec creation inside the project or an explicitly selected source folder (#4447).

#### Permissions, Git and local files

- In `yolo` mode, the approvals hook asks about an edit or shell command that names a path the project's settings specs protect (#4440).
- On a user-level server, an edit that loosens approvals needs a tab from `agnostic-ai view --scope user` or the Companion **Dashboard** (#4428).
- Read-only checks such as `sync --check` no longer run commands that a repository names in its own Git config (#4437).
- Local-only Claude permissions keep their settings and backup paths in `.git/info/exclude` (#4473).
- Specs in `.agnostic-ai/local/` stay out of every file `gitignore.commit` keeps in Git, so a sync with local overrides leaves `git status` clean (#4402).

#### Packs, MCP, specs and import

- Add `packs apply` to install a pack's MCP servers and skills into project tool files without adopting agnostic-ai (#4398).
- Stdio MCP specs can list launch commands in order, sync picks the first that matches the project's files, and lint checks Vibe support (#4396, #4484).
- Import reads Zed and CodeBuddy files with comments and trailing commas, and keeps equivalent imported specs byte for byte (#4331, #4336).
- A generated-block marker named in `AGNOSTIC_AI.md`, a rule or a code example no longer cuts the rest of the instructions from every tool (#4435).
- The note about plain agent and skill references counts only the rules sync writes (#4406).

#### Conversations and Companion

- Companion and web client show how long a working turn has run and its CPU use, plus total agent load (#4326, #4350).
- The web client and Companion share session grouping rules and show quiet times of two weeks or more in weeks (#4345).
- The Companion reads a result file from the CLI to report update failures, including when it restores and reopens the earlier app (#4340).
- Detect open terminal sessions on Linux using `/proc`, with `lsof` as a fallback (#4342).
- Resuming conversations refuses paths with a backslash and apostrophe, and VS Code terminal commands run binaries whose path has spaces (#4433, #4446).

#### Install, upgrade and editors

- `agnostic-ai use` and the first-sync picker keep `agnostic-ai.yaml` valid for any `targets` list style, and replace the file in one step (#4454).
- VS Code and JetBrains offer the same render targets as `agnostic-ai status --json`, including local overrides (#4346).
- `install.sh` names the archive whose checksum is missing, and `upgrade` keeps standalone binaries ahead of the latest stable release (#4432, #4434).
- Lint reads the sync record once per run, and project hooks reuse successful version checks while the installed binary stays the same (#4416, #4417).
- On Windows, OpenCode catalog reads and Codex renames stop the helper and its child processes when they finish or time out (#4459).

### By tool

#### Codex

- The protect hook follows symbolic links, so an `apply_patch` edit through a link into a protected folder is blocked (#4439).
- The protect hook keeps literal backslashes in file names on macOS and Linux and reads backslashes as separators in Git Bash on Windows (#4475).
- The protect hook checks complete Unicode file names and recognizes whitespace around patch headers (#4476).

#### Gemini CLI

- The protect hook follows symbolic links, so a `write_file` or `replace` through a link into a protected folder is blocked (#4439).
- The protected-path hook reads multiline edit payloads on macOS and Linux (#4474).
- The protect hook keeps literal backslashes in file names on macOS and Linux and reads backslashes as separators in Git Bash on Windows (#4475).

#### JetBrains

- The status bar shows `check failed` and displays the error messages on hover when `sync --check` reports errors (#4347).
- The drift status bar runs no CLI command in an untrusted project, shows `not trusted`, and starts checking once you trust it (#4438).
- Sync, Render and the drift status bar no longer report a false timeout when the CLI prints more than the pipe holds (#4445).

#### Grok

- Sync keeps the generated header off hand-written project configs and warns when the TOML merge drops comments (#4442).
- `sync` no longer deletes a permission rule you wrote in `.grok/config.toml` when a spec that also listed it drops it (#4443).

#### Companion

- On Windows, the Companion saves settings while the web interface reads them (#4341).
- The panel footer shows the installed Companion version next to All, Local and Cloud (#4351).

#### Claude Code

- Import quotes skill descriptions with a colon followed by a space so the portable skill passes validation (#4349).

#### OpenCode

- See saved OpenCode chats in Conversations with `agnostic-ai serve --opencode-catalog`, or print them with `conversations catalog --opencode` (#4352).

#### Copilot

- Sync reports invalid MCP option values and lists what Copilot CLI accepts (#4450).

#### Qoder

- Sync reads `if`, `async`, `asyncRewake`, `shell`, and `once` from `x-qoder` hook overrides (#4451).

### Site

- The playground shows both the Goose hook configuration and its plugin manifest (#4393).
- The playground renders Junie rules in `.junie/AGENTS.md` (#4480).

## v0.101.0 - 2026-12-02

### Highlights

- **Breaking:** If a YAML file holds several specs separated by `---`, put each spec in its own file before syncing (#4099).
- **Breaking:** OpenCode agents without `mode` now sync as `subagent`. Set `x-opencode: {mode: null}` to keep OpenCode's own default role (#4154, #4160).
- **Breaking:** Gemini project sync stops if none of an agent's allowed tools map to Gemini. List the intended Gemini tool names in `x-gemini.tools` (#4170).
- Run `agnostic-ai use <tool> --dry-run` to see what adding a tool would import, write and back up before changing any project files (#4188, #4267).
- `validate --json` gives CI scripts errors and warnings in the same format as `lint --json`, with the same exit code as plain `validate` (#4192, #4261).

### General

#### Setup and configuration

- **Breaking:** Each nonempty YAML spec must be one mapping. Split specs separated by `---` into individual files (#4099).
- `init` refuses unsafe paths and unknown tools before scaffolding, and preserves files and links already at the config path (#4143, #4146, #4186).
- `init` accepts mixed-case piped targets and quotes paths containing `#`, and `new --dry-run --quiet` prints the spec (#4186, #4187).
- Local overrides keep values such as `010` and `1.10` as written, including in configs with YAML anchors and merge keys (#4145, #4149).
- Invalid sync modes, empty target names and keys under `outputs` that misspell a configured tool now produce errors (#4119, #4181).

#### Spec files and migrations

- Markdown specs recognize frontmatter after a byte order mark or leading blank lines (#4097, #4113).
- `migrate` can edit a file twice and now rewrites Markdown specs with Windows line endings. Save credentials `--dry-run` says it removes (#4120, #4144, #4238).

#### Adding tools and importing settings

- `use --dry-run` previews config, imports, outputs and backups in a temporary copy, also on Windows, and reports steps that would fail (#4188, #4267, #4322).
- `use` confirms a tool after its import succeeds and skips the backup when the imported MCP server list stays the same (#4188).
- `import --dry-run` lists files it would create or change, counts unchanged files and names the specs that need `--overwrite` (#4189).
- Import counts changed specs by kind and suggests tools with new or edited native files, including on Windows (#4189, #4322).
- A failed single-tool import rolls back its writes, while `import all` keeps the results from successful tools (#4111).

#### Sync and recovery

- `sync --json` keeps earlier entry points in the ledger if one fails to write, and skips deleting `outputs.lock` as stale on a failed update (#4276).
- `sync --untrack` updates the Git index only after a complete sync and removes only tracked, ignored generated files (#4276, #4282).
- If `sync --backup` cannot save a backup, rollback leaves the untouched original file alone (#4272).
- `revert` checks its arguments before modifying files, and `revert --force` keeps restored shared skills (#4106, #4226).
- `cleanup` keeps source backups and removes stale generated backups, and both `cleanup` and `doctor --fix` refuse to write during sync (#4106, #4223).

#### Target selection and drift

- Sync runs each target once, rejects `--except` if it excludes them all and omits notes specific to excluded targets (#4183, #4190, #4283).
- User-scope drift checks group files by cause and suggest a sync command with the same target filters (#4190).
- `sync --plan`, `sync --check` and `doctor` attribute a removed file to its sole recorded writer when that target is still configured (#4190, #4268).
- `status` counts shared instructions in drift and aligns its text columns. Use `status --json` for scripts that read those counts (#4191).
- Strict coverage checks skip notes for entries whose only outputs are marked unmanaged (#4278).

#### Agents and command specs

- Cloud handoff prompts carry the next agent's job, limits and check command, accept a same-role substitute, and report a missing required reviewer (#4179).
- Agent `tools` accepts comma-separated names, and sync names targets that omit a populated `disallowedTools` list (#4167, #4174, #4175).
- Sync notes command `model`, `argument-hint` and `allowed-tools` a tool omits; lint accepts `allowed-tools` if a selected tool writes it (#4176, #4177, #4180).

#### Permissions, privacy and diagnostics

- File rules ending in `/` cover the folder; the gate resolves dangling links behind linked folders and asks about `sed -n` brackets with the delimiter (#4096).
- Permission views no longer show every file denied by `**/secrets/**`; file counts ignore case and include skipped top-level folders a pattern names (#4098).
- Web previews and `render` hide passwords behind `sudo`, `env` or `sh -c` and in `curl -u`, and redact JSON fences tagged `JSON` or `json5` (#4097).
- Sync notes escape line breaks in names and paths, and adapter errors name their tool once (#4148, #4163).

#### Generated files and hooks

- Cursor, GitHub Copilot and Trae quote descriptions YAML would misread, and TOML updates preserve local dates and times (#4100, #4103).
- Hook and MCP `args` and `env` keep numbers and booleans as text, and sync finds hook scripts next to shell quotes and operators (#4104, #4107).
- Decision hooks run in the foreground, and sync omits and notes a hook timeout that is negative, infinite or not a number (#4150, #4153).
- `hook guard after-edit` finds paths relative to its working folder or project root, and `hook run` rejects conflicting inputs before running a hook (#4245).
- Sync omits MCP entries without a usable command or URL, and `mcp tools` lists reachable servers and exits 1 if any probe fails (#4161, #4164, #4200, #4246).

#### Validation and lint

- **Deprecated:** `validate --fix` runs the checks without changing files and prints its notice on stderr (#4192, #4253).
- `validate --json` reports errors and warnings in the `lint --json` format and keeps the text command's exit code (#4192, #4261).
- `validate` fails on a spec whose frontmatter opens with `---` and never closes, as `lint` does with LINT006 (#4192, #4253).
- `validate` only notes a spec no enabled tool reads, unless `on-unsupported: error` rejects it; the web hook form still refuses such a hook (#4259).
- Lint flags misnamed spec folders, wrong value types and bad rule `scope`, and suggests only keys the spec reads (#4113, #4114, #4116, #4152, #4165, #4166).

#### CLI and local server

- Flag misuse reports `AAI-302` with a fix; `graph`, `explain`, `new` and `import reconcile` check flags before the upgrade prompt (#4189, #4190, #4288, #4293).
- Unknown `hook`, `memory`, `handoff`, `mailbox`, `conversations` and `mcp` subcommands exit 1 even with `--help` (#4213, #4214, #4215, #4216, #4217, #4230).
- `serve` stops at startup without a project config and explains a busy port, and `view --scope project` needs one too (#4202, #4203, #4249, #4250, #4257).
- `serve -q` prints only its address line, API bodies over 1 MB get a JSON 413, and `POST /api/global/create` rejects text after JSON (#4115, #4250, #4284).
- Most count messages use the singular for one item, and `init --from` prints the next steps once (#4093, #4095, #4186).

#### Tracing specs and outputs

- `why` names tools that read a shared root file, reports missing or blocked outputs and suggests generated paths with the same filename (#4196).
- `explain` accepts codes typed like `aai301` or `lint7` and bare spec names, lists ambiguous matches and notes a missing `--file` path (#4184, #4198).
- `render` names the same-name spec that replaced a file, and `list --help` explains the labels for local overrides and versioned built-ins (#4221, #4243).
- `compare` shows `excluded` or `unknown` where it said `unsupported` and skips an unstated MCP `type`. In scripts, read `differences` from `--json` (#4235).
- `graph` lists specs with no output, distinguishes same-name specs by kind and links each to its files in DOT and Mermaid diagrams (#4234).

#### Doctor and verification

- `doctor` lists checks with findings under Next step, and `doctor -t` checks only that tool's MCP commands (#4102, #4231).
- `doctor -q` shows findings and next steps, drift lists stop at 10 paths unless `-v`, and JSON adds MCP commands, unset variables and unmanaged files (#4252).
- `verify --record` checks the result path before running a verifier, and `verify compare` counts regressions and missing targets (#4201, #4233).
- `lsp` accepts `--stdio`, finds the project above its folder when the editor names no root, and marks LINT019 and LINT052 on their own lines (#4218, #4237).

#### Packs, projects and memory

- `packs add` rejects credentials in Git URLs and links outside a local pack while preserving executable bits on local scripts (#4236).
- Git hooks check nested projects and refuse links outside the checkout. Use `install-hook --force` to point one at another project (#4256).
- `project` forwards `-q` and `-v` to child commands, drops its extra `exit status` line and completes `--against` with `index` or `HEAD` (#4210, #4222, #4229).
- Memory commands find the nearest config or memory folder above the working directory within the current checkout (#4247).

#### Sessions and handoffs

- The handoff skill records delegate progress and completed reviews before stopping the session's jobs, except those you ask to keep (#4305).
- `handoff list` shortens paths and commit IDs in its table, and the new `handoff list --json` prints absolute paths and full commits (#4214, #4241).
- `mailbox done`, `accept` and `decline` accept a thread ID as an argument, and refusals explain the next step (#4248).
- The text output of `approvals log --since` reports when the time window excludes every recorded decision (#4232).
- `conversations start --help` gives the 4,096-byte limit for a session brief (#4240).

### By tool

#### Companion

- Dismissed message drafts reopen with their text, claimed files leave Send and Cancel visible, and actions a draft blocks say to finish or cancel it (#4302).
- List refreshes keep keyboard focus, errors stay until dismissed, and the keyboard can read clipped titles and scroll long threads or commands (#4303).
- Settings opens while permissions and mailbox options load and explains circle-menu refusals; shortcut help has chat menu keys and inactive shortcuts (#4304).
- Switching to the only matching Codex tab marks its reply read, and idle Claude Code chats with only `/clear` appear under Active (#4274, #4280).
- Source installs verify the module, checks say when it is up to date, and quiet upgrades drop routine Companion lines (#4207, #4219, #4228, #4251, #4288).

#### Web interface

- After a lost connection, the last page stays readable with editing off and shows how to restart `agnostic-ai view` for project or user settings (#4298).
- Conversations refreshes on return or retry, keeps rename drafts and linked tool filters, and explains empty or unavailable chat lists (#4105, #4299).
- Focus follows change previews, protected path edits and the approvals confirmation, and Enter submits changed text or number settings (#4108, #4300).
- Add hook drafts survive filters and finding links, search results show full titles on hover, and Escape closes one dialog at a time (#4090, #4112, #4301).
- Finding buttons name their subject, the Conversations Copy command name starts with its label, and long prompts and replies expand by keyboard (#4299, #4301).

#### Claude Code

- Project sync, user sync and `hook run` read Claude-specific hook settings such as `if`, `once`, `async` and `shell` from `x-claude` (#4150).
- Validation accepts `PreSkillShellCommand`, and sync warns when a prompt hook on that event would block matching shell commands (#4136).
- Project sync names the MCP servers, skills and commands that use a name Claude Code reserves (#4139, #4147).
- Import quotes agent, command and rule descriptions that break YAML, and lint flags misplaced wildcards in `x-claude.permissions` Bash rules (#4109, #4113).

#### GitHub Copilot

- Sync maps matching `allowed-tools` in dedicated skill folders and lists skipped patterns, while import keeps native approvals (#4125, #4141, #4172).
- `lint` and `explain --context` include hand-written instructions VS Code will read and count inlined rules once, including on Windows (#4290, #4322).
- A custom instructions path preserves VS Code's `AGENTS.md` setting, and sync reports both files only when both survive cleanup (#4277, #4286, #4292).

#### Codex

- When hooks share a command, a blocking one stays blocking and one without a matcher still runs for every tool (#4118).
- After `sync --keep-edits`, rule notes reflect the instructions file left on disk (#4277, #4292).
- `hook run --payload` uses the compaction trigger to match `PreCompact` and `PostCompact` hooks (#4287, #4291).

#### OpenCode

- **Breaking:** Portable agents default to `subagent`. Set `x-opencode: {mode: null}` on old imports without `mode` to keep their native role (#4154, #4160).
- Import keeps aliased agent fields and an omitted native mode, and accepts comments and trailing commas in `opencode.json` MCP settings (#4110, #4160).

#### Cursor

- Sync skips unsupported Cursor hook events, lint flags them, and `hook run --expect` checks whether Cursor can run a Claude Code copy (#4215, #4266).
- Import preserves unquoted rule globs such as `*.go` and descriptions with punctuation when reading `.mdc` files (#4109).

#### Gemini CLI

- **Breaking:** Project sync stops if none of an agent's allowed tools map to Gemini. Set `x-gemini.tools` to the intended native tools (#4170).

#### Qoder

- Import keeps MCP gateway URLs under `x-qoder.qoder_url`, and validation accepts `PreModelSwitch` and `PostModelSwitch` hooks (#4136, #4138).

#### Ellipsis

- Sync writes `mcp`, sync and import still accept `mcp_servers`, and import leaves an environment untouched if a server cannot be written back (#4137, #4142).

#### Junie

- Import preserves agent names with spaces and fields that use YAML aliases, and sync refuses names that map to the same ID (#4155, #4160).

#### Qwen Code

- Hooks with `decision: stdout` run in the foreground even when a nested `x-qwen.hooks` handler sets `async: true` (#4151).

#### Factory

- Sync names droids whose names contain characters other than lowercase letters, digits, hyphens and underscores (#4140).

#### Kiro

- Validation accepts the `SubagentStop` hook event (#4136).

### Site

- The Updates page groups releases by month and shows three highlights for the latest release, and the docs index uses the same plain layout (#4082, #4083).
- Docs search finds words inside flags and dotted keys, sidebar and contents links are larger, and wide tables scroll by keyboard (#4088, #4117, #4309).
- Guides fix Cursor's agent folders, date VS Code's Local harness cutoff for `.vscode/mcp.json`, and cover Mistral Vibe approval settings (#4133, #4134, #4135).
- The handoff guide explains the Windows shell limit for Factory hooks, and the Jules guide drops the step to commit `AGENTS.md` (#4156, #4157, #4159).
- The tab rename guide explains why renaming an iTerm2 tab leaves its Companion chat name unchanged (#4037).

## v0.100.0 - 2026-11-28

### Highlights

- **Breaking:** the Companion is now Agnostic Companion: `make companion` builds `agnostic-companion` and macOS downloads use that name (#4048, #4061).
- `builtins: [autosync]` and `install-hook` keep generated tool files current after a clone, pull, rebase or branch switch (#4029).
- Cloud agents get their setup from Git, with `doctor environment` to check it and install steps for Claude Code and Copilot (#4003, #4005, #4006, #4027).
- Rename a chat by renaming its Ghostty, WezTerm or kitty tab, pin chats, and drag one chat onto another to start a handoff (#4037, #4041, #4054).
- Web Conversations groups chats by attention, filters by place and tool, and offers the Companion's row actions and pins (#4013, #4016, #4042, #4056).

### General

- `builtins: [autosync]` syncs tool files on session start, and `install-hook` also covers rebases and prints lines for lefthook, husky or pre-commit (#4029).
- `gitignore.commit: [cloud]` keeps cloud setup files in Git; `doctor`, `init` and `lint` (LINT067) warn on ignored outputs or no memory index (#4027, #4028).
- `doctor environment` lists cloud setup files, Git status and `.gitignore` fixes, plus the variable, secret and domain names specs declare (#4006, #4007).
- `upgrade` updates the npm install holding the running CLI, and the Companion copies that command or links the release page (#4072, #4073).
- `sync --scope user` removes skills and agents it wrote for tools dropped from the home config's `targets`.

### By tool

#### Web Conversations

- Chats that need you come first, then working, active and archived ones, which start collapsed; the place filter is saved in the page address (#4013, #4016).
- Rows offer the Companion's actions and pins, and group actions mark loaded chats that match your filters read or complete (#4042, #4056).

#### Companion

- **Breaking:** the app is now `Agnostic Companion.app`; `agnostic-ai companion` keeps your settings and the installed app path (#4048, #4053, #4061).
- A chat in a single-pane Ghostty, WezTerm or kitty tab follows a tab rename; the tab rename guide lists versions (#4043, #4063, #4066, #4067, #4070).
- Pin chats to the top, and drag one chat onto another to open the handoff form; it keeps focus and typed worktrees on refresh (#4041, #4054, #4061).
- Waiting mailbox threads say what delivery needs and offer Copy message; Needs you skips old history and closed terminal chats (#3988, #4049, #4059).
- Settings match the web, with Updates, shortcuts and simpler archiving; search has more room, Enter opens a chat (#3987, #4009, #4010, #4012, #4015, #4017).

#### Claude Code

- Cloud handoff launches from the exact pushed commit in a temporary single-branch clone (#4019).
- `sync` turns an environment's `install` commands into a Claude Code cloud session hook (#4003).
- LINT043 skips facts already in personal memory in either worktree when both use checkout mode (#4051).
- On Windows, Conversations offers the resume command without a terminal when a file blocks the session data folder (#4014).

#### Codex

- `cloud-handoff` reads the environment id from `git config agnostic-ai.codex-cloud-env`, offers to save it, and refuses invalid ids (#4022, #4025).
- `sync` and `validate` accept an `exec-policies-file` inside `.agnostic-ai/` again; 0.99.0 refused it with AAI-102 (#4036).
- The Codex and Gemini CLI protected paths hook finds the project root from where sync writes it; Codex also runs it below the Git root (#4026).
- Switching to a guessed Codex tab keeps the conversation list closed and shows the notice when you reopen it (#4008).

#### GitHub Copilot

- `x-copilot.setup-steps` generates a GitHub Actions setup workflow from your environment's `install` commands (#4005).
- `cloud-handoff` can send a task to the Copilot coding agent with `gh agent-task create` (preview) and get a pull request back (#4022).
- `sync` keeps `# vX` comments on pinned setup actions, and lint rejects a version comment with a line break (#4023, #4025).

#### Cursor

- Environment spec domains become Cursor's `egressAllowlist` (#4007).

### Site

- The Companion tab rename guide records tested Ghostty, WezTerm, kitty, Konsole and tmux versions (#4058, #4064).
- A fresh-clone walkthrough checks the setup Claude Code and Codex Cloud receive for a small Python project (#4034).
