// Tests for the pure project helpers every extension surface shares:
// which config file names count and where the project root is.

import assert from "node:assert/strict";
import * as fs from "node:fs";
import * as path from "node:path";
import { describe, it } from "node:test";

import {
  CONFIG_FILE_NAMES,
  configRootForChange,
  findConfigFile,
  findProjectRoot,
  pickWorkspaceRoot,
} from "../project";

const root = path.join(path.sep, "work", "my project");

describe("CONFIG_FILE_NAMES", () => {
  it("lists the current name before the legacy one, like the CLI", () => {
    assert.deepEqual(CONFIG_FILE_NAMES, [
      "agnostic-ai.yaml",
      "agnostic.config.yaml",
    ]);
  });
});

describe("package.json", () => {
  const manifest = JSON.parse(
    fs.readFileSync(path.join(__dirname, "..", "..", "package.json"), "utf8"),
  );

  it("activates on every config file name", () => {
    assert.deepEqual(
      manifest.activationEvents,
      CONFIG_FILE_NAMES.map((n) => `workspaceContains:${n}`),
    );
  });

  it("validates every config file name against the schema", () => {
    assert.deepEqual(manifest.contributes.yamlValidation[0].fileMatch, [
      ...CONFIG_FILE_NAMES,
    ]);
  });
});

describe("findConfigFile", () => {
  it("finds agnostic-ai.yaml", () => {
    const cfg = path.join(root, "agnostic-ai.yaml");
    assert.equal(findConfigFile(root, (p) => p === cfg), cfg);
  });

  it("finds the legacy agnostic.config.yaml", () => {
    const cfg = path.join(root, "agnostic.config.yaml");
    assert.equal(findConfigFile(root, (p) => p === cfg), cfg);
  });

  it("prefers agnostic-ai.yaml when both exist", () => {
    assert.equal(
      findConfigFile(root, () => true),
      path.join(root, "agnostic-ai.yaml"),
    );
  });

  it("returns undefined without a config", () => {
    assert.equal(findConfigFile(root, () => false), undefined);
  });
});

describe("pickWorkspaceRoot", () => {
  const first = path.join(path.sep, "work", "first");
  const second = path.join(path.sep, "work", "second");

  it("picks the folder holding agnostic-ai.yaml", () => {
    const exists = (p: string): boolean =>
      p === path.join(second, "agnostic-ai.yaml");
    assert.equal(pickWorkspaceRoot([first, second], exists), second);
  });

  it("picks the folder holding the legacy config", () => {
    const exists = (p: string): boolean =>
      p === path.join(second, "agnostic.config.yaml");
    assert.equal(pickWorkspaceRoot([first, second], exists), second);
  });

  it("falls back to the first folder without a config", () => {
    assert.equal(pickWorkspaceRoot([first, second], () => false), first);
  });

  it("returns undefined without folders", () => {
    assert.equal(pickWorkspaceRoot([], () => true), undefined);
  });
});

describe("configRootForChange", () => {
  const roots = [root, path.join(path.sep, "work", "second project")];
  const exists = (p: string): boolean => p === path.join(root, "agnostic-ai.yaml");

  it("finds the workspace root for the primary, active legacy, or local config", () => {
    assert.equal(configRootForChange(path.join(root, "agnostic-ai.yaml"), roots, exists), root);
    assert.equal(configRootForChange(path.join(roots[1], "agnostic.config.yaml"), roots, exists), roots[1]);
    assert.equal(configRootForChange(path.join(root, "agnostic-ai.local.yaml"), roots, exists), root);
  });

  it("recognizes differently cased config saves only when they identify the active file", () => {
    const primary = path.join(root, "agnostic-ai.yaml");
    const differentlyCased = path.join(root, "Agnostic-AI.yaml");
    const sameFile = (file: string, candidate: string) => file === differentlyCased && candidate === primary;
    assert.equal(configRootForChange(differentlyCased, roots, exists, sameFile), root);
    if (process.platform !== "win32") {
      assert.equal(configRootForChange(differentlyCased, roots, exists, () => false), undefined);
    }
  });

  it("recognizes a deleted case variant when its canonical name is gone", () => {
    const missing = () => false;
    for (const name of ["Agnostic-AI.yaml", "Agnostic-AI.Local.yaml"]) {
      assert.equal(configRootForChange(path.join(root, name), roots, missing, missing, true), root);
    }
  });

  it("ignores a case-variant deletion when the canonical config still exists or is shadowed", () => {
    const missing = () => false;
    assert.equal(configRootForChange(path.join(root, "Agnostic-AI.yaml"), roots, exists, missing, true), undefined);
    assert.equal(configRootForChange(path.join(root, "Agnostic.Config.yaml"), roots, exists, missing, true), undefined);
    const outside = path.join(path.sep, "work", "outside", "Agnostic-AI.Local.yaml");
    assert.equal(configRootForChange(outside, roots, missing, missing, true), undefined);
  });

  it("ignores shadowed legacy files, ordinary saves, and configs outside the workspace roots", () => {
    for (const file of [
      path.join(root, "agnostic.config.yaml"),
      path.join(root, "notes.md"),
      path.join(root, "child", "agnostic-ai.yaml"),
      path.join(path.sep, "work", "outside", "agnostic-ai.local.yaml"),
    ]) {
      assert.equal(configRootForChange(file, roots, exists), undefined, file);
    }
  });
});

describe("findProjectRoot", () => {
  const second = path.join(path.sep, "work", "second folder");
  const configs = new Set([
    path.join(root, "agnostic-ai.yaml"),
    path.join(second, "agnostic.config.yaml"),
  ]);
  const exists = (p: string): boolean => configs.has(p);

  it("finds the config in the document's workspace folder", () => {
    const doc = path.join(root, ".claude", "rules", "tabs.md");
    assert.equal(findProjectRoot(doc, root, exists), root);
  });

  it("uses the second workspace folder for a document inside it", () => {
    const doc = path.join(second, "AGENTS.md");
    assert.equal(findProjectRoot(doc, second, exists), second);
  });

  it("finds a nested project below the workspace folder", () => {
    const nested = path.join(root, "packages", "app");
    const nestedExists = (p: string): boolean =>
      p === path.join(nested, "agnostic-ai.yaml");
    const doc = path.join(nested, "AGENTS.md");
    assert.equal(findProjectRoot(doc, root, nestedExists), nested);
  });

  it("does not climb above the workspace folder", () => {
    const folder = path.join(root, "sub");
    const doc = path.join(folder, "AGENTS.md");
    assert.equal(findProjectRoot(doc, folder, exists), undefined);
  });

  it("climbs to the filesystem root without a workspace folder", () => {
    const doc = path.join(root, "deep", "AGENTS.md");
    assert.equal(findProjectRoot(doc, undefined, exists), root);
  });
});
