### By tool

#### Kiro

- `lint` warns (LINT074) when a hook's top-level `matcher` is not a string, such as `{session_type: [main]}`, and the hook reaches a target other than Kiro (#5372). The other targets do not read it, so the hook runs on every event there. The warning names them and points to `x-kiro.matcher`. A string matcher and `x-kiro.matcher` are not flagged.
