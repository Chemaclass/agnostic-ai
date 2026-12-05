### General

- `use --dry-run` stops with the real run's refusal, worded the same, on a spec file that is a link to a file Git ignores, which it listed as a file it would write, on a spec file that is a link leading outside the project, on a review's `@path` line naming a file Git ignores, and on a hook script that resolves outside the scripts folder. A refused link into the Git folder now names the project's file instead of the preview copy's (#4591, #4606).
