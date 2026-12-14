### By tool

#### Qoder

- `sync` notes a `QueryEnd` hook `timeout` above 15 seconds, and `hook run` stops a `QueryEnd` hook at 5 seconds, or at its `timeout` up to 15.
- `hook run` does not count a `QueryEnd` reply that carries a decision, and judges an `async` `QueryEnd` hook as usual.
