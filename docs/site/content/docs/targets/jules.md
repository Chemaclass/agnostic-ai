+++
title = "Jules"
description = "agnostic-ai v0.108.0 removed the jules target, because Google closed Jules on December 31, 2026."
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

agnostic-ai v0.108.0 removed the `jules` target. Google closed Jules on December 31, 2026 ([announcement](https://jules.google/docs/changelog/#jules-turndown)).

## Remove it from your project {#remove-it}

While `jules` is in `targets`, every command that loads your config stops with an error that names the file to edit.

1. Remove `jules` from `targets` in `agnostic-ai.yaml` or `agnostic-ai.local.yaml`.
2. Run `agnostic-ai sync`.

`AGENTS.md` stays while another selected tool, such as `codex`, uses it. Otherwise sync removes it.

To pick another tool, see [Targets](@/docs/targets/_index.md).
