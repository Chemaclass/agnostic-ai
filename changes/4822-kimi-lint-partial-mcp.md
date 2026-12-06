### By tool

#### Kimi Code

- `lint` accepts a project MCP spec with no command or URL that sets only `disabled` or Kimi's `enabled`, `deferred`, `enabledTools`, or `disabledTools`, when kimi is the only enabled target that reads it. It no longer reports `LINT001` or `LINT008` for the partial override that `sync` writes. With another target enabled, `LINT008` names the targets that cannot use the spec (#4822).
