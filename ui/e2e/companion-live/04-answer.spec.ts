import { spawn, type ChildProcess } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { test, expect, openPanel, openSettings, cli, readText, row, BIN, HOME, CLI_SH, STATE, recordPid, seed } from './live'

test.describe.configure({ mode: 'default' })

const APPROVALS = path.join(HOME, '.agnostic-ai', 'local', 'approvals')
const permissions = (page: any) => page.getByRole('region', { name: 'Settings' }).getByRole('group', { name: 'Permissions' })
const started: ChildProcess[] = []
const note = (line: string) => fs.appendFileSync(path.join(STATE, 'answer-notes.txt'), line + '\n')

test.afterAll(() => {
  for (const child of started) if (child.exitCode === null && child.signalCode === null) child.kill()
})

/** Runs the installed hook command's program the way the hook does, with a PermissionRequest payload. */
function hook(target: 'claude' | 'codex', payload: object) {
  const child = spawn(CLI_SH, ['hook', 'approve', '--target', target], { cwd: (payload as any).cwd })
  started.push(child)
  recordPid(child.pid, `${BIN} hook approve`)
  let out = ''
  child.stdout!.on('data', (data) => (out += data))
  child.stderr!.on('data', (data) => (out += data))
  child.stdin!.end(JSON.stringify(payload))
  const done = new Promise<{ code: number | null; out: string; ms: number }>((resolve) => {
    const t0 = Date.now()
    child.on('exit', (code) => resolve({ code, out, ms: Date.now() - t0 }))
  })
  return { child, done }
}
const pendingFiles = () => (fs.existsSync(path.join(APPROVALS, 'pending')) ? fs.readdirSync(path.join(APPROVALS, 'pending')).filter((name) => name.endsWith('.json') && !name.includes('decision')) : [])
const logTail = () => cli(['approvals', 'log']).trim().split('\n').at(-1) ?? ''
const bash = (command: string) => ({ hook_event_name: 'PermissionRequest', session_id: seed.ids.permission, transcript_path: '', cwd: seed.shop, permission_mode: 'default', tool_name: 'Bash', tool_input: { command: 'rm -rf build && make build', description: command } })

test('flow 4: turning on Answer permission requests from the companion writes the config and the CLI reports it', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  const control = permissions(page).getByRole('switch', { name: 'Answer permission requests from the companion' })
  if ((await control.getAttribute('aria-checked')) !== 'true') await control.click()
  await expect(control).toHaveAttribute('aria-checked', 'true')
  const yaml = readText(path.join(HOME, '.agnostic-ai', 'local', 'agnostic-ai.yaml')) + readText(path.join(HOME, '.agnostic-ai', 'agnostic-ai.yaml'))
  expect(yaml).toMatch(/companion: true/)
  expect(cli(['approvals', 'status'])).toMatch(/Companion buttons: on/)
  note(`menu with companion on: ${(await permissions(page).innerText()).replace(/\s+/g, ' ')}`)
  await expect.poll(() => fs.existsSync(path.join(APPROVALS, 'companion.live')), { timeout: 15_000 }).toBe(true)
  const age = Date.now() - fs.statSync(path.join(APPROVALS, 'companion.live')).mtimeMs
  expect(age).toBeLessThan(15_000)
})

for (const [button, behavior, logged] of [['Approve', '"behavior":"allow"', 'approved by companion'], ['Deny', '"behavior":"deny"', 'denied by companion']] as const) {
  test(`flow 4: a held Claude Code request shows on its row; ${button} answers the hook and the log says "${logged}"`, async ({ page }) => {
    await openPanel(page)
    const before = pendingFiles().length
    const { done } = hook('claude', bash(button))
    await expect.poll(() => pendingFiles().length, { timeout: 10_000 }).toBe(before + 1)
    await page.getByLabel('Search every conversation').fill('Clean the build')
    const held = row(page, 'Clean the build folder and rebuild')
    await expect(held.getByRole('button', { name: button, exact: true })).toBeVisible({ timeout: 15_000 })
    await expect(held).toContainText('rm -rf build && make build')
    await held.getByRole('button', { name: button, exact: true }).click()
    const result = await done
    note(`${button}: exit ${result.code} after ${result.ms}ms, printed ${result.out.trim()}`)
    expect(result.out).toContain(behavior)
    if (button === 'Deny') expect(result.out).toContain('Denied in Agnostic Companion')
    expect(logTail()).toContain(logged)
    await expect(held.getByRole('button', { name: button, exact: true })).toBeHidden()
    expect(pendingFiles().length).toBe(before)
  })
}

test('flow 4: a screen reader hears a request once when it arrives, and that Approve went through', async ({ page }) => {
  await openPanel(page)
  await page.request.post('/api/panel/show')
  const heard: string[] = []
  await page.exposeFunction('hear', (sentence: string) => heard.push(sentence))
  await page.locator('#spoken').evaluate((region) => {
    new MutationObserver((changes) => {
      for (const { addedNodes } of changes) for (const line of addedNodes) (window as any).hear(line.textContent)
    }).observe(region, { childList: true })
  })
  const { done } = hook('claude', bash('spoken'))
  await expect.poll(() => heard, { timeout: 15_000 }).toEqual(['Clean the build folder and rebuild waits for you'])
  // The list is read again every few seconds.
  await page.waitForTimeout(6_000)
  await row(page, 'Clean the build folder and rebuild').getByRole('button', { name: 'Approve', exact: true }).click()
  await done
  await expect.poll(() => heard).toEqual(['Clean the build folder and rebuild waits for you', 'Approved: Clean the build folder and rebuild'])
  await page.request.post('/api/panel/hide')
})

test('flow 4: a held request is counted in Needs you while it waits for an answer', async ({ page }) => {
  await openPanel(page)
  const { child, done } = hook('claude', bash('count'))
  await expect.poll(() => pendingFiles().length, { timeout: 10_000 }).toBe(1)
  await page.waitForTimeout(6_000)
  const inbox = await (await page.request.get('/api/inbox')).json()
  const heldRow = inbox.view.conversations.find((c: any) => c.id === seed.ids.permission)
  note(`held row state=${heldRow?.state} needsYou=${inbox.view.needsYou} pending=${heldRow?.approvals?.pending?.length ?? 0} seenAt=${heldRow?.seenAt} completedAt=${heldRow?.completedAt}`)
  try {
    expect(heldRow?.approvals?.pending?.length).toBe(1)
    // The row holds a request only the companion's buttons (or the 5-minute fallback) can answer.
    await expect(row(page, 'Clean the build folder and rebuild').getByRole('button', { name: 'Approve', exact: true })).toBeVisible({ timeout: 3_000 })
    expect(['blocked', 'unread']).toContain(heldRow.state)
  } finally {
    child.kill()
    await done
  }
})

test('flow 4: a held Codex request that nobody answers times out, prints nothing, and the log says "asked (companion)"', async ({ page }) => {
  test.setTimeout(150_000)
  await openPanel(page)
  const payload = { hook_event_name: 'PermissionRequest', session_id: seed.codexIds.waiting, cwd: seed.docs, permission_mode: 'default', tool_name: 'Bash', tool_input: { command: 'make reindex' } }
  const { done } = hook('codex', payload)
  const held = await expect.poll(() => pendingFiles().length, { timeout: 10_000 }).toBe(1).then(() => true, () => false)
  note(`codex held=${held}`)
  if (held) {
    await page.getByLabel('Search every conversation').fill('Refactor the search index')
    const codexRow = row(page, 'Refactor the search index')
    const shown = await codexRow.getByRole('button', { name: 'Approve', exact: true }).isVisible({ timeout: 15_000 }).catch(() => false)
    note(`codex row shows buttons=${shown}; row text: ${(await codexRow.innerText()).replace(/\s+/g, ' ')}`)
  }
  const result = await done
  note(`codex timeout: exit ${result.code} after ${result.ms}ms, printed ${JSON.stringify(result.out)}; log: ${logTail()}`)
  expect(held).toBe(true)
  expect(result.out.trim()).toBe('')
  expect(result.ms).toBeGreaterThan(55_000)
  expect(logTail()).toMatch(/codex\s+asked \(companion\)/)
})

test('flow 4: in Auto-approve, a Read is approved by the hook itself and logged', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  await permissions(page).getByRole('radio', { name: 'Auto-approve' }).click()
  const confirm = permissions(page).getByRole('button', { name: 'Turn on' })
  if (await confirm.isVisible({ timeout: 1500 }).catch(() => false)) await confirm.click()
  await expect(permissions(page).getByRole('radio', { name: 'Auto-approve' })).toBeChecked()
  const payload = { hook_event_name: 'PermissionRequest', session_id: seed.ids.permission, cwd: seed.shop, permission_mode: 'default', tool_name: 'Read', tool_input: { file_path: path.join(seed.shop, 'agnostic-ai.yaml') } }
  const result = await hook('claude', payload).done
  note(`yolo Read: printed ${result.out.trim()}; log: ${logTail()}`)
  expect(result.out).toContain('"behavior":"allow"')
  expect(logTail()).toMatch(/claude\s+approved\s/)
  // Back to the safe default for the next specs.
  await permissions(page).getByRole('radio', { name: 'Supervised' }).click()
  await expect(permissions(page).getByRole('radio', { name: 'Supervised' })).toBeChecked()
})
