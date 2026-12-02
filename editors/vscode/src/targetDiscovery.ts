import * as path from "node:path";

import { ProcessResult } from "./provenance";

type TargetResult =
  | { kind: "targets"; targets: string[]; stderr: string }
  | { kind: "unavailable" | "failed"; diagnostic: string };

type StatusRunner = (binary: string, args: string[], cwd: string, signal: AbortSignal) => Promise<ProcessResult>;
type StatusRequest = Promise<TargetResult | undefined>;

interface Entry {
  cwd: string;
  controller: AbortController;
  request: StatusRequest;
  state: "pending" | TargetResult["kind"];
}

export class TargetDiscovery {
  private readonly entries = new Map<string, Entry>();
  private disposed = false;

  constructor(private readonly run: StatusRunner, private readonly timeoutMs = 30_000) {}

  get(cwd: string, binary: string): StatusRequest {
    if (this.disposed) return Promise.resolve(undefined);
    cwd = path.resolve(cwd);
    const key = this.key(cwd, binary);
    const cached = this.entries.get(key);
    if (cached) return cached.request;

    const controller = new AbortController();
    const request: StatusRequest = this.load(cwd, binary, controller).then(result => {
      const current = this.entries.get(key);
      if (!current || current.request !== request) return undefined;
      current.state = result?.kind ?? "failed";
      return result;
    });
    this.entries.set(key, { cwd, controller, request, state: "pending" });
    return request;
  }

  isCurrent(cwd: string, binary: string, request: StatusRequest): boolean {
    return this.entries.get(this.key(cwd, binary))?.request === request;
  }

  clearFailure(cwd: string, binary: string): boolean {
    const key = this.key(cwd, binary);
    const state = this.entries.get(key)?.state;
    return (state === "failed" || state === "unavailable") && this.entries.delete(key);
  }

  invalidate(cwd?: string): void {
    this.invalidateEntries(cwd, () => true);
  }

  invalidateAfterSpecChange(cwd: string): boolean {
    return this.invalidateEntries(cwd, entry => entry.state === "pending" || entry.state === "failed");
  }

  private invalidateEntries(cwd: string | undefined, matches: (entry: Entry) => boolean): boolean {
    const root = cwd === undefined ? undefined : path.resolve(cwd);
    let changed = false;
    for (const [key, entry] of this.entries) {
      if (root !== undefined && path.relative(root, entry.cwd) !== "") continue;
      if (!matches(entry)) continue;
      this.entries.delete(key);
      entry.controller.abort();
      changed = true;
    }
    return changed;
  }

  dispose(): void {
    this.disposed = true;
    this.invalidate();
  }

  private key(cwd: string, binary: string): string {
    const root = path.resolve(cwd);
    return JSON.stringify([process.platform === "win32" ? root.toLowerCase() : root, binary]);
  }

  private async load(cwd: string, binary: string, controller: AbortController): Promise<TargetResult | undefined> {
    let finish!: (result: TargetResult | undefined) => void;
    const stopped = new Promise<TargetResult | undefined>(resolve => { finish = resolve; });
    const cancel = () => finish(undefined);
    controller.signal.addEventListener("abort", cancel, { once: true });
    const deadline = setTimeout(() => {
      finish({ kind: "failed", diagnostic: "agnostic-ai status --json timed out." });
      controller.abort();
    }, this.timeoutMs);
    try {
      return await Promise.race([
        stopped,
        this.run(binary, ["status", "--json"], cwd, controller.signal).then(readTargetStatus),
      ]);
    } catch (error) {
      return { kind: "failed", diagnostic: error instanceof Error ? error.message : String(error) };
    } finally {
      clearTimeout(deadline);
      controller.signal.removeEventListener("abort", cancel);
    }
  }
}

export function readTargetStatus(result: ProcessResult): TargetResult {
  const diagnostic = result.stderr.trim();
  if (result.code === -1) return { kind: "unavailable", diagnostic };
  if (result.code !== 0) {
    return { kind: "failed", diagnostic: diagnostic || `agnostic-ai status --json exited with code ${result.code}.` };
  }
  let value: unknown;
  try {
    value = JSON.parse(result.stdout);
  } catch {
    return invalidStatus(diagnostic);
  }
  if (value && typeof value === "object" && "targets" in value) {
    const targets = value.targets;
    if (targets === null) return { kind: "targets", targets: [], stderr: result.stderr };
    if (Array.isArray(targets) && targets.every(target => typeof target === "string")) {
      return { kind: "targets", targets, stderr: result.stderr };
    }
  }
  return invalidStatus(diagnostic);
}

function invalidStatus(diagnostic: string): TargetResult {
  const message = "agnostic-ai status --json returned invalid targets.";
  return { kind: "failed", diagnostic: diagnostic ? `${message}\n${diagnostic}` : message };
}
