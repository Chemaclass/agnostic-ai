+++
title = "Reviews"
description = "reviews/: project guidance for code-review bots, for the whole repository or one directory."
weight = 80

[extra]
group = "Reference"
+++

# Reviews

`reviews/` defines project checks for code-review bots, such as dependency boundaries, error handling, and migration risks. One review spec writes that guidance into each bot's own file:

| Target | Reads |
|--------|-------|
| [Cursor](@/docs/targets/cursor.md) (Bugbot) | `.cursor/BUGBOT.md`, and `<scope>/.cursor/BUGBOT.md` for scoped specs |
| [Codex](@/docs/targets/codex.md) (code review) | a `## Code Review Rules` section of the root or scoped `AGENTS.md` |
| [Ellipsis](@/docs/targets/ellipsis.md) (code review) | one reviewer's prompt in `.ellipsis/code-review.yaml`; scoped specs become sections that apply only to changes in their directory |
| [Factory](@/docs/targets/factory-reference.md#code-review) (Droid CI) | `.factory/skills/review-guidelines/SKILL.md` on the target branch. Scoped reviews raise a sync note |

Other tools report review specs as unsupported. Goose 1.60 removed its native review command; see [legacy review guidance](@/docs/targets/goose-reference.md#reviews).

Ellipsis takes the reviewer, its harness and model, and any posting rules from `x-ellipsis` in a [settings spec](@/docs/spec-format/settings.md). Without a reviewer, sync writes no file and says what is missing.

## Write one

```bash
agnostic-ai new review code-quality
```

It creates `.agnostic-ai/reviews/code-quality.md`. Write the checks the bot should apply, then sync and start a review. The spec supplies guidance only; it does not install or start a bot.

```markdown
---
scope: backend
---

Flag any handler that talks to the database directly instead of going through a repository.
```

Reviews follow `scope` and the folder layout like [rules](@/docs/spec-format/rules.md). Specs with the same scope are joined into one file, without frontmatter.

The Codex section sits in `AGENTS.md`, so every tool that reads `AGENTS.md` loads it, unless a `targets:` filter leaves out `codex`.

## Include a file

Use a line containing only `@path` to include a project file. Paths start at the project root. For example, a folder's `README.md` can supply its review guidance:

```markdown
---
scope: services/billing
target: cursor
---

@services/billing/README.md
```

Sync writes the file's text in place of the line, so a README change shows up in `sync --check`. A missing file, an absolute path, or a path outside the project fails the load ([AAI-001](@/docs/errors.md#aai-001-spec-parse-failed)). So does a file Git ignores, such as `.env`, which may hold secrets, whichever folder the review sits in. A tracked file is never ignored, and outside a Git work tree, or without Git, no file is. A file your own ignore rules (`core.excludesFile` or `.git/info/exclude`) ignore stays ignored even when a committed `.gitignore` re-includes it, or a folder above it, with a `!` line, since a cloned repository could otherwise hand sync a file you ignore everywhere, such as `.env`. When Git runs inside a work tree but cannot answer, as in a checkout another user owns (`safe.directory`) or from a folder it reads as a bare repository, sync stops and says Git could not check the file.

{% <details summary="Details: limits of @path lines"> %}
- A line inside a fenced code block stays as written.
- An included file is not searched for more `@path` lines.
- The files all the review specs include add up to at most 8 MiB, counting a file again for each line that includes it. Over that, `validate` and `sync` stop with an error that names the spec, the include, and the limit.
- Only reviews take `@path` lines. On `AGNOSTIC_AI.md` the [`resolve-imports`](@/docs/sync-settings.md#syncresolve-imports) setting controls them.
{% </details> %}
