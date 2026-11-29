### General

- A misspelling of a configured tool under `outputs`, such as `outputs.cusor` beside `targets: [cursor]`, stops with "unknown target … (did you mean cursor?)". Before, the block was accepted and its paths did nothing.
