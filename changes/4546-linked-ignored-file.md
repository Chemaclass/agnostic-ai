### General

- `sync` stops on a spec file, an instructions file, a file a review `@path` line inlines, a skill's `agents/openai.yaml`, an overlay file, a hook script or a config file that is a link to a file Git ignores, such as `.env`, and names the link and its target, so no generated file receives the ignored text. A link that Git ignores too, such as an untracked link in `.agnostic-ai/local/` or in an installed pack, still loads, and so does a plain file in a linked folder. Git is asked only when a link is followed (#4546).
