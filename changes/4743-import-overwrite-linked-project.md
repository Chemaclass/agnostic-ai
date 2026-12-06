### General

- `import` no longer replaces a spec without `--overwrite` when the project is opened through a folder link and a source folder is a relative path that leaves the project, such as `../shared/rules`. It now checks, saves and records the file the system writes, the one beside the real project (#4743).
