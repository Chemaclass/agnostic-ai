### By tool

#### Claude Code

- Sync notes six more managed-only settings keys as having no effect in `.claude/settings.json` and `~/.claude/settings.json`: `allowedAdminConsoleOrgUUIDs`, `attributionProjectPolicy`, `disableDirectMcpSkills`, `disableRemotePreviewScripts`, `disableWindowsBashCommandSplit` and `enforceAnthropicSignIn`. Claude Code reads them from managed settings only. Sync still writes them (#4676).
