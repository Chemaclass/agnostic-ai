+++
title = "Commands"
description = "commands/: slash commands you run by name, written once for every tool's command picker."
weight = 40

[extra]
group = "Reference"
+++

# Commands

`commands/` holds slash commands, saved prompts that you run by name, such as `/deploy`. The tool sends the body as the prompt.

Use a [skill](@/docs/spec-format/skills.md) instead when the model should pick the workflow itself, or when it needs bundled files. Set `outputs.<target>.emit-skills-as-commands: true` to get both from one skill.

{% <details summary="Details: Claude Code can run a command on its own"> %}
- Claude Code can also run a command without being asked. Add `disable-model-invocation: true` to the command's frontmatter to stop that ([Claude Code](@/docs/targets/claude.md#loading-and-limits)).
{% </details> %}

## Write one

```bash
agnostic-ai new command review-changes
```

It creates `.agnostic-ai/commands/review-changes.md`. Write the prompt, run `agnostic-ai sync`, then type `/review-changes` in a supported tool.

```markdown
---
name: review-changes
description: Review the current branch against main.
x-claude:
  allowed-tools: [Bash(git diff:*), Read, Grep]
---

Diff the branch against `main` and report bugs with `file:line`, most severe first.
```

## Fields

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `name` | no | filename | Command identifier and slash name, such as `/deploy`. |
| `description` | no | empty | Short description shown in slash-command pickers. |
| `argument-hint` | no | empty | Hint shown after the command in Claude Code, Augment, and Factory. |

Sync reports when a tool's generated command omits a populated `argument-hint`, `model`, or `allowed-tools` field. Put native keys under `x-<target>`, like `x-claude.allowed-tools` above. Some tools copy those keys into the command file. Others write a fixed set of keys and report when they skip one of these three. A null override removes the field for that tool.

## Output

Each target page lists the exact directory.

- Gemini writes each command as a `.toml` file named after `name`.
- A `group:name` command, such as `git:commit` from `import gemini`, keeps its namespace only in Gemini CLI and Qwen Code, which write `git/commit`. Every other tool gets `git-commit`, as a file or a skill name, because a colon breaks filenames on Windows. When a command is already named `git-commit`, the other one becomes `git-commit-2`.
- Codex without `outputs.codex.commands-dir`, Copilot, Zed, Windsurf, and Crush get each command as a skill ([below](#tools-without-commands)).
- Other tools without command support skip it with a note.

## Tools without commands {#tools-without-commands}

A tool with skills but no commands gets each command as a skill, if it can stop the model from starting that skill.

| Tools | Result |
|-------|--------|
| [Codex](@/docs/targets/codex.md) | Command written as a skill |
| [Copilot](@/docs/targets/copilot.md), [Zed](@/docs/targets/zed.md), [Windsurf](@/docs/targets/windsurf.md), [Crush](@/docs/targets/crush.md) | Same, only while no other tool writes their skills folder, since a shared `SKILL.md` cannot keep the field |
| Cline, Amp, Warp, Antigravity, Continue, Goose, OpenHands | Skip commands: no documented switch |

<details>
<summary>What the generated skill contains, and name clashes</summary>

The generated skill:

- is written at the top level of the skills folder, whatever folder the command sits in under `commands/`;
- sets `disable-model-invocation: true`, which Codex reads as `allow_implicit_invocation: false` in `agents/openai.yaml`, Copilot and Zed keep in `SKILL.md`, Windsurf writes as `triggers: [user]`, and Crush writes with `user-invocable: true`;
- keeps `name`, `description`, the target fields, and `argument-hint` where the tool reads it, and notes any other field it leaves out. A target field that decides who starts the skill, `disable-model-invocation`, `triggers`, or `user-invocable`, is left out, so the skill stays user-run;
- opens with one line asking the model to run it only when called, and to treat the text typed after its name as its arguments, since these tools do not fill in `$ARGUMENTS` in a skill. Sync notes each `$ARGUMENTS` or `$1` line, and `on-unsupported: error` does not fail on them.

A skill spec with the same name (ignoring case), or a hand-written skill folder of that name the tool reads, wins, and sync notes the skipped command. A tool that reads the same skills folder, such as Gemini CLI reading the copy Codex writes to `.agents/skills`, also sees the skill, even with `target-exclude`; sync notes that it lists the command twice, or that its model can start it.

</details>

## Claude Code body syntax {#claude-code-body-syntax}

A Claude Code command body can use `` !`command` `` lines, ` ```! ` blocks, `$ARGUMENTS`, and `$1`, `$2`, ... ([skill syntax](@/docs/spec-format/skills.md#claude-code-body-syntax)). Sync copies the body as written. Support follows each tool's docs:

| Target | `` !`command` `` | `$ARGUMENTS` | `$1`, `$2`, ... |
|--------|------------------|--------------|-----------------|
| [Claude Code](@/docs/targets/claude.md) | yes | yes | yes |
| [OpenCode](@/docs/targets/opencode.md) | yes | yes | yes |
| [Codex](@/docs/targets/codex.md) | no | yes | yes |
| [Augment](@/docs/targets/augment.md), [Factory](@/docs/targets/factory.md) | no | yes | no |
| [Kiro CLI V3](@/docs/targets/kiro-reference.md#commands) | no | yes | no |
| Cursor, Gemini, Junie, Kilo, Qoder, Trae | no | no | no |

A tool that reads the syntax as plain text gets a note naming each line; `on-unsupported: error` fails the sync, and `lint` reports LINT019. Write a tool's own placeholders in a `::target` fence: Gemini's argument and shell forms ([custom commands](https://geminicli.com/docs/cli/custom-commands)), or Kiro's `${1}` through `${10}` and `${@}`, which sync keeps as written (it does not map a bare `$1`).
