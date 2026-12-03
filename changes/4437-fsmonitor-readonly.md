### General

- Read-only checks such as `sync --check` no longer run the command a repository sets as `core.fsmonitor` in its own Git config. Every Git call the CLI makes now turns that setting off, so `sync`, `status`, `doctor`, `import` and `hook guard stop` read Git status without starting a command the repository chose (#4437).
