### General

- `packs discover` lists the packs your Composer and npm dependencies declare, read from `vendor/composer/installed.json` and `node_modules/.package-lock.json`, with each pack's version, folder, kinds, hook commands and MCP server commands. `--add <package>` installs one as a local pack and records its `package` and `version` in `agnostic.packs.lock`; it refuses a pack with hooks unless `--allow-hooks` is given. `packs list` shows the package and version, `packs update` prints the version change, and the missing-pack error says to install dependencies first (#4397).
