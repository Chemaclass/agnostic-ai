### General

- `render` on a spec that lost to another spec of the same name in the same folder now says which file replaced it and to rename one of them. Before, it said the file was not loaded and blamed its folder or extension, or said the spec was not found.
- `render` with no spec, or with more than one, now says it needs one spec path and shows an example. Before, it printed `accepts 1 arg(s), received 0`.
- `render` in a project whose `targets` list is empty now says the config lists no targets and to add one or pass `-t <target>`. Before, it said no targets produced output for the spec.
