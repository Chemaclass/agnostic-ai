// Seeds a throwaway HOME with Claude Code and Codex sessions in the tools'
// on-disk formats, plus the processes that keep some of them live.
// Usage: . env.sh && node seed.mjs   (writes home, projects and state under COMPANION_LIVE_DIR)
import { spawn, execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'

const live = process.env.COMPANION_LIVE_DIR ? path.resolve(process.env.COMPANION_LIVE_DIR) : ''
const under = (dir) => Boolean(dir) && path.isAbsolute(dir) && path.resolve(dir).startsWith(live + path.sep)
if (!live || !path.isAbsolute(live)) {
  console.error('refusing to seed: COMPANION_LIVE_DIR is not an absolute path')
  process.exit(1)
}
for (const name of ['HOME', 'AGNOSTIC_AI_HOME', 'XDG_CONFIG_HOME', 'TMPDIR']) {
  if (!under(process.env[name])) {
    console.error(`refusing to seed: ${name}=${process.env[name] ?? ''} is not under ${live}`)
    process.exit(1)
  }
}
const home = path.join(live, 'home')
const state = path.join(live, 'state')
if (path.resolve(process.env.HOME) !== home) {
  console.error(`refusing to seed: HOME is ${process.env.HOME}, not ${home}`)
  process.exit(1)
}
if (fs.existsSync(path.join(home, '.claude'))) {
  console.error(`refusing to seed over ${home}`)
  process.exit(1)
}
const shop = path.join(live, 'projects', 'shop')
const docs = path.join(live, 'projects', 'docs-site')
for (const dir of [home, state, shop, docs, path.join(live, 'tmp')]) fs.mkdirSync(dir, { recursive: true })

const now = Date.now()
const iso = (ms) => new Date(ms).toISOString()
const min = 60_000
const write = (file, text) => {
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, text)
}
const jsonl = (lines) => lines.map((line) => JSON.stringify(line)).join('\n') + '\n'
const pids = []
const keepAlive = (stdin = 'ignore') => {
  const child = spawn('sleep', ['14400'], { detached: true, cwd: path.join(live, 'tmp'), stdio: [stdin, 'ignore', 'ignore'] })
  child.unref()
  pids.push(child.pid)
  fs.appendFileSync(path.join(state, 'pids.txt'), `${child.pid} sleep 14400\n`)
  return child.pid
}

// Home config: the CLI's home layer and a project config.
const yaml = 'targets: [claude, codex]\n'
write(path.join(home, '.agnostic-ai', 'agnostic-ai.yaml'), yaml)
write(path.join(shop, 'agnostic-ai.yaml'), yaml)
write(path.join(docs, 'agnostic-ai.yaml'), yaml)
fs.mkdirSync(path.join(home, '.claude'), { recursive: true })
fs.mkdirSync(path.join(home, '.codex'), { recursive: true })

// The marks baseline: anything written after `since` is new to the person.
const since = now - 30 * min
const configDir = process.platform === 'darwin' ? path.join(home, 'Library', 'Application Support', 'agnostic-ai') : path.join(process.env.XDG_CONFIG_HOME, 'agnostic-ai')
write(path.join(configDir, 'conversation-marks.json'), JSON.stringify({ schemaVersion: 'conversation-marks/v1', since: iso(since), marks: {} }, null, 2) + '\n')

// Claude Code.
const claude = path.join(home, '.claude')
const projectDir = (cwd) => path.join(claude, 'projects', cwd.replaceAll('/', '-').replaceAll('.', '-'))
const ids = {
  finished: '0a1b2c3d-0000-4000-8000-000000000001',
  permission: '0a1b2c3d-0000-4000-8000-000000000002',
  question: '0a1b2c3d-0000-4000-8000-000000000003',
  subagents: '0a1b2c3d-0000-4000-8000-000000000004',
  longName: '0a1b2c3d-0000-4000-8000-000000000005',
  secondProject: '0a1b2c3d-0000-4000-8000-000000000006',
  oldDocs: '0a1b2c3d-0000-4000-8000-000000000007',
  unread: '0a1b2c3d-0000-4000-8000-000000000008',
}
const user = (cwd, at, text, extra = {}) => ({ type: 'user', cwd, gitBranch: 'main', entrypoint: 'cli', sessionId: extra.sessionId, timestamp: iso(at), uuid: `u-${at}`, message: { role: 'user', content: text }, ...extra })
const reply = (at, text, sessionId) => ({ type: 'assistant', sessionId, timestamp: iso(at), uuid: `a-${at}`, message: { role: 'assistant', model: 'claude-sonnet-4-5', stop_reason: 'end_turn', content: [{ type: 'text', text }] } })
const toolCall = (at, name, input, sessionId) => ({ type: 'assistant', sessionId, timestamp: iso(at), uuid: `t-${at}`, message: { role: 'assistant', model: 'claude-sonnet-4-5', stop_reason: 'tool_use', content: [{ type: 'text', text: 'Let me check.' }, { type: 'tool_use', id: `toolu_${at}`, name, input }] } })
const title = (sessionId, text) => ({ type: 'custom-title', customTitle: text, sessionId })
const transcript = (cwd, id, lines, lastAt) => {
  const file = path.join(projectDir(cwd), `${id}.jsonl`)
  write(file, jsonl(lines))
  fs.utimesSync(file, new Date(lastAt), new Date(lastAt))
  return file
}
const liveSession = (id, status, waitingFor, startedAt, updatedAt) => {
  const pid = keepAlive()
  const body = { pid, sessionId: id, status, startedAt, statusUpdatedAt: updatedAt, entrypoint: 'cli', cwd: undefined }
  if (waitingFor) body.waitingFor = waitingFor
  write(path.join(claude, 'sessions', `${pid}.json`), JSON.stringify(body) + '\n')
  return pid
}

let t = now - 180 * min
transcript(shop, ids.finished, [user(shop, t, 'Fix the login bug where the session cookie expires early', { sessionId: ids.finished }), reply(t + 20_000, 'Fixed: the cookie now uses the configured lifetime. Tests pass.', ids.finished), title(ids.finished, 'Fix the login bug')], t + 20_000)

t = now - 2 * min
transcript(shop, ids.permission, [user(shop, t - 60_000, 'Clean the build folder and rebuild', { sessionId: ids.permission }), toolCall(t, 'Bash', { command: 'rm -rf build && make build', description: 'Clean and rebuild' }, ids.permission)], t)
liveSession(ids.permission, 'waiting', 'permission prompt', now - 20 * min, t)

t = now - 3 * min
transcript(shop, ids.question, [user(shop, t - 60_000, 'Set up the job queue for emails', { sessionId: ids.question }), toolCall(t, 'AskUserQuestion', { questions: [{ question: 'Which queue backend should I use?', header: 'Queue', options: [{ label: 'Redis', description: 'Fast, needs a server' }, { label: 'SQLite', description: 'No server' }], multiSelect: false }] }, ids.question)], t)
liveSession(ids.question, 'waiting', 'input needed', now - 25 * min, t)

const subStart = now - 10 * min
t = now - 1 * min
transcript(shop, ids.subagents, [user(shop, subStart + 10_000, 'Audit every package for unused exports', { sessionId: ids.subagents }), toolCall(subStart + 30_000, 'Task', { description: 'Audit packages', prompt: 'Find unused exports', subagent_type: 'general-purpose' }, ids.subagents)], t)
liveSession(ids.subagents, 'busy', '', subStart, t)
for (const [n, running] of [['a1', true], ['a2', false]]) {
  const sub = path.join(projectDir(shop), ids.subagents, 'subagents', `agent-${n}.jsonl`)
  const lines = [
    { type: 'user', isSidechain: true, agentId: n, sessionId: ids.subagents, cwd: shop, timestamp: iso(subStart + 40_000), message: { role: 'user', content: 'Find unused exports in one package' } },
    { type: 'assistant', isSidechain: true, agentId: n, sessionId: ids.subagents, timestamp: iso(t), message: { role: 'assistant', model: 'claude-haiku-4-5', stop_reason: running ? 'tool_use' : 'end_turn', content: running ? [{ type: 'tool_use', id: `toolu_sub_${n}`, name: 'Grep', input: { pattern: 'export' } }] : [{ type: 'text', text: 'No unused exports.' }] } },
  ]
  write(sub, jsonl(lines))
  write(sub.replace('.jsonl', '.meta.json'), JSON.stringify({ agentType: 'general-purpose', description: `Audit package ${n}` }) + '\n')
}

t = now - 60 * min
const longTitle = 'Investigate why the nightly export job sometimes writes duplicate rows into the analytics warehouse when two regions retry at the same time'
transcript(shop, ids.longName, [user(shop, t - 60_000, 'Why does the nightly export duplicate rows?', { sessionId: ids.longName }), reply(t, 'Two retries race on the same batch id. I can add a lock.', ids.longName), title(ids.longName, longTitle)], t)
liveSession(ids.longName, 'idle', '', now - 90 * min, t)

t = now - 50 * min
transcript(docs, ids.secondProject, [user(docs, t - 60_000, 'Update the install docs for Homebrew', { sessionId: ids.secondProject }), reply(t, 'Updated the install page and the quickstart.', ids.secondProject), title(ids.secondProject, 'Update the install docs')], t)
liveSession(ids.secondProject, 'idle', '', now - 80 * min, t)

t = now - 26 * 60 * min
transcript(docs, ids.oldDocs, [user(docs, t - 60_000, 'Fix the broken links on the docs site', { sessionId: ids.oldDocs }), reply(t, 'Fixed 4 broken links.', ids.oldDocs)], t)

t = now - 4 * min
transcript(shop, ids.unread, [user(shop, t - 120_000, 'Review the payment PR', { sessionId: ids.unread }), reply(t, 'The PR looks good; one nit about retries.', ids.unread), title(ids.unread, 'Review the payment PR')], t)
liveSession(ids.unread, 'idle', '', now - 40 * min, t)

// Codex: the thread index and history in SQLite, a rollout, and a held lock.
const codex = path.join(home, '.codex')
const codexIds = { finished: '1a2b3c4d-0000-4000-8000-000000000001', waiting: '1a2b3c4d-0000-4000-8000-000000000002' }
const rollout = (id, at) => path.join(codex, 'sessions', ...iso(at).slice(0, 10).split('-'), `rollout-${iso(at).slice(0, 19).replaceAll(':', '-')}-${id}.jsonl`)
const finishedRollout = rollout(codexIds.finished, now - 200 * min)
write(finishedRollout, jsonl([{ type: 'event_msg', timestamp: iso(now - 200 * min), payload: { type: 'task_started' } }, { type: 'event_msg', timestamp: iso(now - 190 * min), payload: { type: 'task_complete' } }]))
const waitingRollout = rollout(codexIds.waiting, now - 15 * min)
write(waitingRollout, jsonl([{ type: 'event_msg', timestamp: iso(now - 12 * min), payload: { type: 'task_started' } }]))
fs.utimesSync(waitingRollout, new Date(now - 10 * min), new Date(now - 10 * min))
const q = (s) => `'${String(s).replaceAll("'", "''")}'`
const sql = `
CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT, created_at_ms INTEGER, updated_at_ms INTEGER, originator TEXT, source TEXT, git_branch TEXT, name TEXT, title TEXT, first_user_message TEXT, rollout_path TEXT, archived INTEGER, archived_at INTEGER, thread_source TEXT, model TEXT, reasoning_effort TEXT);
INSERT INTO threads VALUES (${q(codexIds.finished)}, ${q(shop)}, ${now - 200 * min}, ${now - 190 * min}, 'codex-tui', 'cli', 'main', '', 'Plan the release notes', 'Plan the release notes', ${q(finishedRollout)}, 0, 0, 'user', 'gpt-5.5', 'medium');
INSERT INTO threads VALUES (${q(codexIds.waiting)}, ${q(docs)}, ${now - 15 * min}, ${now - 10 * min}, 'codex-tui', 'cli', 'main', '', 'Refactor the search index', 'Refactor the search index', ${q(waitingRollout)}, 0, 0, 'user', 'gpt-5.5', 'high');
`
execFileSync('sqlite3', [path.join(codex, 'state_5.sqlite')], { input: sql })
const item = (thread, turn, n, at, type, body) => `INSERT INTO thread_items VALUES (${q(thread)}, ${q(turn)}, ${q(`${thread}-${n}`)}, ${n}, ${at}, ${q(JSON.stringify(body))}, ${q(type)});`
const history = `
CREATE TABLE thread_items (thread_id TEXT, turn_id TEXT, item_id TEXT, rollout_ordinal INTEGER, created_at_ms INTEGER, item_json TEXT, item_type TEXT);
${item(codexIds.finished, 't1', 1, now - 200 * min, 'userMessage', { type: 'userMessage', content: [{ type: 'text', text: 'Plan the release notes' }] })}
${item(codexIds.finished, 't1', 2, now - 190 * min, 'agentMessage', { type: 'agentMessage', text: 'Here is the plan for the notes.' })}
${item(codexIds.waiting, 't1', 1, now - 12 * min, 'userMessage', { type: 'userMessage', content: [{ type: 'text', text: 'Refactor the search index' }] })}
`
execFileSync('sqlite3', [path.join(codex, 'thread_history_5.sqlite')], { input: history })
fs.mkdirSync(path.join(codex, 'thread-writer-locks'), { recursive: true })
for (const id of Object.values(codexIds)) write(path.join(codex, 'thread-writer-locks', `${id}.lock`), '')
const lockFd = fs.openSync(path.join(codex, 'thread-writer-locks', `${codexIds.waiting}.lock`), 'r')
keepAlive(lockFd)
fs.closeSync(lockFd)

fs.writeFileSync(path.join(state, 'seed.json'), JSON.stringify({ seededAt: iso(now), since: iso(since), configDir, shop, docs, ids, codexIds, longTitle, pids }, null, 2) + '\n')
console.log(`seeded ${home}; keep-alive pids: ${pids.join(' ')}`)
