### General

- `graph` prints one row for each spec when two specs of different kinds share a name, labelled `style (rule)` and `style (skill)`. Before, they collapsed into one row and one of them was hidden.
- `graph` no longer pads the last column of its table, so no line ends with spaces.
- `graph --format dot` and `graph --format mermaid` link each spec to its own files and group the files in one box per target. Before, every spec pointed at a shared target node, so the picture could not tell which spec made which file, and a spec named like a target or like another spec merged with it.
