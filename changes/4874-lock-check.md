### General

- A dry run no longer changes a byte of a file that another process puts at `.agnostic-ai/.command-lock` in place of a pipe while the dry run checks it (#4874).
- The dry runs of `init`, `cleanup` and `revert` now stop with the same message as the real run when `.agnostic-ai` is a link to nothing or a file. Before, a link to nothing let them exit 0 (#4875).
- The dry run of `init` now refuses a folder that is already a project, with the real run's message, instead of listing the files it would create (#4880).
- The dry runs of `init`, `use`, `cleanup`, `revert` and `import` now stop with the real run's message when you cannot write `.agnostic-ai/.command-lock`, instead of exiting 0 (#4881).
