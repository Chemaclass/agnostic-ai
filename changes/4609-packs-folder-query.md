### General

- `packs add`, `packs update` and `packs apply` refuse a `?` or `#` in the folder after `//`, as in `github.com/acme/lib//agents/pack?token=...`, before Git runs, and the message no longer prints the folder. Before, `packs add` and `packs update` cloned the repository and then named the folder, so a token written there reached the terminal (#4609).
