### General

- `packs add` installs a pack from a folder inside a Git repository: write `//` and the folder after the repository, as in `github.com/acme/lib//agents/pack@v1.2.0`. Only that folder is installed, `agnostic.packs.lock` keeps it in `source`, and `packs update` reinstalls the same folder (#4395).
