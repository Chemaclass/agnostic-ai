package config

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// OnUnsupportedModes are the values on-unsupported accepts.
var OnUnsupportedModes = []string{"warn", "error", "silent"}

// UserNameClashModes are the values sync.global-name-clash accepts.
var UserNameClashModes = []string{"warn", "ignore"}

// CollisionPolicies are the values collision-policy accepts.
var CollisionPolicies = []string{"prompt", "prefer-spec", "fail"}

// ResolveImportsModes are the values sync.resolve-imports accepts.
var ResolveImportsModes = []string{"passthrough", "strip", "inline"}

// CodexSandboxModes are the values outputs.codex.config.sandbox accepts,
// the ones Codex's `sandbox_mode` takes.
var CodexSandboxModes = []string{"read-only", "workspace-write", "danger-full-access"}

// RulesModes maps each target that reads outputs.<target>.rules-mode to
// the one value it reads.
var RulesModes = map[string]string{"claude": "import", "trae": "entry-point"}

// Conventional project file and directory names.
const (
	ConfigFileName        = projectfs.ConfigFileName
	LegacyConfigFileName  = "agnostic.config.yaml"
	LocalOverrideFileName = projectfs.LocalOverrideFileName

	// SourceBaseDir is the conventional parent directory for the project
	// layer's source specs. When `sources:` (or any of its fields) is
	// omitted, each kind defaults to `<SourceBaseDir>/<kind>` relative to
	// the config file, e.g. `.agnostic-ai/agents`.
	SourceBaseDir = projectfs.SourceBaseDir

	// AgnosticOverlayDir keeps captured settings when the native config is rebuilt.
	AgnosticOverlayDir = SourceBaseDir + "/overlays"
	DefaultProjectUser = SourceBaseDir + "/local"
	ProjectLockName    = ".command-lock"
)

// defaultSource returns the conventional project-layer source path for a
// kind subfolder (`agents`, `skills`, ...): `.agnostic-ai/<kind>`.
func defaultSource(kind string) string {
	return SourceBaseDir + "/" + kind
}

type Config struct {
	Version int `yaml:"version"                  json:"version" jsonschema:"enum=1"`
	// The pattern mirrors ParseRequirement so editors flag a bad value.
	Requires string            `yaml:"requires,omitempty"       json:"requires,omitempty" jsonschema:"pattern=^\\s*$|^\\s*(>=|<=|<|=)?\\s*v?\\d+\\.\\d+\\.\\d+(\\s+(>=|<=|<|=)?\\s*v?\\d+\\.\\d+\\.\\d+)*\\s*$" jsonschema_description:"agnostic-ai releases the specs work with: a minimum (>=0.71.0), the default init writes; one exact release (0.73.0), for projects that commit generated files; or a range (>=0.73.0 <0.74.0)."`
	Sources  Sources           `yaml:"sources,omitempty"        json:"sources,omitempty"`
	Targets  []string          `yaml:"targets,omitempty"        json:"targets,omitempty"`
	Builtins []string          `yaml:"builtins,omitempty"       json:"builtins,omitempty" jsonschema_description:"Built-in specs to enable. User specs override them."`
	Outputs  map[string]Output `yaml:"outputs,omitempty"        json:"outputs,omitempty"`
	// Models names model tiers once; a spec `model` that names a tier
	// resolves through it per target.
	Models        map[string]ModelTier `yaml:"models,omitempty"         json:"models,omitempty" jsonschema_description:"Model tiers by name. A spec whose model names a tier gets that tier's model and effort for each target. A tier's description says when to use it; sync lists it in the generated instructions."`
	OnUnsupported string               `yaml:"on-unsupported,omitempty" json:"on-unsupported,omitempty" jsonschema:"enum=warn,enum=error,enum=silent"`
	Gitignore     Gitignore            `yaml:"gitignore,omitempty"      json:"gitignore,omitempty"`
	Sync          SyncConfig           `yaml:"sync,omitempty"           json:"sync,omitempty"`
	Import        ImportConfig         `yaml:"import,omitempty"         json:"import,omitempty"`
	Verify        VerifyConfig         `yaml:"verify,omitempty"         json:"verify,omitempty"`
	Lint          LintConfig           `yaml:"lint,omitempty"           json:"lint,omitempty"`
	Doctor        DoctorConfig         `yaml:"doctor,omitempty"         json:"doctor,omitempty"`
	Coverage      CoverageConfig       `yaml:"coverage,omitempty"       json:"coverage,omitempty"`
	Memory        MemoryConfig         `yaml:"memory,omitempty"         json:"memory,omitempty"`
	Conversations ConversationsConfig  `yaml:"conversations,omitempty" json:"conversations,omitzero"`
	Approvals     ApprovalsConfig      `yaml:"approvals,omitempty"      json:"approvals,omitzero"`
	// ClaudeConfigDirs holds one Claude Code config folder per account.
	ClaudeConfigDirs ClaudeConfigDirs `yaml:"claude-config-dirs,omitempty" json:"claude-config-dirs,omitempty" jsonschema_description:"The Claude Code config folders, one per account, such as ~/.claude and ~/.claude-personal for a second account started with CLAUDE_CONFIG_DIR. Conversations lists the sessions of each, and sync --scope user writes the claude target to each. Each is an absolute path or starts with ~/. Sessions of a folder other than ~/.claude resume with CLAUDE_CONFIG_DIR set to it. Default: CLAUDE_CONFIG_DIR, or ~/.claude. The list in the local file replaces the shared one. Home config only."`
}

// VerifyConfig defines the external command that re-clears generated AI
// harness behavior. Command is an argv list and runs directly, without a
// shell. The verifier receives one versioned JSON document per target on
// stdin and decides whether that harness remains acceptable.
type VerifyConfig struct {
	Command []string `yaml:"command,omitempty" json:"command,omitempty"`
}

// ImportConfig holds per-source knobs for the `import` command. Empty
// values fall back to per-source defaults documented under each substruct.
type ImportConfig struct {
	Codex ImportCodex `yaml:"codex,omitempty" json:"codex,omitempty"`
}

// ImportCodex tunes `agnostic-ai import codex`.
type ImportCodex struct {
	// Shred toggles AGENTS.md H2 sharding. Nil or true keeps the default
	// behavior (one rule spec per ## heading). False keeps each AGENTS.md
	// as a single rule spec, useful when codex AGENTS.md duplicates policy
	// already authored as standalone rules.
	Shred *bool `yaml:"shred,omitempty" json:"shred,omitempty"`
}

// SyncConfig holds declarative knobs for the sync command. Settings here
// are applied globally; per-target overrides live in outputs.<target>.
type SyncConfig struct {
	// CollisionPolicy controls what happens when two enabled targets would
	// emit to the same output path. Accepted values:
	//   prompt      (default) error with a resolution hint; refuses non-interactive stdin
	//   prefer-spec skip the collision pre-flight; let the last adapter win
	//   fail        hard error with no resolution hint
	CollisionPolicy string `yaml:"collision-policy,omitempty" json:"collision-policy,omitempty" jsonschema:"enum=prompt,enum=prefer-spec,enum=fail"`
	// TargetOverview appends a generated, sentinel-marked section to each
	// target's entry-point file (CLAUDE.md, AGENTS.md, ...) listing where
	// that tool's generated artifacts live (rules dir, MCP file, ...).
	// The canonical body stays byte-identical across targets; only the
	// appendix differs per entry-point path. Off by default. The appendix
	// is stripped on `import` so the AGNOSTIC_AI.md round-trip stays
	// lossless. AGNOSTIC_AI.md itself never carries the appendix.
	TargetOverview bool `yaml:"target-overview,omitempty" json:"target-overview,omitempty"`
	// ResolveImports controls how `@path` file-import lines in the shared
	// entry-point body reach targets whose CLI does not resolve them
	// (every target except claude). Accepted values:
	//   passthrough (default) copy the @-line verbatim; the target carries a dead reference
	//   strip       drop the @-line so the file is not littered with unfollowable references
	//   inline      replace the @-line with the referenced file's content, wrapped in a
	//               sentinel block that `import` restores to the original @-line
	// Targets that resolve imports natively (claude) always pass through.
	ResolveImports string `yaml:"resolve-imports,omitempty" json:"resolve-imports,omitempty" jsonschema:"enum=passthrough,enum=strip,enum=inline"`
	// DroppedSummary prints a per-target summary after sync listing which
	// kinds each target could not represent (unsupported) or only emits
	// behind an opt-in key (downgraded / source-dir only), so the loss is
	// visible per target rather than grouped by kind. Off by default; the
	// kind-grouped warnings and coverage notes still print regardless.
	DroppedSummary bool `yaml:"dropped-summary,omitempty" json:"dropped-summary,omitempty"`
	// SharedSkills replaces byte-identical emitted skill folders across
	// targets with per-skill relative symlinks to one canonical copy
	// (`.agents/skills/<name>` preferred) instead of materializing N real
	// trees. Folders whose rendered bytes diverge (per-target `x-<target>`
	// overrides, target-only assets) keep real copies. Off by default; on
	// filesystems without symlink support sync warns and keeps copies.
	SharedSkills bool `yaml:"shared-skills,omitempty" json:"shared-skills,omitempty"`
	// Unmanaged lists output paths the user owns. sync never writes, merges,
	// copies, renames, or removes a matching path and reports each skip;
	// check, doctor, the ledger, the .gitignore block, and revert leave it
	// alone. Entries are project-relative: an exact path, a path.Match glob
	// (`*` stays within one segment), or a directory when the entry ends
	// with `/`. Project-wide rather than per target because one path
	// (AGENTS.md) has many readers.
	Unmanaged []string `yaml:"unmanaged,omitempty" json:"unmanaged,omitempty"`
	// OutputManifest writes `.agnostic-ai/outputs.lock`, the committed list
	// of every path a full sync generates. With no `.sync-state`, as in CI,
	// a tracked file the manifest lists that no spec produces anymore is a
	// leftover, with or without a provenance header.
	OutputManifest bool `yaml:"output-manifest,omitempty" json:"output-manifest,omitempty"`
	// AllowUserNames lists skill and agent names the project shares with
	// the user source on purpose. sync prints no shared-name warning for
	// them; doctor still lists each one, marked as allowed. Names match
	// the way Claude Code folds skill names.
	AllowUserNames []string `yaml:"allow-global-names,omitempty" json:"allow-global-names,omitempty"`
	// UserNameClash sets what sync does with a skill or agent name the
	// project shares with the user source: `warn` (the default when
	// empty) prints the warning, `ignore` prints nothing. doctor still
	// lists each one, marked as ignored.
	UserNameClash string `yaml:"global-name-clash,omitempty" json:"global-name-clash,omitempty" jsonschema:"enum=warn,enum=ignore"`
	// AllowOutsideFolders is read only from the user-level config (see
	// CheckInsideRepository). A project file that sets it still loads,
	// and lint warns that it counts for nothing there.
	AllowOutsideFolders []string `yaml:"allow-outside-folders,omitempty" json:"allow-outside-folders,omitempty" jsonschema_description:"Folders outside the project that sync may read specs, overlays and the files they name from, such as a spec folder shared by several checkouts. Read only from agnostic-ai.yaml in the user-level folder ($AGNOSTIC_AI_HOME, or ~/.agnostic-ai) and its local/agnostic-ai.yaml; in a project's agnostic-ai.local.yaml it counts for nothing. Each entry is a full path or one relative to the user-level folder."`
}

// withoutRepeats keeps the first mention of each target. A tool listed
// twice, in one file or across the base and local config, is still one
// tool: sync wrote it twice and counted it twice.
func withoutRepeats(targets []string) []string {
	if len(targets) < 2 {
		// Nothing to drop, and `targets: []` stays an empty list.
		return targets
	}
	out := make([]string, 0, len(targets))
	for _, target := range targets {
		if !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	return out
}

func (c *Config) WithAdditionalTargets(targets ...string) *Config {
	effective := *c
	effective.Targets = slices.Clone(c.Targets)
	for _, target := range targets {
		if !slices.Contains(effective.Targets, target) {
			effective.Targets = append(effective.Targets, target)
		}
	}
	return &effective
}

// ProvenanceHeaderEnabled returns whether the named target should write
// the `<!-- Generated by agnostic-ai -->` (or `#` line equivalent)
// provenance header to its emitted files. Defaults to true so existing
// projects keep the comment that warns hand-editors. Set
// `outputs.<target>.provenance-header: false` to opt out for a
// byte-stable round-trip from a hand-authored source.
func (c *Config) ProvenanceHeaderEnabled(target string) bool {
	if c == nil {
		return true
	}
	if o, ok := c.Outputs[target]; ok && o.ProvenanceHeader != nil {
		return *o.ProvenanceHeader
	}
	return true
}

// EffectiveCollisionPolicy returns the resolved collision policy for the
// given target. The per-target outputs.<target>.collision-policy wins over
// sync.collision-policy when set; empty values fall back to "prompt".
func (c *Config) EffectiveCollisionPolicy(target string) string {
	if o, ok := c.Outputs[target]; ok && o.CollisionPolicy != "" {
		return o.CollisionPolicy
	}
	if c.Sync.CollisionPolicy != "" {
		return c.Sync.CollisionPolicy
	}
	return "prompt"
}

// Gitignore controls automatic management of .gitignore entries for the
// generated target files. When Enabled, every `sync` run rewrites a
// managed block in `.gitignore` (created if missing) listing every path
// the configured adapters would emit.
type Gitignore struct {
	Enabled bool `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	// Path overrides the .gitignore location relative to the project root.
	Path string `yaml:"path,omitempty"    json:"path,omitempty"`
	// Allow lists re-allow patterns emitted as `!`-prefixed lines at the
	// end of the managed block. Use it to keep tracked files (e.g.
	// `testdata/AGENTS.md` fixtures) that a broader ignore would otherwise
	// catch. Patterns are gitignore globs, emitted verbatim.
	Allow []string `yaml:"allow,omitempty"   json:"allow,omitempty"`
	// Commit names kinds of generated output to keep in version control.
	// The managed block leaves out every path a listed kind writes, for
	// every configured target, so adding a target needs no new pattern.
	// `<target>:<kind>` limits a kind to one target, such as
	// `cursor:environments` for the files a cloud agent reads from Git.
	// `cloud` expands, per configured target, to the kinds that target's
	// cloud agent reads from a clone (see CloudCommitKinds).
	Commit []string `yaml:"commit,omitempty" json:"commit,omitempty" jsonschema:"pattern=^(cloud|([a-z0-9-]+:)?(instructions|agents|skills|commands|hooks|mcps|settings|reviews|environments|ignores))$"`
	// WorktreeInclude keeps the same managed block in `.worktreeinclude`
	// when claude is a target, so Claude Code copies the ignored outputs
	// and the local layer into every worktree it creates. Defaults to true.
	WorktreeInclude       *bool `yaml:"worktree-include,omitempty" json:"worktree-include,omitempty"`
	IgnoreWorktreeInclude bool  `yaml:"ignore-worktree-include,omitempty" json:"ignore-worktree-include,omitempty"`
}

// WorktreeIncludeEnabled reports whether sync manages `.worktreeinclude`.
func (g Gitignore) WorktreeIncludeEnabled() bool {
	return g.WorktreeInclude == nil || *g.WorktreeInclude
}

// GitignoreInstructions is the gitignore.commit kind for entry-point files
// and rule outputs; every other kind is named after its spec source.
const GitignoreInstructions = "instructions"

// GitignoreCommitKinds returns the kind names gitignore.commit accepts.
func GitignoreCommitKinds() []string {
	return []string{GitignoreInstructions, "agents", "skills", "commands", "hooks", "mcps", "settings", "reviews", "environments", "ignores"}
}

// GitignoreCommitCloud is the gitignore.commit preset that keeps every
// file a configured target's cloud agent reads from a clone in Git.
const GitignoreCommitCloud = "cloud"

// cloudCommitKinds lists, per target with a cloud agent, the kinds that
// agent reads from a fresh clone: the instructions it loads, plus the
// environment and hook outputs that set up its session. Codex Cloud takes
// setup from its UI, so it reads only instructions.
var cloudCommitKinds = map[string][]string{
	"amp":       {GitignoreInstructions, "environments"},
	"claude":    {GitignoreInstructions, "environments", "hooks"},
	"codex":     {GitignoreInstructions},
	"copilot":   {GitignoreInstructions, "environments"},
	"cursor":    {GitignoreInstructions, "environments"},
	"ellipsis":  {"environments"},
	"openhands": {GitignoreInstructions, "environments"},
}

// CloudCommitKinds returns the kinds the `cloud` preset commits for
// target, nil for a target without a cloud agent.
func CloudCommitKinds(target string) []string {
	return slices.Clone(cloudCommitKinds[target])
}

// CloudCommitTargets returns the targets the `cloud` preset covers, sorted.
func CloudCommitTargets() []string {
	return slices.Sorted(maps.Keys(cloudCommitKinds))
}

// Validate rejects a gitignore.commit entry whose kind no output belongs
// to, or whose target part is empty, naming source.
func (g Gitignore) Validate(source string) error {
	kinds := GitignoreCommitKinds()
	for _, entry := range g.Commit {
		if entry == GitignoreCommitCloud {
			continue
		}
		target, kind, scoped := strings.Cut(entry, ":")
		if !scoped {
			kind = entry
		}
		if scoped && target == "" {
			return errs.Coded(errs.CodeConfigDecode, "%s: gitignore.commit: %q names no target before the colon", source, entry)
		}
		if scoped && kind == GitignoreCommitCloud {
			return errs.Coded(errs.CodeConfigDecode, "%s: gitignore.commit: %q: %s already covers every configured target, so list it without a target", source, entry, GitignoreCommitCloud)
		}
		if !slices.Contains(kinds, kind) {
			return errs.Coded(errs.CodeConfigDecode, "%s: gitignore.commit: unknown kind %q (want %s, or one of %s, optionally as <target>:<kind>)", source, kind, GitignoreCommitCloud, strings.Join(kinds, ", "))
		}
	}
	return nil
}

// CommitKinds returns the gitignore.commit kinds that apply to target:
// every plain kind, each `<target>:<kind>` naming it, and the kinds the
// `cloud` preset expands to for it.
func (g Gitignore) CommitKinds(target string) []string {
	var out []string
	for _, entry := range g.Commit {
		if entry == GitignoreCommitCloud {
			for _, kind := range cloudCommitKinds[target] {
				if !slices.Contains(out, kind) {
					out = append(out, kind)
				}
			}
			continue
		}
		t, kind, scoped := strings.Cut(entry, ":")
		if !scoped {
			kind = entry
		}
		if (!scoped || t == target) && !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	return out
}

type Sources struct {
	Agents       string `yaml:"agents,omitempty"   json:"agents,omitempty"`
	Skills       string `yaml:"skills,omitempty"   json:"skills,omitempty"`
	Rules        string `yaml:"rules,omitempty"    json:"rules,omitempty"`
	Hooks        string `yaml:"hooks,omitempty"    json:"hooks,omitempty"`
	MCPs         string `yaml:"mcps,omitempty"     json:"mcps,omitempty"`
	Commands     string `yaml:"commands,omitempty" json:"commands,omitempty"`
	Settings     string `yaml:"settings,omitempty"     json:"settings,omitempty"`
	Reviews      string `yaml:"reviews,omitempty"      json:"reviews,omitempty"`
	Environments string `yaml:"environments,omitempty" json:"environments,omitempty"`
	Ignore       string `yaml:"ignore,omitempty"       json:"ignore,omitempty"`
}

// CodexExecPolicy describes one Starlark `prefix_rule(...)` entry
// emitted into `.codex/rules/default.rules`. Codex CLI consumes that file
// as an exec-policy DSL that allow- or forbid-lists shell command
// prefixes; agnostic-ai users declare the data declaratively in
// `agnostic-ai.yaml` and the codex adapter renders the file.
type CodexExecPolicy struct {
	// Pattern is the shell command prefix tokens, e.g. ["composer", "test"].
	Pattern []string `yaml:"pattern"                 json:"pattern"`
	// Decision is one of "allow", "forbidden", "prompt".
	Decision string `yaml:"decision"                json:"decision"`
	// Justification is a free-form comment emitted alongside the rule.
	Justification string `yaml:"justification,omitempty" json:"justification,omitempty"`
	// Match enumerates example commands the rule applies to. Optional;
	// when present they appear as a `# match:` comment block.
	Match []string `yaml:"match,omitempty"         json:"match,omitempty"`
}

type Output struct {
	Dir                         string            `yaml:"dir,omitempty"                      json:"dir,omitempty"`
	File                        string            `yaml:"file,omitempty"                     json:"file,omitempty"`
	RulesFile                   string            `yaml:"rules-file,omitempty"               json:"rules-file,omitempty"`
	RulesDir                    string            `yaml:"rules-dir,omitempty"                json:"rules-dir,omitempty"`
	ReviewFile                  string            `yaml:"review-file,omitempty"              json:"review-file,omitempty"`
	EnvironmentFile             string            `yaml:"environment-file,omitempty"         json:"environment-file,omitempty"`
	SetupFile                   string            `yaml:"setup-file,omitempty"               json:"setup-file,omitempty"`
	IgnoreFile                  string            `yaml:"ignore-file,omitempty"              json:"ignore-file,omitempty"`
	RulesMode                   string            `yaml:"rules-mode,omitempty"               json:"rules-mode,omitempty" jsonschema:"enum=import,enum=entry-point"`
	MCPFile                     string            `yaml:"mcp-file,omitempty"                 json:"mcp-file,omitempty"`
	CLIMCPFile                  string            `yaml:"cli-mcp-file,omitempty"             json:"cli-mcp-file,omitempty"`
	RootMCPFile                 string            `yaml:"root-mcp-file,omitempty"            json:"root-mcp-file,omitempty"`
	Agents                      string            `yaml:"agents,omitempty"                   json:"agents,omitempty"`
	AgentsDir                   string            `yaml:"agents-dir,omitempty"               json:"agents-dir,omitempty"`
	SkillsDir                   string            `yaml:"skills-dir,omitempty"               json:"skills-dir,omitempty"`
	InstructionsDir             string            `yaml:"instructions-dir,omitempty"         json:"instructions-dir,omitempty"`
	CommandsDir                 string            `yaml:"commands-dir,omitempty"             json:"commands-dir,omitempty"`
	ChatmodesDir                string            `yaml:"chatmodes-dir,omitempty"            json:"chatmodes-dir,omitempty"`
	WorkflowsDir                string            `yaml:"workflows-dir,omitempty"            json:"workflows-dir,omitempty"`
	AssistantsDir               string            `yaml:"assistants-dir,omitempty"           json:"assistants-dir,omitempty"`
	TasksFile                   string            `yaml:"tasks-file,omitempty"               json:"tasks-file,omitempty"`
	ConfFile                    string            `yaml:"conf-file,omitempty"                json:"conf-file,omitempty"`
	Model                       string            `yaml:"model,omitempty"                    json:"model,omitempty"`
	WeakModel                   string            `yaml:"weak-model,omitempty"               json:"weak-model,omitempty"`
	MCPDir                      string            `yaml:"mcp-dir,omitempty"                  json:"mcp-dir,omitempty"`
	EmitSkillsAsCommands        bool              `yaml:"emit-skills-as-commands,omitempty"  json:"emit-skills-as-commands,omitempty"`
	EmitAgentsAsCommands        bool              `yaml:"emit-agents-as-commands,omitempty"  json:"emit-agents-as-commands,omitempty"`
	SharedSubagents             *bool             `yaml:"shared-subagents,omitempty"         json:"shared-subagents,omitempty"`
	NestedGlobRules             *bool             `yaml:"nested-glob-rules,omitempty" json:"nested-glob-rules,omitempty"`
	Settings                    *ClaudeSettings   `yaml:"settings,omitempty"                 json:"settings,omitempty"`
	Config                      *CodexConfig      `yaml:"config,omitempty"                   json:"config,omitempty"`
	ExecPolicies                []CodexExecPolicy `yaml:"exec-policies,omitempty"            json:"exec-policies,omitempty"`
	ExecPoliciesFile            string            `yaml:"exec-policies-file,omitempty"       json:"exec-policies-file,omitempty"`
	ExecPoliciesFromPermissions bool              `yaml:"exec-policies-from-permissions,omitempty" json:"exec-policies-from-permissions,omitempty"`
	HooksFile                   string            `yaml:"hooks-file,omitempty"               json:"hooks-file,omitempty"`
	HooksDir                    string            `yaml:"hooks-dir,omitempty"                json:"hooks-dir,omitempty"`
	ProvenanceHeader            *bool             `yaml:"provenance-header,omitempty"        json:"provenance-header,omitempty"`
	CollisionPolicy             string            `yaml:"collision-policy,omitempty"         json:"collision-policy,omitempty" jsonschema:"enum=prompt,enum=prefer-spec,enum=fail"`
}

// ClaudeSettings is the first-class representation of `.claude/settings.json`
// keys that agnostic-ai understands schema-side, rather than treating every
// key as an opaque overlay passthrough. Codex can also translate its Bash permissions.
//
// Layering at emit time: overlay (captured during `import claude`) is the
// base; non-zero fields here are written on top; the spec-derived `hooks`
// block is written last. So a user can either pin a value declaratively in
// `agnostic-ai.yaml` or leave it inside `.claude/settings.json` and let the
// overlay carry it.
type ClaudeSettings struct {
	Model               string             `yaml:"model,omitempty"               json:"model,omitempty"`
	OutputStyle         string             `yaml:"outputStyle,omitempty"         json:"outputStyle,omitempty"`
	APIKeyHelper        string             `yaml:"apiKeyHelper,omitempty"        json:"apiKeyHelper,omitempty"`
	CleanupPeriodDays   *int               `yaml:"cleanupPeriodDays,omitempty"   json:"cleanupPeriodDays,omitempty"`
	IncludeCoAuthoredBy *bool              `yaml:"includeCoAuthoredBy,omitempty" json:"includeCoAuthoredBy,omitempty"`
	Attribution         *ClaudeAttribution `yaml:"attribution,omitempty"         json:"attribution,omitempty"`
	// BashOutputMaxChars raises how much command output Claude Code takes
	// inline before spilling it to a file, up to 128K characters (v2.1.261,
	// code.claude.com/docs/en/settings-reference). A pointer, like
	// CleanupPeriodDays, so an explicit 0 is emitted rather than read as
	// unset. TaskOutputMaxChars is still parsed so existing configs load,
	// but Claude Code v2.1.277 removed it and sync no longer writes it.
	BashOutputMaxChars *int `yaml:"bashOutputMaxChars,omitempty" json:"bashOutputMaxChars,omitempty"`
	TaskOutputMaxChars *int `yaml:"taskOutputMaxChars,omitempty" json:"taskOutputMaxChars,omitempty"`
	// EnabledPlugins maps `plugin-id@marketplace-id` to whether Claude
	// Code should load it. Matches the authoritative schema at
	// json.schemastore.org/claude-code-settings.json, which types
	// `enabledPlugins` as an object, not a list: a marketplace-qualified
	// plugin id cannot be expressed as a bare string.
	EnabledPlugins map[string]bool    `yaml:"enabledPlugins,omitempty"      json:"enabledPlugins,omitempty"`
	Env            map[string]string  `yaml:"env,omitempty"                 json:"env,omitempty"`
	StatusLine     *ClaudeStatusLine  `yaml:"statusLine,omitempty"          json:"statusLine,omitempty"`
	Permissions    *ClaudePermissions `yaml:"permissions,omitempty"         json:"permissions,omitempty"`
}

// ClaudeAttribution mirrors the `attribution` block. Pointer fields preserve
// explicit empty strings, which disable the matching attribution text.
type ClaudeAttribution struct {
	Commit     *string `yaml:"commit,omitempty"     json:"commit,omitempty"`
	PR         *string `yaml:"pr,omitempty"         json:"pr,omitempty"`
	SessionURL *bool   `yaml:"sessionUrl,omitempty" json:"sessionUrl,omitempty"`
}

// ClaudeStatusLine mirrors the `statusLine` block of `.claude/settings.json`.
// Claude Code accepts a `type` (today only "command") and a `command` string.
type ClaudeStatusLine struct {
	Type                 string `yaml:"type,omitempty"                 json:"type,omitempty"`
	Command              string `yaml:"command,omitempty"              json:"command,omitempty"`
	Padding              *int   `yaml:"padding,omitempty"              json:"padding,omitempty"`
	RefreshInterval      *int   `yaml:"refreshInterval,omitempty"      json:"refreshInterval,omitempty"`
	HideVimModeIndicator *bool  `yaml:"hideVimModeIndicator,omitempty" json:"hideVimModeIndicator,omitempty"`
}

// ClaudePermissions mirrors the `permissions` block. Each list contains
// tool-pattern strings such as `Read(*)` or `Shell(rm *)`. Claude Code
// silently drops malformed patterns; agnostic-ai passes through verbatim.
type ClaudePermissions struct {
	Allow []string `yaml:"allow,omitempty" json:"allow,omitempty"`
	Deny  []string `yaml:"deny,omitempty"  json:"deny,omitempty"`
	Ask   []string `yaml:"ask,omitempty"   json:"ask,omitempty"`
}

// CodexConfig is the first-class representation of `.codex/config.toml` keys
// that agnostic-ai manages. Only the Codex adapter reads this struct.
//
// These fields are written into the project-tier `.codex/config.toml` on each
// sync. Keys not listed here (e.g. user-specific overrides) belong in the
// user-level `~/.codex/config.toml` which Codex merges last.
//
// Notify, Profiles, and ModelProviders still parse but are never written:
// Codex ignores those keys in a project config.toml, so sync prints a note.
type CodexConfig struct {
	Sandbox               string                        `yaml:"sandbox,omitempty"                 json:"sandbox,omitempty" jsonschema:"enum=read-only,enum=workspace-write,enum=danger-full-access"`
	ApprovalPolicy        string                        `yaml:"approval-policy,omitempty"         json:"approval-policy,omitempty"`
	Model                 string                        `yaml:"model,omitempty"                   json:"model,omitempty"`
	ModelReasoningEffort  string                        `yaml:"model-reasoning-effort,omitempty"  json:"model-reasoning-effort,omitempty"`
	ModelReasoningSummary string                        `yaml:"model-reasoning-summary,omitempty" json:"model-reasoning-summary,omitempty"`
	HistoryPersistence    string                        `yaml:"history-persistence,omitempty"     json:"history-persistence,omitempty"`
	Notify                []string                      `yaml:"notify,omitempty"                  json:"notify,omitempty"`
	Profiles              map[string]CodexProfile       `yaml:"profiles,omitempty"                json:"profiles,omitempty"`
	ModelProviders        map[string]CodexModelProvider `yaml:"model-providers,omitempty"         json:"model-providers,omitempty"`
}

// CodexModelProvider mirrors a `[model_providers.<id>]` table in the user
// `~/.codex/config.toml`. Each provider declares how Codex talks to a model
// backend (OpenAI-compatible, Azure, Ollama, custom OSS endpoints, ...).
// `Name` and `BaseURL` are usually required; the other fields fill in
// transport details.
type CodexModelProvider struct {
	Name      string `yaml:"name,omitempty"        json:"name,omitempty"`
	BaseURL   string `yaml:"base-url,omitempty"    json:"base-url,omitempty"`
	WireAPI   string `yaml:"wire-api,omitempty"    json:"wire-api,omitempty"`
	APIKeyEnv string `yaml:"api-key-env,omitempty" json:"api-key-env,omitempty"`
	EnvKey    string `yaml:"env-key,omitempty"     json:"env-key,omitempty"`
}

// CodexProfile mirrors a legacy `[profiles.<name>]` table. Codex 0.134.0 and
// later read a profile from `~/.codex/<name>.config.toml` instead, selected
// with `codex --profile <name>`.
type CodexProfile struct {
	Model                 string `yaml:"model,omitempty"                   json:"model,omitempty"`
	Sandbox               string `yaml:"sandbox,omitempty"                 json:"sandbox,omitempty"`
	ApprovalPolicy        string `yaml:"approval-policy,omitempty"         json:"approval-policy,omitempty"`
	ModelReasoningEffort  string `yaml:"model-reasoning-effort,omitempty"  json:"model-reasoning-effort,omitempty"`
	ModelReasoningSummary string `yaml:"model-reasoning-summary,omitempty" json:"model-reasoning-summary,omitempty"`
	ModelProvider         string `yaml:"model-provider,omitempty"          json:"model-provider,omitempty"`
}

// Load reads the project config from root. It prefers
// `agnostic-ai.yaml` and falls back to the legacy
// `agnostic.config.yaml` (with a one-shot stderr deprecation warning
// per process). When `agnostic-ai.local.yaml` exists in the same
// directory, it is deep-merged over the base: scalars and slices in
// the local file replace the base, maps merge recursively.
func Load(root string) (*Config, error) {
	cfg, _, err := LoadWithSources(root)
	return cfg, err
}

// LoadWithSources is Load that also reports the files it parsed, in
// load order (base first, local last). Callers that want to surface
// which files were merged (e.g. `sync` summary) use this variant.
func LoadWithSources(root string) (*Config, []string, error) {
	return LoadWithAccess(root, projectfs.Access{})
}

// LoadWithAccess reports the config and its sources using the given project file access.
func LoadWithAccess(root string, access projectfs.Access) (*Config, []string, error) {
	return LoadWithAccessWarnings(root, access, os.Stderr)
}

// LoadWithAccessWarnings sends legacy filename warnings to the supplied writer.
func LoadWithAccessWarnings(root string, access projectfs.Access, warnings io.Writer) (*Config, []string, error) {
	basePath, legacy, err := ResolveConfigPath(root)
	if err != nil {
		return nil, nil, err
	}
	if legacy {
		warnLegacyOnce(basePath, warnings)
	}
	files, err := readConfigFiles(root, basePath, filepath.Join(root, LocalOverrideFileName), access)
	if err != nil {
		return nil, nil, err
	}
	return loadFiles(root, files, access)
}

// LoadPlanned returns what Load would return once base is root's
// agnostic-ai.yaml, without writing it, so a command that starts a
// project can refuse the personal config before its first write.
func LoadPlanned(root string, base []byte) (*Config, error) {
	return LoadPlannedWithAccess(root, base, projectfs.Access{})
}

// LoadPlannedWithAccess reads planned config using the given project file access.
func LoadPlannedWithAccess(root string, base []byte, access projectfs.Access) (*Config, error) {
	files := []*configFile{{path: filepath.Join(root, ConfigFileName), data: base}}
	local, err := readPersonalConfigFile(root, filepath.Join(root, LocalOverrideFileName), access)
	if err != nil {
		return nil, err
	}
	if local != nil {
		files = append(files, local)
	}
	cfg, _, err := loadFiles(root, files, access)
	return cfg, err
}

// loadFiles checks, merges and validates the config files of the project
// at root, base first.
func loadFiles(root string, files []*configFile, access projectfs.Access) (*Config, []string, error) {
	var wrong []string
	for _, f := range files {
		wrong = append(wrong, typeErrors(f)...)
		if msg := versionError(f); msg != "" {
			wrong = append(wrong, msg)
		}
	}
	if len(wrong) > 0 {
		return nil, nil, errs.Coded(errs.CodeConfigDecode, "%s", strings.Join(wrong, "\n"))
	}

	cfg := configForDecode()
	var err error
	if len(files) > 1 {
		err = loadAndMerge(cfg, files[0], files[1])
	} else {
		err = loadInto(cfg, files[0])
	}
	if err != nil {
		return nil, nil, err
	}
	cfg.applyDefaults()
	cfg.Targets = withoutRepeats(cfg.Targets)
	cfg.outputsIntoPreviewCopy(root, access)

	sources := make([]string, 0, len(files)+1)
	for _, f := range files {
		sources = append(sources, f.path)
	}
	if err := cfg.validate(root, files); err != nil {
		return nil, nil, err
	}
	if len(files) == 1 {
		inherited, err := inheritPersonalMemory(cfg, root, access.Git)
		if err != nil {
			return nil, nil, err
		}
		if inherited != "" {
			sources = append(sources, inherited)
		}
	}
	return cfg, sources, nil
}

// validate checks the loaded cfg against the config files it came from,
// base first. The first failing check decides the error a user sees.
func (c *Config) validate(root string, files []*configFile) error {
	var unknown []string
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.path
		unknown = append(unknown, unknownKeys(f)...)
	}
	source := strings.Join(paths, " + ")
	if len(unknown) > 0 {
		return errs.Coded(errs.CodeConfigDecode, "%w", &UnknownKeysError{Source: source, Requires: c.Requires, Targets: c.Targets, Keys: unknown})
	}
	if !slices.Contains(OnUnsupportedModes, c.OnUnsupported) {
		return errs.Coded(errs.CodeConfigDecode, "%s: on-unsupported: %q is not one of %s",
			source, c.OnUnsupported, strings.Join(OnUnsupportedModes, ", "))
	}
	if mode := c.Sync.UserNameClash; mode != "" && !slices.Contains(UserNameClashModes, mode) {
		return errs.Coded(errs.CodeConfigDecode, "%s: sync.global-name-clash: %q is not one of %s",
			source, mode, strings.Join(UserNameClashModes, ", "))
	}
	// A misspelled mode read as the default, so `in-line` left dead imports.
	if mode := c.Sync.ResolveImports; mode != "" && !slices.Contains(ResolveImportsModes, mode) {
		return errs.Coded(errs.CodeConfigDecode, "%s: sync.resolve-imports: %q is not one of %s",
			source, mode, strings.Join(ResolveImportsModes, ", "))
	}
	if policy := c.Sync.CollisionPolicy; policy != "" && !slices.Contains(CollisionPolicies, policy) {
		return errs.Coded(errs.CodeConfigDecode, "%s: sync.collision-policy: %q is not one of %s",
			source, policy, strings.Join(CollisionPolicies, ", "))
	}
	for _, target := range slices.Sorted(maps.Keys(c.Outputs)) {
		if policy := c.Outputs[target].CollisionPolicy; policy != "" && !slices.Contains(CollisionPolicies, policy) {
			return errs.Coded(errs.CodeConfigDecode, "%s: outputs.%s.collision-policy: %q is not one of %s",
				source, target, policy, strings.Join(CollisionPolicies, ", "))
		}
	}
	for i, target := range c.Targets {
		if strings.TrimSpace(target) == "" {
			return errs.Coded(errs.CodeConfigDecode, "%s: targets: entry %d is empty; name a tool or remove it", source, i+1)
		}
	}
	if err := validateClosedTargets(c.Targets, files); err != nil {
		return err
	}
	if codex := c.Outputs["codex"].Config; codex != nil && codex.Sandbox != "" && !slices.Contains(CodexSandboxModes, codex.Sandbox) {
		return errs.Coded(errs.CodeConfigDecode, "%s: outputs.codex.config.sandbox: %q is not one of %s",
			source, codex.Sandbox, strings.Join(CodexSandboxModes, ", "))
	}
	if err := validateUnmanaged(c.Sync.Unmanaged, source); err != nil {
		return err
	}
	if err := validateProjectPaths(c, root, source); err != nil {
		return err
	}
	cleanOutputPaths(c)
	if err := validateRequires(c.Requires, source); err != nil {
		return err
	}
	if err := ValidateModels(c.Models, source); err != nil {
		return err
	}
	if err := c.Lint.Validate(source); err != nil {
		return err
	}
	if err := c.Gitignore.Validate(source); err != nil {
		return err
	}
	if err := c.Coverage.Validate(source); err != nil {
		return err
	}
	if _, err := c.Conversations.ShellThreshold(source); err != nil {
		return err
	}
	if err := c.ClaudeConfigDirs.Validate(source); err != nil {
		return err
	}
	if err := c.Approvals.Validate(source); err != nil {
		return err
	}
	base, err := files[0].yamlMap()
	if err != nil {
		return err
	}
	if err := validateOutsideFolders(base, files[0].path); err != nil {
		return err
	}
	return validateMemory(c.Memory, base, files[0].path, source)
}

// TeamBuiltins returns the built-ins the shared config in root turns
// on, without agnostic-ai.local.yaml.
func TeamBuiltins(root string) ([]string, error) {
	return TeamBuiltinsWithAccess(root, projectfs.Access{})
}

// TeamBuiltinsWithAccess uses the given project access to read shared config.
func TeamBuiltinsWithAccess(root string, files projectfs.Access) ([]string, error) {
	path, _, err := ResolveConfigPath(root)
	if err != nil {
		return nil, err
	}
	var team struct {
		Builtins []string `yaml:"builtins"`
	}
	data, err := ReadConfigFileWithAccess(root, path, files)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(data, &team); err != nil {
		return nil, errs.Coded(errs.CodeConfigDecode, "parse %s: %w", path, errs.YAMLLine(err, data))
	}
	return team.Builtins, nil
}

// ResolveConfigPath returns the path of the base config file in root.
// It prefers ConfigFileName and falls back to LegacyConfigFileName;
// legacy is true when the fallback won.
func ResolveConfigPath(root string) (path string, legacy bool, err error) {
	primary := filepath.Join(root, ConfigFileName)
	if fileExists(primary) {
		return primary, false, nil
	}
	legacyPath := filepath.Join(root, LegacyConfigFileName)
	if fileExists(legacyPath) {
		return legacyPath, true, nil
	}
	return "", false, errs.Coded(errs.CodeConfigMissing, "read config: %w", &MissingError{Root: root})
}

// MissingError says root holds no config file, so a caller can tell
// which folder lacked one.
type MissingError struct {
	Root string
}

func (e *MissingError) Error() string {
	return fmt.Sprintf("no %s or %s in %s", ConfigFileName, LegacyConfigFileName, e.Root)
}

// configFile is one config file, read once. Every check and decode
// shares its bytes and its node tree, so all of them see one snapshot.
type configFile struct {
	path   string
	data   []byte
	doc    *yaml.Node
	parsed bool
}

// readConfigFiles reads basePath and, when it exists, localPath, both
// config files of the project at root.
func readConfigFiles(root, basePath, localPath string, access projectfs.Access) ([]*configFile, error) {
	data, err := ReadConfigFileWithAccess(root, basePath, access)
	if err != nil {
		return nil, err
	}
	files := []*configFile{{path: basePath, data: data}}
	local, err := readPersonalConfigFile(root, localPath, access)
	if err != nil {
		return nil, err
	}
	if local != nil {
		files = append(files, local)
	}
	return files, nil
}

// readPersonalConfigFile reads localPath, or returns nil when the
// project has no personal config there.
func readPersonalConfigFile(root, localPath string, access projectfs.Access) (*configFile, error) {
	if !PersonalConfigPresentWithAccess(localPath, access) {
		return nil, nil
	}
	data, err := ReadConfigFileWithAccess(root, localPath, access)
	if err != nil {
		return nil, err
	}
	return &configFile{path: localPath, data: data}, nil
}

// root returns the file's top node, or nil when the file holds no
// document or is not valid YAML.
func (f *configFile) root() *yaml.Node {
	if doc := f.document(); doc != nil {
		return doc.Content[0]
	}
	return nil
}

func (f *configFile) document() *yaml.Node {
	if !f.parsed {
		f.parsed = true
		var doc yaml.Node
		if yaml.Unmarshal(f.data, &doc) == nil && len(doc.Content) > 0 {
			f.doc = &doc
		}
	}
	return f.doc
}

// decode decodes the file into v, as yaml.Unmarshal of its bytes would.
// Decoding an empty node would set v to its zero value, where
// yaml.Unmarshal leaves v alone, so a file with no document falls back.
func (f *configFile) decode(v any) error {
	if doc := f.document(); doc != nil {
		return doc.Decode(v)
	}
	return errs.YAMLLine(yaml.Unmarshal(f.data, v), f.data)
}

func (f *configFile) yamlMap() (map[string]any, error) {
	out := map[string]any{}
	if len(f.data) == 0 {
		return out, nil
	}
	if err := f.decode(&out); err != nil {
		return nil, errs.Coded(errs.CodeConfigDecode, "parse %s: %w", f.path, err)
	}
	return out, nil
}

// loadInto decodes f directly into cfg. Used when no local override
// file is present and the map-merge round-trip is wasteful.
func loadInto(cfg *Config, f *configFile) error {
	if err := f.decode(cfg); err != nil {
		return errs.Coded(errs.CodeConfigDecode, "parse %s: %w", f.path, err)
	}
	return nil
}

// loadAndMerge parses base and local as untyped maps, deep-merges
// local over base, and decodes the result into cfg.
//
// Two mappings merge as YAML nodes instead, so a base value keeps the
// text it was written with. Through an untyped map an unquoted `1.10` or
// `010` became the number 1.1 or 8 before it reached a string field, and
// the same project loaded differently once a local file existed. Aliases
// and merge keys are resolved first; a file where that fails keeps the
// map path.
func loadAndMerge(cfg *Config, base, local *configFile) error {
	// Each file is read as a map first, as before: that is what rejects a
	// duplicate key, which a node merge would fold into one silently.
	if _, err := base.yamlMap(); err != nil {
		return err
	}
	if _, err := local.yamlMap(); err != nil {
		return err
	}
	// A local file with no document, empty or comments only, overrides
	// nothing, so the base loads as it does without one.
	if local.document() == nil {
		return loadInto(cfg, base)
	}
	if b, l := mappingRoot(base), mappingRoot(local); b != nil && l != nil {
		replaceLocalTierNodes(b, l)
		mergeNodes(b, l)
		if err := b.Decode(cfg); err != nil {
			return errs.Coded(errs.CodeConfigDecode, "parse merged config: %w", err)
		}
		return nil
	}
	merged, err := base.yamlMap()
	if err != nil {
		return err
	}
	over, err := local.yamlMap()
	if err != nil {
		return err
	}
	replaceLocalTiers(merged, over)
	deepMerge(merged, over)
	data, err := yaml.Marshal(merged)
	if err != nil {
		return fmt.Errorf("re-encode merged config: %w", err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return errs.Coded(errs.CodeConfigDecode, "parse merged config: %w", err)
	}
	return nil
}

// mappingRoot returns a copy of the file's top-level mapping with every
// alias and merge key resolved, or nil when the file has no such mapping
// or one that cannot be resolved. A copy, so merging into it leaves the
// file's parsed document alone.
func mappingRoot(f *configFile) *yaml.Node {
	doc := f.document()
	if doc == nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	return resolveNode(doc.Content[0], 0)
}

// maxAliasDepth bounds alias chains, so a document that refers to itself
// falls back to the decoder, which reports it.
const maxAliasDepth = 64

// resolveNode copies n with each alias replaced by a copy of the node it
// names and each `<<` merge key folded into its mapping, as the decoder
// would: a key written in the mapping wins over a merged one, and among
// several merged mappings the first wins. Scalars keep their text. It
// returns nil for a merge value that is not a mapping or a list of them.
func resolveNode(n *yaml.Node, depth int) *yaml.Node {
	if depth > maxAliasDepth {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		if n.Alias == nil {
			return nil
		}
		return resolveNode(n.Alias, depth+1)
	}
	out := *n
	out.Anchor = ""
	out.Content = nil
	if n.Kind != yaml.MappingNode {
		for _, child := range n.Content {
			resolved := resolveNode(child, depth+1)
			if resolved == nil {
				return nil
			}
			out.Content = append(out.Content, resolved)
		}
		return &out
	}
	var merged []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		// The key is resolved too: an alias used as a key holds the
		// anchor's name, not the text the key stands for.
		key, value := resolveNode(n.Content[i], depth+1), resolveNode(n.Content[i+1], depth+1)
		if key == nil || value == nil {
			return nil
		}
		if key.Tag != "!!merge" {
			out.Content = append(out.Content, key, value)
			continue
		}
		sources := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			sources = value.Content
		}
		for _, source := range sources {
			if source.Kind != yaml.MappingNode {
				return nil
			}
			merged = append(merged, source)
		}
	}
	for _, source := range merged {
		for i := 0; i+1 < len(source.Content); i += 2 {
			if mappingValue(&out, source.Content[i].Value) < 0 {
				out.Content = append(out.Content, source.Content[i], source.Content[i+1])
			}
		}
	}
	return &out
}

// mappingValue returns the index of key's value in the mapping m, or -1.
func mappingValue(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i + 1
		}
	}
	return -1
}

func nullNode(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!null" }

// replaceLocalTierNodes is replaceLocalTiers for mapping nodes.
func replaceLocalTierNodes(base, local *yaml.Node) {
	li, bi := mappingValue(local, "models"), mappingValue(base, "models")
	if li < 0 || bi < 0 || local.Content[li].Kind != yaml.MappingNode || base.Content[bi].Kind != yaml.MappingNode {
		return
	}
	tiers, baseTiers := local.Content[li], base.Content[bi]
	for i := 0; i+1 < len(tiers.Content); i += 2 {
		if nullNode(tiers.Content[i+1]) {
			continue
		}
		if at := mappingValue(baseTiers, tiers.Content[i].Value); at >= 0 {
			baseTiers.Content = append(baseTiers.Content[:at-1], baseTiers.Content[at+1:]...)
		}
	}
}

// mergeNodes is deepMerge for mapping nodes, with the same rules.
func mergeNodes(dst, src *yaml.Node) {
	for i := 0; i+1 < len(src.Content); i += 2 {
		key, value := src.Content[i], src.Content[i+1]
		at := mappingValue(dst, key.Value)
		if at < 0 {
			dst.Content = append(dst.Content, key, value)
			continue
		}
		current := dst.Content[at]
		switch {
		case current.Kind == yaml.MappingNode && nullNode(value):
		case current.Kind == yaml.MappingNode && value.Kind == yaml.MappingNode && len(value.Content) > 0:
			mergeNodes(current, value)
		default:
			dst.Content[at] = value
		}
	}
}

// readYAMLMap reads path, a config file of the project in its folder.
func readYAMLMap(path string) (map[string]any, error) {
	data, err := ReadConfigFile(filepath.Dir(path), path)
	if err != nil {
		return nil, err
	}
	return (&configFile{path: path, data: data}).yamlMap()
}

// replaceLocalTiers drops each base model tier the local file redefines,
// so a local tier replaces the shared one whole, as in the user source.
// A merged tier would keep a shared target's model the local file meant
// to leave out.
func replaceLocalTiers(base, local map[string]any) {
	localTiers, _ := local["models"].(map[string]any)
	baseTiers, _ := base["models"].(map[string]any)
	for name, tier := range localTiers {
		if tier != nil {
			delete(baseTiers, name)
		}
	}
}

// deepMerge folds src into dst. Maps merge recursively; scalars and
// slices in src replace dst entirely. Slice concat is intentionally
// not supported: targets and similar lists should be authoritative
// per-layer so override semantics stay obvious.
func deepMerge(dst, src map[string]any) {
	for k, sv := range src {
		if dv, ok := dst[k]; ok {
			dstMap, dstIsMap := dv.(map[string]any)
			srcMap, srcIsMap := sv.(map[string]any)
			if dstIsMap && sv == nil {
				continue
			}
			if dstIsMap && srcIsMap && len(srcMap) > 0 {
				deepMerge(dstMap, srcMap)
				continue
			}
		}
		dst[k] = sv
	}
}

// ReadConfigFile reads path, a config file of the project at root, under
// the rule sync applies to a spec file: a cloned repository can commit
// agnostic-ai.yaml or agnostic-ai.local.yaml as a link to a file of the
// user, whose values would steer the project and whose text a parse
// error would quote. A link that leads outside root or into a Git folder
// is refused before the file is parsed; a link inside root still reads.
func ReadConfigFile(root, path string) ([]byte, error) {
	return ReadConfigFileWithAccess(root, path, projectfs.Access{})
}

// ReadConfigFileWithAccess applies the given project file access to the config read.
func ReadConfigFileWithAccess(root, path string, access projectfs.Access) ([]byte, error) {
	data, err := access.ReadLinkedFile(path, root)
	if _, opening := errors.AsType[*fs.PathError](err); opening {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, err
}

// PersonalConfigPresent reports whether the loader reads the personal
// config at path: a file Stat finds, or in a preview copy a link to
// nothing that stands for a pipe or device, which the read refuses as
// the real run refuses the project's file.
func PersonalConfigPresent(path string) bool {
	return PersonalConfigPresentWithAccess(path, projectfs.Access{})
}

func PersonalConfigPresentWithAccess(path string, access projectfs.Access) bool {
	_, standIn := access.PreviewStandIn(path)
	return fileExists(path) || standIn
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// warnLegacyOnce prints the deprecation warning a single time per
// process per legacy path. Load is called several times in a typical
// sync flow; spamming the same warning is noise.
var legacyWarnedPaths sync.Map

func warnLegacyOnce(path string, warnings io.Writer) {
	if _, loaded := legacyWarnedPaths.LoadOrStore(path, struct{}{}); loaded {
		return
	}
	_, _ = fmt.Fprintf(warnings,
		"! %s is deprecated. Rename to %s, or run `agnostic-ai migrate`.\n",
		LegacyConfigFileName, ConfigFileName)
}

// DefaultTargets returns the safe out-of-the-box target list. Codex, Amp,
// and Warp all default to the root AGENTS.md per the community spec, but the
// entry-point pointer body is byte-identical across them, so sync writes it
// once (auto-dedup) and enabling more than one does not collide. The default
// still picks only Codex (which also emits .codex/config.toml) and leaves Amp
// and Warp out, since they add no new entry-point. A real collision needs two
// targets to set a conflicting `outputs.<target>.rules-file: AGENTS.md`.
//
// Claude Code is a fourth reader of that file since v2.1.277, but not a
// writer: it reads AGENTS.md only when no CLAUDE.md sits at or above the
// working directory, and this repo always writes CLAUDE.md for claude. The
// dedup reasoning above is about writers contending for one path, so it is
// unchanged by that reader.
// CodeBuddy is explicit because its native agent names and tool limits reject existing specs.
// Kimi needs explicit selection because its native tool lists cannot preserve scoped restrictions.
func DefaultTargets() []string {
	return []string{
		"claude", "codex", "gemini", "qwen", "cursor",
		"copilot", "aider", "cline", "windsurf", "continue",
		"zed", "opencode", "antigravity",
		"junie", "kiro", "crush", "trae",
		"qoder", "openhands", "factory", "kilo", "pi", "vibe",
	}
}

func configForDecode() *Config {
	return &Config{
		Version: SupportedVersion,
		Targets: DefaultTargets(),
	}
}

// NewWithDefaults constructs a project config for the selected targets.
func NewWithDefaults(targets []string) *Config {
	cfg := &Config{Version: SupportedVersion, Targets: targets}
	cfg.applyDefaults()
	return cfg
}

func (c *Config) applyDefaults() {
	c.Sources.Agents = cmp.Or(c.Sources.Agents, defaultSource("agents"))
	c.Sources.Skills = cmp.Or(c.Sources.Skills, defaultSource("skills"))
	c.Sources.Rules = cmp.Or(c.Sources.Rules, defaultSource("rules"))
	c.Sources.Hooks = cmp.Or(c.Sources.Hooks, defaultSource("hooks"))
	c.Sources.MCPs = cmp.Or(c.Sources.MCPs, defaultSource("mcps"))
	c.Sources.Commands = cmp.Or(c.Sources.Commands, defaultSource("commands"))
	c.Sources.Settings = cmp.Or(c.Sources.Settings, defaultSource("settings"))
	c.Sources.Reviews = cmp.Or(c.Sources.Reviews, defaultSource("reviews"))
	c.Sources.Environments = cmp.Or(c.Sources.Environments, defaultSource("environments"))
	c.Sources.Ignore = cmp.Or(c.Sources.Ignore, defaultSource("ignore"))
	c.OnUnsupported = cmp.Or(c.OnUnsupported, "warn")
}
