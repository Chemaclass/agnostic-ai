### General

- `use --dry-run` and `import --dry-run` now ask Git with the `.gitignore` lines the real run writes before it loads, such as `/.agnostic-ai/local/`. A spec linked to a file under those paths, or a review that includes one, now ends the preview with the real run's refusal, and a link the real run accepts no longer stops the preview (#4603).
