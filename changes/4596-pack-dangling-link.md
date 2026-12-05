### General

- `packs add` and `packs update` refuse a Git pack that holds a link in a spec folder, such as `rules/old.md`, to a file the pack lacks. Before, the pack installed and every later `sync` stopped until it was removed. A link with a missing target elsewhere, such as under `docs/`, still installs. `packs apply` names the link in the same words (#4596).
