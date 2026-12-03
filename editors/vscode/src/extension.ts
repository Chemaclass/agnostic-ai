import * as fs from "fs";
import * as path from "path";
import * as vscode from "vscode";

import { updateDriftStatus } from "./drift";
import { DriftChecks } from "./driftChecks";
import { execCommand } from "./process";
import { createDiagnosticSession, diagnosticFailure } from "./diagnosticClient";
import { SourceDiagnostics } from "./sourceDiagnostics";
import { TargetDiscovery } from "./targetDiscovery";
import { DEFAULT_BINARY, TerminalAction, terminalCommand } from "./terminal";

import {
  NavigationPlan,
  WhyOutputError,
  describeWhyFailure,
  parseWhyOutput,
  planNavigation,
  whyArgs,
} from "./provenance";
import {
  CONFIG_FILE_NAMES,
  LOCAL_OVERRIDE_FILE_NAME,
  configRootForChange,
  findConfigFile,
  findProjectRoot,
  pickWorkspaceRoot,
} from "./project";

let statusBar: vscode.StatusBarItem | undefined;
let driftChecks: DriftChecks | undefined;
let sourceDiagnostics: SourceDiagnostics | undefined;
let targetDiscovery: TargetDiscovery | undefined;

export function activate(context: vscode.ExtensionContext): void {
  const out = vscode.window.createOutputChannel("agnostic-ai");
  const discovery = new TargetDiscovery((cli, args, cwd, signal) =>
    execCommand(cli, args, cwd, signal, "Status command"),
  );
  targetDiscovery = discovery;
  const provider = new RenderCodeLensProvider(discovery);

  context.subscriptions.push(
    vscode.commands.registerCommand("agnostic-ai.sync", () =>
      runInTerminal("sync"),
    ),
    vscode.commands.registerCommand("agnostic-ai.syncCheck", () =>
      runInTerminal("sync --check"),
    ),
    vscode.commands.registerCommand("agnostic-ai.doctorFix", () =>
      runInTerminal("doctor --fix"),
    ),
    vscode.commands.registerCommand("agnostic-ai.status", () =>
      runInTerminal("status"),
    ),
    vscode.commands.registerCommand(
      "agnostic-ai.renderCurrent",
      async (target?: string, specPath?: string) =>
        renderCurrent(out, discovery, () => provider.refresh(), target, specPath),
    ),
    vscode.commands.registerCommand(
      "agnostic-ai.openSource",
      (uri?: vscode.Uri) => openCanonicalSource(uri),
    ),
  );

  const configNames = [...CONFIG_FILE_NAMES, LOCAL_OVERRIDE_FILE_NAME];
  const configFiles = vscode.workspace.createFileSystemWatcher(`**/{${configNames.join(",")}}`);
  context.subscriptions.push(configFiles, discovery);
  initRenderCodeLens(context, discovery, provider);
  initStatusBar(context);
  initSourceDiagnostics(context, out, configFiles);
}

export async function deactivate(): Promise<void> {
  driftChecks?.dispose();
  driftChecks = undefined;
  statusBar?.dispose();
  targetDiscovery?.dispose();
  targetDiscovery = undefined;
  await sourceDiagnostics?.dispose();
  sourceDiagnostics = undefined;
}

function initSourceDiagnostics(
  context: vscode.ExtensionContext,
  output: vscode.OutputChannel,
  configFiles: vscode.FileSystemWatcher,
): void {
  const report = (current: { binary: string; cwd: string }, error: unknown) => {
    const message = diagnosticFailure(current, error);
    output.appendLine(message);
    void vscode.window.showErrorMessage(message);
  };
  const diagnostics = new SourceDiagnostics({
    create: current => createDiagnosticSession(current, output, error => report(current, error)),
    failure: report,
  });
  sourceDiagnostics = diagnostics;
  const refresh = () => {
    const cwd = projectRoot();
    void diagnostics.update(cwd && findConfigFile(cwd, fs.existsSync) ? { cwd, binary: binary() } : undefined);
  };
  context.subscriptions.push(
    new vscode.Disposable(() => { void diagnostics.dispose(); }),
    configFiles.onDidCreate(refresh),
    configFiles.onDidDelete(refresh),
    vscode.workspace.onDidChangeWorkspaceFolders(refresh),
    vscode.workspace.onDidChangeConfiguration(event => {
      if (event.affectsConfiguration("agnostic-ai.binaryPath")) refresh();
    }),
  );
  refresh();
}

// ---------------------------------------------------------------------------
// Process helpers
// ---------------------------------------------------------------------------

function binary(): string {
  return (
    vscode.workspace
      .getConfiguration("agnostic-ai")
      .get<string>("binaryPath") || DEFAULT_BINARY
  );
}

function projectRoot(): string | undefined {
  const folders = vscode.workspace.workspaceFolders ?? [];
  return pickWorkspaceRoot(
    folders.map((f) => f.uri.fsPath),
    fs.existsSync,
  );
}

function runInTerminal(action: TerminalAction): void {
  const cwd = projectRoot();
  if (!cwd) {
    vscode.window.showErrorMessage(
      "agnostic-ai: open a workspace folder first.",
    );
    return;
  }
  const command = terminalCommand(binary(), action, vscode.env.shell);
  if (command === undefined) {
    void vscode.window.showErrorMessage(
      "agnostic-ai: cannot quote the configured binary path for this terminal profile.",
    );
    return;
  }
  const term = vscode.window.createTerminal({
    name: "agnostic-ai",
    cwd,
  });
  term.sendText(command, true);
  term.show();
}

// ---------------------------------------------------------------------------
// Render current spec
// ---------------------------------------------------------------------------

async function renderCurrent(
  out: vscode.OutputChannel,
  discovery: TargetDiscovery,
  refreshLenses: () => void,
  target?: string,
  specPath?: string,
): Promise<void> {
  const cwd = projectRoot();
  if (!cwd) return;
  let active = specPath;
  if (!active) {
    const editor = vscode.window.activeTextEditor;
    if (!editor) {
      vscode.window.showErrorMessage(
        "agnostic-ai: open a spec file before rendering.",
      );
      return;
    }
    active = editor.document.uri.fsPath;
  }
  const rel = path.relative(cwd, active);
  const cli = binary();
  const targets = await resolveTargets(out, discovery, refreshLenses, cwd, cli, target);
  if (!targets || !currentRenderContext(cwd, cli)) return;
  out.show(true);
  out.appendLine(`# render ${rel} → ${targets.join(", ")}`);
  const res = await execCommand(cli, ["render", rel, "--target", targets.join(",")], cwd);
  if (res.code === -1) {
    showBinaryMissingError(cli);
    return;
  }
  if (res.stdout) out.appendLine(res.stdout.replace(/\n$/, ""));
  if (res.stderr) out.appendLine(res.stderr.replace(/\n$/, ""));
}

async function resolveTargets(
  out: vscode.OutputChannel,
  discovery: TargetDiscovery,
  refreshLenses: () => void,
  cwd: string,
  cli: string,
  preselected?: string,
): Promise<string[] | undefined> {
  if (preselected) return [preselected];
  if (!vscode.workspace.isTrusted) {
    void vscode.window.showErrorMessage("agnostic-ai: trust this workspace to load render targets.");
    return undefined;
  }
  if (!findConfigFile(cwd, fs.existsSync)) {
    void vscode.window.showErrorMessage("agnostic-ai: no agnostic-ai.yaml or agnostic.config.yaml found in this workspace folder.");
    return undefined;
  }
  const retrying = discovery.clearFailure(cwd, cli);
  const request = discovery.get(cwd, cli);
  const isCurrent = () => currentRenderContext(cwd, cli) && discovery.isCurrent(cwd, cli, request);
  const result = await request;
  if (!result || !isCurrent()) return undefined;
  if (result.kind !== "targets") {
    if (result.diagnostic) out.appendLine(result.diagnostic);
    if (result.kind === "unavailable") showBinaryMissingError(cli);
    else void vscode.window.showErrorMessage(result.diagnostic);
    return undefined;
  }
  if (retrying) refreshLenses();
  if (result.stderr) out.appendLine(result.stderr.trimEnd());
  if (result.targets.length === 0) {
    void vscode.window.showErrorMessage("agnostic-ai: this project configures no render targets.");
    return undefined;
  }
  const pick = await vscode.window.showQuickPick(result.targets, {
    placeHolder: "Pick target(s) to render",
    canPickMany: true,
  });
  return pick?.length && isCurrent() ? pick : undefined;
}

function currentRenderContext(cwd: string, cli: string): boolean {
  return projectRoot() === cwd && binary() === cli;
}

// ---------------------------------------------------------------------------
// Open canonical source
// ---------------------------------------------------------------------------

// openCanonicalSource resolves the project that owns the document (the
// nearest agnostic-ai config inside the document's own workspace folder),
// asks the CLI for provenance, and opens the source spec. It never runs
// sync and never opens a path the CLI did not report.
async function openCanonicalSource(uri?: vscode.Uri): Promise<void> {
  const target = uri ?? vscode.window.activeTextEditor?.document.uri;
  if (!target || target.scheme !== "file") {
    vscode.window.showErrorMessage(
      "agnostic-ai: open a generated file on disk first.",
    );
    return;
  }
  const folder = vscode.workspace.getWorkspaceFolder(target)?.uri.fsPath;
  const root = findProjectRoot(target.fsPath, folder, fs.existsSync);
  if (!root) {
    vscode.window.showErrorMessage(
      "agnostic-ai: no agnostic-ai.yaml or agnostic.config.yaml found above this file.",
    );
    return;
  }
  // `why` follows symlinks in the file argument but not in its working
  // directory, so hand it canonical paths on both sides.
  let realRoot: string;
  let realDoc: string;
  try {
    realRoot = fs.realpathSync.native(root);
    realDoc = fs.realpathSync.native(target.fsPath);
  } catch {
    vscode.window.showErrorMessage(
      "agnostic-ai: this file is not on disk. Save it first.",
    );
    return;
  }
  const cli = binary();
  const res = await execCommand(cli, whyArgs(realRoot, realDoc), realRoot);
  if (res.code === -1) {
    showBinaryMissingError(cli);
    return;
  }
  if (res.code !== 0) {
    vscode.window.showErrorMessage(`agnostic-ai: ${describeWhyFailure(res)}`);
    return;
  }
  let plan: NavigationPlan;
  try {
    plan = planNavigation(parseWhyOutput(res.stdout), root, isFile);
  } catch (err) {
    if (!(err instanceof WhyOutputError)) throw err;
    vscode.window.showErrorMessage(
      `agnostic-ai: unsupported \`why\` output (${err.message}). Upgrade the CLI.`,
    );
    return;
  }
  if (plan.kind === "error") {
    vscode.window.showErrorMessage(`agnostic-ai: ${plan.message}`);
    return;
  }
  if (plan.missing) {
    vscode.window.showWarningMessage(
      `agnostic-ai: skipped missing source(s): ${plan.missing.join(", ")}.`,
    );
  }
  let chosen = plan.kind === "open" ? plan.path : undefined;
  if (plan.kind === "pick") {
    const pick = await vscode.window.showQuickPick(plan.items, {
      placeHolder: "Pick the source spec to open",
      matchOnDescription: true,
    });
    chosen = pick?.path;
  }
  if (chosen) await vscode.window.showTextDocument(vscode.Uri.file(chosen));
}

function isFile(p: string): boolean {
  try {
    return fs.statSync(p).isFile();
  } catch {
    return false;
  }
}

// ---------------------------------------------------------------------------
// Codelens
// ---------------------------------------------------------------------------

function initRenderCodeLens(
  context: vscode.ExtensionContext,
  discovery: TargetDiscovery,
  provider: RenderCodeLensProvider,
): void {
  const sourceFiles = vscode.workspace.createFileSystemWatcher("**/*.{md,yaml}");
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;
  const scheduleRefresh = () => {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => provider.refresh(), 50);
  };
  const refreshConfig = (uri: vscode.Uri, deleted = false): boolean => {
    if (uri.scheme !== "file") return false;
    const roots = (vscode.workspace.workspaceFolders ?? []).map(folder => folder.uri.fsPath);
    const root = configRootForChange(uri.fsPath, roots, fs.existsSync, isSameFile, deleted);
    if (!root) return false;
    discovery.invalidate(root);
    scheduleRefresh();
    return true;
  };
  const refreshProject = (uri: vscode.Uri, deleted = false) => {
    if (refreshConfig(uri, deleted) || uri.scheme !== "file") return;
    const ext = path.extname(uri.fsPath);
    if (ext !== ".md" && ext !== ".yaml") return;
    const cwd = vscode.workspace.getWorkspaceFolder(uri)?.uri.fsPath;
    if (cwd && discovery.invalidateAfterSpecChange(cwd) && projectRoot() === cwd) scheduleRefresh();
  };
  context.subscriptions.push(
    provider,
    sourceFiles,
    new vscode.Disposable(() => clearTimeout(refreshTimer)),
    vscode.languages.registerCodeLensProvider(
      [
        { language: "markdown", scheme: "file" },
        { language: "yaml", scheme: "file" },
      ],
      provider,
    ),
    sourceFiles.onDidCreate(refreshProject),
    sourceFiles.onDidChange(refreshProject),
    sourceFiles.onDidDelete(uri => refreshProject(uri, true)),
    vscode.workspace.onDidSaveTextDocument(document => refreshProject(document.uri)),
    vscode.workspace.onDidChangeWorkspaceFolders(() => {
      discovery.invalidate();
      provider.refresh();
    }),
    vscode.workspace.onDidGrantWorkspaceTrust(() => provider.refresh()),
    vscode.workspace.onDidChangeConfiguration(event => {
      if (event.affectsConfiguration("agnostic-ai.binaryPath")) discovery.invalidate();
      if (event.affectsConfiguration("agnostic-ai")) provider.refresh();
    }),
  );
}

function isSameFile(left: string, right: string): boolean {
  try {
    const a = fs.statSync(left, { bigint: true });
    const b = fs.statSync(right, { bigint: true });
    return a.dev === b.dev && a.ino === b.ino;
  } catch {
    return false;
  }
}

class RenderCodeLensProvider implements vscode.CodeLensProvider {
  private readonly emitter = new vscode.EventEmitter<void>();
  readonly onDidChangeCodeLenses = this.emitter.event;

  constructor(private readonly discovery: TargetDiscovery) {}

  dispose(): void { this.emitter.dispose(); }

  refresh(): void {
    this.emitter.fire();
  }

  async provideCodeLenses(
    document: vscode.TextDocument,
    token: vscode.CancellationToken,
  ): Promise<vscode.CodeLens[]> {
    const enabled = vscode.workspace
      .getConfiguration("agnostic-ai")
      .get<boolean>("codeLens.enabled", true);
    if (!enabled || !vscode.workspace.isTrusted || token.isCancellationRequested) return [];
    const cwd = projectRoot();
    if (!cwd) return [];
    const docPath = document.uri.fsPath;
    if (!isInsideSpecSources(cwd, docPath) || !findConfigFile(cwd, fs.existsSync)) return [];
    const cli = binary();
    const request = this.discovery.get(cwd, cli);
    const result = await request;
    if (result?.kind !== "targets" || token.isCancellationRequested
      || !currentRenderContext(cwd, cli) || !this.discovery.isCurrent(cwd, cli, request)) return [];
    const range = new vscode.Range(0, 0, 0, 0);
    return result.targets.map(
      (t) =>
        new vscode.CodeLens(range, {
          title: `Render to ${t}`,
          command: "agnostic-ai.renderCurrent",
          arguments: [t, docPath],
        }),
    );
  }
}

function isInsideSpecSources(root: string, file: string): boolean {
  const rel = path.relative(root, file);
  if (rel.startsWith("..") || path.isAbsolute(rel)) return false;
  // Match either the default `.agnostic-ai/<kind>/...` layout or the
  // top-level `<kind>/...` layout the legacy `init .` produces.
  const segs = rel.split(path.sep);
  const kinds = ["agents", "skills", "rules", "hooks", "mcps"];
  if (segs.length >= 2 && kinds.includes(segs[0])) return true;
  if (segs.length >= 3 && segs[0].startsWith(".") && kinds.includes(segs[1]))
    return true;
  return false;
}

// ---------------------------------------------------------------------------
// Status bar drift indicator
// ---------------------------------------------------------------------------

function initStatusBar(context: vscode.ExtensionContext): void {
  statusBar = vscode.window.createStatusBarItem(
    vscode.StatusBarAlignment.Right,
    100,
  );
  statusBar.command = "agnostic-ai.syncCheck";
  statusBar.tooltip = "Checking generated files with agnostic-ai sync --check.";
  context.subscriptions.push(statusBar);
  const seconds =
    vscode.workspace
      .getConfiguration("agnostic-ai")
      .get<number>("driftPollSeconds") || 30;
  const checks = new DriftChecks({
    context: () => {
      const cwd = projectRoot();
      return cwd ? { cwd, binary: binary() } : undefined;
    },
    run: (context, signal) => execCommand(context.binary, ["sync", "--check", "--json"], context.cwd, signal),
    publish: result => { if (statusBar) updateDriftStatus(statusBar, result); },
    pollMilliseconds: Math.max(5, seconds) * 1000,
  });
  driftChecks = checks;
  checks.request();
  context.subscriptions.push(
    new vscode.Disposable(() => checks.dispose()),
    vscode.workspace.onDidSaveTextDocument(() => checks.request()),
    vscode.workspace.onDidChangeWorkspaceFolders(() => {
      checks.request();
      if (!projectRoot()) statusBar?.hide();
    }),
    vscode.workspace.onDidChangeConfiguration(event => {
      if (event.affectsConfiguration("agnostic-ai.binaryPath")) checks.request();
    }),
  );
}

function showBinaryMissingError(cli: string): void {
  if (cli !== DEFAULT_BINARY) {
    void vscode.window.showErrorMessage(
      `agnostic-ai: configured binary "${cli}" was not found. Correct agnostic-ai.binaryPath in Settings.`,
      "Open binary path setting",
    ).then(pick => {
      if (pick) void vscode.commands.executeCommand("workbench.action.openSettings", "agnostic-ai.binaryPath");
    });
    return;
  }
  vscode.window
    .showErrorMessage(
      "agnostic-ai: binary not found on PATH. Install it from the project README, then reload the window.",
      "Open install instructions",
    )
    .then((pick) => {
      if (pick) {
        vscode.env.openExternal(
          vscode.Uri.parse(
            "https://github.com/Chemaclass/agnostic-ai#install",
          ),
        );
      }
    });
}
