### General

- `import --dry-run` and `use --dry-run` end as the real run does with a link to `/dev/fd` or `/dev` inside a tool or spec folder: the preview links it to the folder itself instead of copying it, which stopped the preview with `bad file descriptor` (#4810).
