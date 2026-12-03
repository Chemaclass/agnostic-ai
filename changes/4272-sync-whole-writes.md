### General

- `sync` now replaces each changed output whole: it writes a new file beside it, saves it to disk, then moves it into place, and a failed run puts files back the same way. A write that fails partway, as on a full disk, no longer leaves an output or `.agnostic-ai/outputs.lock` cut short, so a later `sync --keep-edits` completes the manifest instead of keeping the cut copy as a hand edit. Sync refuses to change an output that has another hard link, or that another user owns, and names the path; the hard-link check is Unix only (#4272).
