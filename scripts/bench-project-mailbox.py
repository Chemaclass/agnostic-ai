"""Time a single empty Codex mailbox hook through each project binary path."""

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


def source_launcher(project_dir, native, node_platform):
    modules = project_dir / 'node_modules'
    package = modules / 'agnostic-ai'
    for path in ('bin/agnostic-ai.js', 'lib/platforms.js', 'package.json'):
        dst = package / path
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(NPM_SOURCE / path, dst)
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


def prepare_run(root, binary, node_platform, published):
    root.mkdir()
    bin_dir = root / 'bin'
    bin_dir.mkdir()
    native = bin_dir / BINARY_NAME
    shutil.copy2(binary, native)
    env = isolated_environment(root, bin_dir)
    plain = project(root / 'native')
    npm = project(root / 'npm')
    source_launcher(npm, native, node_platform)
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


def call(case):
    argv, cwd, env = case
    start = time.perf_counter_ns()
    result = subprocess.run(argv, cwd=cwd, env=env, input=PAYLOAD,
                            capture_output=True, timeout=30)
    elapsed_us = (time.perf_counter_ns() - start) / 1000
    if result.returncode or result.stdout:
        diagnostic = (result.stdout + result.stderr).decode(errors='replace').strip()
        raise ValueError(f'{cwd.name} {argv[1:]} exited {result.returncode}: {diagnostic}')
    return elapsed_us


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
        fixtures = {name: prepare_run(root / name, binary, node_platform, published)
                    for name, binary in binaries.items()}
        samples = {(name, scenario): [] for name, cases in fixtures.items() for scenario in cases}
        for scenario in fixtures['baseline']:
            for cases in fixtures.values():
                call(cases[scenario])
            names = list(fixtures)
            for i in range(args.runs):
                order = names if i % 2 == 0 else reversed(names)
                for name in order:
                    samples[name, scenario].append(call(fixtures[name][scenario]))
        print(f'# {platform.system()} {platform.machine()}, Node {node_version}, one warm-up per row')
        print('subject\tbinary\tsamples\tmedian_us\tmin_us\tmax_us')
        for scenario in fixtures['baseline']:
            for name in fixtures:
                times = samples[name, scenario]
                print(f'{scenario}\t{name}\t{len(times)}\t{statistics.median(times):.0f}\t'
                      f'{min(times):.0f}\t{max(times):.0f}')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--baseline', required=True, type=Path)
    parser.add_argument('--candidate', type=Path)
    parser.add_argument('--runs', type=int, default=15)
    parser.add_argument('--published-project', type=Path,
                        help='include the launcher from a project with an existing npm install')
    args = parser.parse_args()
    if args.runs < 1:
        parser.error('--runs must be positive')
    try:
        run(args)
    except (OSError, ValueError, subprocess.SubprocessError) as err:
        parser.exit(1, f'error: {err}\n')


if __name__ == '__main__':
    main()
