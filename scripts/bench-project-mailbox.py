"""Time an empty Codex mailbox hook through project paths or shell probes."""

import argparse
import json
import os
from pathlib import Path
import platform
import shutil
import statistics
import subprocess
import tempfile
import time


NPM_SOURCE = Path(__file__).resolve().parents[1] / 'npm'
HOOK = ('hook', 'mailbox', '--target', 'codex')
PAYLOAD = b'{"session_id":"3a016a87-75a7-45f1-b1f2-4c67862d6da8","hook_event_name":"UserPromptSubmit"}\n'
BINARY_NAME = 'agnostic-ai.exe' if os.name == 'nt' else 'agnostic-ai'

# Freeze the Codex UserPromptSubmit command from the builtin-mailbox golden.
MAILBOX_RESOLVE = (
    "export AGNOSTIC_AI_TARGET=codex; sh -c '"
    'd=$(pwd); until [ -x "$d/node_modules/.bin/agnostic-ai" ] || [ -f "$d/agnostic-ai.yaml" ] '
    '|| [ -f "$d/agnostic.config.yaml" ] || [ "$d" = "$(dirname "$d")" ]; do d=$(dirname "$d"); done; '
    'bin="$d/node_modules/.bin/agnostic-ai"; [ -x "$bin" ] || bin=agnostic-ai; '
    'command -v "$bin" >/dev/null || exit 0; '
)
PROJECT_HELP = (
    'AGNOSTIC_AI_NO_UPDATE_CHECK=1 "$bin" project --help >/dev/null 2>&1 || { '
    'echo "agnostic-ai: this version has no project command; upgrade to 0.83.0 or newer" >&2; exit 1; }; '
)
MAILBOX_LAUNCH = '"$bin" project -- hook mailbox --target codex'
MAILBOX_STATUS_QUO = MAILBOX_RESOLVE + PROJECT_HELP + 'exec ' + MAILBOX_LAUNCH + "'"
# Stream the real hook's stdout and stderr. An older binary can also print its parser error.
MAILBOX_PROPOSED = (
    MAILBOX_RESOLVE + 'if ' + MAILBOX_LAUNCH + '; then exit 0; else hook_status=$?; fi; '
    + PROJECT_HELP + 'exit "$hook_status"' + "'"
)


def isolated_environment(home, bin_dir):
    env = {key: value for key, value in os.environ.items()
           if not key.upper().startswith(('AGNOSTIC_AI_', 'NODE_', 'CLAUDE_', 'CODEX_', 'GIT_'))}
    for key, subdir in [('HOME', 'home'), ('USERPROFILE', 'home'), ('APPDATA', 'appdata'),
                        ('LOCALAPPDATA', 'localappdata'), ('XDG_CONFIG_HOME', 'config'),
                        ('XDG_CACHE_HOME', 'cache'), ('XDG_DATA_HOME', 'data'),
                        ('CODEX_HOME', 'codex'), ('CLAUDE_CONFIG_DIR', 'claude'),
                        ('AGNOSTIC_AI_HOME', 'agnostic')]:
        directory = home / subdir
        directory.mkdir(mode=0o700, parents=True, exist_ok=True)
        env[key] = str(directory)
    env.update(AGNOSTIC_AI_NO_UPDATE_CHECK='1', GIT_CONFIG_NOSYSTEM='1',
               GIT_CONFIG_GLOBAL=os.devnull,
               PATH=os.pathsep.join((str(bin_dir), env.get('PATH', os.defpath))))
    return env


def project(path):
    path.mkdir()
    (path / 'agnostic-ai.yaml').write_text('version: 1\ntargets: [codex]\n', encoding='utf-8')
    return path


def source_launcher(project_dir, native, node_platform, npm_source):
    modules = project_dir / 'node_modules'
    package = modules / 'agnostic-ai'
    for path in ('bin/agnostic-ai.js', 'lib/platforms.js', 'package.json'):
        dst = package / path
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(npm_source / path, dst)
    platform_name = '@agnostic-ai/' + node_platform
    package_dir = modules / platform_name
    package_dir.mkdir(parents=True)
    (package_dir / 'package.json').write_text(
        json.dumps({'name': platform_name, 'version': '0.0.0-dev'}), encoding='utf-8')
    shutil.copy2(native, package_dir / BINARY_NAME)
    if os.name != 'nt':
        shim = modules / '.bin' / 'agnostic-ai'
        shim.parent.mkdir()
        shim.symlink_to('../agnostic-ai/bin/agnostic-ai.js')


def prepare_run(root, binary, node_platform, published, npm_source):
    root.mkdir()
    bin_dir = root / 'bin'
    bin_dir.mkdir()
    native = bin_dir / BINARY_NAME
    shutil.copy2(binary, native)
    env = isolated_environment(root, bin_dir)
    plain = project(root / 'native')
    npm = project(root / 'npm')
    source_launcher(npm, native, node_platform, npm_source)
    wrapped = (native, 'project', '--', *HOOK)
    cases = {
        'direct': ((native, *HOOK), plain, env),
        'native-project': (wrapped, plain, env),
        'node-project': (wrapped, npm, env),
    }
    if published is not None:
        installed = project(root / 'published')
        shutil.copytree(published / 'node_modules', installed / 'node_modules', symlinks=True)
        cases['published-node-project'] = (wrapped, installed, env)
    return cases


def call(case, *, require_clean_stderr=False):
    argv, cwd, env = case
    start = time.perf_counter_ns()
    result = subprocess.run(argv, cwd=cwd, env=env, input=PAYLOAD,
                            capture_output=True, timeout=30)
    elapsed_us = (time.perf_counter_ns() - start) / 1000
    if result.returncode or result.stdout or (require_clean_stderr and result.stderr):
        diagnostic = (result.stdout + result.stderr).decode(errors='replace').strip()
        raise ValueError(f'{cwd.name} {argv[1:]} exited {result.returncode}: {diagnostic}')
    return elapsed_us


def collect(cases, runs, *, require_clean_stderr=False):
    for case in cases.values():
        call(case, require_clean_stderr=require_clean_stderr)
    names = list(cases)
    samples = {name: [] for name in names}
    for i in range(runs):
        shift = i % len(names)
        for name in names[shift:] + names[:shift]:
            samples[name].append(call(cases[name], require_clean_stderr=require_clean_stderr))
    return samples


def sample_summary(times):
    return f'{len(times)}\t{statistics.median(times):.0f}\t{min(times):.0f}\t{max(times):.0f}'


def shell_probe_rows(cases, runs, node_platform):
    launchers = (('native-project', 'native'), ('node-project', 'source-node'),
                 ('published-node-project', 'published-node'))
    rows = {}
    for scenario, launcher in launchers:
        if scenario not in cases:
            continue
        wrapped, cwd, env = cases[scenario]
        binary = wrapped[0]
        if launcher != 'native':
            modules = cwd / 'node_modules'
            binary = modules / '.bin' / 'agnostic-ai'
            platform_binary = modules / '@agnostic-ai' / node_platform / BINARY_NAME
            for entry in (binary, platform_binary):
                if not entry.resolve().is_relative_to(modules) or not entry.is_file() or not os.access(entry, os.X_OK):
                    raise ValueError(f'expected an executable inside the copied node_modules: {entry}')
        baseline = (binary, 'project', '--', *HOOK)
        baseline_env = dict(env, AGNOSTIC_AI_TARGET='codex')
        subjects = {
            'status-quo': (('sh', '-c', MAILBOX_STATUS_QUO), cwd, env),
            'proposed': (('sh', '-c', MAILBOX_PROPOSED), cwd, env),
            'baseline': (baseline, cwd, baseline_env),
        }
        rows[launcher] = collect(subjects, runs, require_clean_stderr=True)
    return rows


def run(args):
    binaries = {'baseline': args.baseline.resolve()}
    if args.candidate is not None:
        binaries['candidate'] = args.candidate.resolve()
    for path in binaries.values():
        if not path.is_file() or not os.access(path, os.X_OK):
            raise ValueError(f'not an executable file: {path}')
    published = args.published_project
    if published is not None:
        modules = published / 'node_modules'
        launcher = modules / 'agnostic-ai' / 'bin' / 'agnostic-ai.js'
        if not launcher.is_file():
            raise ValueError('--published-project must contain an installed agnostic-ai npm package')
        if os.name != 'nt' and not os.access(modules / '.bin' / 'agnostic-ai', os.X_OK):
            raise ValueError('--published-project is missing the executable npm bin link')
    with tempfile.TemporaryDirectory(prefix='agnostic-mailbox-bench-') as tmp:
        root = Path(tmp).resolve()
        env = isolated_environment(root / 'platform', root)
        node_version, node_platform = subprocess.check_output(
            ('node', '-p', "[process.version, process.platform + '-' + process.arch].join(' ')"),
            env=env, cwd=root, text=True, timeout=30).split()
        fixtures = {name: prepare_run(root / name, binary, node_platform, published, args.npm_source)
                    for name, binary in binaries.items()}
        if args.shell_probe:
            rows = shell_probe_rows(fixtures['baseline'], args.runs, node_platform)
            print(f'# {platform.system()} {platform.machine()}, Node {node_version}, one warm-up per row')
            print('launcher\tsubject\tsamples\tmedian_us\tmin_us\tmax_us')
            for launcher, subjects in rows.items():
                for subject, times in subjects.items():
                    print(f'{launcher}\t{subject}\t{sample_summary(times)}')
            if args.samples_file is not None:
                args.samples_file.write_text(json.dumps(rows, indent=2) + '\n', encoding='utf-8')
            return
        samples = {scenario: collect({name: cases[scenario] for name, cases in fixtures.items()}, args.runs)
                   for scenario in fixtures['baseline']}
        print(f'# {platform.system()} {platform.machine()}, Node {node_version}, one warm-up per row')
        print('subject\tbinary\tsamples\tmedian_us\tmin_us\tmax_us')
        for scenario in fixtures['baseline']:
            for name in fixtures:
                print(f'{scenario}\t{name}\t{sample_summary(samples[scenario][name])}')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--baseline', required=True, type=Path)
    parser.add_argument('--candidate', type=Path)
    parser.add_argument('--runs', type=int, default=15)
    parser.add_argument('--published-project', type=Path,
                        help='include the launcher from a project with an existing npm install')
    parser.add_argument('--shell-probe', action='store_true',
                        help='time three Unix mailbox shell subjects with one native binary')
    parser.add_argument('--npm-source', type=Path, default=NPM_SOURCE,
                        help='npm launcher source folder, defaults to npm/ beside scripts/')
    parser.add_argument('--samples-file', type=Path,
                        help='write shell-probe samples in microseconds as JSON')
    args = parser.parse_args()
    if args.runs < 1:
        parser.error('--runs must be positive')
    if args.shell_probe and (os.name != 'posix' or args.candidate is not None):
        parser.error('--shell-probe requires a Unix shell and a single --baseline binary')
    if args.samples_file is not None and not args.shell_probe:
        parser.error('--samples-file requires --shell-probe')
    try:
        run(args)
    except (OSError, ValueError, subprocess.SubprocessError) as err:
        parser.exit(1, f'error: {err}\n')


if __name__ == '__main__':
    main()
