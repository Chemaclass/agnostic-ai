# OpenCode hook compatibility

Run `make opencode-hooks-test`. The same check runs in `make ci-local` and CI. Normal Go tests do not need Node or Bun.

The check renders actual hook specs, compiles their modules against released TypeScript packages, and loads them with the released public `Host.load`. It calls the registered tool callbacks with types from that release and real child processes. It checks arguments, native JSON stdin, the triggering session's checkout, environment isolation, matching, sequential execution, blocking, failures, timeouts, and unload cleanup. The V1 control uses Bun's real `$` helper.

Pins: OpenCode V2 plugin 2.0.26, OpenCode V1 plugin 1.3.10, Bun 1.3.10. Bun is installed through its official optional platform packages with install scripts disabled. This is a test dependency only.

The V1 plugin uses Zod 4.6.6. The V2 fixture uses the published util files for module loading and glob matching in `util-fixture/`. The rest of the util package handles work outside this fixture, including installing npm packages. Using this subset keeps those dependencies out of the test install. The V2 plugin, its host and types still come from the registry.

The files under `util-fixture/dist/` are copied byte for byte from the [OpenCode util 2.0.26 archive](https://registry.npmjs.org/@opencode/util/-/util-2.0.26.tgz). Its integrity is `sha512-RebqfdFEEby7IFA7agajYvCpeW4VoaPkKu/ZMhBXsEYRnpz2NMyoI7zapFvvDJdYl4B0/kPnmt5vUVuqRWm0lQ==`. When updating the V2 plugin, match the util version it declares, verify the registry archive before copying the files, and check the imports for new dependencies. Use the full registry package again once its dependency tree passes the audit.

The suite exercises the public util matching APIs and rimraf's resolved CommonJS glob API with glob 15.0.20 and minimatch 11.0.31. See [build dependency checks](../../../docs/internal/build-dependencies.md#check-npm-dependencies).

On macOS and Linux, the suite proves real command execution, blocking, process-tree cleanup, and unload. On Windows, the released loader registers V2 callbacks, setup warns, matching callbacks refuse before session lookup or command execution, and unmatched events do not block. The actual V1 control runs on every OS. No Windows V2 launcher or startup measurement is included.

The V2 fixture uses the public loader, not a running OpenCode server. Core's extra check for a default ID/setup definition is private. Its contract is established from [the released loader](https://github.com/anomalyco/opencode/blob/5e73d5cb1f788637b1b3d5cf1298ea694cbad0c5/packages/core/src/plugin/module.ts#L77), and the loaded definition is checked before setup. No model or remote service is used.
