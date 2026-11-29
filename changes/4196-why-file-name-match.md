### General

- `why` no longer traces a path that only shares a file name with a generated file. `why docs/reviewer.md` now fails as not tracked and adds the generated files with that name, such as `did you mean .claude/agents/reviewer.md?` (#4196).
