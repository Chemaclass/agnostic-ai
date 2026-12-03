### General

- Read-only checks such as `sync --check` no longer run commands a repository names in its own Git config. Every Git call the CLI makes now turns off `core.fsmonitor`, which Git would start on a status read, and `log.showSignature`, which makes Git start `gpg.program` on a signed commit. `sync`, `status`, `doctor`, `import reconcile` and `hook guard stop` read Git without starting a command the repository chose. The `handoff-hook` scripts turn off `core.fsmonitor` too, so session start and stop no longer run it (#4437).
