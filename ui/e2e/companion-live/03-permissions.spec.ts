import fs from 'node:fs'
import path from 'node:path'
import { test, expect, openPanel, openSettings, cli, tree, changed, readText, HOME, STATE, seed } from './live'

test.describe.configure({ mode: 'serial' })

const permissions = (page: any) => page.getByRole('region', { name: 'Settings' }).getByRole('group', { name: 'Permissions' })
const LOCAL_CONFIG = path.join(HOME, '.agnostic-ai', 'local', 'agnostic-ai.yaml')
const note = (line: string) => fs.appendFileSync(path.join(STATE, 'permissions-notes.txt'), line + '\n')

async function choose(page: any, label: string) {
  await openPanel(page)
  await openSettings(page)
  await permissions(page).getByRole('radio', { name: label }).click()
  const confirm = permissions(page).getByRole('button', { name: 'Turn on' })
  if (await confirm.isVisible({ timeout: 1500 }).catch(() => false)) await confirm.click()
  await expect(permissions(page).getByRole('radio', { name: label })).toBeChecked()
  // Reload: the choice comes back from the server, not the page's memory.
  await page.reload()
  await openSettings(page)
  await expect(permissions(page).getByRole('radio', { name: label })).toBeChecked()
}

function statusLines() {
  const status = cli(['approvals', 'status'])
  note(`--- approvals status\n${status}`)
  return status
}

test('flow 4: Ask me writes mode ask and the CLI and menu agree', async ({ page }) => {
  await choose(page, 'Ask me')
  const config = readText(LOCAL_CONFIG) + readText(path.join(HOME, '.agnostic-ai', 'agnostic-ai.yaml'))
  expect(/mode: ask/.test(config) || !/mode:/.test(config)).toBe(true)
  const status = statusLines()
  expect(status).toMatch(/claude\s+ask/)
  expect(status).toMatch(/codex\s+ask/)
  await expect(permissions(page)).not.toContainText('need setup')
  // With no approvals block, ask is the default: sync writes no mode key, so the menu offers no setup for it.
  expect(status).toMatch(/claude\s+ask, from default/)
  expect(status).not.toMatch(/run sync --scope user to write/)
  await expect(permissions(page)).not.toContainText('own auto mode')
})

test('flow 4: Let the tool\'s reviewer decide writes mode review; status lines match', async ({ page }) => {
  await choose(page, "Let the tool's reviewer decide")
  expect(readText(LOCAL_CONFIG)).toMatch(/mode: review/)
  const status = statusLines()
  expect(status).toMatch(/claude\s+review/)
  expect(status).toMatch(/codex\s+review/)
  const menu = (await permissions(page).innerText()).replace(/\s+/g, ' ')
  note(`--- menu after review\n${menu}`)
  // Before setup the CLI falls back to ask and the menu must say setup is needed.
  if (/falls back to ask/.test(status)) await expect(permissions(page)).toContainText(/need setup|Setup required/)
})

test('flow 4: Approve every call for me writes mode yolo; status lines match', async ({ page }) => {
  await choose(page, 'Approve every call for me')
  expect(readText(LOCAL_CONFIG)).toMatch(/mode: yolo/)
  const status = statusLines()
  expect(status).toMatch(/claude\s+yolo/)
  expect(status).toMatch(/codex\s+yolo/)
  const menu = (await permissions(page).innerText()).replace(/\s+/g, ' ')
  note(`--- menu after yolo\n${menu}`)
  if (/falls back to ask: the hook is not installed/.test(status)) await expect(permissions(page)).toContainText('Claude Code and Codex need setup.')
})

test('flow 4: Finish setup lists the files it changes, and applying changes exactly those', async ({ page }) => {
  await openPanel(page)
  await openSettings(page)
  await permissions(page).getByRole('button', { name: 'Finish setup…' }).click()
  const sheet = permissions(page).getByRole('group', { name: 'Finish setup?' })
  await expect(sheet).toBeVisible()
  const listed = (await sheet.getByRole('listitem').allInnerTexts()).map((text: string) => text.trim())
  note(`--- finish setup lists\n${listed.join('\n')}`)
  expect(listed.length).toBeGreaterThan(0)
  const listedPaths = listed.map((line: string) => line.replace(/^(create|update|change|modify|delete|remove)\s+/, ''))
  const before = tree(HOME)
  await sheet.getByRole('button', { name: 'Apply' }).click()
  await expect(sheet).toBeHidden({ timeout: 60_000 })
  await expect(permissions(page)).not.toContainText('need setup', { timeout: 30_000 })
  const after = tree(HOME)
  const touched = changed(before, after)
    .map((file) => path.join(HOME, file))
    // The server's own bookkeeping, and the transcripts, sessions and approvals data the run writes, are not tool settings.
    .filter((file) => !/conversation-marks|\.lock$|\/projects\/|\/sessions\/|companion\.live|\/mailbox\/|companion(?:-state)?\.json$|decisions\.jsonl$/.test(file))
  note(`--- files changed by apply\n${touched.join('\n')}`)
  const real = (p: string) => fs.realpathSync(p)
  expect(touched.map(real).sort()).toEqual(listedPaths.filter((p: string) => fs.existsSync(p)).map(real).sort())
  const status = statusLines()
  expect(status).toMatch(/claude\s+yolo, from approvals\.mode; through the PermissionRequest hook/)
  note(`--- menu after setup\n${(await permissions(page).innerText()).replace(/\s+/g, ' ')}`)
  const settings = JSON.parse(readText(path.join(HOME, '.claude', 'settings.json')))
  expect(JSON.stringify(settings.hooks?.PermissionRequest ?? [])).toContain('agnostic-ai hook approve --target claude')
  expect(readText(path.join(HOME, '.codex', 'hooks.json'))).toContain('agnostic-ai hook approve --target codex')
})

test('flow 4: switching back to Ask me says what it removes and leaves no approving hook behind', async ({ page }) => {
  const before = tree(HOME)
  await choose(page, 'Ask me')
  const menu = (await permissions(page).innerText()).replace(/\s+/g, ' ')
  note(`--- menu after back to ask\n${menu}`)
  const after = tree(HOME)
  const touched = changed(before, after).filter((file) => !/conversation-marks|\.lock$|\/projects\/|\/sessions\/|companion\.live|\/mailbox\//.test(file))
  note(`--- files changed by back to ask\n${touched.join('\n')}`)
  const status = statusLines()
  expect(status).toMatch(/claude\s+ask/)
  expect(status).toMatch(/codex\s+ask/)
  // In ask mode the hook may stay (it asks); nothing may approve on its own.
  const payload = JSON.stringify({ hook_event_name: 'PermissionRequest', session_id: seed.ids.permission, cwd: seed.shop, permission_mode: 'default', tool_name: 'Read', tool_input: { file_path: path.join(seed.shop, 'agnostic-ai.yaml') } })
  const out = cli(['hook', 'approve', '--target', 'claude'], { input: payload })
  note(`--- hook in ask mode printed: ${JSON.stringify(out)}`)
  expect(out).not.toContain('"behavior":"allow"')
})

test('flow 4: an explicit Ask me leaves the Claude Code key to a sync, says so, and Finish setup writes it', async ({ page }) => {
  await choose(page, 'Ask me')
  const settingsFile = path.join(HOME, '.claude', 'settings.json')
  const defaultMode = () => {
    const text = readText(settingsFile)
    return text ? JSON.parse(text).permissions?.defaultMode : undefined
  }
  note(`--- claude permissions.defaultMode after explicit ask: ${JSON.stringify(defaultMode())}`)
  expect(defaultMode()).toBeUndefined()
  const status = statusLines()
  expect(status).toMatch(/claude\s+ask, from approvals\.mode/)
  expect(status).toMatch(/permissions\.defaultMode is unset in [\s\S]*?run sync --scope user to write/)
  note(`--- menu after explicit ask\n${(await permissions(page).innerText()).replace(/\s+/g, ' ')}`)
  await expect(permissions(page)).toContainText('Claude Code may still answer prompts with its own auto mode until you finish setup.')

  await permissions(page).getByRole('button', { name: 'Finish setup…' }).click()
  const sheet = permissions(page).getByRole('group', { name: 'Finish setup?' })
  await expect(sheet).toBeVisible()
  note(`--- finish setup under explicit ask lists\n${(await sheet.getByRole('listitem').allInnerTexts()).join('\n')}`)
  await sheet.getByRole('button', { name: 'Apply' }).click()
  try {
    await expect.poll(defaultMode, { timeout: 60_000 }).toBe('default')
    expect(statusLines()).not.toMatch(/permissions\.defaultMode is unset/)
    await expect(permissions(page)).not.toContainText('own auto mode', { timeout: 10_000 })
    await page.reload()
    await openSettings(page)
    await expect(permissions(page).getByRole('radio', { name: 'Ask me' })).toBeChecked()
    await expect(permissions(page)).not.toContainText('own auto mode')
  } finally {
    // Later specs expect the key unset, as the seed left it.
    const settings = JSON.parse(readText(settingsFile) || '{}')
    if (settings.permissions) delete settings.permissions.defaultMode
    fs.writeFileSync(settingsFile, JSON.stringify(settings, null, 2) + '\n')
  }
})
