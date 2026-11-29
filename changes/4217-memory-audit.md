### General

- `memory list`, `memory lint` and `memory index` find the project from any folder below its root. The project is the nearest folder, from the working directory up, with a config or a memory folder, and the search stops at the root of the Git checkout. Before, they looked only in the working directory, so from a subfolder `list` printed nothing, `lint` passed without checking, and `index` rebuilt nothing.
- `memory list` and `memory index` print `No memory store found in .agnostic-ai/memory/ or .agnostic-ai/local/memory/.` when neither memory folder exists, as `memory lint` does, and `memory list` prints `No facts.` when the folders hold no fact. Before, both printed nothing. `--quiet` hides these lines.
- `memory import --dry-run` prints `Nothing to copy from <folder>.` when no fact is left to copy. Before, it printed `Nothing copied from <folder>.`, as if the import had run.
- `memory index --quiet` prints nothing when it succeeds. Before, it still printed one status line per index, such as `.agnostic-ai/memory/MEMORY.md: up to date`.
- `memory path` and `memory import` use the same project as `memory list`, `lint` and `index`. In a nested Git checkout with no config of its own, or below a folder with its own memory folder, they now use that folder. Before, they used the enclosing project that has a config.
