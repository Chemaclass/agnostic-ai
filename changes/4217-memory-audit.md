### General

- `memory list`, `memory lint` and `memory index` find the project from any folder below its root, as `memory path` does. Before, they looked only in the working directory, so from a subfolder `list` printed nothing, `lint` passed without checking, and `index` rebuilt nothing.
