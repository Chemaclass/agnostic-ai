# Changelog

Changes by release, following [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Releases before v0.100.0 are in [docs/CHANGELOG-archive.md](docs/CHANGELOG-archive.md).

## [Unreleased]

### Companion

- The orbiting dots around a working chat count every working subagent its list shows, including `codex exec` runs started from Claude Code, so they match the "N subagents" line.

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
