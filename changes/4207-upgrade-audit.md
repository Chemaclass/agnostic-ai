### General

- `upgrade --quiet` no longer prints the install summary or the status lines such as `Already on latest`. Notes that start with `!`, a failed release lookup, the path of a copy that wins on PATH, errors, the build provenance result and the package manager's own output still print. `upgrade --check --quiet` prints its report as before (#4207).
- `upgrade --quiet` also drops the companion update's download, build and success lines. Its `!` warnings and the build provenance result still print, and a failed companion update prints its full output (#4207).
- `upgrade --requires` on a build that is not a stable release now says what to do: install a stable release with `agnostic-ai upgrade`, or edit `requires` by hand (#4207).
- `upgrade --help` now says that `--check` looks up the latest release online (#4207).
