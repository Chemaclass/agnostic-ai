### By tool

#### Ellipsis

- Sync writes `x-ellipsis.combine` to `.ellipsis/code-review.yaml`, after `reviewers`, and import keeps a `combine` block from a hand-written file. The block replaced `output`, which Ellipsis still accepts and ignores, so sync now prints a note when `x-ellipsis.output` is set. The docs say what Ellipsis does without a `combine` block: it requests changes when a comment it posts has a severity and a confidence of 4 or 5, and approves otherwise (#4677).
