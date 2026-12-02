// Pure project helpers shared by every extension surface.
//
// Free of the `vscode` module so it runs under `node --test`. A project
// is a directory holding `agnostic-ai.yaml` or the legacy
// `agnostic.config.yaml`; when both exist the first wins, matching the
// CLI's own lookup order.

import * as path from "path";

export const CONFIG_FILE_NAMES = ["agnostic-ai.yaml", "agnostic.config.yaml"];

/** The per-developer file the CLI merges over the base config. */
export const LOCAL_OVERRIDE_FILE_NAME = "agnostic-ai.local.yaml";

/** The config file in dir, preferring agnostic-ai.yaml like the CLI. */
export function findConfigFile(
  dir: string,
  exists: (p: string) => boolean,
): string | undefined {
  return CONFIG_FILE_NAMES.map((n) => path.join(dir, n)).find(exists);
}

/**
 * The first workspace folder holding a config. Falls back to the first
 * folder so commands run from a clean tree still launch (the binary
 * will surface its own error).
 */
export function pickWorkspaceRoot(
  folders: string[],
  exists: (p: string) => boolean,
): string | undefined {
  const withConfig = folders.find(
    (f) => findConfigFile(f, exists) !== undefined,
  );
  return withConfig ?? folders[0];
}

/**
 * Finds the nearest directory holding an agnostic-ai config, walking up
 * from the document. Stops at the workspace folder when one is given, so
 * a document resolves inside its own folder in a multi-root workspace.
 */
export function findProjectRoot(
  documentPath: string,
  workspaceFolder: string | undefined,
  exists: (p: string) => boolean,
): string | undefined {
  let dir = path.dirname(documentPath);
  for (;;) {
    if (findConfigFile(dir, exists) !== undefined) return dir;
    if (workspaceFolder !== undefined && dir === workspaceFolder) return undefined;
    const parent = path.dirname(dir);
    if (parent === dir) return undefined;
    dir = parent;
  }
}

export function configRootForChange(
  file: string,
  workspaceRoots: string[],
  exists: (p: string) => boolean,
  sameFile: (left: string, right: string) => boolean = () => false,
  deleted = false,
): string | undefined {
  const fileName = path.basename(file);
  const lowerName = fileName.toLowerCase();
  if (lowerName !== LOCAL_OVERRIDE_FILE_NAME && !CONFIG_FILE_NAMES.includes(lowerName)) return undefined;
  const dir = path.dirname(file);
  const root = workspaceRoots.find(folder => path.relative(folder, dir) === "" || sameFile(folder, dir));
  if (!root) return undefined;
  const matches = (name: string) => {
    if (lowerName !== name) return false;
    if (fileName === name) return true;
    const canonical = path.join(root, name);
    // A deleted file no longer has an inode to compare with the canonical name.
    if (deleted) return !exists(canonical);
    return process.platform === "win32" || sameFile(file, canonical);
  };
  if (matches(LOCAL_OVERRIDE_FILE_NAME) || matches(CONFIG_FILE_NAMES[0])) return root;
  if (matches(CONFIG_FILE_NAMES[1]) && !exists(path.join(root, CONFIG_FILE_NAMES[0]))) return root;
  return undefined;
}
