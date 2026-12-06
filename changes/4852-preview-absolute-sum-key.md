### General

- `import --dry-run` no longer asks for `--overwrite` on a spec that an earlier `import` through a folder link wrote back into the project, such as through `../proj/rules`, when the import itself replaces it without asking (#4852).
