import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { terminalCommand } from "../terminal";

describe("terminal command line", () => {
  it("keeps the PATH default command bare", () => {
    for (const shell of ["/bin/bash", "pwsh.exe", "cmd.exe", ""]) {
      assert.equal(terminalCommand("agnostic-ai", "sync", shell), "agnostic-ai sync");
    }
  });

  it("quotes spaces and apostrophes in a POSIX shell", () => {
    assert.equal(terminalCommand("/tmp/a b/agnostic-ai", "sync", "/bin/bash"), "'/tmp/a b/agnostic-ai' sync");
    assert.equal(
      terminalCommand("/tmp/O'Neil/agnostic-ai", "sync --check", "/bin/zsh"),
      String.raw`'/tmp/O'\''Neil/agnostic-ai' sync --check`,
    );
  });

  it("calls a literal path in PowerShell", () => {
    assert.equal(terminalCommand("/tmp/a b/agnostic-ai", "sync", "/usr/bin/pwsh"), "& '/tmp/a b/agnostic-ai' sync");
    assert.equal(
      terminalCommand(String.raw`C:\Program Files\O'Neil\agnostic-ai.exe`, "doctor --fix", String.raw`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`),
      String.raw`& 'C:\Program Files\O''Neil\agnostic-ai.exe' doctor --fix`,
    );
    assert.equal(terminalCommand("/tmp/O’Neil/agnostic-ai", "status", "pwsh"), "& '/tmp/O’’Neil/agnostic-ai' status");
  });

  it("quotes a Windows path with spaces and an apostrophe in Command Prompt", () => {
    assert.equal(
      terminalCommand(String.raw`C:\Program Files\O'Neil\agnostic-ai.exe`, "status", String.raw`C:\Windows\System32\CMD.EXE`),
      String.raw`"C:\Program Files\O'Neil\agnostic-ai.exe" status`,
    );
  });

  it("uses fish's single-quoted escapes", () => {
    assert.equal(
      terminalCommand(String.raw`/tmp/O'Neil\Tools/agnostic-ai`, "sync", "/usr/bin/fish"),
      String.raw`'/tmp/O\'Neil\\Tools/agnostic-ai' sync`,
    );
  });

  it("keeps a plain path usable in other terminal profiles", () => {
    assert.equal(terminalCommand("/opt/bin/agnostic-ai", "status", "/bin/other"), "/opt/bin/agnostic-ai status");
    assert.equal(terminalCommand("/tmp/a b/agnostic-ai", "sync", "/bin/other"), undefined);
  });
});
