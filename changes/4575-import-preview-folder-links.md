### General

- `import --dry-run --diff` no longer prints a nested instructions file under a folder link that leads to a folder Git ignores, such as `sub` linked to an ignored `private/` holding `AGENTS.md`. The search for nested config does not follow such a link, so a real import never reads that file, but the preview copy held the folder as a plain one. A folder link an importer opens by name, such as a spec folder or a configured rules folder, previews as before (#4575).
