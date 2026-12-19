# Upstream sources per target

Canonical vendor docs for every registered target. Auditors fetch from here instead of searching, which is the single biggest cost saver in a run: a fixed, known list of pages beats discovery every time.

One `## <target>` section is required per registered target, each with a `docs:` line and a `watch:` line. `tests/integration/target_audit_sources_test.go` enforces that, so a new adapter cannot merge without its vendor docs landing here too.

Keep each section's prose, everything but the `docs:`, `changelog:`, `schema:`, and `code:` lines, at 350 words or fewer; the same test enforces it. A section holds the URL lines, `watch:`, and one-line `quirk:` (fetch routes), `trap:` (a claim that once caused a wrong finding) and `decision:` (a choice already made) bullets. State a temporary gap as an open issue link, never as a standing fact. Do not append dated "verified on" notes or release summaries that changed nothing we emit. Git history, `scripts/target-audit/signals.tsv`, and the closed `target-audit` issues keep that record.

Where a host serves a `.md` copy that moves less often than the scraped page, list the `.md` URL: it carries no navigation, cookie banner, or build stamp, so a site rebuild does not mark it changed. Measure a host with `scripts/docfetch.sh --mirrors` and `--compare-mirrors` before switching it (#1127).

`docs` = the pages describing the file formats agnostic-ai emits. `changelog` = where new features land first; read it before the docs when hunting for "what changed since last audit". A `github.com/<owner>/<repo>/releases` changelog reads the releases API. Its row hashes the tag and date of each stable release, so a prerelease or a rolling `nightly` tag never moves it, and its delta carries the notes of each release newer than the last audit's, under `# new releases`. Prefer it to a scraped changelog page wherever a vendor publishes GitHub releases. `schema` = a JSON Schema the vendor publishes for a file we write. Its row hashes key paths, types, enums, and required lists only, so its delta names each added or removed setting and ignores reworded descriptions. It is the highest-signal row a target has: list one wherever the vendor or SchemaStore publishes it. `code` = a source file on GitHub that defines a surface no schema covers, such as the hook event enum or the loader that finds skills and instructions. It moves when the pull request merges, before the docs. Pin one or two files per target, never a directory, and only for a target whose source is public. Each line carries `(added <date>)`; drop a file that gave no confirmed finding or signal within four weeks, since code churns more than docs.

## URL line grammar

`scripts/docfetch.sh` parses the `docs:`, `changelog:`, `schema:`, and `code:` lines, so they follow one grammar. Entries are separated by ` · `. A full URL sets the base for the entries after it on that line. `/path` resolves against that URL's origin, and `.../path` against its directory. Text in parentheses is commentary and is never fetched, and neither is anything inside backticks. Any other line in a section, including `watch:`, `quirk:`, and `trap:` notes, is prose for a human and is not fetched.

## What a fetch proves

Vendors move doc hosts often, so a 404 is itself a finding: record it as `docs-moved` and put the replacement URL in the report so this file gets patched.

**A 200 is not a correct entry.** One run found four entries whose URLs were live and whose named authority was dead, and each one had hidden a real finding from earlier runs. A URL health check cannot catch that class, so read the content of an entry you rely on, not its status code.

`scripts/docfetch.sh` runs the recovery ladder for client-rendered pages, moved URLs, app shells, and blocked hosts, and tags every row with the mode that produced its text. Read `.agnostic-ai/skills/target-audit/references/fetch-playbook.md` when a row comes back `failed`, `app-shell`, `soft-404`, `extract-limit`, or `redirected`. That file also holds the per-vendor routes and the fetch failures that have cost real audit time.

---

## claude

- docs: https://code.claude.com/docs/en/memory (rules) · /docs/en/claude-directory (session cleanup) · /docs/en/hooks · /docs/en/worktrees.md (hook cwd follows the active worktree while CLAUDE_PROJECT_DIR stays at the launch root) · /docs/en/sub-agents · /docs/en/skills (slash-commands merged in; `.claude/commands/` still works) · /docs/en/mcp · /docs/en/settings (prose on file precedence and reload) · /docs/en/settings-reference (the settings **key** table; that is the page an auditor needs, and it is a different page from /settings, both 200 as of 2026-09-11) · /docs/en/desktop (preview servers in `.claude/launch.json`, which environment `dev-commands` write since #1372) · /docs/en/plugins/mods/overview · /docs/en/plugins/mods/events · /docs/en/plugins/mods/reference · /docs/en/plugins/loading
- changelog: https://github.com/anthropics/claude-code/blob/main/CHANGELOG.md
- schema: https://www.schemastore.org/claude-code-settings.json · /claude-code-launch.json
- watch: `.claude/rules/` loading, settings.json, plugin and marketplace keys. MCP fields `headersHelper`, `timeout`, `alwaysLoad`, `bareElicitationCapability` and `oauth`; explicit false forces tool deferral since 2.1.287 (#1642). AGENTS.md fallback, provider carve-outs, project toggle scope, and `.claude/AGENTS.md` discovery. Stable hook common fields. The `PermissionRequest` reply and whether a hook `allow` skips `ask` rules (decision 022), which the approvals built-in relies on.
- decision: `oauth.clientSecret` is not emitted. The secret "is stored securely in your system keychain ... not in your config".
- decision: experimental agent hooks stay excluded. Command, HTTP, MCP-tool and prompt handlers emit and import.
- quirk: when `/settings-reference` and the CHANGELOG disagree, prefer the CHANGELOG. The reference once documented `taskOutputMaxChars` without a marker after v2.1.277 made it a no-op; since 2026-09-25 it carries "Removed in v2.1.277". A missing deprecation marker there has meant stale before.
- quirk: date a CHANGELOG entry by parsing the `## <version>` headings. Summarised fetches and flat dumps misdated it twice.
- decision: we kept emitting `taskOutputMaxChars` while npm `stable` sat below 2.1.277. `stable` reached 2.1.277 by 2026-09-29, so it goes (#1381).
- trap: `.claude/settings.json` is not claude-only. Copilot CLI reads a five-key subset, `enabledPlugins` and `hooks` included (#956).
- trap: Claude does not read `AGENTS.local.md`, `AGENTS.override.md` or anything under `.agents/`.
- trap: Claude Code reads AGENTS.md when no CLAUDE.md exists (v2.1.277). So claude must always write CLAUDE.md, in every layout, or it inherits codex's AGENTS.md (#885). The user toggle cannot substitute: "Claude Code ignores it in project and local settings files."
- decision: `import claude` walks CLAUDE.md, `.claude/CLAUDE.md`, AGENTS.md, `.claude/AGENTS.md`; root AGENTS.md yields to codex, amp, warp, crush, kiro or opencode (#893). `doctor_unmanaged.go` keeps `{"AGENTS.md", "codex"}` single-owner on purpose.
- trap: Mods ship in 2.1.287 at `/docs/en/plugins/mods/`, not `/docs/en/mods`. In-process handlers are unsandboxed and differ from settings hooks. Skill assets can bundle a skills-dir plugin enabled through `x-claude.enabledPlugins`.

## codex

- docs: https://learn.chatgpt.com/docs/build-skills.md · /docs/agent-configuration/subagents.md · /docs/custom-prompts.md · /docs/hooks.md · /docs/config-file/config-reference.md · /docs/agent-configuration/rules.md (exec-policy precedence, not AGENTS.md discovery) · /docs/agent-configuration/agents-md.md (AGENTS.md discovery) · /docs/permissions.md (beta Permission Profiles, filesystem and network only)
- changelog: https://learn.chatgpt.com/docs/changelog (on 2026-09-27 it dropped and then restored the Codex CLI 0.157.x entries within hours) · https://github.com/openai/codex/releases (the stable CLI releases with their notes; alphas are prereleases and never hash)
- schema: https://learn.chatgpt.com/docs/config-schema.json · https://www.schemastore.org/codex-hooks.json · /codex-skill-metadata.json
- code: https://github.com/openai/codex/blob/main/codex-rs/hooks/src/events/mod.rs (one module per hook event, added 2026-09-30) · https://github.com/openai/codex/blob/main/codex-rs/core/src/agents_md.rs (`AGENTS.md` discovery and fallback names, added 2026-09-30)
- watch: the skills dir, which moved `.codex/skills` to `.agents/skills`; prompts, deprecated in favour of skills; hooks JSON event names; the local-environment page (https://learn.chatgpt.com/docs/environments/local-environment.md), which does not yet show the `.codex/environments/environment.toml` layout. The `PermissionRequest` reply, its fail-closed fields, and the order of a hook allow against `approvals_reviewer = "auto_review"`, which the approvals built-in relies on.
- trap: the `environment.toml` layout (`[setup]`, `[setup.win32]`, `[cleanup]`, `[[actions]]` with `name`, `icon`, `command`, optional `platform`) comes from files the Codex app writes, not from docs (#1393). If the page starts documenting it, diff against `internal/adapters/codex/environment.go`.
- trap: package-style MCP names (`/`, `@`, `:`) round-trip; do not re-file. `checkSpecName` no longer exists, and its only grep hits are stale `.claude/worktrees/` copies. The live check is `spec.ValidateName`, and `writeCodexMCPs` uses `spec.MCPFileName`. Non-bare TOML headers quote via `tomlKeySegment` (#706).
- trap: three permission surfaces, do not conflate them (#923). `approval_policy` is one global mode. Permission Profiles cover filesystem and network, with no ask verb. Exec-policy `prefix_rule` matches the portable lists, and we already write it through `outputs.codex.exec-policies`.
- trap: `model_reasoning_effort` is not a closed enum. `ReasoningEffort` in `codex-rs/protocol/src/openai_models.rs` parses any non-empty string as `Custom`. Treat the doc tier lists as guidance and re-pull that file if a value set is asserted.

## gemini

- docs: https://geminicli.com/docs/cli/session-management/ · https://geminicli.com/docs/hooks/ (`GEMINI_PROJECT_DIR`, which the memory hook roots on, target-audit 2026-10-14) · https://geminicli.com/docs/hooks/reference/ · https://geminicli.com/docs/core/subagents.md · https://geminicli.com/docs/reference/tools.md · https://geminicli.com/docs/cli/skills/ · /docs/cli/custom-commands/ · /docs/reference/configuration · /docs/cli/trusted-folders/ (the folder trust that gates project `.gemini/settings.json`, behind the "run it only in a folder you trust" memory hook note, target-audit 2026-10-14) · /docs/cli/gemini-ignore/ (the ignore file Gemini CLI actually reads is `.geminiignore`; `.aiexclude` belongs to Gemini Code Assist, a different product, target-audit 2026-08-27)
- changelog: https://github.com/google-gemini/gemini-cli/releases
- schema: https://github.com/google-gemini/gemini-cli/blob/main/schemas/settings.schema.json
- code: https://github.com/google-gemini/gemini-cli/blob/main/packages/core/src/hooks/types.ts (the `HookEventName` enum, added 2026-09-30) · https://github.com/google-gemini/gemini-cli/blob/main/packages/core/src/agents/agentLoader.ts (agent frontmatter and MCP fields, added 2026-09-30) · https://github.com/google-gemini/gemini-cli/blob/main/packages/core/src/hooks/hookRunner.ts (hook env variables, `$GEMINI_PROJECT_DIR` substitution, shell selection and plain-text stdout, which the hooks page does not state, added 2026-10-15)
- watch: `.gemini/skills/` vs `.agents/skills` alias precedence, the `settings.json` hooks and mcpServers schema, the `/docs/core/subagents.md` frontmatter table for new fields, and whether `kind: remote` needs more than passthrough.
- trap: hooks need a nested `hooks` array; the v0.59.0 loader drops flat entries (`packages/core/src/hooks/hookRegistry.ts`, #762). Handler timeouts are milliseconds; `sequential` belongs to the definition.
- trap: subagent `tools` takes Gemini's snake_case names from `/docs/reference/tools.md` (`run_shell_command`, `replace`, `grep_search`), not Claude's. `geminiToolName` in `internal/adapters/gemini/agents.go` maps eight generic names and drops the rest with a coverage note. Re-check on tool renames (`grep_search` keeps `search_file_content` as legacy alias).
- decision: `.gemini/agents/*.md` emits since #733; the old per-agent TOML command survives behind `outputs.gemini.emit-agents-as-commands`.

## cursor

- note: the legacy Cursor docs redirects now identify the Grok Build Agents Window. Verify installed Cursor behavior independently before treating a redirected page as a Cursor runtime contract.
- docs: https://cursor.com/docs/skills · /docs/subagents · /docs/rules · /docs/hooks · /docs/mcp · /docs/bugbot · /docs/reference/third-party-hooks.md (the Claude Code hook-compatibility page; uncited until target-audit 2026-09-12, #756) · https://cursor.com/help/customization/skills.md (the old `/docs/agent/chat/commands` 308s here, to a "migrate commands to skills" FAQ; no Cursor page documents `.cursor/commands` any more, target-audit 2026-08-27) · https://cursor.com/docs/configuration/worktrees (`.cursor/worktrees.json`, which environment `setup` writes since #1368)
- changelog: https://cursor.com/changelog
- schema: https://cursor.com/schemas/environment.schema.json
- watch: `.mdc` frontmatter fields; camelCase hook events (`beforeShellExecution`); environment.json schema; the Third-Party Imports default flipping or being renamed; `.cursor/hooks.json` changing rank; a skill precedence rule or a new compatibility root.
- trap: Cursor loads Claude Code hooks. `/docs/reference/third-party-hooks.md` ranks `.cursor/hooks.json` 3rd and `.claude/settings.json` 6th, and "All matching hooks from every source run." Syncing claude and cursor runs every hook twice. Gated by "Include Third-Party Plugins, Skills, and Other Configs", on by default. Do not assert whether camelCase names inside `.claude/settings.json` fire; the mapping covers PascalCase only.
- trap: Cursor natively loads `.cursor/skills/` and `.agents/skills/`, where codex now writes. The third-party switch gates Claude/Codex compatibility roots, not the native shared root (#957). Do not infer cross-root precedence or repeated loading.
- decision: cursor stdio MCP entries emit `type` (the field table marks it required, #895). Keep it cursor-only: Claude Code reads a missing `type` as stdio, and the shared builder serves claude, kiro, junie, qoder, factory and copilot.
- trap: `/docs/mcp` rows **Roots** as "Supported". That is the protocol capability, not a config key; no per-server field table has `roots`.
- quirk: try official pages and `.md` mirrors before a reader proxy. Anonymous `r.jina.ai` requests can return 401 even when the official page loads.
- note: prompt hooks emit `type`, `prompt`, optional `model` and common options (#768).

## copilot

- docs: https://docs.github.com/en/copilot/reference/custom-agents-configuration.md · https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/add-skills.md · https://code.visualstudio.com/docs/agent-customization/mcp-servers (MCP; VS Code's docs are authoritative for `.vscode/mcp.json`, docs.github.com does not cover it) · https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers.md (the Copilot CLI MCP page; this is the one that names the accepted top-level keys) · https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference.md (Copilot CLI user, repository, and local settings plus repository model policy) · https://code.visualstudio.com/docs/agents/reference/mcp-configuration (the VS Code-only MCP fields `targets/copilot.md` cites) · https://docs.github.com/en/copilot/concepts/customizations/hooks.md · https://docs.github.com/en/copilot/reference/hooks-reference.md (14 events) · https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/use-hooks.md (the default-branch requirement) · https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference.md (Copilot CLI MCP server fields such as `deferTools`, `filterMapping`, `oauthScopes` and `oidc`)
- changelog: https://github.blog/changelog/label/copilot/
- watch: `applyTo` semantics in `.github/instructions/*.instructions.md`; agent frontmatter keys; `cli-config-dir-reference` precedence, its fourteen repository keys (a `permissions` key retires the MDM note) and the model allowlist format; the hooks table (14 rows against 12 PascalCase spellings); cloud agent gaining `exec`; a sixth key in the `.claude/settings.json` cross-read subset; any page naming the `.mcp.json` top-level key or a cloud-agent `.github/mcp.json`.
- decision: Copilot CLI reads `.mcp.json` and `.github/mcp.json`, not `.vscode/mcp.json` ("It uses the unsupported top-level key `servers`"). We write `.github/mcp.json`; root `.mcp.json` is opt-in via `outputs.copilot.root-mcp-file` because claude shares the root (#646).
- decision: hooks pass `event:` through verbatim, since the page accepts camelCase and PascalCase. Wrapper is `{"version": 1}` with an integer; the field is `timeoutSec`.
- trap: `userPromptTransformed` and `subagentStart` are camelCase-only, so `SubagentStart` parses and never fires. `HookEvents` derives the PascalCase list from `hookLifecycle` and excludes the legacy `SubagentStart` sort key (#888).
- trap: `agentStop` pairs with `Stop`, not `AgentStop`. Grepping `AgentStop` finds nothing; no pairing was dropped.
- trap: hook sources combine, and the CLI also reads `.claude/settings.json` for five keys, `enabledPlugins` and `hooks` among them. One spec targeting claude and copilot runs twice (#755, #956).
- trap: `exec`/`args` are "Only supported in Copilot CLI"; cloud agent honors only `bash`/`command`.
- trap: there is no project `.copilot/settings.json`. Every mention is `~/.copilot/settings.json`; the repo file is `.github/copilot/settings.json`.
- trap: permissions are MDM-only (#917). Unlisted repository keys "are silently ignored", and `~/.copilot/permissions-config.json` "doesn't support deny rules".
- trap: no VS Code page documents a per-server `roots` key. When a field claim repeats across targets, check `BuildRoots` in `emit/mcp.go` and every page it feeds.
- decision: `disabledMcpServers` in `.github/copilot/settings.json` is the disable route; `mcp.json` has no `disabled` key.
- decision: hook `cwd` and `env` stay copilot-scoped. Do not share the MCP `tools` allowlist with codex, whose `tools` is a map of sub-tables.
- decision: preserve top-level `inputs` and `sandbox` in `.vscode/mcp.json`; CLI and root mirror files are wholly managed (#757). `dev.debug` is stdio only (#769).

## aider

- status: dormant. `main` last moved 2026-05-22 (sha 5dc9490). aider.chat is a Jekyll site in `aider/website/`, so `gh api repos/Aider-AI/aider --jq '.pushed_at'` bounds the whole target. Re-open the full sweep if it moves past 2026-05-22.
- docs: https://aider.chat/docs/usage/conventions.html · https://aider.chat/docs/config/aider_conf.html
- changelog: https://aider.chat/HISTORY.html
- watch: whether Aider gained any per-file rules/skills surface (today it is conventions + `.aiderignore` only).
- trap: `releases/latest` returns v0.86.0 and misleads. Aider stopped publishing Releases but kept tagging (newest v0.86.2 / v0.86.3.dev). Read tags.

## cline

- docs: https://docs.cline.bot/customization/cline-rules.md · /customization/skills.md · /getting-started/config.md (append `.md` to any path for a clean markdown mirror; `llms.txt` lists every page)
- changelog: https://github.com/cline/cline/releases
- code: https://github.com/cline/cline/blob/main/apps/vscode/src/sdk/hooks-adapter.ts (the VS Code hook adapter, added 2026-10-15) · https://github.com/cline/cline/blob/main/apps/vscode/src/core/hooks/hook-factory.ts (VS Code hook discovery, added 2026-10-15)
- quirk: the source of truth for project paths is `sdk/packages/shared/src/storage/paths.ts` in `cline/cline`, the `resolve*ConfigSearchPaths` functions. Read it before trusting `/getting-started/config`. Print it with `gh api repos/cline/cline/contents/sdk/packages/shared/src/storage/paths.ts --jq '.content' | base64 -d`.
- trap: `apps/vscode/src/core/storage/disk.ts` (`GlobalFileNames`) is no longer the authority. `GlobalFileNames.clineRules` has zero call sites. Cite it only for what the VS Code extension alone resolves.
- trap: rules live in two layouts, `.clinerules` and `.cline/rules`. Source: `resolveWorkspaceRulesConfigPaths`, "Every Cline surface ... must honor both". `.clinerules` stays our default because the VS Code Rules panel creates there. Do not call `.clinerules` deprecated: `resources/deprecations.md` does not list it.
- trap: agents at `.cline/agents/` must be `.yml`/`.yaml` with `---` frontmatter carrying `name` and `description`. Source: `configured-agent-config.ts` (`isYamlFile`, `ConfiguredAgentFrontmatterSchema`), repeated in `cline-hub` and `cli`. A file that fails the schema is dropped silently.
- trap: the skills doc and source disagree. The doc lists `.claude/skills`, the source (`getWorkspaceSkillDirectories`) lists `.agents/skills`. We emit to `.cline/skills`, which both name, and import reads all four. Inert, do not re-decide.
- decision: workflows emit to `.clinerules/workflows`. Only that path reaches the VS Code extension; `.cline/workflows` does not. `CLINERULES_EXCLUDED_SUBDIRECTORIES` keeps workflows, hooks and skills out of the rules scan.
- decision: hooks emit one extensionless executable script per event under `.clinerules/hooks`, the only layout both the VS Code extension and the SDK runtime run (#889, #1723). Source: `hook-file-config.ts`, ten event names. `/customization/hooks` is a stub. `PreCompact` never runs (`undefined` in `HOOK_CONFIG_FILE_EVENT_MAP`); VS Code also defers `TaskResume`, `TaskError`, `SessionShutdown` (`hooks-adapter.ts`), so sync notes them CLI-only (#3723).
- decision: `.cline/cron/` is not a surface. `resolveWorkspaceCronSpecsDir` is "reserved for future" use and scope defaults to `global`.
- quirk: `docs.cline.bot/features/workflows` 404s. `.clineignore` is vendor-flagged deprecated; no impact, cline declares no `KindIgnore`.
- watch: `paths.ts` resolvers for a project path we do not write, a fifth skills directory, or a VS Code reader for `.cline/workflows`. `isYamlFile` and the agent zod schema for a new required key. `HookConfigFileName` for an eleventh event, `PreCompact` gaining a runtime event, `/customization/hooks` gaining content. `.cline/plugins/` (unemitted, no schema). MCP config location. A second rule conditional beyond `paths`, since `alwaysApply: false` with no globs has no representation.

## windsurf

- docs: https://docs.devin.ai/desktop/devin-local/customizations.md · https://docs.devin.ai/cli/subagents.md · https://docs.devin.ai/cli/reference/permissions.md (the complete `allowed-tools` vocabulary) · https://docs.devin.ai/cli/extensibility/hooks/overview.md · https://docs.devin.ai/cli/extensibility/hooks/lifecycle-hooks.md (the only page that documents `SessionStart`) · https://docs.devin.ai/desktop/cascade.md · https://docs.devin.ai/desktop/context-awareness/devin-ignore.md · https://docs.devin.ai/desktop/devin-local/overview.md · https://docs.devin.ai/cli/extensibility/rules.md · https://docs.devin.ai/cli/extensibility/skills/overview.md · https://docs.devin.ai/cli/extensibility/skills/creating-skills.md (the full SKILL.md frontmatter reference) · https://docs.devin.ai/cli/extensibility/mcp/configuration.md · https://docs.devin.ai/cli/reference/configuration/read-config-from.md (what Devin CLI imports from other tools by default, and the switch for each; target-audit 2026-12-07)
- changelog: https://docs.devin.ai/desktop/changelog.md (`windsurf.com/changelog` 308s to docs.devin.ai and the rendered page is client-side, so the `.md` mirror is the only fetchable form) · https://docs.devin.ai/cli/changelog/stable.md (the **CLI** release stream, read for the first time on 2026-09-11, #737: four of six windsurf outputs, `.devin/agents/`, `.devin/hooks.v1.json`, `.devin/mcp_config.json`, and `AGENTS.md`, are Devin CLI surfaces, and the Desktop changelog above never covers them)
- watch: the `.devin/rules/` read path after the Devin rebrand, and whether rule discovery reads subdirectories inside `.devin/rules/`, where a scoped rule lands. Also watch `/cli/subagents` for format changes (vendor calls custom subagents "experimental"), `/cli/reference/permissions` for a sixth `allowed-tools` name, and `Exec` for an exact-command form.
- quirk: Cascade is removed (changelog v3.9.19: "Devin Local is now the only agent available in Devin Desktop"). The `/desktop/cascade/*` and `/desktop/devin-local` pages lag it; trust the changelog.
- decision: Workflows went with Cascade, so `outputs.windsurf.workflows-dir` no longer emits and only warns (`warnWorkflowsDirRemoved` in `windsurf.go`). The workflows URL stays listed to catch a return; do not report the retired surface as missing.
- decision: `.devinignore` controls indexing, Tab and DeepWiki, not Devin Local file tools. Current Desktop reads `.codeiumignore`, not `.windsurfignore`. Keep the compatibility copy for older Windsurf; `outputs.windsurf.ignore-file` moves only the main file (#3561).
- trap: `allowed-tools` and `permissions` vocabularies differ. `allowed-tools` is `read`/`edit`/`grep`/`glob`/`exec` plus `mcp__<server>__<tool>`. `permissions` also takes `web_search` (CLI v3000.10.21). Keep `devinTool` (agent.go) and `devinPermissionTool` (settings.go) separate. `webfetch` stays out of both; only a sentence about `permissions` licenses an entry.
- decision: `Exec` prefix-matches, so an exact `Bash(cmd)` widens. A widened deny emits (CLI v3000.10.31: "A command deny such as `Exec(rm)` blocks the command"); allow and ask drop.
- decision: `.devin/config.json` takes only `permissions`, `read_config_from` and `hooks` in project scope, so portable `model` stays out with a coverage note.
- hazard: `/cli/subagents` also reads `.agents/agents/`, the tree antigravity, goose and openhands write, so Devin sees two profiles per agent. A shared file is blocked on `model` (Devin model ID vs antigravity tier enum); see `target-behavior.md`.
- quirk: `.devin/hooks.v1.json` tool names are lowercase snake_case, so a Claude-style matcher surfaces a coverage note. `.devin/skills/` is primary; `.agents/skills/` and the legacy `.windsurf/skills/` are also read (#3045).

## continue

- status: **wound down.** continue.dev reads "Continue has joined Cursor". The docs still resolve and the adapter still emits. Baseline: `continuedev/continue` `main` head 5522c6f, 2026-07-21. Compare `repos/continuedev/continue/commits/main` against it, not `pushed_at`, which tracks any branch. Low priority until `main` moves.
- docs: https://docs.continue.dev/customize/deep-dives/rules · /customize/deep-dives/mcp · /reference (all client-rendered with no `.md` mirror and no `llms.txt`; the working source is `continuedev/continue` at `docs/customize/deep-dives/*.mdx`)
- changelog: https://github.com/continuedev/continue/releases
- trap: do not bound activity with `pushed_at`. It tracks any branch, dependabot included. Read `repos/continuedev/continue/commits/main` instead.
- quirk: the MCP prose page names transports but not field placement. Read `packages/config-yaml/src/schemas/mcp/index.ts` for `type` literals and `requestOptions` nesting (#726, #730).
- decision: `outputs.continue.assistants-dir` is an opt-in export. Its shape matches `configYamlSchema`, and no doc says Continue scans a project directory for it. Source evidence: `core/config/ConfigHandler.ts` loads the workspace root's `.continue/assistants`, `.continue/agents` and `.continue/configs` as local profiles (#3401).
- decision: `.continue/mcpServers/*.yaml` files hold exactly one server. JSONC `.json` files import as a root `mcpServers` map or a bare server (`loadJsonMcpConfigs.ts`).
- watch: a sixth rule frontmatter key in `docs/customize/deep-dives/rules.mdx`. A hub successor to `.continue/rules/`, since `/hub/` is gone. The MCP zod schema. A vendor-confirmed discovery path for assistants.

## amp

- docs: https://ampcode.com/llms.txt (the index; it lists every docs page and each link serves raw markdown) · https://ampcode.com/docs/customize/agents-md · /docs/customize/skills · /docs/customize/global-plugins-and-skills · /docs/customize/mcp · /docs/customize/plugins · /docs/cli/settings · /docs/tools · /docs/model-selector · /docs/orbs/customizing · /docs/orbs/portals · /docs/integrations (Linear subscriptions and project routing, configured in account settings)
- changelog: https://ampcode.com/news.rss (official Chronicle feed; `ampcode.com/chronicle` serves an app shell; individual posts keep `/news/<slug>`)
- schema: https://ampcode.com/cli-settings.schema.json (the authoritative `.amp/settings.json` key list; `/docs/cli/settings` prose lists a subset)
- trap: `ampcode.com/manual` returns 200 but serves an empty SvelteKit shell. Do not cite it.
- blocker: `/docs/tools` lists no tool names; it defers to `amp tools list`. A tool table there would unblock mapping portable `deny` onto `amp.tools.disable` (written today via `x-amp`, #950). Portable `allow` and `ask` stay blocked: "By default, Amp does not ask for approval before running tools."
- watch: `.agents/skills/` (shared with codex/zed/crush), `amp.mcpServers` and `amp.tools.disable` in `.amp/settings.json`, and the orb files `.agents/setup`, `.agents/resume`, `.amp/services.yaml`, plus the tools table above.
- decision: `install` maps to `.agents/setup`, `terminals` to `.amp/services.yaml` (#637). `.agents/resume` stays unmapped: it runs on every wake with thread credentials, which no Environment field models.
- trap: `.agents/commands/` is retired (custom commands removed 2026-01-29). Agents reach amp only through `outputs.amp.rules-file` (#727). Re-file only on a vendor page naming a file-based agent or command path; plugins are TypeScript.
- trap: `.agents/checks/` is gone; `/docs/customize/checks` 404s and `llms.txt` has no `checks/` hit. Do not file a reviews emitter.
- decision: `includeTools` is implied, never shown, inside `amp.mcpServers`, so `x-amp` carries it (#634). A vendor example would settle a top-level mapping.

## zed

- docs: https://zed.dev/docs/ai/skills · /docs/ai/mcp · /docs/tasks · /docs/ai/instructions
- changelog: https://zed.dev/releases
- watch: `context_servers` (not `mcpServers`) key; a lifecycle-hook surface appearing; `.rules` leaving the instruction lookup list, which is the only reason to move the entry point back to `AGENTS.md`.
- quirk: read `crates/settings_content/src/project.rs`, not `/docs/ai/mcp`, for per-server fields. Every `ContextServerSettingsContent` variant has `enabled` (default true), plus `timeout`/`oauth` on `Http` and `remote` on `Stdio`/`Extension`. `enabled` emits from `disabled: true`; the rest go through `x-zed` (#641).
- trap: `configuring-zed.md` describes editor settings. The All Settings reference documents `context_servers` and per-server timeouts, and the released source includes it in `ProjectSettingsContent`.
- trap: `context_server_timeout` beside `context_servers` is user-managed; our merge replaces only the `context_servers` map, so it survives. Not drift.
- decision: entry point is `.rules` (rank 1 of nine in `/docs/ai/instructions`, first match wins). Copilot's pointer file at rank 5 outranked `AGENTS.md` at rank 7 (#624).
- decision: `x-zed` Task passthrough is a generic merge (`MergeCustomTargetMeta`), not a field list, because `/docs/tasks` keeps growing fields (#563).
- note: the rules library was retired in 1.4.2. Skill names are 1-64 lowercase alphanumerics with single hyphens; sync validates it (#766).

## warp

- docs: https://docs.warp.dev/terminal/entry/yaml-workflows.md · https://docs.warp.dev/agents/capabilities/skills.md · https://docs.warp.dev/factories/factory-skills.md (versioned shared and per-agent factory procedures) · https://docs.warp.dev/agents/capabilities/mcp.md · https://docs.warp.dev/agents/capabilities/rules.md (project instruction discovery) · https://docs.warp.dev/agents/cli/configuration.md (CLI user-level instruction discovery)
- changelog: https://docs.warp.dev/changelog/2026.md (dated release entries; advance the year when a new annual page appears) · https://docs.warp.dev/changelog.md (year index, retained to detect new annual pages; the old getting-started path redirects here)
- schema: https://www.schemastore.org/warp-workflows.json
- watch: a native rules-dir surface (today: AGENTS.md, `.agents/skills/`, workflows, `.warp/.mcp.json`); another move of the MCP page (it 308s from `/knowledge-and-collaboration/mcp`); whether either MCP table gains `description`, `disabled` or `roots`.
- fact: Warp indexes eleven default skill directories, `.agents/skills/` recommended (#590); `.kiro/skills/` is the eleventh (#4689). `.opencode/skills/` is one, so Warp reads OpenCode skills with no extra write. Native `.agents/skills/` folders with bundled assets import (#765).
- fact: Warp also loads project MCP servers from Claude Code's `.mcp.json`, Codex's `.codex/config.toml` and `.agents/.mcp.json`, each needing explicit approval. No same-name dedupe is documented (#1158).
- trap: the env var is `WARP_SKILL_DIRS`, not `SKILLS_DIRS` (#663). It serves Cloud agents indexing skills outside the repo. It does not extend the eleven defaults.
- fact: the MCP command table has `command`/`args`/`env`/`working_directory` (Warp's name for `cwd`, #606). The URL table has only `url`/`headers`, no discriminant (#592).
- decision: we emit no `description`, `disabled` or `roots` (#641). `disabled` raises a coverage note; the other two go through `x-warp`.

## opencode

- docs: https://opencode.ai/docs/agents.md (V2, the `latest` docs) · /docs/skills.md · /docs/mcp-servers.md · /docs/commands.md · /docs/instructions.md (V2 entry-point and inline instruction files) · /docs/policies.md (the top-level `policies` array in `opencode.json`, which gates which providers and resources OpenCode may use; separate from permissions, which gate what tools may do) · /docs/plugins.md (`.opencode/plugins/*.ts`, the hook surface) · /docs/permissions.md (V2 ordered `permissions` array) · /docs/config.md (which config files load and in what order; every `.opencode` config overrides every direct config) · https://opencode.ai/docs/migrate-v1 (V1 config compatibility and upgrade boundaries) · /docs/build/plugins/migrate-v1 (V2 plugin API) · https://opencode.ai/v1/docs/permissions.md (V1 top-level `permission` key in `opencode.json`) · /v1/docs/agents.md (V1 agent frontmatter and `permission` map) · /v1/docs/mcp-servers.md (V1 `mcp.<name>` and `enabled`) · /v1/docs/plugins.md (V1 hook plugin API) · /v1/docs/skills.md (V1 skill discovery) · https://github.com/anomalyco/opencode/blob/v1.19.6/packages/web/src/content/docs/rules.mdx (V1 instructions reference, pinned to the current V1 release)
- trap: V1 `/v1/docs/permissions/` makes `webfetch`/`websearch` look pattern-capable, but the exclusion at `internal/adapters/opencode/permission.go:47` is right. `/v1/docs/agents/`: "The remaining keys accept the shorthand action only." `$defs.PermissionConfig` agrees.
- changelog: https://github.com/anomalyco/opencode/releases (V1 releases; the repo moved from `sst`, and the default branch is `dev`) · https://opencode.ai/update/api/latest/cli/npm (active V2 `@opencode/cli` distribution, version and source revision)
- schema: https://opencode.ai/config.json
- quirk: Former `docs.opencode.ai/docs/` routes now redirect to V2 (2026-11-20). Use the versioned V1 references for V1 permission and plugin checks.
- watch: V1 and V2 plugin APIs and native `mcp.servers` compatibility; `agents/` (plural) dir; which foreign skill trees it scans; the `mcp` block shape; new entries in the V1 `/v1/docs/plugins/` "Events" section; `experimental.session.compacting` losing its prefix; a published full tool list.
- trap: rules lookup is an upward walk for files named exactly `AGENTS.md` (`fs.up({ targets: ["AGENTS.md"] })` in `packages/core/src/instruction-context.ts`, branch `dev`). Nothing reads `.opencode/AGENTS.md`, so the entry point is root `AGENTS.md` (#623). User `~/.config/opencode/AGENTS.md` is out of project scope.
- decision: agent `tools` is vendor-deprecated for `permission`, so sync does not write `tools`. A portable `can` or `tools` list becomes the agent `permission` map in `internal/adapters/opencode/agent.go`, as on Kilo: `*: deny` first, listed keys allowed, unmapped names noted; `x-opencode.permission` wins per key (#2236).
- note: MCP `cwd` (local) and `timeout` (ms) emit (#641); remote `oauth` goes through `x-opencode`.
- decision: hooks are codegen in `.opencode/plugins/`, two shapes (#892): a direct `"tool.execute.before"` key and one `event` hook switching on `event.type`. `experimental.session.compacting` and `shell.env` get a coverage note: they rewrite output, not run a command. Vendor tool names are lowercase (`bash`, `read`), so Claude-cased matchers get a coverage note.
- decision: the top-level `permission` key in `opencode.json` is written by `internal/adapters/opencode/permission.go` (#922 closed). `Edit` and `Write` collapse to `edit`, globs are bare (`git *`, not `Bash(git:*)`), with allow, ask, then deny patterns. V2 uses an ordered `permissions` array. `/docs/policies/` is a different feature.
- trap: MCP permissions DO map (#947). `/v1/docs/agents/` matches keys against tool names "for built-ins, custom tools, and MCP tools". `mcp__<server>__<tool>` becomes `<server>_<tool>`, server name verbatim, as kilo does. Only whole-server rules stay noted: `spec.SplitPermissionRule` needs both halves.
- quirk: resolve the schema root `$ref` to `#/$defs/Config` before reading `$defs.PermissionConfig`; the bare root once produced "no permission key". Read the V1 agents page for additional permission details.

## antigravity

- docs: https://antigravity.google/docs/rules (moved from `/docs/rules-workflows?tab=ide` on 2026-09-24; one page covers all three surfaces, and the `.md` mirror serves clean Markdown) · /docs/skills?tab=ide · /docs/mcp?tab=ide · /docs/hooks?tab=ide · /docs/plugins · /docs/build-plugins (plugin manifests, components, and standalone versus bundled MCP filenames) · /docs/slash-commands · /docs/customization-discovery (the `rules.json`, `skills.json` and `agents.json` manifests, and `personal_customization_dir`) · /docs/ide/workflows (still on the old path, and deprecated: "Workflows are deprecated, and a new workflows system is on the way. Your current workflows keep working for now." (checked 2026-11-06)) · https://antigravity.google/docs/subagents (the `/docs/ide/subagents` variant 404s; this is the real path) · https://codelabs.developers.google.com/getting-started-with-antigravity-skills
- changelog: https://antigravity.google/docs/changelog (live; the old /changelog path is a meta-refresh to it since 2026-10-08; updates frequently; splits into four product tabs, Hub/2.0, IDE, CLI, and SDK, each on its own version track, confirmed 2026-08-09, #590; filter to the IDE tab, since that is what this adapter targets)
- watch: MCP fields beyond stdio `command`/`args`/`env`/`cwd`, remote `serverUrl`/`headers`, and `disabled`. `description`, `roots` and a `type` discriminant are unconfirmed and omitted on purpose; do not file them as missing. A fourth subagent `model` tier beyond `inherit`/`flash`/`pro`. Docs catching up on `inheritCustomizations`, the `rules:` key and `skills.json`/`agents.json`/`rules.json` discovery; they appear only in Hub changelog prose, so do not model them.
- quirk: append `.md` to a docs path for a clean markdown mirror. `changelog.md` 404s, but the changelog HTML reads fine with curl plus a tag-strip. Pass `--compressed`; one edge returned raw brotli.
- quirk: old `/docs/ide/rules|skills|mcp|hooks` are refresh stubs to the `?tab=ide` pages. `https://antigravity.google/llms.txt` lists the canonical set.
- decision: every rule starts with `trigger` frontmatter; a file without it is silently discarded. Mapping follows windsurf and cursor: `alwaysApply` true or unset is `always_on`, false with `globs` is `glob`, false with `description` is `model_decision`, false alone is `manual` (#1113, supersedes #865).
- decision: `.agents/AGENTS.md` is the documented per-subdirectory entry point (`<dir>/.agents/AGENTS.md`), still clear of codex/amp/warp's root `AGENTS.md` (#1114, corrects #865, which predates the docs page naming it).
- decision: a scoped rule emits to `<scope>/.agents/rules/<name>.md`, the vendor's own directory-scoped discovery; never nested deeper than one level (#1114).
- trap: hooks (`.agents/hooks.json`) run in the IDE: `transcriptPath` resolves under `~/.gemini/antigravity-ide`. Do not re-open.
- decision: subagents emit to nested `.agents/agents/<name>/agent.md` (#717). Never write a generic `tools`: the vocabulary (`read_file`, `run_command`) has zero Claude overlap and an unmapped name can hang the subagent. Use `x-antigravity.tools`.
- decision: user-level skills go to `~/.gemini/config/skills/`; `~/.gemini/antigravity/skills/` is legacy (#896).
- note: `/docs/slash-commands` documents `/learn` proposing changes in `learning_proposal.md` before approved writes to `AGENTS.md`, `GEMINI.md`, `.agents/rules/*.md` or `.agents/skills/<name>/SKILL.md`. This is documented behavior, not a native execution check.
- note: a rules file caps at 24,000 bytes and truncates over it, a coverage note (#1114, corrects the earlier 12,000-character/undocumented-outcome reading). A separate 20,000-token aggregate budget across `always_on` rules demotes the largest to a path-plus-description pointer; docs-only, no note.

## junie

- docs: https://junie.jetbrains.com/docs/starting-page-get-started-with-junie.json (machine-readable getting-started topic) · /docs/agent-skills.html · /docs/guidelines-and-memory.html (CLI guidelines lookup order) · /docs/junie-cli-subagents.html (CLI-only native subagents, `.junie/agents/` or `.agents/`, live since 2026-03-10) · /docs/custom-slash-commands.html (CLI-only native slash commands, `.junie/commands/`, live since 2026-04-13) · /docs/junie-cli-hooks.html · /docs/junie-cli-mcp-configuration.html · /docs/junie-cli-acp.html (current JetBrains IDE integrations and Junie-only MCP scope) · /docs/junie-cli-extensions.html · /docs/junie-cli-configuration.html · /docs/junie-review-agent.html (the `/review` slash command and `junie --review`; a read-only subagent that "reads project guidelines and any code-review-related agent skills", so our skills and guidelines reach it) · https://junie.jetbrains.com/docs/custom-llm-models.html (project profiles under `.junie/models/*.json`) · /docs/environment-variables.html (the fullest statement of the guidelines lookup) · /docs/automated-code-reviews.html (committed GitHub Action workflows, separate from native CLI `/review`) · /docs/action-allowlist-junie-cli.html (the allowlist, documented at `~/.junie/` only; reachable from `HelpTOC.json`, not from the visible nav) · /docs/junie-cli-demo.html (listed in `HelpTOC.json`, uncited until target-audit 2026-09-20) · https://www.jetbrains.com/help/ai-assistant/junie-agent.html (Junie in AI Assistant, including .aiignore)
- changelog: https://plugins.jetbrains.com/api/plugins/26104/updates?size=20 (Marketplace release versions, dates, and notes) · https://junie.jetbrains.com/blog/
- watch: the guidelines lookup is first match wins, not a merge (#552): `.junie/AGENTS.md`, then root `AGENTS.md` (combined with `.junie/playbook.md` and `.junie/rules/*.md`), then legacy `.junie/guidelines.md`. We always write `.junie/AGENTS.md`, so a change to step 1 revives everything below it. Also watch the `.junie/mcp/mcp.json` schema, a fourth skills root, a CLI page naming `.aiignore`, and an allow/deny/ask key in the project config table.
- quirk: the getting-started HTML and Marketplace pages serve app shells to curl. Read the topic JSON, the Marketplace updates API and `HelpTOC.json` instead.
- trap: audits missed the subagents and slash-command pages by only checking what we emit (#604, #605). Every audit, diff `HelpTOC.json` against the list above for new pages.
- trap: the subagent frontmatter table and the "Configure subagent usage" toggle (Early Access, `/settings` only) differ; only the toggle is caveated.
- decision: automatic project hooks stay declined. Junie ignores project-local hooks by default and requires an explicit config choice or user hooks file.
- decision: `.aiignore` is emitted (#728) but documented for AI Assistant; import must tolerate its absence. AI Assistant documents an explicit permission prompt for ignored files. CLI enforcement is unverified.
- decision: skills also load from `.agents/skills/`, shared with ten other targets; `--skill-default-locations false` disables it.
- decision: no project-tier permissions (#917). The allowlist lives at `~/.junie/allowlist.json` only, and the project config table has no rule list. The adapter raises a coverage note.

## kiro

- docs: https://kiro.dev/docs/steering.md · /docs/mcp.md · /docs/mcp/configuration.md · /docs/hooks.md · /docs/hooks/types.md · /docs/hooks/actions.md · /docs/skills.md · /docs/custom-agents.md · /docs/custom-agents/configuration-reference.md · /docs/workflows.md · /docs/workflows/authoring.md · /docs/cli/chat/manage-prompts.md (where CLI V3 reads workspace prompts it exposes as slash commands) · /docs/tools.md · /docs/memory.md (repository-scoped learned memory and access controls) · /docs/sandbox.md (project `.kiro/settings/sandbox.json`, target-audit 2026-10-14) · /docs/powers.md · /docs/powers/installation.md · https://kiro.dev/docs/kiroignore.md · https://kiro.dev/docs/cli/v3/hooks-migration.md (the vendor's own current link for the 2.x-to-3.0 hook migration page; the `/docs/cli/v3/hooks/` form recorded below still resolves to the same page, both 200 through the proxy on 2026-09-20) · https://kiro.dev/docs/permissions.md (capability-based permissions for the IDE and CLI, target-audit 2026-12-07)
- changelog: https://kiro.dev/changelog/ (the slashless form 301s here) · https://kiro.dev/changelog/cli/ (the CLI stream; it carried the reviewer preview text the main page only names, target-audit 2026-12-07)
- watch: steering `inclusion:` values (`always` / `fileMatch`); the agent `tools` category vocabulary (`read`/`write`/`shell`/`web`/`subagent`, `knowledge` by direct ID, plus `@server_name`/`@mcp`/`@builtin`/`*`), which `kiroToolCategory` in kiro.go maps onto; a new row in the `/docs/hooks/types/` triggers table; a `type` discriminant on remote MCP entries (none documented, we emit `"type": "http"`); the `/docs/kiroignore/` Capability table, since enforcement differs by surface; a project-level powers directory.
- quirk: kiro.dev rejects some clients. Try direct pages and `.md` mirrors; reader proxies can refuse changelogs.
- quirk: the old `/docs/cli/custom-agents/configuration-reference/` path is an HTTP 200 meta-refresh stub, not a 3xx. Inspect with `curl -D -` before calling a page gone.
- trap: take trigger casing from `/docs/hooks/actions/`, never from display names. "Prompt Submit" is `UserPromptSubmit`, "Pre Task Execution" is `PreTaskExec`.
- trap: camelCase triggers (`agentSpawn`, `preToolUse`, `fileEdited`) are the 2.x format inside agent config. 3.0 uses PascalCase `trigger` values in standalone `.kiro/hooks/*.json`, which we emit. Tell them apart by schema keys, never page dates: `trigger` in a `version: v1` envelope is 3.0.
- trap: V3 `v1` triggers: `SessionStart`, `SessionEnd`, `Stop`, `PreToolUse`, `PostToolUse`, `PreTaskExec`, `PostTaskExec`, `UserPromptSubmit`, `PostFileCreate`, `PostFileSave`, `PostFileDelete`, `Manual` (#907, #1576), plus CLI 3.1.0 `PreCompact` and `PostCompact` (#3136). CLI `Manual` stays; its exclusion covers IDE hooks. 2.x renames: `agentSpawn` to `SessionStart`, `fileEdited` to `PostFileSave`, `fileCreated` to `PostFileCreate`.
- trap: V3 accepts `AgentSpawn` only as an alias of `SessionStart` (`/docs/hooks/types/`); validate names `SessionStart` (#907, #1580).
- decision: hook `version` is the string `"v1"`, and the adapter writes it as a string (`hooksFile.Version` in `kiro/hooks.go`).
- decision: MCP `oauth` and `oauthScopes` (remote only), `autoApprove` and `disabledTools` emit behind `emit.WithKiroMCPExtras()` (#634). Skills write natively to `.kiro/skills/` (#642). Hook `description` emits generically, `confirm` only via `x-kiro`.
- decision: a valid `x-kiro.action` works without a command and replaces the fallback command list; invalid actions error (#772). An omitted timeout uses the vendor default.
- decision: we emit no powers. Powers install per user with no committed project path. Agents reach installed powers through `x-kiro.includePowers` (#1068).
- trap: Custom agents inherit default resources alongside listed `resources`; `chat.disableInheritingDefaultResources` defaults false. Sync writes no steering copy of `AGENTS.md` rules; LINT029 covers the opt-out (#1643).

## crush

- docs: https://github.com/charmbracelet/crush (a stub since December 2026 that points to crush.charm.land; older tagged READMEs back the pinned claims) · https://crush.charm.land/integrations/skills.md (skill discovery paths) · https://crush.charm.land/advanced/global-context.md (project context files and `.crushignore`; both added target-audit 2026-12-07) · https://github.com/charmbracelet/crush/blob/main/docs/integrations/hooks/index.md · https://github.com/charmbracelet/crush/blob/main/docs/integrations/hooks/02-execution.md · https://github.com/charmbracelet/crush/blob/main/docs/integrations/hooks/03-input-output.md · https://github.com/charmbracelet/crush/blob/main/docs/integrations/hooks/04-examples.md (hook docs moved from `docs/hooks/README.md`, target-audit 2026-12-05; `04-examples.md` added 2026-12-06)
- changelog: https://github.com/charmbracelet/crush/releases (the feed carries a rolling `nightly` tag whose timestamp bumps daily while its body stays static artifact-verification boilerplate; it reads like a daily ship and is not one, so compare against the newest real version tag, target-audit 2026-09-07)
- schema: https://raw.githubusercontent.com/charmbracelet/crush/main/schema.json (the only place the MCP property set appears closed; main moves ahead of the published charm.land copy)
- watch: the `crush.json` `mcp` block; agents or commands surfaces; `crushrc` / `.crushrc`, the Bash config format now preferred over JSON (#674); changes to the supported lifecycle hook events.
- quirk: the rolling `nightly` release bumps daily with static boilerplate. Compare against the newest real version tag.
- decision: map MCP fields explicitly. `schema.json` sets `"additionalProperties": false` on `MCPConfig`, so a passthrough typo breaks the config.
- decision: MCP `timeout` converts portable milliseconds to seconds, rounding up; `x-crush.timeout` already uses seconds. Crush defaults to 10 seconds. Hook `timeout` maps in seconds, and Crush's hook default is 30.
- decision: Supported lifecycle hooks merge into the same `crush.json` write as `mcp` (#629). Only tool and permission events accept matchers; tool names are lowercase (`^bash$`). A Claude-style matcher raises a coverage note.
- decision: `.crushignore` at the project root is emitted and imported (#770); subdirectory files are excluded.

## trae

- docs: https://docs.trae.ai/ide/rules · https://docs.trae.ai/ide/model-context-protocol · https://docs.trae.ai/ide/add-mcp-servers · https://docs.trae.ai/ide/skills · https://docs.trae.ai/ide/subagents · https://docs.trae.ai/ide/slash-commands · https://docs.trae.ai/ide/hook-configuration-reference · https://docs.trae.ai/ide/automate-actions-with-hooks · https://docs.trae.ai/ide/ignore-files · https://docs.trae.ai/ide/sandbox (the sandbox the hook pages say hook commands run in; its `sandbox.json` is user level, not a project file)
- changelog: https://www.trae.ai/api/changelog (primary JSON feed) · https://docs.trae.ai/ide/changelog (documentation alternative; extract the router payload's text, which can lag the JSON feed)
- quirk: WebFetch and a `.md` suffix both fail; the page is an SPA shell. Curl to disk, brace-match `window._ROUTER_DATA`, and collect the Quill delta's `ops[].insert` per `zoneId`.
- quirk: walk `window._ROUTER_DATA`'s nav tree for the full page list. The sidebar missed `/ide/ignore-files` and `/ide/automate-actions-with-hooks` for three audits.
- quirk: `docs.trae.ai/ide/mcp` 302s to a marketing page. The live MCP pages are `model-context-protocol` and `add-mcp-servers`.
- decision: `.trae/mcp.json` omits `type` and `disabled` because neither doc example shows them.
- decision: a generic `model:` on subagents is dropped when the "Available models" table lacks the value.
- trap: the hook `tool_name` vocabulary is not the subagent one. The terminal tool is `RunCommand`, not `Bash`; `LSP` and `TodoWrite` are absent. A Claude-style matcher matches nothing. `hooks.go` keeps its own list (#729).
- trap: Trae can read Claude Code hooks from `.claude/settings.json`. With both targets on, enabling that runs every hook twice. It is off by default ("Toggle the **Import Hook configuration in CLAUDE** switch on").
- watch: both MCP pages stay live and gain no `type` or `disabled`. The subagent Beta toggle's default and the "Available models" table. Hook schema `version` (only 1 supported) and `loop_limit`. The six hook events. The Claude hook import switch defaulting on, which makes it a finding.

## jules

- docs: https://jules.google/docs
- changelog: https://jules.google/docs/changelog/
- watch: today AGENTS.md only; any per-file surface is new.

## goose

- docs: https://github.com/aaif-goose/goose/blob/main/documentation/docs/guides/context-engineering/using-goosehints.md · .../using-skills.md · .../custom-agents.md · .../hooks.md · .../plugins.md (the Open Plugins package shape: manifest, component directories, and the project `.agents/plugins/<plugin-name>/` location) (the GitHub `documentation/docs/` tree is the working source; the rendered site at goose-docs.ai is not fetchable and its `llms.txt` lists no skills, agents, or hooks page)
- changelog: https://github.com/aaif-goose/goose/releases
- watch: `CONTEXT_FILE_NAMES` (default `AGENTS.md`, `.goosehints`) for a third name, the `plugins.md` component table for a third component, project plugins moving off `.agents/plugins/`, and recipes or extensions becoming project-scoped.
- quirk: `github.com/block/goose` 301s to `aaif-goose/goose`. Citation refresh only, not a docs-moved finding.
- decision: scoped rules route to nested `<scope>/.goosehints` through goose's nested hint discovery (#608).
- decision: slash commands stay declined. They are user-tier only, under `slash_commands:` in `~/.config/goose/config.yaml`.
- decision: `plugins.md` is the plugin authority, not the hooks page. "A plugin can provide skills, hooks, or both", so `plugin.json` follows a skills-only bundle too (#862).
- trap: custom-agent frontmatter is `name`, `description`, `model` only. Check the `AgentMetadata` struct in `crates/goose/src/agents/platform_extensions/summon.rs`, not the doc table. No `deny_unknown_fields`, so stray keys are ignored. This settled #864 against `color` in the shared `.agents/agents/` renderer.
- quirk: the agent loader skips nested directories, so Antigravity coexists at `<name>/agent.md` (#717).
- quirk: before 1.60, review checks read and composed root `.agents/REVIEW.md` and `<scope>/.agents/REVIEW.md` (`crates/goose/src/checks/mod.rs`, #771). Released 1.60 removes the review subcommand and its consumer (#3403).

## augment

- docs: https://docs.augmentcode.com/setup-augment/guidelines.md · https://docs.augmentcode.com/cli/subagents.md · /cli/settings.md · /cli/rules.md · /cli/skills.md · /cli/hooks.md · /cli/custom-commands.md · /cli/integrations.md · https://docs.augmentcode.com/cli/permissions.md (repository `toolPermissions` in `.augment/settings.json`; append `.md` to any path for a markdown mirror) · https://docs.augmentcode.com/cli/v0/hooks.md · /cli/v0/config.md · /cli/v0/permissions.md · /cli/v0/subagents.md · /cli/v0/rules.md · /cli/v0/skills.md · /cli/v0/custom-commands.md · /cli/v0/integrations.md (Auggie 0.x remains under the npm `v0-release` tag; unversioned `/cli/` pages describe the stable 1.x default)
- changelog: https://www.augmentcode.com/changelog
- watch: 0.x versus 1.x native field changes; `.augment-guidelines` vs AGENTS.md; whether `.augment/rules/` exists; a path matcher on `read`/`write`, which retires a coverage note.
- quirk: append `.md` to any docs path for a markdown mirror.
- decision: project MCP and hooks merge into `<workspace>/.augment/settings.json` in one `MergeJSONFile` call (#633, #629). `/cli/config` calls it the home for "shared MCP servers". That file is CLI-only; the IDE extensions use their own Settings Panel.
- decision: commands emit to `.augment/commands/<name>.md`, nested directories as namespaces, with `description`, `argument-hint` and `model` (#630).
- fact: the 0.x hooks page has five events (`PreToolUse`, `PostToolUse`, `Stop`, `SessionStart`, `SessionEnd`); the 1.x page has seven. `timeout` is milliseconds, default 60000. The 0.37.1 and 1.2.0 bundles run `args` with no shell; without `args`, 1.x uses a shell and 0.x splits words or uses `bash -c`.
- fact: 1.x hook matchers take `bash`, `read`, `edit`, `write`, ..., case-insensitively; 0.x names still match "for now" (#3347). 0.x is case-sensitive. Session events omit the matcher key.
- trap: 0.x shell rules use `terminal`, 1.x `bash`. The 1.x legacy table omits `terminal`, but the 1.2.2 bundle groups `["bash","terminal"]` with the legacy names, so our rules match on both (#3722).
- fact: `toolPermissions` (#856) is an ordered array, first match wins. `permission` must be an object with `type`; a bare string is dropped. 0.x types are `allow`, `deny`, `webhook-policy`, `script-policy`; the 1.x page adds `ask-user`. Only `terminal` (0.x) or `bash` (1.x) takes a matcher (`shellInputRegex`), so a path-scoped rule raises a coverage note. MCP tools are named `{tool-name}_{server-name}`, truncated at 64 characters.
- decision: the optional rule field `eventType` (`tool-call` default, `tool-response`) is omitted. `x-augment` is the route for the response phase.
- fact: 1.x SessionStart output "is not added to the agent's context"; 0.x injects it. Memory reaches Augment through its rule. `/cli/v0/hooks.md`, "Output Routing", lists under "**To Agent (injected into conversation):**" the line "* SessionStart stdout or `additionalContext`", and the matrix row "| 0 | SessionStart | stdout | Agent | Inject context at session start |". `hook run` reads Augment context as Claude Code does (#1853, checked 2026-10-07).

## qoder

- docs: https://docs.qoder.com/user-guide/rules.md · https://docs.qoder.com/extensions/subagent.md · https://docs.qoder.com/extensions/skills.md · https://docs.qoder.com/cli/subagent.md · https://docs.qoder.com/cli/mcp-servers.md · https://docs.qoder.com/cli/Skills.md · https://docs.qoder.com/user-guide/chat/model-context-protocol.md · https://docs.qoder.com/cli/mcp-reference.md · https://docs.qoder.com/cli/hooks-reference.md · https://docs.qoder.com/cli/hooks.md · https://docs.qoder.com/cli/commands.md · https://docs.qoder.com/user-guide/commands.md · https://docs.qoder.com/cli/settings.md (the canonical page for `.qoder/settings.json`, and the source of the JSONC statement behind #725) · https://docs.qoder.com/cli/permissions.md (project `permissions.allow`, `permissions.deny`, and `permissions.ask`) · https://docs.qoder.com/cli/plugins-reference.md (plugin manifests, project installations and marketplace controls) · https://docs.qoder.com/cli/settings-reference.md (every `settings.json` key with type, default, and whether it needs a restart; the fastest way to spot a new block) · https://docs.qoder.com/cli/config-scope.md (which of the three files a key belongs in: `~/.qoder/settings.json`, `<project>/.qoder/settings.json`, `<project>/.qoder/settings.local.json`) · https://docs.qoder.com/cli/memory.md (the auto-memory store paths; `docs/site/content/docs/target-behavior.md` claims Qoder cannot relocate it, and that claim had no tracked page until 2026-09-22)
- changelog: https://changelog.qoder.com/cli.md and /ide.md (the `docs.qoder.com/release-notes/` pages froze at CLI 1.1.82 on 2026-11-03 and IDE 1.38.0 on 2026-10-30, and still answer 200 with the old text; `qoder.com/changelog` redirects to the client-rendered `changelog.qoder.com/app`, so these `.md` copies are the fetchable form; target-audit 2026-12-07)
- watch: `.qoder/rules/`, `.qoder/agents/`, `.qoder/skills/<name>/SKILL.md`, `.qoder/commands/<name>.md`, `.qoder/settings.json`; CLI `.agents/skills/` compatibility is enabled by default since 1.1.11 (2026-08-01); keep the IDE-native `.qoder/skills/` default and check both products independently; a new row on `/cli/hooks-reference`; the User-Level-wins command precedence on `/cli/commands`; a file-configurable form of the in-process `sdk` MCP transport; the sentence on `/cli/hooks` that `shell` is ignored when `args` is set, in case the pair becomes an error. The `PermissionRequest` reply (`hookEventName` required), whether a hook runs before or after `permissions.ask`, and whether the payload carries `permission_mode`, which the approvals built-in relies on.
- quirk: `docs.qoder.com/llms.txt` needs `curl --compressed`.
- quirk: the CLI (`/cli/*`) and IDE trees document two products. Keep both.
- quirk: read `/cli/mcp-reference` for MCP, not `/cli/mcp-servers`. Nine of its ten keys map explicitly; `qoder_url` passes through `x-qoder` (`MergeCustomTargetMeta` in `qoder/mcp.go`). Not a gap.
- quirk: check the event list on `/cli/hooks-reference`. The Qoder adapter supplies the event names used by validation. Hook `timeout` is seconds, default 600.
- trap: "Local Subagent Full Field Reference" means `kind: local`, not the user tier. It is the project-tier frontmatter reference.
- fact: subagent `memory` (`user`, `project`, `local`) emits since #953, markdown only. It is inert unless top-level `autoMemoryEnabled` (default `false`) is on. Documented, not runtime-verified.
- decision: comma-separated `tools` and `disallowedTools` is our choice. The vendor also accepts arrays (#563).
- decision: MCP lives in `.qoder/settings.json` under `mcpServers`, not `.mcp.json` (#641). An old `.mcp.json` still outranks it and needs manual removal.
- decision: the `args` exec form emits (#746). The adapter writes `shell` anyway with a no-op note.
- decision: commands go to `.qoder/commands/<command_name>.md` with `description` required and `name` cosmetic (#630).
- decision: the `sdk` transport has no command or URL, so we emit nothing.

## openhands

- docs: https://docs.openhands.dev/overview/skills · /overview/skills/path · https://docs.openhands.dev/openhands/usage/settings/mcp-settings · /openhands/usage/customization/hooks · /openhands/usage/customization/repository · /sdk/guides/agent-file-based (append `.md` to any path for a markdown mirror)
- changelog: https://github.com/OpenHands/OpenHands/releases (the org renamed; the recorded `All-Hands-AI/OpenHands` URL 301s here and still resolves, corrected 2026-09-11, #737)
- watch: the `.agents/skills/` shared tree, and whether Cloud documents the same automatic agent registration as `LocalConversation`.
- trap: microagents are resolved. The vendor heads the section "Skills (formerly Microagents)" and says "use `.agents/skills/` for new skills".
- decision: path-triggered rules use flat Markdown in `.agents/skills/` so Codex discovers only skill folders (#3768). OpenHands SDK 1.63.1 skips `SKILL.md` and `README.md` at that level and treats `AGENT.md`, `AGENTS.md`, `CLAUDE.md`, and `GEMINI.md` as always-on. Use safe filenames for reserved names and prefix each rule's native name with `path-rule/` to keep it distinct from folder skills.
- decision: `.openhands/hooks.json` uses the Claude-compatible PascalCase wrapper, with a coverage note for OpenHands matchers (`file_editor`, `terminal`).
- quirk: the agent loader skips subdirectories, so Antigravity coexists at `.agents/agents/<name>/agent.md` (#717).
- decision: agent `color` stays unemitted with a coverage note (#864). Goose shares `.agents/agents/` and has no such key. Use `x-openhands.color`. Re-open only if Goose adds `color` or OpenHands stops sharing the path.
- fact: SessionStart context is delivered. In software-agent-sdk [`504a88c`](https://github.com/OpenHands/software-agent-sdk/blob/504a88cab0fb48ee5226238ad7b8f1d865fa84a8/openhands-sdk/openhands/sdk/hooks/conversation_hooks.py) (v1.62.0), `run_session_start` queues `additional_context` and `inject_pending_additional_context` sends it once as a `MessageEvent` after the system prompt. Earlier SDKs (`608a102`) only logged it. `hook run` reports context on `UserPromptSubmit`, `Stop`, and `SessionStart` (#3382, checked 2026-11-13; #1853 was right for the older SDK).

## factory

- docs: https://docs.factory.com/harness/subagents.md · /harness/skills.md · /harness/hooks.md · /harness/custom-slash-commands.md · /harness/mcp.md · /droid-cli/settings.md (the `settings.json` **key** reference: every key, its options, and its default. Its own location table lists `~/.factory/settings.json` alone. **Do not read that as a user-tier-only file and stop**, which is how this pairing hid the missing project-tier emitter for three runs) · /enterprise/hierarchical-settings-and-org-control.md (**the page that settles the project tier, and it is real**: "Settings are authored in `.factory/` folders, using the **same schema** at every level", with the levels table row "| **Project** | `<git-root>/.factory/` | Repo maintainers |" and "Each `.factory/` folder can contain: - `settings.json`: general settings (models, safety, preferences, telemetry)." Corroborated on /harness/skills: "The **User** tab writes the choice to `disabledSkills` in `~/.factory/settings.json`; the **Project** tab writes to `<project>/.factory/settings.json`." Read this page for scope and `/droid-cli/settings` for keys, never the reverse. It carries the org-managed schema and the precedence order too, and the org half stays out of our reach) · /enterprise/llm-safety-and-agent-controls.md (**the only page with the command-pattern examples**, and the one that names the sandbox's extra network keys) · https://docs.factory.com/autonomy-and-safety/sandbox.md (the `sandbox.*` full reference; the hierarchical page is captioned "Where `sandbox.*` lives") · https://docs.factory.com/ (append `.md` to any path for a markdown mirror)
- changelog: https://docs.factory.com/changelog/release-notes.md (not linked from the docs nav, but listed in `docs.factory.com/llms.txt` under `## Changelog`)
- watch: `.factory/droids/` frontmatter keys, project-scoped MCP config, removal of the legacy `.factory/commands/` loader, and the `tools` ID table.
- trap: `/droid-cli/settings` lists only `~/.factory/settings.json`. The project tier is real; read the hierarchical page for scope.
- trap: portable `deny` maps to `commandBlocklist`, not `commandDenylist`. The denylist prompts: "A denied command can still be run if you explicitly approve it." Portable `ask` maps to `commandDenylist`. Check `internal/adapters/factory/settings.go` before re-filing.
- trap: `tools` is not a Claude pass-through. The closed table rejects unknown IDs, so `Bash`/`Write`/`WebFetch` translate to `Execute`/`Create`/`FetchUrl`. `TodoWrite` and `Skill` stay unlisted; `tools: all` is rejected.
- decision: `sandbox.*` gets no portable kind (kernel enforcement, no `ask` tier, egress filtering). Reach it through `x-factory` on a settings spec (#949).
- decision: skills go to the shared `.agents/skills/` tree, which the vendor lists as "Compatibility". Its own tier is `.factory/skills/`. Framing, not drift.
- quirk: hooks.json is keyed by event with no `hooks` wrapper, nine events, `timeout` in seconds.
- quirk: MCP `timeout` and `connectTimeout` are milliseconds; remote `oauth` fields emit through a Factory-only mapping (#774).

## kilo

- docs: https://kilo.ai/docs (client-rendered; use WebFetch) · /docs/customize/custom-rules · /docs/customize/agents-md · /docs/customize/agent-permissions (the `permission` map `x-kilo` reaches: actions, patterns and precedence, **no tool names**) · /docs/automate/tools (the closed tool vocabulary, mirrored at `packages/kilo-docs/pages/automate/tools/index.md`) · /docs/getting-started/settings/auto-approving-actions (the same names as `permission` keys in `kilo.jsonc`) · /docs/code-with-ai/agents/goals (the reserved `goal` agent name, #736) · /docs/customize/custom-subagents · /docs/customize/skills (the `skills.paths` / `skills.urls` config keys, the `/.github/skills` absolute-then-project-relative fallback, and the three default skill trees, target-audit 2026-09-18 #861, #865; mirrored at `Kilo-Org/kilocode`'s `packages/kilo-docs/pages/customize/skills.md`) (raw source also mirrored at `Kilo-Org/kilocode`'s `packages/kilo-docs/pages/customize/custom-subagents.md`, useful when the rendered site defeats fetching; appending `.md` to a kilo.ai docs path used to serve that raw source directly but now 404s there, confirmed 2026-08-09, #590, so use the GitHub mirror instead).
- code: https://github.com/Kilo-Org/kilocode/blob/main/packages/opencode/src/session/instruction.ts (the only place that states the user `~/.config/kilo/AGENTS.md` read and the project-root rule for `instructions`, added 2026-10-15)
- changelog: https://github.com/Kilo-Org/kilocode/releases (kilo.ai defeats fetching, so cite the GitHub mirror under `packages/kilo-docs/pages/`)
- schema: https://app.kilo.ai/config.json
- quirk: kilo.ai `.md` paths 404. Use the GitHub mirror and try `<page>/index.md` before calling a page gone.
- trap: read shared-board releases in order. v7.7.0 and v7.7.1 still name `experimental.shared_agent_board`; v7.7.2, same day, moves it to top-level `shared_agent_board`.
- trap: tool names are not on `customize/agent-permissions`. They are on `automate/tools/index.md` and `auto-approving-actions`.
- watch: the `.kilo/plugin/` module shape (`export default { id, server }`, #1105), `kilo.jsonc` `mcp` shape, `.kilo/agents/` vs custom modes, `.kilocode/rules/` compatibility, a second reserved command name beyond `goal`, a fourth default skill tree, and `shared_agent_board`.
- decision: root `kilo.jsonc` loses to `.kilo/kilo.jsonc`, but configs merge by key, so only redeclared keys shadow. Documented, not moved (#644).
- decision: one `instructions` path per rule; glob recursion is unconfirmed.
- decision: `disable`/`hidden`/`steps`/`temperature`/`top_p` are `x-kilo` only by design (#562).
- decision: a `skills-dir` outside the three default trees writes `skills.paths` (#861).
- decision: `.kilocodeignore` is emitted natively; no invented permission translation (#773). MCP OAuth objects beyond `oauth:false` stay out (#775).

## ellipsis

- docs: https://www.ellipsis.dev/docs/code-review.md · /docs/code-review/schema.md (the five top-level blocks and the reviewer fields) · /docs/code-review/verdict.md (what `combine` takes, and how a run decides the review and the check; split from the overview page on 2026-12-14) · /docs/code-review/comments.md (the recheck agent) · /docs/sessions.md (harness types and model IDs) · /docs/claude.md · /docs/codex.md · /docs/antigravity.md (the keys each `harness.type` takes) · /docs/permissions.md · /docs/agents.md (the pull request filters `pull_requests` reuses) · /docs/environments.md · /docs/environments/schema.md (environment keys, `build_base` and MCP servers) · /docs/secrets.md (the `${NAME}` syntax); every docs page has a `.md` copy without navigation
- changelog: https://github.com/ellipsis-dev/cli/releases (the docs have no changelog page; the CLI releases are the closest dated record)
- watch: a second file path or a file kind other than `code_review`, a new top-level block, a reviewer key beside `harness` and `prompt`, a `harness.type` beside `claude_code`, `codex` and `antigravity`, a new key on a harness page, `output` defaults, and the 64-reviewer limit. Unknown fields fail the vendor's sync, so a new required field is a finding.
- decision: one reviewer, with scoped reviews as conditional prompt sections, because the vendor's per-reviewer `paths` filter needs several reviewers (#2187). Revisit after a real pull request trial.
- decision: reviewer, model, filters, posting, and budget come from `x-ellipsis` on a settings spec, copied as written; the prompt comes only from review specs.

## codebuddy

- docs: https://www.codebuddy.ai/docs/cli/memory · /docs/cli/sub-agents · /docs/cli/skills · /docs/cli/slash-commands · /docs/cli/settings · /docs/cli/hooks · /docs/cli/mcp
- changelog: https://www.codebuddy.ai/docs/cli/release-notes/README (index only; follow and read the linked current stable release-note bodies)
- watch: CLI project and global discovery, first-existing MCP filenames, explicit transport types, conditional rule activation, native tools, project auto-mode limits, hooks and frontmatter approval.
- fact: npm package `@tencent-ai/codebuddy-code` is the released CLI. IDE configuration is a separate product surface.

## grok

- docs: https://docs.grok.com/build/features/project-rules · https://docs.grok.com/build/features/subagents · https://docs.grok.com/build/features/skills-plugins-marketplaces · https://docs.grok.com/build/features/mcp-servers · https://docs.grok.com/build/features/hooks · https://docs.grok.com/build/settings · https://docs.grok.com/build/settings/reference (compact and verbose permission forms) · https://docs.grok.com/build/features/permissions (the `[permission] rules` format, target-audit 2026-12-07)
- changelog: https://grok.com/product/build/changelog
- note: the public Rust snapshot declares 1.0.45. The current Grok Build 2.x sources and release notes describe the Agents Window and Terminal UI separately. No current-release mapping to that older snapshot is established.
- watch: Gitignored project rule discovery, project config scope, native agent tool names and effort values, skill invocation fields, hook shell and exit semantics, MCP transport and enabled fields, GROK_HOME paths, model table ownership.
- trap: project rules must be visible to Git. Keep this target explicit and require gitignore.commit instructions, without changing a user's ignore or trust policy.
- trap: the hooks page Events table omits `StopCancelled`, but the source snapshot declares it (`crates/codegen/xai-grok-hooks/src/event.rs`) and `changelogs/1.0.4.md` added it. Keep it in `HookEvents` (#3721).

## qwen

- docs: https://qwenlm.github.io/qwen-code-docs/en/users/configuration/settings/ · https://qwenlm.github.io/qwen-code-docs/en/users/features/sub-agents/ · https://qwenlm.github.io/qwen-code-docs/en/users/features/skills/ · https://qwenlm.github.io/qwen-code-docs/en/users/features/commands/ · https://qwenlm.github.io/qwen-code-docs/en/users/features/mcp/ · https://qwenlm.github.io/qwen-code-docs/en/users/features/hooks/ · https://qwenlm.github.io/qwen-code-docs/en/users/configuration/qwen-ignore/ · https://qwenlm.github.io/qwen-code-docs/en/users/features/rules/
- changelog: https://github.com/QwenLM/qwen-code/releases
- code: https://github.com/QwenLM/qwen-code/blob/v0.29.4/packages/core/src/config/storage.ts (added 2026-10-23, moved to v0.29.4 2026-12-06; released native paths) · https://github.com/QwenLM/qwen-code/blob/v0.29.4/packages/core/src/hooks/types.ts (added 2026-10-23, moved to v0.29.4 2026-12-06; released event names, timeout contract and the `onFailure` event list) · https://github.com/QwenLM/qwen-code/blob/v0.29.4/docs/users/features/hooks.md (added 2026-12-06; released hooks docs, ahead of the site page, which has no `onFailure` text yet)
- watch: QWEN_HOME versus QWEN_RUNTIME_DIR; project and scoped QWEN.md discovery; Markdown commands and legacy TOML removal; native agent tools, approvalMode, record-valued mcpServers, and effort implementation; settings permission lists; MCP httpUrl versus url; hook events, seconds, and project trust; user ignore support. The `PermissionRequest` reply, whether an allow skips `permissions.ask`, and which variables a project `.env` or settings `env` may set for hooks, which the approvals built-in relies on.
- trap: the releases feed includes the separate TypeScript SDK. Compare CLI v-tags when choosing a CLI baseline; releases/latest can select the SDK.
- decision: portable agent effort and permissionMode are unsupported. Explicit native agent approval fields belong under x-qwen.
- decision: HTTP uses httpUrl, SSE uses url, MCP timeout is milliseconds, and command hook timeout is seconds.
- decision: user-level commands and ignore files are outside the current user-level target table. Project command support does not imply user-level command sync.
- trap: `hooks.enabled`, `hooks.disabled` and `hooks.notifications` are skipped metadata in the released registry. Top-level `disableAllHooks` is the active control.
- decision: native skill `model` round-trips under x-qwen and is applied as modelOverride. Shared skill model is not promoted.
- trap: `isMcpServerDisabled` checks `mcp.excluded` and extension preferences, not a settings server's `disabled` field, despite manager comments mentioning it. Portable disabled servers are omitted.

## vibe

- docs: https://docs.mistral.ai/vibe/code/cli/configuration-reference · https://docs.mistral.ai/vibe/code/cli/agents · https://docs.mistral.ai/vibe/code/cli/skills · https://docs.mistral.ai/vibe/code/cli/hooks
- changelog: https://github.com/mistralai/mistral-vibe/releases
- code: https://github.com/mistralai/mistral-vibe/blob/v3.2.7/vibe/core/config/vibe_schema.py (stable release commit c3b1461b22133d2b6154b2ad0c54ca74c6c6320b; native config schema) · https://github.com/mistralai/mistral-vibe/blob/v3.2.7/vibe/core/config/models.py (MCP transports, authentication, and defaults) · https://github.com/mistralai/mistral-vibe/blob/v3.2.7/vibe/core/hooks/models.py (native hook events and strict restrictions)
- watch: VIBE_HOME, trusted project loading, AGENTS.md hierarchy, agent_type and enabled_tools, skill flags, config.toml mcp_servers arrays and auth, hooks.toml JSON decisions and Windows shell selection.
- trap: empty enabled_tools enables every tool; skills allowed-tools does not enforce restrictions; hook exit 2 is a failure, not a denial.
- decision: native hooks only; v3.1.1 adds pre_agent, notification, session_start and session_end to pre_tool, post_tool and post_agent. v3.2.3 adds pre_llm and post_llm; strict is valid only for pre_tool, post_tool, pre_agent, pre_llm and post_llm. Project and user-level sync emit all nine native events; portable event translation and built-in target selection remain unchanged. User TOML arrays are owned by native name and retain unrelated text.

## pi

- docs: https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/configuration.md · https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/skills.md · https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/prompt-templates.md · https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/mcp.md · https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/settings.md · https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/security.md · https://github.com/earendil-works/pi/blob/v1.4.0/packages/coding-agent/docs/configuration.md (released discovery and trust baseline) · https://github.com/earendil-works/pi/blob/v1.4.0/packages/coding-agent/docs/mcp.md (released transport and enabled contract)
- changelog: https://github.com/earendil-works/pi/releases
- watch: PI_CODING_AGENT_DIR; ancestor instruction discovery and first-readable filename order; project trust boundaries; skill duplicate precedence and allowed-tools enforcement; direct-child prompt discovery; MCP enabled inversion, transport support, and control-only overrides; model and thinking settings; native agents or hooks.
- trap: badlogic/pi-mono redirects to earendil-works/pi. The current package is @earendil-works/pi-coding-agent; the old @mariozechner package is not the current behavior reference.
- decision: instructions load without project trust; project settings, MCP, skills, and prompt templates require Pi's trust choice. Sync does not grant trust or set defaultProjectTrust.
- decision: portable disabled becomes native enabled with the opposite value. SSE is unsupported; allowed-tools is skill metadata, not an enforced permission limit.
- decision: commands sync only at project scope. User-level instructions, skills, MCP, and settings use the whole PI_CODING_AGENT_DIR root.

## kimi

- docs: https://moonshotai.github.io/kimi-code/en/configuration/config-files · https://moonshotai.github.io/kimi-code/en/customization/agents · https://moonshotai.github.io/kimi-code/en/customization/skills · https://moonshotai.github.io/kimi-code/en/customization/mcp · https://moonshotai.github.io/kimi-code/en/customization/hooks
- changelog: https://github.com/MoonshotAI/kimi-code/releases
- code: https://github.com/MoonshotAI/kimi-code/blob/914549ff404ade6c8ff5d55ad23c8d9c4fbf3e58/packages/agent-core-v2/src/app/mcpConfig/configLoader.ts (stable 2.9.0 MCP loading and validation entry point; moved from 2.4.1 2026-12-06) · https://github.com/MoonshotAI/kimi-code/blob/914549ff404ade6c8ff5d55ad23c8d9c4fbf3e58/packages/agent-core-v2/src/mcpCore/config-schema.ts (released MCP fields and executor values) · https://github.com/MoonshotAI/kimi-code/blob/914549ff404ade6c8ff5d55ad23c8d9c4fbf3e58/packages/agent-core-v2/src/mcpCore/config-override.ts (added 2026-12-06; fields a partial project entry may set)
- watch: branded instruction discovery, Markdown agent policy and skill headers, disabled MCP layers and bearer env fields, KIMI_CODE_HOME and selected TOML settings/hooks
