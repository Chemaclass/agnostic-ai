### General

- `packs apply` takes a folder inside a Git repository, as `packs add` does: write `//` and the folder after the repository, as in `github.com/acme/lib//agents/pack@v1.2.0`. Only that folder is applied, it is refused for the same bad folders and links as `packs add`, and `--remove` takes the same source (#4595).
