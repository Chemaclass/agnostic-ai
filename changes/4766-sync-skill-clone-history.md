### General

- `sync` and `use` leave out the history of a spec skill that is its own Git clone, and of a skills folder that is one. Before, `use` failed while writing the skill's `.git` into the tool folder, and a clone could make a skill from a file in its history. `use --dry-run` now plans that skill too (#4766).
