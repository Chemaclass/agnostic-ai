### General

- `sync --scope user` no longer deletes a file another target owns inside one of the synced target's folders. Before, with `CLAUDE_CONFIG_DIR` pointing inside `~/.trae/hooks`, `sync --scope user --only trae` removed `CLAUDE.md` and the personal lines in it (#4910). This also keeps hook scripts still used by another target and protects instructions left under an old configuration folder.
