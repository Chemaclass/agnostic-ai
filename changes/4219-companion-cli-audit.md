### General

- `companion update-status` ends with `Up to date.` when the installed release is the latest or newer. Before, it always printed an `Upgrade with:` line. A dev or pre-release build still gets the upgrade line, an npm install that could not be verified still gets its warning, and `--json` is unchanged. When the check failed, the last line says so and names the release and date of the last successful check, with no upgrade advice (#4219).
- `companion update-status --help` names all eight fields of the `--json` object, with `confirmsRelease` and `imageError` (#4219).
- `companion install-command --help` and `companion update-app --help` say the commands are macOS only. The first also names the folders it links into, `/usr/local/bin` and `~/.local/bin`, and says it changes nothing when another `agnostic-ai` is on PATH (#4219).
- `companion install-command` and `companion update-app` answer a missing `--app` path with `no companion app at <path>`. Before, they printed a raw `lstat` error. `update-app` now reports a bad `--version` before a missing app (#4219).
- `companion install-command` links into `/usr/local/bin` only when that folder is an entry of PATH. Before, a PATH with `/opt/usr/local/bin` or `/usr/local/bin-old` matched too, and the link went to a folder that was not on PATH (#4219).
