### General

- `packs add` and `packs update` refuse a pack from Git that holds a link leading outside the pack or into a `.git` folder, as they already did for a pack from a local folder; nothing is installed, the installed pack and `agnostic.packs.lock` stay as they were, and the message names the link. `sync` stops on a pack installed by an older version that holds such a link, and names it (#4429).
