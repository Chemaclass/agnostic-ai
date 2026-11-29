### General

- `install-hook` run in a project that sits in a folder below the root of the git repository writes hooks that run in that folder. Before, the pre-commit hook ran at the root, found no config and refused every commit, and the checkout, merge and rewrite hooks did nothing. A hook that is already installed is left as it is, since every worktree of the repository shares it: run `install-hook --force` to point it at the project.
- `install-hook` stops and writes nothing when neither the working folder nor the repository root holds `agnostic-ai.yaml`. Before, it installed a pre-commit hook that refused every commit. `install-hook --post-checkout` still installs there and warns that the hooks do nothing until a config exists.
- `install-hook` leaves the hook file executable when it adds its lines to a hook that was not. Before, it reported success and git skipped the hook.
- The checkout, merge and rewrite hooks also run for a project whose config is still named `agnostic.config.yaml`. Run `install-hook --post-checkout` again to update installed hooks.
- `install-hook -q` prints nothing on success.
- `install-hook post-checkout`, or any other extra word, is an error. Before, it installed the pre-commit hook and ignored the word.
- `install-hook --help` shows `--post-checkout` as a flag without a value, has one short paragraph per mode, and says how to undo an install.
- `install-hook --scope user` with no user source says the folder is missing and how to create it, in place of a raw `stat` error.
- `install-hook --shared` prints paths from the working folder. It lists the hooks git stops running one per line, says where to copy them, and names the command that moves the ones `install-hook` wrote. A sync hook that is already there is reported as `already installed`.
- `install-hook` no longer writes through a hook, or a hooks folder, that is a link leading out of the repository. It leaves the file as it is and prints the lines to add by hand. With `--post-checkout` it checks all three hooks before it writes the first.
- The checkout, merge and rewrite hooks end quietly on a branch that does not hold the project folder. They test for the config before they change into the folder.
- For a project below the root of the repository, the lines `install-hook` prints for lefthook, husky or pre-commit run in the project folder. Before, they ran at the root. The sync lines end quietly on a branch with no config in that folder.
- The hooks of a project below the root of the repository do nothing when a branch has replaced the project folder with a link that leads out of the worktree. The checkout, merge and rewrite hooks end quietly, and the pre-commit hook stops the commit with one line. The lines printed for husky and pre-commit, and the sync lines for lefthook, do the same.
- `sync --check --against` checks the right folder for a project whose folder name starts or ends with a space.
- The lefthook lines for a project in a folder with `@` or `+` in its name, such as `@scope/app`, are valid YAML.
