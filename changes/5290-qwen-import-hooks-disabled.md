### By tool

#### Qwen Code

- `import qwen` keeps `hooks.disabled` in the settings spec, so a hook you turned off stays off after sync rewrites `.qwen/settings.json`.
- If you imported before this fix, copy `hooks.disabled` from `.qwen/settings.json` to `x-qwen.hooks.disabled` in the settings spec by hand.
