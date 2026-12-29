+++
title = "Jules"
description = "agnostic-ai v0.108.0 removed the jules target, because Google closes Jules on December 31, 2026."
weight = 230

[extra]
group = "Reference"
nav_title = "Jules (removed)"

[extra.moved]
set-up-this-tool = "@/docs/targets/jules.md#remove-it"
config-keys = "@/docs/targets/jules.md#remove-it"
first-rule = "@/docs/targets/jules.md#remove-it"
output = "@/docs/targets/jules.md#remove-it"
verify = "@/docs/targets/jules.md#remove-it"
protected-paths = "@/docs/targets/jules.md#remove-it"
+++

# Jules (removed)

agnostic-ai v0.108.0 removed the `jules` target, because Google closes Jules on December 31, 2026. Save your configuration and history with the [official export instructions](https://jules.google/docs/changelog/#jules-turndown) before that day.

## Remove it from your project {#remove-it}

While `jules` is in `targets`, every command that loads your config stops with an error that names the file to edit.

1. Remove `jules` from `targets` in `agnostic-ai.yaml` or `agnostic-ai.local.yaml`. If it is the only tool, [pick another one](@/docs/targets/_index.md) in its place.
2. Remove `jules` from `models` tiers and `coverage.accept`, and delete `::target jules` blocks.
3. Run `agnostic-ai sync`.

`AGENTS.md` stays while another selected tool, such as `codex`, uses it. Otherwise sync removes it. To stop using agnostic-ai for every tool, set `targets: []` and run `agnostic-ai sync --allow-empty-targets`.
