import os
from pathlib import Path
import pty
import re
import select
import shlex
import signal
import sys
import termios
import time


READY = Path(os.environ["PACK_TEST_READY"])
PROMPT = b"PACK_SHELL> "


def run_git():
    def interrupt(*_):
        sys.exit(130)

    signal.signal(signal.SIGINT, interrupt)
    signal.alarm(20)
    with os.fdopen(os.open("/dev/tty", os.O_RDWR), "rb") as terminal:
        fd = terminal.fileno()

        def continued(*_):
            if os.tcgetpgrp(fd) == os.getpgrp():
                os.write(fd, b"Pack foreground resumed\n")

        signal.signal(signal.SIGCONT, continued)
        os.write(fd, b"Pack credential prompt: ")
        assert terminal.readline() == b"fixture\n", "incorrect fixture credential"
        READY.write_text(str(os.getppid()))
        os.write(fd, b"Pack waiting for response\n")
        if os.environ["PACK_TEST_INTERRUPT"] == "suspend":
            deadline = time.monotonic() + 8
            while not READY.with_suffix(".read-start").exists():
                assert time.monotonic() < deadline, "background read was not released"
                time.sleep(0.01)
            assert os.tcgetpgrp(fd) != os.getpgrp(), "fixture was not running in the background"
        assert terminal.readline() == b"resumed\n", "incorrect resumed response"
        os.write(fd, b"Pack continued response received\n")
        terminal.readline()
    sys.exit(1)


def run_peer():
    interrupted = False

    def interrupt(*_):
        nonlocal interrupted
        interrupted = True

    signal.signal(signal.SIGINT, interrupt)
    signal.alarm(20)
    READY.with_suffix(".peer").touch()
    for line in sys.stdin.buffer:
        sys.stdout.buffer.write(line)
        sys.stdout.buffer.flush()
    observed = "interrupt" if interrupted else "no interrupt"
    print(f"Pack pipeline peer saw EOF ({observed})", flush=True)


def drive_shell(bash, cli):
    pid, tty = pty.fork()
    if pid == 0:
        os.environ.update(PS1=PROMPT.decode(), PROMPT_COMMAND="", TERM="dumb", LC_ALL="C")
        os.execv(bash, [bash, "--noprofile", "--norc", "-i"])

    output = bytearray()
    offset = 0

    def expect(pattern, seconds=4):
        nonlocal offset
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            match = re.search(pattern, output[offset:])
            if match:
                end = offset + match.end()
                consumed = output[offset:end]
                offset = end
                return consumed
            if select.select([tty], [], [], 0.05)[0]:
                output.extend(os.read(tty, 4096))
        raise AssertionError(f"missing terminal output: {pattern!r}")

    try:
        expect(PROMPT)
        os.write(tty, b"set -o pipefail\n")
        expect(PROMPT)
        helper = shlex.join([cli, "-test.run=^TestPacksSignalHelperProcess$"])
        peer = shlex.join([sys.executable, __file__, "peer"])
        os.write(tty, f"{helper} 2>&1 | {peer}\n".encode())
        expect(b"Pack credential prompt: ")
        os.write(tty, b"fixture\n")
        expect(b"Pack waiting for response")
        deadline = time.monotonic() + 4
        while not READY.with_suffix(".peer").exists():
            assert time.monotonic() < deadline, "pipeline peer did not start"
            time.sleep(0.01)

        mode = os.environ["PACK_TEST_INTERRUPT"]
        if mode == "suspend":
            os.write(tty, termios.tcgetattr(tty)[6][termios.VSUSP])
            expect(b"Stopped")
            expect(PROMPT)
            os.write(tty, b"bg %1\n")
            expect(PROMPT)
            os.write(tty, b"jobs %1\n")
            expect(rb"\[1\][+-]? +Running +")
            expect(PROMPT)
            READY.with_suffix(".read-start").touch()
            deadline = time.monotonic() + 4
            while True:
                os.write(tty, b"jobs -s %1\n")
                result = expect(PROMPT)
                if re.search(rb"\[1\][+-]? +Stopped(?: +|\r?\n)", result):
                    break
                assert time.monotonic() < deadline, "background Git did not stop reading the tty"
                time.sleep(0.01)
            os.write(tty, b"fg %1\n")
            expect(b"Pack foreground resumed")
            os.write(tty, b"resumed\n")
            expect(b"Pack continued response received")

        if mode == "direct":
            os.kill(int(READY.read_text()), signal.SIGTERM)
            expect(rb"Pack pipeline peer saw EOF \(no interrupt\)")
        else:
            os.write(tty, termios.tcgetattr(tty)[6][termios.VINTR])
            expect(rb"Pack pipeline peer saw EOF \(interrupt\)")
        expect(PROMPT)
        os.write(tty, b"printf 'pack-exit=%s\\n' \"$?\"\n")
        expect(b"pack-exit=1\r?\n")
        assert b"context canceled" in output, "CLI did not report cancellation"
        assert b"unexpected fallback clone" not in output, "cancelled fetch started a clone"
        assert b"--latest" not in output, "CLI reported a fetch failure instead of cancellation"
    finally:
        os.close(tty)
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        os.waitpid(pid, 0)
        sys.stdout.buffer.write(output)


if sys.argv[1] == "drive":
    drive_shell(*sys.argv[2:])
elif sys.argv[1] == "git":
    run_git()
elif sys.argv[1] == "peer":
    run_peer()
