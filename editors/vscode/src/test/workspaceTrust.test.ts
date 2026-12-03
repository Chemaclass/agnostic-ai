import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { describe, it } from "node:test";

describe("workspace trust", () => {
  it("stays off in an untrusted workspace so no background check runs the CLI", () => {
    const manifest = createRequire(__filename)("../../package.json");
    const support = manifest.capabilities?.untrustedWorkspaces;
    assert.equal(support?.supported, false);
    assert.ok(support.description.length > 0);
  });
});
