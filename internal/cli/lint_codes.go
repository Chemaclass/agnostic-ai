package cli

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/spf13/cobra"
)

// lintCode describes one finding `lint` can raise, for `explain LINTnnn`.
// Keep in sync with the tables in docs/site/content/docs/cli-reference/lint-codes.md.
type lintCode struct {
	Severity lintSeverity
	Title    string
	Cause    string
	Fix      string
	Config   string
}

var lintCodeRe = regexp.MustCompile(`^LINT\d{3}$`)

func isLintCode(s string) bool { return lintCodeRe.MatchString(s) }

var lintCodes = map[string]lintCode{
	"LINT055": {
		Severity: lintWarn,
		Title:    "Null value in local configuration",
		Cause:    "An empty (null) key in agnostic-ai.local.yaml is ignored when the shared value is a group of settings, so the shared value stays. Over a list or a single value, null replaces the shared value, and an empty `targets:` replaces the default targets. A key whose children are all commented out is empty. An empty `requires:` is not reported, since it turns the version check off.",
		Fix:      "Remove the key. Write `{}` to clear a shared group, except a model tier, where `{}` fails to load.",
	},
	"LINT056": {
		Severity: lintWarn,
		Title:    "Opening Markdown block is not frontmatter",
		Cause:    "A Markdown spec starts with a delimited block that is not a YAML mapping. Sync keeps the block as body text.",
		Fix:      "Keep the block for Markdown text, or write a YAML mapping if it should be frontmatter.",
	},
	"LINT057": {
		Severity: lintWarn,
		Title:    "sync.unmanaged entry uses **",
		Cause:    "A `sync.unmanaged` entry contains `**`. The matcher reads `**` as `*`, which stays inside one folder name. `**/x` matches one folder deep, so it misses the root and deeper folders. `**` and `**.md` match only names in the root folder. `dir/**` matches only files directly inside `dir/`. Sync prints the same note.",
		Fix:      "For `dir/**`, write `dir/`. Otherwise add one entry per depth, such as `*/.cursor/BUGBOT.md` and `*/*/.cursor/BUGBOT.md`. A trailing `/` entry must be a literal path such as `a/.cursor/`; it takes no wildcards.",
	},
	"LINT075": {
		Severity: lintWarn,
		Title:    "Target for a tool that closes",
		Cause:    "`targets` selects a tool its vendor closes, and a later release removes the target. Google closes Jules on December 31, 2026. Sync prints the same note and still writes the files until then.",
		Fix:      "Remove the target from `targets`. `AGENTS.md` stays while another selected tool, such as `codex`, uses it. Otherwise sync removes it.",
	},
	"LINT058": {
		Severity: lintWarn,
		Title:    "Old Codex MCP environment field",
		Cause:    "An MCP spec that reaches Codex sets `experimental_environment`. Codex now reads `environment_id`, the ID of a configured executor, and ignores the old key. Sync writes `local` as `environment_id = \"local\"` and leaves any other value, such as `remote`, out, with a note on project sync.",
		Fix:      "Run `agnostic-ai migrate --only mcps` to rewrite `experimental_environment: local`. For another value, set `environment_id` to a configured executor ID, or remove the key.",
	},
	"LINT059": {
		Severity: lintWarn,
		Title:    "MCP timeout out of range",
		Cause:    "An MCP spec that reaches Crush, Pi or Junie sets `timeout` below 1000. The spec field is milliseconds: Crush and Pi read seconds, so sync writes a limit of one second or less, and Junie accepts 1000 ms or more. Import stored Crush and Pi seconds unchanged, and the Pi page said to write seconds, before this check existed, so the value is most likely seconds. Or an MCP spec that reaches Junie sets `timeout` or `x-junie.timeout` above 3600000 (one hour). Junie ignores such a value and uses 60 seconds; sync prints the same note.",
		Fix:      "For a value below 1000, multiply `timeout` by 1000. To set a value for one tool only, use `x-crush.timeout` or `x-pi.timeout` in seconds, or `x-junie.timeout` in milliseconds. For Junie above one hour, lower the value to 3600000 or less, or set a lower `x-junie.timeout`.",
	},
	"LINT063": {
		Severity: lintWarn,
		Title:    "rules-file replaced by a shared instructions file",
		Cause:    "`outputs.<target>.rules-file` names a file that sync also writes as another enabled target's instructions file. Sync writes that file after the merged one, so the merged file never survives. The target still reads the file, and the other target's version carries every rule the merged file would hold, so nothing is lost.",
		Fix:      "Remove the key, or point it at another path.",
	},
	"LINT065": {
		Severity: lintError,
		Title:    "Invalid Copilot setup steps",
		Cause:    "An environment spec sets x-copilot.setup-steps to a value or job option the Copilot setup workflow cannot use.",
		Fix:      "Set x-copilot.setup-steps to true or to a map of supported job options. Use an integer from 1 to 59 for timeout-minutes and a full actions/checkout commit hash for checkout.",
	},
	"LINT064": {
		Severity: lintError,
		Title:    "Project file loosens approvals",
		Cause:    "`agnostic-ai.yaml` or `agnostic-ai.local.yaml` in a project sets an `approvals` key other than `mode: ask`. A cloned repository, a pull request, or the agent itself can write those files, so `edits`, `review`, `yolo`, `tools`, `projects` and `always-ask` are read only from the home config. Approvals ignore the key.",
		Fix:      "Move the setting to `$AGNOSTIC_AI_HOME/agnostic-ai.yaml` or its `local/` file. A project file may keep `approvals.mode: ask` to turn approvals off for the repository.",
	},
	"LINT066": {
		Severity: lintError,
		Title:    "Invalid cloud environment requirements",
		Cause:    "An environment spec lists a value, repeats a variable name, or gives `variables` or `allowed-domains` an invalid form.",
		Fix:      "List variables as unique name mappings with optional description and secret fields. List domain names without URLs. Enter variable values in the cloud tool UI.",
	},
	"LINT062": {
		Severity: lintWarn,
		Title:    "rules-file on a target that writes none",
		Cause:    "`outputs.<target>.rules-file` is set on a target that writes no merged rules file, so sync ignores it. That target keeps its instructions file and its rules as if the key were unset.",
		Fix:      "Remove the key.",
	},
	"LINT061": {
		Severity: lintWarn,
		Title:    "rules-mode the target does not read",
		Cause:    "`outputs.<target>.rules-mode` holds a value that target does not read, so sync ignores it. Claude reads `import` and Trae reads `entry-point`; no other target reads the key.",
		Fix:      "Fix the value, or remove the key. A later release will refuse it.",
	},
	"LINT060": {
		Severity: lintError,
		Title:    "MCP root without uri",
		Cause:    "An MCP spec's `roots` is not a list, or an item is not a mapping with a text `uri`, such as `- file:///path`. Every tool drops such an item without a note. Sync and `validate` refuse the spec too.",
		Fix:      "Write each root as a mapping: `- uri: file:///path`, with an optional `name`.",
	},
	"LINT001": {
		Severity: lintWarn,
		Title:    "Empty spec",
		Cause:    "A spec has no body and no description, so every target receives an empty file or entry. Hook specs are skipped: one with nothing to run is LINT052.",
		Fix:      "Write the spec's body or description, or delete the file.",
	},
	"LINT003": {
		Severity: lintError,
		Title:    "Duplicate spec name",
		Cause:    "Two specs of one kind share a `name`. The loader keeps one body and the other is lost. Hooks that share an event and matcher are fine.",
		Fix:      "Rename one of the specs, or merge them into one file.",
	},
	"LINT004": {
		Severity: lintWarn,
		Title:    "Spec no enabled target reads",
		Cause:    "No target in `targets` reads this spec, so sync writes it nowhere: none supports its kind, or sync leaves the spec out for each one that does, because of its `targets:` or because it is a portable `on:` hook that tool maps to no event. The finding lists the targets that support the kind. A spec handed to an enabled external adapter on PATH is not reported: such an adapter declares no kinds.",
		Fix:      "Enable one of the listed targets in agnostic-ai.yaml, or delete the spec.",
	},
	"LINT005": {
		Severity: lintWarn,
		Title:    "Hook matcher on an event without one",
		Cause:    "A hook sets `matcher`, but its event does not consume a matcher, so the native tool ignores it.",
		Fix:      "Drop the matcher, or use a tool-call event such as `PreToolUse` or `PostToolUse`.",
	},
	"LINT006": {
		Severity: lintError,
		Title:    "Unclosed frontmatter",
		Cause:    "Frontmatter opens with `---` and never closes, so the raw YAML is emitted as body.",
		Fix:      "Add the closing `---` line after the metadata.",
	},
	"LINT007": {
		Severity: lintWarn,
		Title:    "Likely misspelled frontmatter key",
		Cause:    "A frontmatter key is one edit away from a key agnostic-ai reads (`glob:` for `globs:`), so the setting is lost. A key some enabled target reads at the top level is not flagged.",
		Fix:      "Use the suggested key. Put target-native keys under `x-<target>:`.",
	},
	"LINT008": {
		Severity: lintError,
		Title:    "MCP server without command or url, or with an unknown type",
		Cause:    "A stdio MCP server lacks `command:`, an `http`, `sse`, or `ws` one lacks `url:`, or `type:` is not `stdio`, `http`, `sse`, `ws`, or one of the aliases `local` (stdio), `streamable-http` and `remote` (http). `x-<target>` cannot set either reserved field. A command list is valid for Vibe. Lint warns when another enabled MCP target skips that list. Pi rejects the list and stops sync. A spec with no connection that sets only `disabled` or Kimi's `enabled`, `deferred`, `enabledTools`, or `disabledTools` is a partial override of a Kimi user server: it is valid when kimi is the only enabled target that reads it, and lint names the other targets otherwise. Zed extension-backed servers can omit both fields when `x-zed.settings` is set and the server reaches Zed alone.",
		Fix:      "Set `command:` for stdio servers or `url:` for remote ones at the top level of the MCP spec. Use one of the listed types.",
	},
	"LINT009": {
		Severity: lintWarn,
		Title:    "Permission that approves more than it says",
		Cause:    "An `allow` rule such as `Bash(git * main)` also matches a force push to main. A `deny` rule with the same shape blocks nothing in Claude Code. `ask` rules are skipped.",
		Fix:      "Write the exact value, or keep `*` at the end, as in `Bash(go test:*)`.",
	},
	"LINT010": {
		Severity: lintError,
		Title:    "Conditional rule in user specs",
		Cause:    "With `--scope user`, a rule has scope, path, glob, or target conditions, which `sync --scope user` rejects.",
		Fix:      "Remove the conditions, or move the rule into a project's `.agnostic-ai/`.",
	},
	"LINT011": {
		Severity: lintWarn,
		Title:    "Session-start context over budget",
		Cause:    "A target loads more words at session start than the budget allows: the entry-point file, always-on rules, skill and agent descriptions, and `@`-imported rules. Codex's scoped `AGENTS.md` chain is also checked against its byte budget, and targets with a published byte cap warn past it.",
		Fix:      "Scope rules with `globs`, move detail into skills, shorten descriptions, or raise the budget. Setting a review spec to `target: cursor` takes its text out of Codex's `AGENTS.md`.",
		Config:   "lint.instructions-words (default 2000), lint.codex-chain-bytes (default 32768)",
	},
	"LINT012": {
		Severity: lintWarn,
		Title:    "Description too long",
		Cause:    "A skill or agent description, or `x-<target>.description`, is longer than the budget. A skill description past 1024 characters, the Agent Skills limit, warns even under a raised budget.",
		Fix:      "Shorten the description and move detail into the body.",
		Config:   "lint.description-chars (default 1024)",
	},
	"LINT013": {
		Severity: lintError,
		Title:    "Malformed rule globs",
		Cause:    "A rule's `globs`, `paths`, or `x-<target>.globs` is neither a string nor a list of strings, so the rule loads in every session, or `paths` and `globs` name different patterns, or `scope` is not one folder inside the project.",
		Fix:      "Write `globs` as one string or a YAML list of strings, set only one of `paths` and `globs`, and write `scope` as one folder such as `backend`.",
	},
	"LINT014": {
		Severity: lintError,
		Title:    "User-level setting a target cannot take",
		Cause:    "With `--scope user`, a settings `effort` or `permissions.default-mode` holds a value a target's user settings cannot take, such as effort `max` for Claude or Copilot. `sync --scope user` drops it with a note. The finding names the field and the values the target accepts.",
		Fix:      "Use one of the values the finding lists, or set the field per target.",
	},
	"LINT015": {
		Severity: lintWarn,
		Title:    "Spec names a target-native path",
		Cause:    "A spec body names another spec by a target-native path such as `.claude/skills/style/SKILL.md`, which other targets do not have.",
		Fix:      "Use the `.agnostic-ai/` source path the finding names.",
	},
	"LINT016": {
		Severity: lintError,
		Title:    "Invalid dev-commands entry",
		Cause:    "A `dev-commands` entry in an environment spec has no `name:`, has neither `command:` nor `url:`, repeats a name, is not a mapping, sets a key no target reads, or gives `cwd`, `url`, `auto-port`, `port`, or `env` the wrong type. An entry with a `url:` and no `command:` is valid for Claude, which opens a server you already run, but is reported when it reaches a target that needs a command, such as Codex; the finding names that target. `x-claude` overrides are checked too.",
		Fix:      "Fix the entry the finding names so it has a unique name, a command or url, and correctly typed fields. For a url-only entry, add a command or give the target its own list without it, such as `x-codex.dev-commands`.",
	},
	"LINT017": {
		Severity: lintWarn,
		Title:    "gitignore.commit names a disabled target",
		Cause:    "A `gitignore.commit` entry such as `cursor:environments` names a target missing from `targets`, so it commits nothing.",
		Fix:      "Add the target to `targets`, or remove the entry.",
	},
	"LINT018": {
		Severity: lintWarn,
		Title:    "Skill sets scope",
		Cause:    "A skill's frontmatter sets `scope`, which has no effect. A skill's scope comes from its folder under `skills/`.",
		Fix:      "Move the skill folder under the scope it belongs to and drop `scope`. Use `workspaces` for extra Cursor copies.",
	},
	"LINT019": {
		Severity: lintWarn,
		Title:    "Claude Code body syntax other targets read as text",
		Cause:    "A skill or command line uses Claude Code body syntax (a `!` command substitution, a `!` code block, `$ARGUMENTS`, or `$0`, `$1`, ...) outside a `::target` fence, and an enabled target reads it as plain text.",
		Fix:      "Put the line between `::target claude` and `::end`, and give other targets their own `::target` block, or rewrite it without the syntax.",
	},
	"LINT020": {
		Severity: lintWarn,
		Title:    "Rule folder and scope disagree",
		Cause:    "A rule sits in a folder that names a project directory, such as `rules/backend/`, but its `scope:` points outside it. The frontmatter wins.",
		Fix:      "Move the file to the folder for its scope, or drop `scope`.",
	},
	"LINT021": {
		Severity: lintWarn,
		Title:    "Bash permission without a matching Codex prefix",
		Cause:    "With Codex enabled, a supported Bash `allow` or `deny` rule has no explicit Codex prefix that covers it with the same effective decision, so Codex decides differently.",
		Fix:      "Add the Codex prefix rule the finding names, or narrow the portable rule.",
	},
	"LINT022": {
		Severity: lintWarn,
		Title:    "Protected path covers generated output",
		Cause:    "A settings `protected` path covers a file sync writes, such as `.claude/**`. Sync regenerates that file from its source spec, so the protection guards the wrong file.",
		Fix:      "Protect the spec under `.agnostic-ai/` instead.",
	},
	"LINT023": {
		Severity: lintError,
		Title:    "Invalid protected block",
		Cause:    "A settings `protected` block has no `paths`, a `decision` other than `ask` or `deny`, an unknown key, or a path outside the project or with a character class, brace, or negation. `sync` fails on the same block.",
		Fix:      "Fix the block the finding names.",
	},
	"LINT024": {
		Severity: lintWarn,
		Title:    "Unused or unchecked coverage.accept entry",
		Cause:    "A `coverage.accept` entry matches no coverage note on one of its targets, for example because the target now supports the field. A target that fails to load or emit gets its own LINT024 naming the error, and its entries are not checked.",
		Fix:      "For an unused entry, remove it or that target from it. For an unchecked target, fix the error the finding names and run lint again before removing anything.",
	},
	"LINT025": {
		Severity: lintWarn,
		Title:    "Model tier without an entry for a target",
		Cause:    "A `models` tier a spec names has no entry and no `default` for an enabled target that writes the spec, so the spec gets that tool's default model. Also raised for a tier named like a Claude model, such as `opus`.",
		Fix:      "Add the target or a `default` to the tier, or rename a tier that shadows a Claude model name.",
	},
	"LINT026": {
		Severity: lintWarn,
		Title:    "Claude model name reaches another target",
		Cause:    "A Claude model name reaches a target that cannot load it, through an agent's shared `model` or the `default` of a tier the agent names.",
		Fix:      "Write `model: {claude: <name>}`, or add the target to the tier.",
	},
	"LINT027": {
		Severity: lintError,
		Title:    "MCP value JSON cannot hold",
		Cause:    "An MCP spec holds a value JSON cannot hold, such as a YAML `.nan` or `.inf`, in the field the finding names. `sync` fails on it.",
		Fix:      "Replace the value with a finite number or a string.",
	},
	"LINT028": {
		Severity: lintWarn,
		Title:    "Tool reference form in an MCP url or args",
		Cause:    "An MCP spec's `url` or an `args` element holds a reference form only one tool reads, such as Cursor's `${env:NAME}`, OpenCode's `{env:NAME}`, or Continue's `${{ secrets.NAME }}`. Sync copies it as text, so each enabled tool that does not read that form gets the literal. Only the field sync writes for the transport is checked: `args` for stdio, `url` for a remote server. Older imports wrote these.",
		Fix:      "Write `${NAME}` so sync writes each tool's own form, or move the value under `x-<target>:` for the one tool that reads it.",
	},
	"LINT029": {
		Severity: lintWarn,
		Title:    "Kiro agent resources without AGENTS.md",
		Cause:    "A Kiro agent sets `x-kiro.resources` without `file://AGENTS.md`, and the always-on rules reach Kiro only through the `## Rules` block of `AGENTS.md`. Custom agents inherit `AGENTS.md` by default, but with Kiro's `chat.disableInheritingDefaultResources` setting on, that agent loads none of those rules.",
		Fix:      "Add `file://AGENTS.md` to the agent's `x-kiro.resources`, or ignore the warning if the setting stays off.",
	},
	"LINT030": {
		Severity: lintWarn,
		Title:    "Bare Gemini hook variable",
		Cause:    "A hook that emits to Gemini CLI has a command with a bare `$GEMINI_PROJECT_DIR`, `$GEMINI_CWD`, `$GEMINI_PLANS_DIR`, `$GEMINI_SESSION_ID`, or `$CLAUDE_PROJECT_DIR`. Gemini replaces each bare name with a shell-escaped value as text, before the shell runs, one name after another. Quotes, comments, heredocs, and other shell syntax around it, or a project path holding another such name, can turn the value into code. The braced `${NAME}` form is not replaced. See https://github.com/google-gemini/gemini-cli/blob/fb972b2f87fe7d5b06d37eac711490162d98de2c/packages/core/src/hooks/hookRunner.ts#L526-L531.",
		Fix:      "Write `\"${NAME}\"`: Gemini leaves the braced form to the shell, which reads the variable Gemini sets.",
	},
	"LINT031": {
		Severity: lintWarn,
		Title:    "Placeholder description",
		Cause:    "A spec's `description` still starts with `TODO`, the placeholder `agnostic-ai new` writes. Sync copies it to every target, where it shows in tool pickers and decides when a skill fires.",
		Fix:      "Replace the `description` with what the spec is for, and when it applies.",
	},
	"LINT032": {
		Severity: lintError,
		Title:    "Portable hook a target cannot run",
		Cause:    "A hook's `on:` or `match:` holds an unknown value, mixes with `event:` or `matcher:`, names an event an enabled target it reaches does not read the same way, or names a tool kind an enabled target it reaches has no tool for, so sync leaves it out there.",
		Fix:      "Use a value from the hooks page, keep one of `on:` and `event:`, or scope the hook away from that target with `target-exclude:`.",
	},
	"LINT033": {
		Severity: lintError,
		Title:    "Reference to an unknown agent or skill",
		Cause:    "A spec body holds `{{$AGENT:<name>}}` or `{{$SKILL:<name>}}`, and no agent or skill in the project has that name, or that agent or skill does not sync to a target the spec reaches. Sync would render an invocation phrase that points at nothing.",
		Fix:      "Use one of the names the finding lists, add the agent or skill, or scope both specs to the same targets.",
	},
	"LINT035": {
		Severity: lintError,
		Title:    "MCP env or headers value that is a literal",
		Cause:    "An MCP spec's `env` or `headers` value is neither a `${NAME}` reference nor marked `!literal`, so it may be a secret that sync writes into every tool's config. Empty values, numbers, booleans, and `x-<target>` blocks are not checked. `sync` stops on it.",
		Fix:      "Write a secret as `${NAME}` and set the variable, or mark a plain setting `NODE_ENV: !literal production`. `agnostic-ai migrate --only secrets` does both.",
	},
	"LINT034": {
		Severity: lintWarn,
		Title:    "Native hook event with an exact portable form",
		Cause:    "A hook's `event:` and `matcher:` have a portable `on:` and `match:` that give every enabled target the hook reaches the same native event and matcher, so the portable form syncs the same files. The finding names the values. It is raised for exactly the hooks `agnostic-ai migrate --only hooks` rewrites.",
		Fix:      "Run `agnostic-ai migrate --only hooks`, or write the `on:` and `match:` the finding names in place of `event:` and `matcher:`.",
	},
	"LINT037": {Title: "Native tool alias has a neutral capability", Severity: lintWarn, Cause: "A tool alias has an exact neutral form. This suggestion is enabled only by --suggest-capabilities.", Fix: "Use the suggested capability or run migrate --only capabilities."},
	"LINT038": {Severity: lintWarn, Title: "Bare capability covers every operation", Cause: "A bare capability in permissions.allow or permissions.ask now becomes a native permission for every operation it covers. Before permission capabilities, the lowercase spelling matched no tool.", Fix: "Scope shell, read, or edit, name one MCP tool, or restrict web access through a target-native permission field. write takes no path; edit(path) also covers edits."},
	"LINT039": {
		Severity: lintWarn,
		Title:    "Memory index too long",
		Cause:    "A shared memory index, `.agnostic-ai/memory/MEMORY.md` or `.agnostic-ai/local/memory/MEMORY.md`, has more than 100 lines, or the two indexes pass 6,000 bytes. Codex, Copilot, Cursor, Gemini CLI, Qoder, Factory, Trae, Devin CLI, Auggie CLI, and Cline in VS Code load memory through a session-start hook that keeps the first 6,000 bytes, so they never see the facts past it; the finding names them. Every other target loads both indexes whole every session.",
		Fix:      "Merge duplicate facts and drop stale ones. The `shared-memory` skill does this when asked to clean up memory.",
	},
	"LINT040": {
		Severity: lintError,
		Title:    "Memory index links a missing file",
		Cause:    "A line in a memory index links a fact file that does not exist, so a tool that follows it finds nothing.",
		Fix:      "Restore the file, or run `agnostic-ai memory index` to drop the line.",
	},
	"LINT041": {
		Severity: lintWarn,
		Title:    "Memory fact missing from the index",
		Cause:    "A fact file in a memory folder has no index line, so no tool loads it.",
		Fix:      "Run `agnostic-ai memory index` to add a line from the fact's frontmatter, or delete the file.",
	},
	"LINT042": {
		Severity: lintError,
		Title:    "Secret in a memory file",
		Cause:    "A line in a memory index or fact file looks like a credential, such as a token by its prefix, a URL password, or a `Bearer` token. Every tool reads memory as plain text, and project memory is committed. The finding names the line, never the value.",
		Fix:      "Remove the secret from the file and from Git history if it was committed, and rotate it.",
	},
	"LINT043": {
		Severity: lintWarn,
		Title:    "Memory facts no longer load",
		Cause:    "A memory store holds facts personal memory lacks, and no tool reads that store any longer: Claude Code's own auto memory store once sync points Claude at personal memory, or the personal store of the other `memory.personal` mode after a switch. It counts facts by file name, and notes kept in that store's index as one more, leaves out facts you declined, and never prints what a fact says.",
		Fix:      "Run the `agnostic-ai memory import` command the finding names. It copies the facts into personal memory and leaves the source as it is. To leave a fact behind, decline it with `--skip <file>`, or decline every fact not imported yet with `--skip-rest`.",
	},
	"LINT067": {
		Severity: lintWarn,
		Title:    "Project memory index missing",
		Cause:    "The `memory` built-in is on, but `.agnostic-ai/memory/MEMORY.md` does not exist, and a target names it by path: the generated `CLAUDE.md` imports it, Kiro and Antigravity include it, and OpenCode and Kilo Code list it. Without the file these load nothing. Targets that load memory through a session-start hook or the memory rule skip a missing index, so they are not checked, and neither is personal memory, which is missing in CI and on a fresh clone.",
		Fix:      "Run `agnostic-ai memory index` to create the file, empty when there are no facts, then commit it. Or remove `memory` from `builtins`.",
	},
	"LINT045": {
		Severity: lintError,
		Title:    "Invalid session retention",
		Cause:    "session-retention-days is not an integer of 1 or more. Sync stops before changing any tool settings.",
		Fix:      "Use a positive integer, or remove the field to leave native retention unchanged.",
	},
	"LINT044": {
		Severity: lintError,
		Title:    "Hidden character in a memory file",
		Cause:    "A line in a memory index or fact file holds a character a reviewer cannot see: a zero-width character, a bidirectional control, a line or paragraph separator, an invisible operator, a soft hyphen, a byte order mark, or a Unicode tag. They can hide text from a pull request, and project memory is committed, so anyone who can push changes what every tool reads. The finding is an error in project memory and a warning in personal memory. It names the line and the code points, never the text. The session-start hook leaves these characters out of the context it prints; tools that load the file whole still read them.",
		Fix:      "Delete the characters, or retype the line. A zero-width joiner or non-joiner between two non-ASCII characters, as in a family emoji or a Persian word, is not reported.",
	},
	"LINT046": {
		Severity: lintWarn,
		Title:    "Repeated frontmatter key",
		Cause:    "A spec's frontmatter, or a YAML spec such as a hook or MCP server, writes one top-level key more than once. The loader keeps the last value and drops the others, so sync still works, but other YAML parsers and editors with a YAML schema reject the file. `import cursor` in 0.83.0 left a repeated `workspaces` key.",
		Fix:      "Delete the extra lines and keep the one with the value you want. `lint --strict` fails until you do.",
	},
	"LINT047": {
		Severity: lintWarn,
		Title:    "Skill or command name Claude Code refuses",
		Cause:    "With Claude Code enabled, a skill or command name, from its folder, file, or frontmatter `name`, holds a character Claude Code refuses: a control, zero-width, text-direction, or private-use character, `<` or `>`, or a blank other than one plain space between words, such as a no-break space, two spaces in a row, or a space at the start or end. Claude Code does not load that skill or command. The finding names the code points.",
		Fix:      "Rename the folder or file, or edit the `name:` line, to remove the characters.",
	},
	"LINT050": {
		Severity: lintError,
		Title:    "Invalid agent turn limit or background flag",
		Cause:    "An agent's `maxTurns` is not a whole number of 1 or more, or its `background` is not `true` or `false`. Sync stops before writing any agent. Values under `x-<target>` are the tool's own and are not checked.",
		Fix:      "Write `maxTurns: 20` or `background: true`, or remove the field.",
	},
	"LINT048": {
		Severity: lintWarn,
		Title:    "Agent without a description",
		Cause:    "An agent spec with a body has no `description`. Tools read it to decide when to hand the agent a task. Claude Code skips an agent file without one, so sync writes the agent's name there instead and prints a note.",
		Fix:      "Add a `description:` that says when to use the agent.",
	},
	"LINT049": {
		Severity: lintWarn,
		Title:    "MCP credential outside env and headers",
		Cause:    "An MCP spec holds what the import detector reads as a credential in a place LINT035 does not check: user info or a token in `url`, a token in `args`, an `env` or `headers` value in an `x-<target>` block, or the default of a `${NAME:-default}` reference. Sync writes it into each tool's MCP file. The finding names the server and the field, never the value.",
		Fix:      "Write the credential as a `${NAME}` reference with no default and set the variable. `lint --strict` fails until you do.",
	},
	"LINT052": {
		Severity: lintError,
		Title:    "Hook with nothing to run",
		Cause:    "A hook spec has no `command`, no other handler such as `prompt` or `url`, at the top level or under an `x-<target>` block, and no native form such as `x-kiro.action` or `x-gemini.hooks`, so sync writes it to no tool. A key such as `run:` or `comand:` is named as the likely misspelling. `validate` reports the same problem.",
		Fix:      "Add `command:` with the shell command to run, or rename the misspelled key to `command:`.",
	},
	"LINT051": {
		Severity: lintWarn,
		Title:    "Overlay file sync does not read",
		Cause:    "A file under `.agnostic-ai/overlays/` is not one any target reads, such as `gemini.settings.json` or a misspelled `claude.setings.json`. Its keys reach no tool. A name that differs from a known overlay only in case is read only where file names ignore case, such as macOS and Windows. Sync prints the same note. A known overlay of a target missing from `targets` is not flagged. Dot files, dot folders, and README files at the top of `overlays/` are skipped.",
		Fix:      "For a `<target>.settings.*` file of a tool that merges `x-<target>` from settings specs, such as Gemini CLI, move the keys there. Otherwise rename the file to an overlay the finding lists, or delete it.",
	},
	"LINT069": {
		Severity: lintWarn,
		Title:    "Field with the wrong kind of value",
		Cause:    "A `description` is a list, a map or a number, an agent's `model` is a list or a number, or an agent's `tools` or `disallowedTools` holds an entry that is not a tool name. Sync copies the value into each tool's file as written, where the tool ignores the field or skips the file.",
		Fix:      "Write `description` as one line of text, `model` as text or a map with one line of text per tool, and `tools` as a list of names.",
	},
	"LINT070": {
		Severity: lintWarn,
		Title:    "Hook event Cursor's hooks file does not have",
		Cause:    "A hook reaches Cursor with an `event:` that `.cursor/hooks.json` does not take, such as Claude Code's `PreToolUse` where Cursor has `preToolUse`. Another target the hook reaches has the event, so `validate` passes it. Sync leaves the hook out of `.cursor/hooks.json` and prints a note, or stops with `on-unsupported: error`. When Claude Code gets the hook too, Cursor runs that copy from `.claude/settings.json` while its third-party hooks setting is on.",
		Fix:      "Write `on:` and `match:` with a portable event, set `x-cursor.event` to a Cursor event, or add `target-exclude: cursor`.",
	},
	"LINT071": {
		Severity: lintError,
		Title:    "Invalid MCP command candidates",
		Cause:    "An MCP server uses `command-candidates` at user scope, sets both launch fields, or has an invalid candidate list.",
		Fix:      "Choose one launch field. Give each candidate a command and optional args. Use project-relative paths without `..`, and put a bare command without `when-exists` last.",
	},
	"LINT072": {
		Severity: lintWarn,
		Title:    "Outside folder list in the project's local config",
		Cause:    "`agnostic-ai.local.yaml` sets `sync.allow-outside-folders`. Sync reads that list only from the user-level config, since a project handed over as an archive can carry its own `.git` and an untracked local file, so a folder listed here counts for nothing.",
		Fix:      "Move the entries to `sync.allow-outside-folders` in `agnostic-ai.yaml` in the user-level folder (`$AGNOSTIC_AI_HOME`, or `~/.agnostic-ai`), as full paths, and remove the key from `agnostic-ai.local.yaml`.",
	},
	"LINT073": {
		Severity: lintWarn,
		Title:    "Agent name Gemini CLI does not load",
		Cause:    "With Gemini enabled, an agent's name has a character other than a lowercase letter, number, hyphen or underscore, or starts with `_`. Gemini CLI's agent loader rejects the file, so the agent never appears in `/agents`. Sync still writes the file and prints one note.",
		Fix:      "Rename the agent, for example `Code.Reviewer` to `code-reviewer`, or add `target-exclude: gemini`.",
	},
	"LINT074": {
		Severity: lintWarn,
		Title:    "Non-string hook matcher that targets other than Kiro do not read",
		Cause:    "A hook's `matcher`, as a target resolves it, is not a string, such as `{session_type: [main]}` or a list. Only Kiro reads one, and only a `session_type` object on `SessionStart` or `SessionEnd`; it drops the rest. A target that writes the hook but does not read the matcher runs it on every event. Kimi and Grok are not named: Kimi writes no project hook and sync fails on a non-string matcher, and Grok copies the value as is, with behavior not verified. A string matcher, or a string `x-<target>.matcher` for that target, is not flagged.",
		Fix:      "For a `session_type` object on `SessionStart` or `SessionEnd`, move it to `x-kiro.matcher` or add `targets: [kiro]`. Otherwise use a string matcher.",
	},
	"LINT068": {
		Severity: lintWarn,
		Title:    "Spec folder sync does not read",
		Cause:    "A folder under `.agnostic-ai/` holds spec files and has a name one letter away from a spec folder, such as `rule/` for `rules/` or `mcp/` for `mcps/`. Sync reads only the folders `sources` names, so those specs reach no tool.",
		Fix:      "Rename the folder to the one the finding names, or point `sources` in `agnostic-ai.yaml` at it.",
	},
	"LINT053": {
		Severity: lintError,
		Title:    "Spec, setting, or linked file a selected tool refuses",
		Cause:    "A tool in `targets` refuses a spec or setting before it writes anything, and that stops sync for every tool. CodeBuddy takes agent names of lowercase letters and hyphens only. Zed and OpenCode take skill names of 1 to 64 lowercase letters or digits with single hyphens, and Junie takes agent names that start with a lowercase letter or digit followed by lowercase letters, digits, hyphens, or underscores; this covers commands and agents a tool writes as skills. Grok reads project rules only from committed files, so it refuses rules while `gitignore.enabled` is on and `gitignore.commit` lacks `grok:instructions`. Gemini refuses an agent tool restriction when none of its names map. A project file sync reads, such as an instructions file, an overlay, a skill's `agents/openai.yaml`, or a hook script, is a link that leads outside the project, into a Git folder, or to a file Git ignores; the finding names the file and where it leads, never its text. An `@path` line that `sync.resolve-imports: inline` copies is refused too when it names a file Git ignores or leads into a Git folder outside the project. Each tool reports its first refusal, and a file several tools read is reported once. Tools outside `targets` and `lint --scope user` are not checked.",
		Fix:      "Rename the spec as the message says, add `grok:instructions` to `gitignore.commit`, or set `x-gemini.tools` to the intended native names. Replace a linked file with a copy, or link to a file inside the project, and inline a file Git tracks, outside any Git folder; a script a hook names by its `.agnostic-ai/scripts/` path must stay inside that folder. Removing the tool from `targets` also clears a refusal that is the tool's own.",
	},
	"LINT054": {
		Severity: lintError,
		Title:    "Invalid voice dictation setting",
		Cause:    "A settings spec's `voice` is not a mapping, or `voice.enabled` is not a boolean, `voice.mode` is not `hold` or `tap`, `voice.language` is not a string, or it holds another key. Sync stops before changing any tool settings.",
		Fix:      "Write `enabled: true`, `mode: hold` or `mode: tap`, and `language` as text. Set other native voice keys under `x-<target>`.",
	},
	"LINT036": {
		Severity: lintError,
		Title:    "Capability sync cannot read",
		Cause:    "An agent's `can:` holds an unknown capability, a malformed `shell(<pattern>)` or `mcp:<server>`, or a value that is not a list, sits beside `tools:`, or sits under `x-<target>`. Or a settings permission rule is an unknown capability, a pattern on a capability that takes none, such as `write(.env)`, an empty pattern, or not a string, such as an unquoted rule holding `: `. Sync stops rather than write the agent or settings without their restriction.",
		Fix:      "Use a capability from the agents or settings page or a Claude Code name, and keep one of `can:` and `tools:`.",
	},
}

type explainLintCodeOutput struct {
	Version  string `json:"version"`
	Command  string `json:"command"`
	Code     string `json:"code"`
	Title    string `json:"title"`
	Severity string `json:"severity"`
	Cause    string `json:"cause"`
	Fix      string `json:"fix"`
	Config   string `json:"config,omitempty"`
}

func runExplainLintCode(cmd *cobra.Command, code string, jsonOut bool) error {
	entry, ok := lintCodes[code]
	if !ok {
		return fmt.Errorf("unknown lint code: %s (see https://agnostic-ai.org/docs/cli-reference/lint-codes/ for the list)", code)
	}
	if jsonOut {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(explainLintCodeOutput{
			Version:  "1",
			Command:  "explain",
			Code:     code,
			Title:    entry.Title,
			Severity: entry.Severity.String(),
			Cause:    entry.Cause,
			Fix:      entry.Fix,
			Config:   entry.Config,
		})
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s: %s (%s)\n", code, entry.Title, entry.Severity)
	_, _ = fmt.Fprintf(out, "\nCause:\n  %s\n", entry.Cause)
	_, _ = fmt.Fprintf(out, "\nFix:\n  %s\n", entry.Fix)
	if entry.Config != "" {
		_, _ = fmt.Fprintf(out, "\nConfig:\n  %s\n", entry.Config)
	}
	return nil
}
