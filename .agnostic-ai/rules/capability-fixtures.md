---
name: capability-fixtures
description: Keep adapter capability declarations, site data and golden fixtures in sync.
globs: ["internal/adapters/**/*.go", "docs/site/data/capabilities.toml"]
alwaysApply: false
---

When supported kinds change, update `caps.Supports`, the target's row in `docs/site/data/capabilities.toml`, `kitSinkBundle` and the integration fixture together. The CLI builds its kind-support table from the adapters.

When emitted bytes change, refresh:

- Adapter kit-sink golden file: `UPDATE_GOLDEN=1 go test ./internal/adapters/<target>/ -run TestKitSink_GoldenSnapshot`.
- Integration golden files: `UPDATE_GOLDEN=1 go test ./tests/integration/ -run 'TestGolden|TestSiteDocs_Compare|TestSiteDocs_LandingExplorer'`. Compare and landing data come from `tests/integration/fixtures/`.

Review each regenerated diff; discard unrelated churn.
