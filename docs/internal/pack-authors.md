# Authoring a spec pack

[Contributor docs](README.md)

A pack is a Git repository or local directory with the same source layout as an agnostic-ai project. Install it with `agnostic-ai packs add` to use its specs as project defaults.

Run `agnostic-ai packs new ./my-pack` for a skill, an MCP server and a README to edit, or start with one spec. Publish a version tag and test installation in a temporary project with the command under [Versioning](#versioning).

## Layout

```
<repo-root>/
├── agents/
├── skills/
├── rules/
├── hooks/
└── mcps/
```

Leave out empty directories. The loader uses the default directory names without an `agnostic-ai.yaml`.

## Check before you publish

Run `agnostic-ai packs check ./my-pack` from any folder, with or without a project. It reports the findings of `validate` and `lint` (exit 1 on an error, as `lint` does) and lists for each tool which specs it gets from `sync` and which it leaves out, with the reason. Use `--targets` to look at some tools and `--json` in CI. It stops on a link that leaves the pack folder, as `packs add` does, and it never runs a command from the pack.

## Spec content

Follow the [user spec format](../site/content/docs/spec-format/_index.md) for YAML header fields (frontmatter) and the Markdown body:

- Set `name:` (name that projects use to override a spec).
- Write a short `description:` that says what the spec does (adapters show it in combined documents).
- Avoid project-specific `globs:`. Prefer patterns that match files for a language or framework.

## A pack inside a library's repository

A library can keep its pack in a folder next to its code, with the same layout under that folder. Users name the folder after `//`:

```bash
agnostic-ai packs add github.com/your-org/your-lib//agents/pack@v1.2.0 --name your-lib
```

Only that folder is installed. Keep every file the pack needs inside it: a link that leads outside the folder stops the install, even when it stays inside the repository. Tell users to pass `--name` to `packs add`, since the default name is the last folder (`pack` above). `packs apply` takes the same `//` source and applies only that folder, under the same checks.

## A pack inside a Composer or npm package

A library installed with Composer or npm can declare a pack it ships, so `agnostic-ai packs discover` finds it. Declare the folder in the package's own manifest. In `composer.json`:

```json
{"extra": {"agnostic-ai": {"pack": "agents/pack"}}}
```

In `package.json`:

```json
{"agnostic-ai": {"pack": "agents/pack"}}
```

The folder is a path inside the package, with no `..`, leading slash, or part starting with `-`, and every file the pack needs stays inside it. Make sure the package archive includes it: Composer's `archive.exclude` and npm's `files` can leave it out. The pack is named after the package, `acme/lib` and `@acme/lib` both becoming `acme-lib`; add `"name": "acme"` next to `"pack"` to choose another name of letters, digits, `.`, `_` and `-`. `discover` lists every MCP server command of the pack and what its hooks, environments, settings, and frontmatter `hooks:` run. `--add` refuses a pack holding any of those unless the user passes `--allow-hooks`, so a pack of skills, rules and MCP servers is easier to adopt.

## Versioning

Use Semantic Versioning tags, such as `v1.2.0`. Users can select an exact version:

```bash
agnostic-ai packs add github.com/your-org/your-pack@v1.2.0
```

Renames are breaking (project overrides using the old names stop working). Adding entries is non-breaking.

## Naming

The default installation directory is the last part of the repository path (`github.com/foo/go-rules` → `go-rules`). Choose a name that does not conflict with another installed pack. Users can rename with `--name`.

## Distribution

Use any Git host. The CLI runs the system `git` command to clone packs and uses the same authentication as `git clone`.
