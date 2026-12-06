### General

- On Windows, `import` no longer replaces a spec without `--overwrite` when the project is opened through a folder link and a source folder is a relative path that leaves the project, such as `../shared/rules`. Windows takes `..` from the link's own path, so the import now checks, saves and records the file it writes there, not the one beside the real project.
- On Windows, `import --dry-run` and `use --dry-run` now work with a source folder outside the project when the temp folder has a short name, such as `C:\Users\RUNNER~1`, and name a spec they would replace by its own path, not by the preview copy.
