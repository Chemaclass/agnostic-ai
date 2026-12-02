import assert from "node:assert/strict";
import * as path from "node:path";
import { describe, it } from "node:test";

import { ProcessResult } from "../provenance";
import { readTargetStatus, TargetDiscovery } from "../targetDiscovery";

const root = path.resolve(path.sep, "work", "first project");
const second = path.resolve(path.sep, "work", "second project");
const binary = "agnostic-ai";

function status(targets: string[]): ProcessResult {
  return { code: 0, stdout: JSON.stringify({ targets }), stderr: "" };
}

function fixture() {
  const calls: {
    binary: string;
    args: string[];
    cwd: string;
    signal: AbortSignal;
    resolve(result: ProcessResult): void;
  }[] = [];
  const targets = new TargetDiscovery((binary, args, cwd, signal) =>
    new Promise(resolve => calls.push({ binary, args, cwd, signal, resolve })));
  return { targets, calls };
}

describe("CLI render target discovery", () => {
  it("shares one lazy status call per normalized root and binary", async t => {
    const { targets, calls } = fixture();
    t.after(() => targets.dispose());
    assert.equal(calls.length, 0);
    const lenses = targets.get(root, binary);
    const picker = targets.get(root + path.sep, binary);
    assert.equal(picker, lenses);
    const otherProject = targets.get(second, binary);
    const otherBinary = targets.get(root, "/different/agnostic-ai");
    assert.deepEqual(calls.map(call => [call.binary, call.args, call.cwd]), [
      [binary, ["status", "--json"], root],
      [binary, ["status", "--json"], second],
      ["/different/agnostic-ai", ["status", "--json"], root],
    ]);
    calls[0].resolve(status(["cursor", "claude"]));
    calls[1].resolve(status(["codex"]));
    calls[2].resolve(status([]));
    assert.deepEqual(await lenses, { kind: "targets", targets: ["cursor", "claude"], stderr: "" });
    assert.deepEqual(await otherProject, { kind: "targets", targets: ["codex"], stderr: "" });
    assert.deepEqual(await otherBinary, { kind: "targets", targets: [], stderr: "" });
    assert.equal(targets.get(root, binary), lenses);
    assert.equal(calls.length, 3);
  });

  it("discards an old completion after the config changes", async t => {
    const { targets, calls } = fixture();
    t.after(() => targets.dispose());
    const previous = targets.get(root, binary);
    const independent = targets.get(second, binary);
    targets.invalidate(root);
    assert.equal(calls[0].signal.aborted, true);
    assert.equal(calls[1].signal.aborted, false);
    assert.equal(targets.get(second, binary), independent);
    assert.equal(targets.isCurrent(root, binary, previous), false);
    const current = targets.get(root, binary);
    assert.equal(calls.length, 3);
    calls[2].resolve(status(["codex", "claude"]));
    calls[1].resolve(status(["cursor"]));
    calls[0].resolve(status(["stale"]));
    assert.equal(await previous, undefined);
    assert.equal(targets.isCurrent(root, binary, current), true);
    assert.deepEqual(await current, { kind: "targets", targets: ["codex", "claude"], stderr: "" });
    assert.equal(targets.get(root, binary), current);
  });

  it("caches a failure and retries only after invalidation", async t => {
    const { targets, calls } = fixture();
    t.after(() => targets.dispose());
    const failed = targets.get(root, binary);
    calls[0].resolve({ code: -1, stdout: "", stderr: "spawn agnostic-ai ENOENT" });
    assert.deepEqual(await failed, { kind: "unavailable", diagnostic: "spawn agnostic-ai ENOENT" });
    assert.equal(targets.get(root, binary), failed);
    assert.equal(calls.length, 1);
    targets.invalidate();
    const replacement = targets.get(root, binary);
    calls[1].resolve(status(["claude"]));
    assert.equal((await replacement)?.kind, "targets");
  });

  it("lets a manual retry replace a cached failure and share the new request", async t => {
    const { targets, calls } = fixture();
    t.after(() => targets.dispose());
    const failed = targets.get(root, binary);
    assert.equal(targets.clearFailure(root, binary), false);
    calls[0].resolve({ code: 1, stdout: "", stderr: "malformed spec" });
    assert.equal((await failed)?.kind, "failed");
    assert.equal(targets.get(root, binary), failed);
    assert.equal(targets.clearFailure(root, binary), true);
    const retry = targets.get(root, binary);
    const lenses = targets.get(root, binary);
    assert.equal(retry, lenses);
    calls[1].resolve(status(["claude"]));
    assert.deepEqual(await retry, { kind: "targets", targets: ["claude"], stderr: "" });
    assert.equal(targets.clearFailure(root, binary), false);
    assert.equal(calls.length, 2);
  });

  it("retries failed discovery after a source edit and keeps an ongoing successful lookup", async t => {
    const { targets, calls } = fixture();
    t.after(() => targets.dispose());
    const failed = targets.get(root, binary);
    const pending = targets.get(root, "pending CLI");
    const success = targets.get(root, "working CLI");
    const unavailable = targets.get(root, "missing CLI");
    const otherProject = targets.get(second, binary);
    calls[0].resolve({ code: 1, stdout: "", stderr: "malformed sibling spec" });
    calls[2].resolve(status(["claude"]));
    calls[3].resolve({ code: -1, stdout: "", stderr: "ENOENT" });
    calls[4].resolve({ code: 1, stdout: "", stderr: "malformed sibling spec" });
    await Promise.all([failed, success, unavailable, otherProject]);

    assert.equal(targets.invalidateAfterSpecChange(root), true);
    assert.equal(calls[1].signal.aborted, false);
    calls[1].resolve(status(["claude"]));
    assert.deepEqual(await pending, { kind: "targets", targets: ["claude"], stderr: "" });
    assert.equal(targets.invalidateAfterSpecChange(root), false);
    assert.equal(targets.get(root, "working CLI"), success);
    assert.equal(targets.get(root, "missing CLI"), unavailable);
    assert.equal(targets.get(second, binary), otherProject);
    assert.equal(calls.length, 5);

    const retry = targets.get(root, binary);
    assert.equal(targets.get(root, binary), retry);
    calls[5].resolve(status(["codex"]));
    assert.deepEqual(await retry, { kind: "targets", targets: ["codex"], stderr: "" });
  });

  it("retries a lookup that failed while a source edit was pending", async t => {
    const { targets, calls } = fixture();
    t.after(() => targets.dispose());
    const picker = targets.get(root, binary);
    targets.invalidateAfterSpecChange(root);
    calls[0].resolve({ code: 1, stdout: "", stderr: "malformed spec" });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(calls.length, 2);
    calls[1].resolve(status(["codex"]));
    assert.deepEqual(await picker, { kind: "targets", targets: ["codex"], stderr: "" });
    assert.equal(targets.get(root, binary), picker);
  });

  it("cancels work on dispose and never returns its result", async () => {
    const { targets, calls } = fixture();
    const pending = targets.get(root, binary);
    targets.dispose();
    assert.equal(calls[0].signal.aborted, true);
    calls[0].resolve(status(["stale"]));
    assert.equal(await pending, undefined);
    assert.equal(await targets.get(root, binary), undefined);
    assert.equal(calls.length, 1);
  });

  it("times out even if the runner has not finished shutting down", { timeout: 1000 }, async t => {
    const targets = new TargetDiscovery((_binary, _args, _cwd, signal) => {
      const never = new Promise<ProcessResult>(() => {});
      t.after(() => assert.equal(signal.aborted, true));
      return never;
    }, 10);
    t.after(() => targets.dispose());
    const pending = targets.get(root, binary);
    assert.deepEqual(await pending, { kind: "failed", diagnostic: "agnostic-ai status --json timed out." });
    assert.equal(targets.get(root, binary), pending);
  });
});

describe("status --json target results", () => {
  it("keeps the CLI target order and separate warnings", () => {
    assert.deepEqual(readTargetStatus({ ...status(["codex", "claude"]), stderr: "legacy config filename\n" }),
      { kind: "targets", targets: ["codex", "claude"], stderr: "legacy config filename\n" });
    assert.deepEqual(readTargetStatus({ code: 0, stdout: '{"targets":null}', stderr: "" }),
      { kind: "targets", targets: [], stderr: "" });
  });

  it("keeps CLI diagnostics for an invalid or missing config", () => {
    for (const diagnostic of ["[AAI-003] no config", "[AAI-004] malformed configuration"]) {
      assert.deepEqual(readTargetStatus({ code: 1, stdout: '{"targets":["stale"]}', stderr: diagnostic }),
        { kind: "failed", diagnostic });
    }
  });

  it("rejects invalid or incomplete status output", () => {
    for (const stdout of ["garbled", "{}", "null", '{"targets":[null]}', '{"targets":"claude"}']) {
      const result = readTargetStatus({ code: 0, stdout, stderr: "" });
      assert.equal(result.kind, "failed");
      if (result.kind === "failed") assert.match(result.diagnostic, /status --json.*invalid/i);
    }
  });
});
