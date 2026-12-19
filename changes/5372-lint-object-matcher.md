### By tool

#### Kiro

- `lint` warns (LINT074) when a hook's matcher, as a target resolves it, is not a string, such as `{session_type: [main]}`, and a target other than Kiro writes the hook (#5372). Those targets do not read it, so the hook runs on every event there. For a `session_type` object on `SessionStart` or `SessionEnd`, the warning points to `x-kiro.matcher`; otherwise it asks for a string matcher. Kimi and Grok are not named. A string matcher and `x-kiro.matcher` are not flagged.
