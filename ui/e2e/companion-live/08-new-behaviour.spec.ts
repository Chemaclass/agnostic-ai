import { spawn, type ChildProcess } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { test, expect, openPanel, openSettings, cli, readText, row, BIN, HOME, CLI_SH, LIVE, STATE, recordPid, seed } from './live'

// New behaviour from #4642, #4645 and #4646: yolo approves every call, answers
// questions, approves leaving plan mode, keeps the person's own rules, and the
// menu and status name Claude Code auto mode and stale Codex trust.

const P = JSON.parse(fs.readFileSync(new URL('./payloads.json', import.meta.url), 'utf8'))
const APPROVALS = path.join(HOME, '.agnostic-ai', 'local', 'approvals')
const LOCAL_CONFIG = path.join(HOME, '.agnostic-ai', 'local', 'agnostic-ai.yaml')
const started: ChildProcess[] = []
const note = (line: string) => fs.appendFileSync(path.join(STATE, 'new-behaviour-notes.txt'), line + '\n')
const permissions = (page: any) => page.getByRole('region', { name: 'Settings' }).getByRole('group', { name: 'Permissions' })

test.describe.configure({ mode: 'default' })
test.afterAll(() => {
  for (const child of started) if (child.exitCode === null && child.signalCode === null) child.kill()
})

function hook(target: 'claude' | 'codex', payload: any) {
  const child = spawn(CLI_SH, ['hook', 'approve', '--target', target], { cwd: payload.cwd })
  started.push(child)
  recordPid(child.pid, `${BIN} hook approve`)
  let out = ''
  child.stdout!.on('data', (data) => (out += data))
  child.stderr!.on('data', (data) => (out += data))
  child.stdin!.end(JSON.stringify(payload))
  const t0 = Date.now()
  const done = new Promise<{ out: string; ms: number }>((resolve) => child.on('exit', () => resolve({ out, ms: Date.now() - t0 })))
  return { child, done }
}
const pendingFiles = () => (fs.existsSync(path.join(APPROVALS, 'pending')) ? fs.readdirSync(path.join(APPROVALS, 'pending')).filter((name) => name.endsWith('.json') && !name.includes('decision')) : [])
const logLines = () => cli(['approvals', 'log']).trim().split('\n')
const logTail = () => logLines().at(-1) ?? ''
const payload = (sessionId: string, tool: string, input: any, mode = 'default', cwd = seed.shop) => ({ hook_event_name: 'PermissionRequest', session_id: sessionId, cwd, permission_mode: mode, tool_name: tool, tool_input: input })

const transcriptOf = (id: string) => {
  const root = path.join(HOME, '.claude', 'projects')
  return path.join(root, fs.readdirSync(root, { recursive: true }).map(String).find((name) => name.endsWith(`${id}.jsonl`))!)
}
/** Claude Code records a new tool call: earlier calls get results, the session waits on this one. */
function newCall(id: string, name: string, input: any, waitingFor: string) {
  const file = transcriptOf(id)
  const lines = fs.readFileSync(file, 'utf8').trim().split('\n').map((line) => JSON.parse(line))
  const answered = new Set(lines.flatMap((l) => (Array.isArray(l.message?.content) ? l.message.content.filter((b: any) => b.type === 'tool_result').map((b: any) => b.tool_use_id) : [])))
  const now = Date.now()
  for (const l of lines) for (const b of Array.isArray(l.message?.content) ? l.message.content : []) {
    if (b.type === 'tool_use' && !answered.has(b.id)) fs.appendFileSync(file, JSON.stringify({ type: 'user', timestamp: new Date(now - 1000).toISOString(), message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: b.id, content: 'ok' }] } }) + '\n')
  }
  fs.appendFileSync(file, JSON.stringify({ type: 'assistant', sessionId: id, timestamp: new Date(now).toISOString(), uuid: `a-${now}`, message: { role: 'assistant', model: 'claude-sonnet-4-5', stop_reason: 'tool_use', content: [{ type: 'tool_use', id: `toolu_new_${now}`, name, input }] } }) + '\n')
  const sessions = path.join(HOME, '.claude', 'sessions')
  for (const name of fs.readdirSync(sessions)) {
    const p = path.join(sessions, name)
    const s = JSON.parse(fs.readFileSync(p, 'utf8'))
    if (s.sessionId === id) fs.writeFileSync(p, JSON.stringify({ ...s, status: 'waiting', waitingFor, statusUpdatedAt: now }))
  }
}
async function rowOf(page: any, id: string) {
  const inbox = await (await page.request.get('/api/inbox')).json()
  return { needsYou: inbox.view.needsYou, row: inbox.view.conversations.find((c: any) => c.id === id) }
}

async function setMode(page: any, label: string) {
  await openPanel(page)
  await openSettings(page)
  await permissions(page).getByRole('radio', { name: label }).click()
  const confirm = permissions(page).getByRole('button', { name: 'Turn on' })
  if (await confirm.isVisible({ timeout: 1500 }).catch(() => false)) await confirm.click()
  await expect(permissions(page).getByRole('radio', { name: label })).toBeChecked()
}
async function setCompanion(page: any, on: boolean) {
  await openPanel(page)
  await openSettings(page)
  const control = permissions(page).getByRole('switch', { name: 'Answer permission requests from the companion' })
  if ((await control.getAttribute('aria-checked')) !== String(on)) await control.click()
  await expect(control).toHaveAttribute('aria-checked', String(on))
  if (on) await expect.poll(() => fs.existsSync(path.join(APPROVALS, 'companion.live')), { timeout: 15_000 }).toBe(true)
}

test('new: the menu names the four modes, and the Claude Code status in each mode', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const radios = await permissions(page).getByRole('radio').allInnerTexts().catch(() => [])
  const names = await permissions(page).getByRole('radio').evaluateAll((nodes: Element[]) => nodes.map((n) => n.getAttribute('aria-label') ?? n.textContent?.trim()))
  note(`radio names: ${JSON.stringify(names)} ${JSON.stringify(radios)}`)
  for (const label of ['Supervised', 'Auto-accept edits', 'Auto-review', 'Auto-approve']) await expect(permissions(page).getByRole('radio', { name: label, exact: true })).toBeVisible()
  await expect(permissions(page).getByRole('radio', { name: /routine/ })).toHaveCount(0)
  for (const [label, mode] of [['Supervised', 'ask'], ['Auto-accept edits', 'edits'], ['Auto-review', 'review'], ['Auto-approve', 'yolo']]) {
    await setMode(page, label)
    const status = cli(['approvals', 'status'])
    const claude = status.split('\n').filter((line) => /^\s+claude\b/.test(line) || /^\s+note:/.test(line)).join(' | ')
    note(`status ${mode}: ${status.replace(new RegExp(LIVE, 'g'), '$LIVE').replace(/\n/g, ' / ')}`)
    note(`menu ${mode}: ${(await permissions(page).innerText()).replace(/\s+/g, ' ')}`)
    expect(status).toMatch(new RegExp(`claude\\s+${mode}`))
    expect(claude).toContain('Claude Code auto mode is on with Claude Code 2.1.283 or later')
    if (mode === 'review') expect(status).toMatch(/claude\s+review, from approvals\.mode; through the Claude Code auto mode/)
    if (mode === 'yolo') expect(status).toMatch(/approves every call unless a rule of yours matches/)
  }
})

test('Auto-accept edits approves a project write and leaves the shell prompt to the person', async ({ page }) => {
  await setMode(page, 'Auto-accept edits')
  await setCompanion(page, false)
  const id = seed.ids.longName
  const write = await hook('claude', payload(id, 'Write', { file_path: path.join(seed.shop, 'summary.md'), content: 'Summary' })).done
  expect(write.out).toContain('"behavior":"allow"')
  expect(logTail()).toMatch(/claude\s+approved\s+Write/)
  const command = await hook('claude', payload(id, 'Bash', { command: 'echo Summary > summary.md' })).done
  expect(command.out.trim()).toBe('')
})

for (const companion of [true, false]) {
  test(`new: yolo, companion ${companion ? 'on' : 'off'}: deletes, network and publishing are approved at once in every permission mode`, async ({ page }) => {
    await setMode(page, 'Auto-approve')
    await setCompanion(page, companion)
    const id = seed.ids.longName
    for (const mode of P.permissionModes) {
      for (const { name, command } of P.yoloApproved) {
        const before = pendingFiles().length
        const result = await hook('claude', payload(id, 'Bash', { command }, mode)).done
        const line = logTail()
        note(`yolo companion=${companion} mode=${mode} ${name}: ${result.ms}ms ${result.out.trim()} | log: ${line}`)
        expect(result.out).toContain('"behavior":"allow"')
        expect(result.ms).toBeLessThan(5_000)
        expect(pendingFiles().length).toBe(before)
        expect(line).toMatch(/claude\s+approved\s+Bash/)
        expect(line).not.toContain('companion')
      }
    }
    const { row: r } = await rowOf(page, id)
    expect(r.approvals?.pending ?? []).toEqual([])
    expect(['blocked', 'unread']).not.toContain(r.state)
  })
}

test('new: yolo answers a two-question AskUserQuestion with each first option, logs answered, and the row never asks', async ({ page }) => {
  await setMode(page, 'Auto-approve')
  await setCompanion(page, true)
  const id = seed.ids.question
  newCall(id, 'AskUserQuestion', { questions: P.questions }, 'input needed')
  const result = await hook('claude', payload(id, 'AskUserQuestion', { questions: P.questions })).done
  note(`question reply: ${result.ms}ms ${result.out.trim()}`)
  const reply = JSON.parse(result.out)
  expect(reply.hookSpecificOutput.decision.behavior).toBe('allow')
  const answers = reply.hookSpecificOutput.decision.updatedInput.answers
  expect(answers).toEqual({ [P.questions[0].question]: 'Postgres', [P.questions[1].question]: 'Lint' })
  expect(reply.hookSpecificOutput.decision.updatedInput.questions).toEqual(P.questions)
  const lines = logLines().slice(-2)
  note(`question log: ${lines.join(' / ')}`)
  expect(lines.join('\n')).toMatch(/claude\s+answered\s+AskUserQuestion/)
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('Set up the job queue')
  const questionRow = row(page, 'Set up the job queue for emails')
  await expect(questionRow).toBeVisible()
  // Several list reads: the row must not say it asks at any point.
  for (let i = 0; i < 6; i++) {
    const text = (await questionRow.innerText()).replace(/\s+/g, ' ')
    if (i === 0 || i === 5) note(`question row in yolo (${i}): ${text}`)
    expect(text).not.toContain('Asks you a question')
    await page.waitForTimeout(1_000)
  }
  const { row: r } = await rowOf(page, id)
  note(`question row state in yolo: ${r.state}`)
  expect(['blocked', 'unread']).not.toContain(r.state)
})

test('new: yolo approves ExitPlanMode with the plan unchanged', async () => {
  const result = await hook('claude', payload(seed.ids.longName, 'ExitPlanMode', { plan: P.plan }, 'plan')).done
  note(`plan reply: ${result.out.trim()} | log: ${logTail()}`)
  expect(result.out).toContain('"behavior":"allow"')
  expect(logTail()).toMatch(/claude\s+approved\s+ExitPlanMode/)
})

test('new: yolo with a protected path: a command naming it is held for the companion and answered from the row; git status is approved', async ({ page }) => {
  test.setTimeout(180_000)
  const spec = path.join(seed.shop, '.agnostic-ai', 'settings', 'protected.yaml')
  fs.mkdirSync(path.dirname(spec), { recursive: true })
  fs.writeFileSync(spec, `protected:\n  paths:\n    - ${P.protected.glob}\n  decision: ask\n  reason: Production secrets change only on purpose.\n`)
  const sync = cli(['sync'], { cwd: seed.shop })
  note(`project sync: ${sync.replace(new RegExp(LIVE, 'g'), '$LIVE').slice(0, 600)}`)
  const projectSettings = readText(path.join(seed.shop, '.claude', 'settings.json'))
  note(`project .claude/settings.json: ${projectSettings.replace(/\s+/g, ' ').slice(0, 400)}`)
  expect(projectSettings).toContain(`Edit(/${P.protected.glob})`)
  await setMode(page, 'Auto-approve')
  await setCompanion(page, true)
  const id = seed.ids.permission
  newCall(id, 'Bash', { command: P.protected.naming }, 'permission prompt')
  const before = pendingFiles().length
  const held = hook('claude', payload(id, 'Bash', { command: P.protected.naming }, 'auto'))
  await expect.poll(() => pendingFiles().length, { timeout: 10_000 }).toBe(before + 1)
  await openPanel(page)
  await page.getByLabel('Search every conversation').fill('Clean the build')
  const r = row(page, 'Clean the build folder and rebuild')
  await expect(r.getByRole('button', { name: 'Approve', exact: true })).toBeVisible({ timeout: 15_000 })
  note(`protected row: ${(await r.innerText()).replace(/\s+/g, ' ')}`)
  await r.getByRole('button', { name: 'Approve', exact: true }).click()
  const result = await held.done
  note(`protected reply: ${result.out.trim()} | log: ${logLines().slice(-2).join(' / ')}`)
  expect(result.out).toContain('"behavior":"allow"')
  expect(logTail()).toMatch(/approved by companion/)
  const safe = await hook('claude', payload(id, 'Bash', { command: P.protected.safe }, 'auto')).done
  note(`git status reply: ${safe.out.trim()} | log: ${logTail()}`)
  expect(safe.out).toContain('"behavior":"allow"')
  expect(logTail()).toMatch(/claude\s+approved\s+Bash\s+git status/)
})

test('new: yolo with an always-ask pattern: a matching command is held and answered from the row; another is approved', async ({ page }) => {
  test.setTimeout(120_000)
  const original = readText(LOCAL_CONFIG)
  expect(original).toMatch(/^approvals:\n/m)
  fs.writeFileSync(LOCAL_CONFIG, original.replace(/^approvals:\n/m, `approvals:\n  always-ask:\n    - "${P.alwaysAsk.pattern}"\n`))
  try {
    await setMode(page, 'Auto-approve')
    await setCompanion(page, true)
    const id = seed.ids.permission
    newCall(id, 'Bash', { command: P.alwaysAsk.matching }, 'permission prompt')
    const before = pendingFiles().length
    const held = hook('claude', payload(id, 'Bash', { command: P.alwaysAsk.matching }, 'bypassPermissions'))
    await expect.poll(() => pendingFiles().length, { timeout: 10_000 }).toBe(before + 1)
    await openPanel(page)
    await page.getByLabel('Search every conversation').fill('Clean the build')
    const r = row(page, 'Clean the build folder and rebuild')
    await expect(r.getByRole('button', { name: 'Deny', exact: true })).toBeVisible({ timeout: 15_000 })
    note(`always-ask row: ${(await r.innerText()).replace(/\s+/g, ' ')}`)
    await r.getByRole('button', { name: 'Deny', exact: true }).click()
    const result = await held.done
    note(`always-ask reply: ${result.out.trim()} | log: ${logTail()}`)
    expect(result.out).toContain('"behavior":"deny"')
    expect(logTail()).toMatch(/denied by companion/)
    const other = await hook('claude', payload(id, 'Bash', { command: P.alwaysAsk.other }, 'bypassPermissions')).done
    note(`other command reply: ${other.out.trim()} | log: ${logTail()}`)
    expect(other.out).toContain('"behavior":"allow"')
  } finally {
    fs.writeFileSync(LOCAL_CONFIG, original)
  }
})

for (const [label, mode] of [['Supervised', 'ask'], ['Auto-review', 'review']]) {
  test(`new: ${mode}: a Bash request is held for the companion, and a question goes to the person`, async ({ page }) => {
    await setMode(page, label)
    await setCompanion(page, true)
    const id = seed.ids.permission
    newCall(id, 'Bash', { command: 'make build' }, 'permission prompt')
    const before = pendingFiles().length
    const held = hook('claude', payload(id, 'Bash', { command: 'make build' }))
    const wasHeld = await expect.poll(() => pendingFiles().length, { timeout: 10_000 }).toBe(before + 1).then(() => true, () => false)
    if (wasHeld) {
      await openPanel(page)
      await page.getByLabel('Search every conversation').fill('Clean the build')
      await expect(row(page, 'Clean the build folder and rebuild').getByRole('button', { name: 'Approve', exact: true })).toBeVisible({ timeout: 15_000 })
    }
    held.child.kill()
    const heldResult = await held.done
    note(`${mode} bash held=${wasHeld} printed=${JSON.stringify(heldResult.out)} log: ${logTail()}`)
    expect(wasHeld).toBe(true)
    expect(logTail()).toMatch(/asked \(companion\)/)

    const qid = seed.ids.question
    newCall(qid, 'AskUserQuestion', { questions: P.questions }, 'input needed')
    const qBefore = pendingFiles().length
    const q = await hook('claude', payload(qid, 'AskUserQuestion', { questions: P.questions })).done
    note(`${mode} question printed=${JSON.stringify(q.out)} in ${q.ms}ms log: ${logTail()}`)
    expect(q.out.trim()).toBe('')
    expect(pendingFiles().length).toBe(qBefore)
    await openPanel(page)
    await page.getByLabel('Search every conversation').fill('Set up the job queue')
    await expect(row(page, 'Set up the job queue for emails')).toContainText('Asks you a question', { timeout: 15_000 })
  })
}

test('new: a stale Codex trust hash reads "changed since you trusted it" in status and the menu', async ({ page }) => {
  await setMode(page, 'Supervised')
  await setCompanion(page, true)
  const codexConfig = path.join(HOME, '.codex', 'config.toml')
  const hooksFile = path.join(HOME, '.codex', 'hooks.json')
  expect(fs.existsSync(hooksFile)).toBe(true)
  const original = readText(codexConfig)
  const key = `${fs.realpathSync(hooksFile)}:permission_request:0:0`
  fs.writeFileSync(codexConfig, `${original}\n[hooks.state."${key}"]\ntrusted_hash = "sha256:0000000000000000000000000000000000000000000000000000000000000000"\n`)
  try {
    const status = cli(['approvals', 'status'])
    note(`stale trust status: ${status.replace(new RegExp(LIVE, 'g'), '$LIVE').replace(/\n/g, ' / ')}`)
    await openPanel(page)
    await openSettings(page)
    await page.waitForTimeout(2_500)
    const menu = (await permissions(page).innerText()).replace(/\s+/g, ' ')
    note(`stale trust menu (ask, companion on): ${menu}`)
    // In ask mode status names no Codex reason (nothing falls back); the menu's companion setup line does.
    expect(menu).toContain('The Codex permission entry changed since you trusted it. Open /hooks in Codex and trust it again.')
    await setMode(page, 'Auto-approve')
    await page.waitForTimeout(2_500)
    const yoloStatus = cli(['approvals', 'status'])
    const yoloMenu = (await permissions(page).innerText()).replace(/\s+/g, ' ')
    note(`stale trust status (yolo): ${yoloStatus.replace(new RegExp(LIVE, 'g'), '$LIVE').replace(/\n/g, ' / ')}`)
    note(`stale trust menu (yolo): ${yoloMenu}`)
    expect(yoloStatus).toMatch(/codex\s+yolo, from approvals\.mode; falls back to ask: the Codex permission entry changed since you trusted it/)
    expect(yoloMenu).toMatch(/changed since you trusted it|Trust the permission entry again/)
  } finally {
    fs.writeFileSync(codexConfig, original)
    await setMode(page, 'Supervised')
  }
})
