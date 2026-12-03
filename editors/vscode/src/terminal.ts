export const DEFAULT_BINARY = "agnostic-ai";

export type TerminalAction = "sync" | "sync --check" | "doctor --fix" | "status";

export function terminalCommand(binary: string, action: TerminalAction, shell: string): string | undefined {
  if (binary === DEFAULT_BINARY) return `${binary} ${action}`;
  if (/[\p{Cc}\p{Zl}\p{Zp}]/u.test(binary)) return undefined;

  const shellName = shell.split(/[\\/]/).pop()?.toLowerCase().replace(/\.exe$/, "");
  switch (shellName) {
    case "powershell":
    case "pwsh":
      return `& '${binary.replace(/['\u2018-\u201B]/g, "$&$&")}' ${action}`;
    case "cmd":
      // Quoted paths can still expand environment variables in cmd.
      if (/["%!]/.test(binary)) return undefined;
      return `"${binary}" ${action}`;
    case "fish":
      return `'${binary.replace(/[\\']/g, "\\$&")}' ${action}`;
    case "ash":
    case "bash":
    case "dash":
    case "ksh":
    case "mksh":
    case "sh":
    case "zsh":
      return `'${binary.replace(/'/g, "'\\''")}' ${action}`;
    default:
      return /^[\w./-]+$/.test(binary) ? `${binary} ${action}` : undefined;
  }
}
