### By tool

#### Kiro

- `lint` warns (LINT074) when a hook's top-level `matcher` is an object, such as `{session_type: [main]}`, and the hook reaches a target other than Kiro (#5372). Those targets write the hook with no matcher, so it runs on every event. The warning names them and points to `x-kiro.matcher`. A string matcher and `x-kiro.matcher` are not flagged.
