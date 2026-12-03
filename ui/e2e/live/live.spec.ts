import { expect, test, type Page } from '@playwright/test'
import type { ChildProcess } from 'node:child_process'
import { execFile, spawn } from 'node:child_process'
import { mkdir, mkdtemp, readdir, readFile, rm, stat, symlink, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { createServer } from 'node:net'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'
import { findingDetails, selectTab } from '../helpers'

const run = promisify(execFile)
const uiRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..')
const binary = resolve(process.env.AGNOSTIC_E2E_BIN ?? join(uiRoot, '..', process.platform === 'win32' ? 'agnostic-ai.exe' : 'agnostic-ai'))

async function put(file: string, body: string) {
  await mkdir(dirname(file), { recursive: true })
  await writeFile(file, body)
}

async function projectFiles(root: string) {
  const files: Record<string, { bytes: string; mode: number }> = {}
  async function visit(directory: string, prefix = '') {
    const entries = await readdir(directory, { withFileTypes: true })
    for (const entry of entries.sort((a, b) => a.name.localeCompare(b.name))) {
      const relative = prefix + entry.name
      if (relative === '.agnostic-ai/.command-lock') continue
      const file = join(directory, entry.name)
      if (entry.isDirectory()) await visit(file, relative + '/')
      else files[relative] = { bytes: (await readFile(file)).toString('base64'), mode: (await stat(file)).mode & 0o777 }
    }
  }
  await visit(root)
  return files
}

async function stop(child: ChildProcess) {
  if (child.exitCode !== null || child.signalCode !== null) return
  await new Promise<void>((done) => {
    const timer = setTimeout(() => child.kill('SIGKILL'), 3_000)
    child.once('exit', () => { clearTimeout(timer); done() })
    child.kill('SIGTERM')
  })
}

async function serverURL(server: ChildProcess) {
  return new Promise<string>((accept, reject) => {
    let output = ''
    const timer = setTimeout(() => reject(new Error(`Server did not start: ${output}`)), 15_000)
    server.once('error', (error) => { clearTimeout(timer); reject(error) })
    server.once('exit', (code) => { clearTimeout(timer); reject(new Error(`Server exited ${code}: ${output}`)) })
    server.stderr?.on('data', (data) => { output += data.toString() })
    server.stdout?.on('data', (data) => {
      output += data.toString()
      const match = output.match(/http:\/\/127\.0\.0\.1:\d+\//)
      if (match) { clearTimeout(timer); accept(match[0]) }
    })
  })
}

async function availablePort() {
  const listener = createServer()
  return new Promise<number>((accept, reject) => {
    listener.once('error', reject)
    listener.listen(0, '127.0.0.1', () => {
      const address = listener.address()
      if (!address || typeof address === 'string') { listener.close(); reject(new Error('No test port')); return }
      listener.close((error) => error ? reject(error) : accept(address.port))
    })
  })
}

async function fixture(userLevel = false, allowedOrigins: string[] = [], gitRepository = false) {
  const temporary = await mkdtemp(join(tmpdir(), 'agnostic-ui-live-'))
  const project = join(temporary, 'project')
  const home = join(temporary, 'global')
  const userHome = join(temporary, 'user')
  const root = userLevel ? home : project
  const sources = userLevel ? home : join(project, '.agnostic-ai')
  const config = join(root, 'agnostic-ai.yaml')
  const settings = join(sources, 'settings', 'native.yaml')
  const localSettings = join(sources, 'local', 'settings', 'native.yaml')
  const configBytes = '# Keep this layout.\nversion: 1\ntargets:\n    - claude # team tool\nbuiltins: []\n'
  const sharedBytes = '# Shared settings.\nname: native\nx-claude:\n    verbose: false\n'
  const localBytes = '# Personal settings.\nname: native\nx-claude:\n    alwaysThinkingEnabled: true\n'
  const env = {
    ...process.env,
    AGNOSTIC_AI_HOME: home,
    AGNOSTIC_AI_NO_UPDATE_CHECK: '1',
    AGNOSTIC_AI_TARGET: '',
    HOME: userHome,
    USERPROFILE: userHome,
    LOCALAPPDATA: join(temporary, 'cache'),
    XDG_CACHE_HOME: join(temporary, 'cache'),
    NO_COLOR: '1',
  }
  let child: ChildProcess | undefined
  const close = async () => {
    if (child) await stop(child)
    if (!temporary.startsWith(join(tmpdir(), 'agnostic-ui-live-'))) throw new Error('Unexpected fixture directory')
    console.log(`Removing test fixture ${temporary}`)
    await rm(temporary, { recursive: true, force: true })
  }
  try {
    await mkdir(project, { recursive: true })
    await mkdir(home, { recursive: true })
    await mkdir(userHome, { recursive: true })
    await put(config, configBytes)
    await put(settings, sharedBytes)
    await put(localSettings, localBytes)
    await put(join(sources, 'agents', 'reviewer.md'), '---\nname: reviewer\ndescription: Review changes.\ntools: [Read]\n---\nReview one change.\n')
    if (userLevel) {
      await put(config, configBytes.replace('builtins: []', 'builtins: [memory]'))
      await put(join(home, 'local', 'agnostic-ai.yaml'), 'builtins: [memory]\n')
    } else {
      await put(join(project, 'fixture-marker'), 'selected project\n')
      await put(join(project, 'fake-mcp.mjs'), `import {createInterface} from 'node:readline';
import {readFileSync} from 'node:fs';
if(readFileSync('fixture-marker','utf8')!=='selected project\\n')process.exit(2);
createInterface({input:process.stdin}).on('line',line=>{
 const message=JSON.parse(line);if(message.id===undefined)return;
 const result=message.method==='initialize'
  ?{protocolVersion:'2025-03-26',capabilities:{tools:{}},serverInfo:{name:'fixture',version:'1'}}
  :{tools:[{name:'workspace-tool',description:'A local test tool.',inputSchema:{type:'object',properties:{}}}]};
 process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:message.id,result})+'\\n');
});\n`)
      await put(join(sources, 'mcps', 'fixture.yaml'), `name: fixture\ncommand: ${JSON.stringify(process.execPath)}\nargs: [fake-mcp.mjs]\n`)
      const listed = await run(binary, ['mcp', 'tools', '--dir', project, '--timeout', '3s', '--json'], { cwd: temporary, env, timeout: 10_000 })
      expect(listed.stdout).toContain('workspace-tool')
      if (gitRepository) await run('git', ['init', '--quiet'], { cwd: project, env })
      await run(binary, ['sync'], { cwd: project, env })
    }
    const args = ['serve', '--addr', '127.0.0.1:0', ...allowedOrigins.flatMap((origin) => ['--allow-origin', origin]), ...(userLevel ? ['--scope', 'user'] : ['--dir', project])]
    child = spawn(binary, args, { cwd: temporary, env, stdio: ['ignore', 'pipe', 'pipe'] })
    const url = await serverURL(child)
    // Opens the page as `view --scope user` does, through an unlock file, so
    // the tab gets the session key that adding a hook or MCP server needs.
    const unlock = async (page: Page) => {
      const offer = await fetch(`${url}api/session/offer`, { method: 'POST', headers: { 'Content-Type': 'application/json' } })
      expect(offer.status).toBe(200)
      const { file } = await offer.json() as { file: string }
      const code = /#unlock=([0-9a-f]+)/.exec(await readFile(file, 'utf8'))?.[1]
      expect(code).toBeTruthy()
      await page.goto(`${url}unlock#unlock=${code}`)
      await expect.poll(() => page.evaluate(() => sessionStorage.getItem('agnostic-ai.session'))).toBeTruthy()
    }
    return { root, userHome, url, env, config, configBytes, settings, sharedBytes, localSettings, localBytes, unlock, close }
  } catch (error) {
    await close()
    throw error
  }
}

async function voiceScreenshot(page: Page, path: string) {
  await page.mouse.move(1, 1)
  await page.evaluate(() => {
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
    window.scrollTo(0, 0)
  })
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0)
  await page.screenshot({ path, fullPage: true, animations: 'disabled' })
}

test('live user-level voice saves false, mode and language, then removes its empty scaffold', async ({ page }, testInfo) => {
  const f = await fixture(true)
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    const spec = join(f.root, 'settings', 'defaults.yaml')
    const native = join(f.userHome, '.claude', 'settings.json')
    const original = '{"voice":{"enabled":false},"theme":"dark"}\n'
    await mkdir(dirname(native), { recursive: true })
    await writeFile(native, original, { mode: 0o600 })
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByRole('button', { name: 'User (every project)', exact: true }).click()
    await page.getByText('Unconfigured fields', { exact: false }).click()
    const voice = page.locator('.field-row').filter({ has: page.getByText('Voice dictation', { exact: true }) })
    const mode = page.locator('.field-row').filter({ has: page.getByText('Voice mode', { exact: true }) })
    const language = page.locator('.field-row').filter({ has: page.getByText('Voice language', { exact: true }) })
    await voice.getByRole('switch', { name: 'Voice dictation value' }).click()
    await voice.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(voice.getByRole('button', { name: 'Clear', exact: true })).toBeVisible()
    await expect.poll(() => readFile(spec, 'utf8')).toContain('enabled: true')
    expect(await readFile(spec, 'utf8')).toMatch(/^# Created by agnostic-ai serve\./)
    await voice.getByRole('switch').click()
    await voice.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(spec, 'utf8')).toContain('enabled: false')
    await expect(voice.getByRole('switch')).not.toBeChecked()
    await mode.getByRole('combobox', { name: 'Voice mode value' }).selectOption('tap')
    await mode.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(spec, 'utf8')).toContain('mode: tap')
    await language.getByRole('textbox', { name: 'Voice language value' }).fill('es')
    await language.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(spec, 'utf8')).toContain('language: es')
    for (const field of [voice, mode, language]) await expect(field).toContainText('Run agnostic-ai sync --scope user to apply.')
    await voiceScreenshot(page, testInfo.outputPath('voice-global-desktop.png'))
    await page.setViewportSize({ width: 390, height: 844 })
    await voiceScreenshot(page, testInfo.outputPath('voice-global-mobile.png'))
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    for (const [field, member] of [[voice, 'enabled'], [mode, 'mode']] as const) {
      await field.getByRole('button', { name: 'Clear', exact: true }).click()
      await expect.poll(() => readFile(spec, 'utf8')).not.toContain(`${member}:`)
    }
    await language.getByRole('button', { name: 'Clear', exact: true }).click()
    await expect(language.getByText('Not set', { exact: true })).toBeVisible()
    await expect(readFile(spec, 'utf8')).rejects.toMatchObject({ code: 'ENOENT' })
    expect(await readFile(native, 'utf8')).toBe(original)
    expect((await stat(native)).mode & 0o777).toBe(0o600)
  } finally {
    await f.close()
  }
})

test('live project voice stays read-only when empty or configured and rejects both edit endpoints', async ({ page, request }, testInfo) => {
  const f = await fixture()
  try {
    const reason = 'Voice is written only by sync --scope user. Open Settings in agnostic-ai ui --scope user.'
    for (const configured of [false, true]) {
      if (configured) await put(f.settings, f.sharedBytes + 'voice:\n  enabled: false\n  mode: hold\n  language: es\n')
      await page.goto(`${f.url}?view=settings&tab=preferences`)
      await page.getByRole('button', { name: 'Project (committed)', exact: true }).click()
      if (!configured) await page.getByText('Unconfigured fields', { exact: false }).click()
      for (const label of ['Voice dictation', 'Voice mode', 'Voice language']) {
        const field = page.locator('.field-row').filter({ has: page.getByText(label, { exact: true }) })
        await expect(field).toContainText(reason)
        await expect(field.getByRole('switch')).toHaveCount(0)
        await expect(field.getByRole('textbox')).toHaveCount(0)
        await expect(field.getByRole('combobox')).toHaveCount(0)
      }
    }
    const before = await readFile(f.settings, 'utf8')
    for (const [key, value] of [['voice.enabled', false], ['voice.mode', 'tap'], ['voice.language', 'fr']] as const) {
      for (const next of [value, null]) {
        const response = await request.post(new URL('/api/edit/field', f.url).href, { data: { audience: 'shared', key, target: 'all', value: next } })
        expect(response.status()).toBe(400)
      }
      for (const next of [false, null]) {
        const response = await request.post(new URL('/api/edit/value', f.url).href, { data: { audience: 'shared', path: '.agnostic-ai/settings/native.yaml', key, value: next } })
        expect(response.status()).toBe(400)
      }
    }
    expect(await readFile(f.settings, 'utf8')).toBe(before)
    await voiceScreenshot(page, testInfo.outputPath('voice-project-desktop.png'))
    await page.setViewportSize({ width: 390, height: 844 })
    await voiceScreenshot(page, testInfo.outputPath('voice-project-mobile.png'))
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  } finally {
    await f.close()
  }
})

const rulesGroup = (page: Page, label: string) => page.getByRole('group', { name: label, exact: true })
const alsoRow = (page: Page, label: string) => page.locator('.authority-also-row').filter({ has: page.getByText(label, { exact: true }) })

async function addRuleTo(page: Page, list: string) {
  await page.getByRole('button', { name: 'Add a rule', exact: true }).click()
  await page.getByRole('menuitem', { name: list, exact: true }).click()
}

test('live Authority previews source changes, saves rules, and applies them on the next sync', async ({ page }, testInfo) => {
  const f = await fixture(false, [], true)
  try {
    const original = '# Shared settings.\nname: native\npermissions:\n    deny: [edit(.env)] # Keep this rule.\nx-claude:\n    verbose: false\n'
    await put(f.settings, original)
    const nativeFile = join(f.root, '.claude', 'settings.json')
    const nativeBefore = await readFile(nativeFile, 'utf8')
    await page.goto(`${f.url}?view=authority`)
    const row = rulesGroup(page, 'Ask first')
    await addRuleTo(page, 'Ask first')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push *)\nread(private/**)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    const preview = row.getByRole('region', { name: 'Ask first change preview' })
    await expect(preview).toContainText('.agnostic-ai/settings/native.yaml')
    expect(await readFile(f.settings, 'utf8')).toBe(original)
    expect(await readFile(nativeFile, 'utf8')).toBe(nativeBefore)
    await page.screenshot({ path: testInfo.outputPath('permission-preview-desktop.png'), animations: 'disabled' })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme: 'dark' })
    await expect(preview.getByRole('button', { name: 'Apply', exact: true })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await page.screenshot({ path: testInfo.outputPath('permission-preview-mobile.png'), animations: 'disabled' })
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved')).toContainText('Run agnostic-ai sync')
    const saved = await readFile(f.settings, 'utf8')
    expect(saved).toContain('# Shared settings.')
    expect(saved).toContain('deny: [edit(.env)] # Keep this rule.')
    expect(saved).toContain('shell(git push *)')
    expect(await readFile(nativeFile, 'utf8')).toBe(nativeBefore)
    await page.reload()
    await expect(row).toContainText('read(private/**)')
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const native = JSON.parse(await readFile(nativeFile, 'utf8'))
    expect(native.permissions.ask).toEqual(expect.arrayContaining(['Bash(git push *)', 'Read(private/**)']))
    expect(native.permissions.deny).toContain('Edit(.env)')
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
  } finally { await f.close() }
})

test('live Authority sets protected paths, keeps a project deny for a local block, and leaves the mode to user-level settings', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    const original = '# Shared settings.\nname: native\npermissions:\n    deny: [edit(.env)] # Keep this rule.\nx-claude:\n    verbose: false\n'
    await put(f.settings, original)
    await page.goto(`${f.url}?view=authority`)
    const mode = alsoRow(page, 'Default permission mode')
    await expect(mode).toContainText('Applies through user-level sync only. Set it in user-level settings.')
    await expect(mode.getByRole('button', { name: 'Open user-level view', exact: true })).toBeVisible()
    await expect(mode.getByRole('combobox')).toHaveCount(0)

    const guarded = alsoRow(page, 'Protected paths')
    await guarded.getByRole('button', { name: 'Add paths', exact: true }).click()
    await guarded.getByRole('textbox', { name: 'Paths to protect', exact: true }).fill('.github/**\n\ncomposer.lock')
    await guarded.getByRole('combobox', { name: 'Protected paths decision', exact: true }).selectOption('deny')
    await guarded.getByRole('textbox', { name: 'Protected paths reason', exact: true }).fill('CI and the lock file change only on purpose.')
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    const preview = guarded.getByRole('region', { name: 'Protected paths change preview' })
    await expect(preview).toContainText('Project (committed)')
    await expect(preview).toContainText('+protected:')
    expect(await readFile(f.settings, 'utf8')).toBe(original)
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved .banner-title')).toHaveText('Saved .agnostic-ai/settings/native.yaml')
    await expect(page.locator('.permission-saved')).toContainText('Run agnostic-ai sync')
    await expect.poll(() => readFile(f.settings, 'utf8')).toBe(original + 'protected:\n  paths:\n    - .github/**\n    - composer.lock\n  decision: deny\n  reason: CI and the lock file change only on purpose.\n')

    await page.reload()
    await expect(guarded).toHaveClass(/is-set/)
    await expect(guarded).toContainText('composer.lock')

    await put(f.localSettings, f.localBytes + 'protected:\n    paths: [notes/]\n')
    await page.reload()
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    await guarded.getByRole('button', { name: 'Edit paths', exact: true }).click()
    await expect(guarded.getByRole('textbox', { name: 'Paths to protect', exact: true })).toHaveValue('notes/')
    await expect(guarded.getByRole('combobox', { name: 'Protected paths decision', exact: true })).toHaveValue('deny')
    await expect(guarded.getByRole('textbox', { name: 'Protected paths reason', exact: true })).toHaveValue('CI and the lock file change only on purpose.')
    await guarded.getByRole('textbox', { name: 'Protected paths reason', exact: true }).fill('My notes.')
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(preview).toContainText('Local (not committed)')
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.localSettings, 'utf8')).toContain('protected:\n  paths:\n    - notes/\n  reason: My notes.\n')
    await run('git', ['check-ignore', '-q', '.agnostic-ai/local/settings/native.yaml'], { cwd: f.root, env: f.env })

    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const native = JSON.parse(await readFile(join(f.root, '.claude', 'settings.json'), 'utf8'))
    expect(native.permissions.deny).toEqual(expect.arrayContaining(['Edit(.env)', 'Edit(/notes/**)']))
    expect(native.permissions.ask ?? []).not.toContain('Edit(/notes/**)')
  } finally { await f.close() }
})

test('live Authority rejects a stale protected paths draft after another save refreshes the page', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    const base = '# Shared settings.\nname: native\nx-claude:\n    verbose: false\n'
    await put(f.settings, base + 'protected:\n    paths: [vendor]\n')
    await page.goto(`${f.url}?view=authority`)
    const guarded = alsoRow(page, 'Protected paths')
    await guarded.getByRole('button', { name: 'Edit paths', exact: true }).click()
    await guarded.getByRole('textbox', { name: 'Paths to protect', exact: true }).fill('mine/')
    const changed = base + 'protected:\n    paths: [theirs/]\n'
    await put(f.settings, changed)
    const ask = rulesGroup(page, 'Ask first')
    await addRuleTo(page, 'Ask first')
    await ask.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push *)')
    await ask.getByRole('button', { name: 'Preview', exact: true }).click()
    await ask.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(guarded).toContainText('theirs/')
    await expect(guarded.getByRole('textbox', { name: 'Paths to protect', exact: true })).toHaveValue('mine/')
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(guarded.getByRole('alert')).toContainText('changed after editing began')
    expect(await readFile(f.settings, 'utf8')).toContain('paths: [theirs/]')
    await guarded.getByRole('button', { name: 'Reload', exact: true }).click()
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await guarded.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.settings, 'utf8')).toContain('paths:\n    - mine/\n')
  } finally { await f.close() }
})

test('live Authority rejects a local protected paths draft when the project block it inherits changes', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    const base = '# Shared settings.\nname: native\nx-claude:\n    verbose: false\n'
    await put(f.settings, base + 'protected:\n    paths: [vendor]\n')
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const guarded = alsoRow(page, 'Protected paths')
    await guarded.getByRole('button', { name: 'Edit paths', exact: true }).click()
    await expect(guarded.getByRole('textbox', { name: 'Paths to protect', exact: true })).toHaveValue('vendor')
    await guarded.getByRole('textbox', { name: 'Protected paths reason', exact: true }).fill('Mine.')
    await put(f.settings, base + 'protected:\n    paths: [vendor, .github/**]\n')
    const ask = rulesGroup(page, 'Ask first')
    await addRuleTo(page, 'Ask first')
    await ask.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push *)')
    await ask.getByRole('button', { name: 'Preview', exact: true }).click()
    await ask.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved')).toBeVisible()
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(guarded.getByRole('alert')).toContainText('inherits changed after editing began')
    expect(await readFile(f.localSettings, 'utf8')).not.toContain('protected')
    await guarded.getByRole('button', { name: 'Cancel', exact: true }).click()
    await guarded.getByRole('button', { name: 'Edit paths', exact: true }).click()
    await expect(guarded.getByRole('textbox', { name: 'Paths to protect', exact: true })).toHaveValue('vendor\n.github/**')
    await guarded.getByRole('textbox', { name: 'Protected paths reason', exact: true }).fill('Mine.')
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await guarded.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.localSettings, 'utf8')).toMatch(/\nprotected:\n {2}reason: Mine\.\n$/)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const native = JSON.parse(await readFile(join(f.root, '.claude', 'settings.json'), 'utf8'))
    expect(native.permissions.ask).toEqual(expect.arrayContaining(['Edit(/vendor)', 'Edit(/.github/**)']))
  } finally { await f.close() }
})

test('live Authority adds, edits, and resets the first local protected block with no settings spec', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const guarded = alsoRow(page, 'Protected paths')
    const source = join(f.root, '.agnostic-ai', 'local', 'settings', 'permissions.yaml')
    await guarded.getByRole('button', { name: 'Add paths', exact: true }).click()
    await guarded.getByRole('textbox', { name: 'Paths to protect', exact: true }).fill('notes/')
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await guarded.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(source, 'utf8').catch(() => '')).toContain('- notes/')
    await guarded.getByRole('button', { name: 'Edit paths', exact: true }).click()
    await expect(guarded.getByRole('textbox', { name: 'Paths to protect', exact: true })).toHaveValue('notes/')
    await guarded.getByRole('textbox', { name: 'Paths to protect', exact: true }).fill('notes/\ndrafts/')
    await guarded.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(guarded.getByRole('region', { name: 'Protected paths change preview' })).toContainText('.agnostic-ai/local/settings/permissions.yaml')
    await guarded.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(source, 'utf8').catch(() => '')).toContain('- drafts/')
    await guarded.getByRole('button', { name: 'Reset to project paths', exact: true }).click()
    await guarded.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(guarded.getByRole('button', { name: 'Add paths', exact: true })).toBeVisible()
    await expect.poll(async () => (await readFile(source, 'utf8').catch(() => '')).includes('protected')).toBe(false)
    await expect(guarded.getByRole('alert')).toHaveCount(0)
  } finally { await f.close() }
})

test('live user Authority sets the default permission mode and user-level sync writes it for Claude', async ({ page }) => {
  const f = await fixture(true)
  try {
    await page.goto(`${f.url}?view=authority`)
    const mode = alsoRow(page, 'Default permission mode')
    const modeValue = mode.getByRole('combobox', { name: 'Default permission mode value', exact: true })
    await expect(modeValue.locator('option')).toHaveText(['Choose a value', 'default', 'manual', 'acceptEdits', 'plan', 'auto', 'dontAsk', 'bypassPermissions'])
    await modeValue.selectOption('plan')
    await mode.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(mode.getByRole('alert')).toContainText('needs a tab opened with agnostic-ai view --scope user')
    expect(await readFile(f.settings, 'utf8')).not.toContain('default-mode')
    await f.unlock(page)
    await page.goto(`${f.url}?view=authority`)
    await modeValue.selectOption('plan')
    await mode.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved .banner-title')).toHaveText('Saved settings/native.yaml')
    await expect(page.locator('.permission-saved')).toContainText('Run agnostic-ai sync --scope user')
    await expect.poll(() => readFile(f.settings, 'utf8')).toMatch(/^# Shared settings\.\nname: native\nx-claude:\n {4}verbose: false\npermissions:\n {2,4}default-mode: plan\n$/)
    await page.reload()
    await expect(modeValue).toHaveValue('plan')
    await expect(mode).toHaveClass(/is-set/)
    const guarded = alsoRow(page, 'Protected paths')
    await expect(guarded).toContainText('sync --scope user does not write protected paths')

    await run(binary, ['sync', '--scope', 'user', '--only', 'claude'], { cwd: f.root, env: f.env })
    const native = JSON.parse(await readFile(join(f.userHome, '.claude', 'settings.json'), 'utf8'))
    expect(native.permissions.defaultMode).toBe('plan')
  } finally { await f.close() }
})

test('live user Authority updates and resets a local mode set in one of several settings specs', async ({ page }) => {
  const f = await fixture(true)
  try {
    await put(join(f.root, 'settings', 'a.yaml'), 'name: a\npermissions:\n    allow: [read]\n')
    await put(f.localSettings, f.localBytes + 'permissions:\n    default-mode: bypassPermissions\n')
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const mode = alsoRow(page, 'Default permission mode')
    await mode.getByRole('combobox', { name: /Override file/ }).selectOption('settings/native.yaml')
    const modeValue = mode.getByRole('combobox', { name: 'Default permission mode value', exact: true })
    await expect(modeValue).toHaveValue('bypassPermissions')
    await modeValue.selectOption('plan')
    await mode.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.localSettings, 'utf8')).toContain('default-mode: plan\n')
    await expect(mode.getByRole('alert')).toHaveCount(0)
    await mode.getByRole('button', { name: 'Reset to the user value', exact: true }).click()
    await expect.poll(() => readFile(f.localSettings, 'utf8')).toBe(f.localBytes)
    await expect(mode.getByRole('alert')).toHaveCount(0)
  } finally { await f.close() }
})

test('live user Authority creates, updates, and resets the first local mode with no settings spec', async ({ page }) => {
  const f = await fixture(true)
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    await f.unlock(page)
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const mode = alsoRow(page, 'Default permission mode')
    const modeValue = mode.getByRole('combobox', { name: 'Default permission mode value', exact: true })
    const source = join(f.root, 'local', 'settings', 'permissions.yaml')
    await modeValue.selectOption('plan')
    await mode.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(source, 'utf8').catch(() => '')).toMatch(/default-mode: plan\n/)
    await expect(modeValue).toHaveValue('plan')
    // The page reloads after Save; a choice made before that reload is lost.
    await expect(mode.getByRole('button', { name: 'Apply', exact: true })).toBeDisabled()
    await modeValue.selectOption('acceptEdits')
    await mode.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(source, 'utf8').catch(() => '')).toMatch(/default-mode: acceptEdits\n/)
    await expect(mode.getByRole('alert')).toHaveCount(0)
    await mode.getByRole('button', { name: 'Reset to the user value', exact: true }).click()
    await expect.poll(() => readFile(source, 'utf8').catch(() => '')).not.toContain('default-mode')
    await expect(mode.getByRole('alert')).toHaveCount(0)
  } finally { await f.close() }
})

test('live Authority replaces one personal list and resets it without changing other settings', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    const shared = '# Shared settings.\nname: native\npermissions:\n    ask: [shell(git push *)]\n    deny: [edit(.env)]\nx-claude:\n    verbose: false\n'
    await put(f.settings, shared)
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const row = rulesGroup(page, 'Ask first')
    await row.getByRole('button', { name: /^Edit rule / }).first().click()
    await expect(row.getByRole('textbox', { name: 'Ask first rules', exact: true })).toHaveValue('shell(git push *)')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push origin main)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    const preview = row.getByRole('region', { name: 'Ask first change preview' })
    await expect(preview).toContainText('Local (not committed)')
    await expect(preview).toContainText('.agnostic-ai/local/settings/native.yaml')
    expect(await readFile(f.localSettings, 'utf8')).toBe(f.localBytes)
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(row).toContainText('local overrides this file’s project rules.')
    expect(await readFile(f.settings, 'utf8')).toBe(shared)
    expect(await readFile(f.localSettings, 'utf8')).toContain('alwaysThinkingEnabled: true')
    await run('git', ['check-ignore', '-q', '.agnostic-ai/local/settings/native.yaml'], { cwd: f.root, env: f.env })
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const native = JSON.parse(await readFile(join(f.root, '.claude', 'settings.json'), 'utf8'))
    expect(native.permissions.ask).toEqual(['Bash(git push origin main)'])
    expect(native.permissions.deny).toEqual(['Edit(.env)'])
    await page.reload()
    await row.getByRole('button', { name: 'Reset to the project rules', exact: true }).click()
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(row.locator('.authority-scope')).toHaveText(['Project'])
    expect(await readFile(f.localSettings, 'utf8')).toBe(f.localBytes)
    expect(await readFile(f.settings, 'utf8')).toBe(shared)
  } finally { await f.close() }
})

test('live Authority rejects a changed preview and preserves the rule draft for a new preview', async ({ page }) => {
  const f = await fixture()
  try {
    await page.goto(`${f.url}?view=authority`)
    const row = rulesGroup(page, 'Ask first')
    await addRuleTo(page, 'Ask first')
    const textbox = row.getByRole('textbox', { name: 'Ask first rules', exact: true })
    await textbox.fill('shell(git push *)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(row.getByRole('region', { name: 'Ask first change preview' })).toBeVisible()
    const external = f.sharedBytes + '# Added from another editor.\n'
    await put(f.settings, external)
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(row.getByRole('alert')).toContainText('changed')
    await expect(textbox).toHaveValue('shell(git push *)')
    expect(await readFile(f.settings, 'utf8')).toBe(external)
    await row.getByRole('button', { name: 'Reload', exact: true }).click()
    await expect(row.getByRole('status')).toContainText('Your draft is kept')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved')).toContainText('Saved')
    expect(await readFile(f.settings, 'utf8')).toContain('# Added from another editor.')
    expect(await readFile(f.settings, 'utf8')).toContain('shell(git push *)')
  } finally { await f.close() }
})

test('live Authority selects a personal-only list by declared spec across multiple settings files', async ({ page }) => {
  const f = await fixture()
  try {
    await put(f.settings, 'name: workspace\nx-claude:\n  verbose: false\n')
    await put(f.localSettings, 'name: workspace\npermissions:\n  ask: [shell(git push origin main)]\nx-claude:\n  alwaysThinkingEnabled: true\n')
    await put(join(f.root, '.agnostic-ai', 'settings', 'other.yaml'), 'name: other\neffort: high\n')
    await page.goto(`${f.url}?view=authority`)
    const row = rulesGroup(page, 'Ask first')
    await row.getByLabel('Settings file for Ask first').selectOption('.agnostic-ai/settings/native.yaml')
    await row.getByRole('button', { name: 'View local settings' }).click()
    await row.getByRole('button', { name: /^Edit rule / }).first().click()
    await expect(row.getByRole('textbox', { name: 'Ask first rules' })).toHaveValue('shell(git push origin main)')
    await row.getByRole('textbox', { name: 'Ask first rules' }).fill('shell(git push origin release)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved')).toContainText('.agnostic-ai/local/settings/native.yaml')
    expect(await readFile(f.localSettings, 'utf8')).toContain('shell(git push origin release)')
    expect(await readFile(f.localSettings, 'utf8')).toContain('alwaysThinkingEnabled: true')
    expect(await readFile(f.settings, 'utf8')).not.toContain('permissions')
    await row.getByRole('button', { name: 'Reset to the project rules', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.localSettings, 'utf8')).not.toContain('permissions')
  } finally { await f.close() }
})

test('live Authority keeps editing the first personal-only spec through save and reset', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const row = rulesGroup(page, 'Ask first')
    await addRuleTo(page, 'Ask first')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push origin main)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await row.getByRole('button', { name: /^Edit rule / }).first().click()
    await expect(row.getByRole('textbox', { name: 'Ask first rules', exact: true })).toHaveValue('shell(git push origin main)')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push origin release)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await row.getByRole('button', { name: 'Reset to the project rules', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    // With its last rule gone, Add a rule moves from the toolbar to the empty state.
    await expect(page.getByRole('heading', { name: 'No rules yet.', exact: true })).toBeVisible()
    await addRuleTo(page, 'Ask first')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('read(private/**)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(row.getByRole('list', { name: 'Saved Ask first rules' })).toBeVisible()
    const source = join(f.root, '.agnostic-ai', 'local', 'settings', 'permissions.yaml')
    expect(await readFile(source, 'utf8')).toContain('read(private/**)')
  } finally { await f.close() }
})

test('live Authority explains whole-group personal clears and refuses masked shared edits', async ({ page, request }) => {
  const f = await fixture()
  try {
    const shared = 'name: native\npermissions:\n  allow: [read]\n'
    const local = 'name: native\npermissions: null\n'
    await put(f.settings, shared)
    await put(f.localSettings, local)
    await page.goto(`${f.url}?view=authority`)
    const row = rulesGroup(page, 'Allowed without asking')
    await expect(row.locator('.authority-rule')).toContainText(['read'])
    await expect(row).toContainText('clears every permission list')
    await expect(row.getByRole('button', { name: /^(Edit rule |Remove rule |Reset to the project rules)/ })).toHaveCount(0)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    await expect(row).toContainText('clears every permission list')
    await expect(row.getByRole('button', { name: /^(Edit rule |Remove rule |Reset to the project rules)/ })).toHaveCount(0)
    const response = await request.post(`${f.url}api/edit/permissions`, { data: { action: 'preview', audience: 'shared', path: '.agnostic-ai/settings/native.yaml', key: 'permissions.allow', before: ['read'], rules: ['read(src/**)'] } })
    expect(response.status()).toBeGreaterThanOrEqual(400)
    expect(await response.text()).toContain('clears every permission list')
    expect(await readFile(f.settings, 'utf8')).toBe(shared)
    expect(await readFile(f.localSettings, 'utf8')).toBe(local)
  } finally { await f.close() }
})

test('live Authority asks for a valid source after deleting a personal-only spec beside another source', async ({ page }) => {
  const f = await fixture()
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    await page.goto(`${f.url}?view=authority`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const row = rulesGroup(page, 'Ask first')
    await addRuleTo(page, 'Ask first')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('shell(git push origin main)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(row.getByRole('list', { name: 'Saved Ask first rules' })).toBeVisible()
    await put(join(f.root, '.agnostic-ai', 'settings', 'other.yaml'), 'name: other\neffort: high\n')
    await page.reload()
    const source = row.getByLabel('Settings file for Ask first')
    await source.selectOption('.agnostic-ai/local/settings/permissions.yaml')
    await row.getByRole('button', { name: 'Reset to the project rules', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(source).toBeVisible()
    await expect(source).toHaveValue('')
    await expect(row).toContainText('Choose the file whose ask first rules you want to change.')
    await source.selectOption('.agnostic-ai/settings/other.yaml')
    await addRuleTo(page, 'Ask first')
    await row.getByRole('textbox', { name: 'Ask first rules', exact: true }).fill('read(private/**)')
    await row.getByRole('button', { name: 'Preview', exact: true }).click()
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.permission-saved')).toContainText('.agnostic-ai/local/settings/other.yaml')
    expect(await readFile(join(f.root, '.agnostic-ai', 'local', 'settings', 'other.yaml'), 'utf8')).toContain('read(private/**)')
  } finally { await f.close() }
})

test('live Settings keeps a cleared personal tool value distinct from shared inheritance', async ({ page }) => {
  const f = await fixture()
  try {
    await put(f.config, f.configBytes.replace('    - claude # team tool\n', '    - claude # team tool\n    - codex\n'))
    await put(f.settings, 'name: native\nmodel:\n  default: sonnet\n  codex: gpt-5\n')
    await put(f.localSettings, 'name: native\nmodel:\n  codex: null\n')
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const row = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    await expect(row.locator('.field-source').filter({ hasText: 'gpt-5' })).toHaveCount(0)
    await row.getByText('What each tool gets').click()
    await row.getByRole('combobox', { name: 'Tool', exact: true }).selectOption('codex')
    const input = row.getByRole('textbox', { name: 'Default model for Codex value', exact: true })
    await expect(input).toHaveValue('')
    await expect(input).toHaveAttribute('placeholder', 'Cleared for you')
    await row.getByRole('button', { name: 'Preview local reset', exact: true }).click()
    const preview = row.getByRole('region', { name: 'Default model for Codex change preview' })
    await expect(preview).toBeVisible()
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.localSettings, 'utf8')).not.toContain('null')
    await expect(input).toHaveValue('gpt-5')
  } finally { await f.close() }
})

test('live Settings shows the selected audience and edits only personal values', async ({ page }) => {
  const f = await fixture()
  try {
    const sharedConfig = f.configBytes.replace('builtins: []', 'builtins: [handoff]')
    const sharedSettings = 'name: native\nmodel: sonnet\neffort: high\nx-claude:\n  verbose: false\n'
    await put(f.config, sharedConfig)
    await put(join(f.root, 'agnostic-ai.local.yaml'), 'builtins: [caveman]\n')
    await put(f.settings, sharedSettings)
    await put(f.localSettings, 'name: native\nmodel: opus\nx-claude:\n  verbose: true\n')
    await page.goto(`${f.url}?view=settings`)
    const caveman = page.getByRole('switch', { name: 'caveman built-in' })
    const handoff = page.getByRole('switch', { name: 'handoff built-in', exact: true })
    const verbose = page.getByRole('switch', { name: 'x-claude.verbose', exact: true })
    const model = page.getByRole('textbox', { name: 'Default model value', exact: true })
    await expect(caveman).toHaveAttribute('aria-checked', 'false')
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    await expect(caveman).toBeDisabled()
    await selectTab(page, 'Preferences')
    await expect(verbose).toHaveAttribute('aria-checked', 'false')
    await expect(verbose).toBeDisabled()
    await expect(model).toHaveValue('sonnet')

    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    await selectTab(page, 'Built-ins')
    await expect(caveman).toHaveAttribute('aria-checked', 'true')
    await expect(handoff).toHaveAttribute('aria-checked', 'false')
    await expect(caveman).toBeEnabled()
    await selectTab(page, 'Preferences')
    await expect(verbose).toHaveAttribute('aria-checked', 'true')
    await expect(model).toHaveValue('opus')
    const effort = page.locator('.field-row').filter({ has: page.getByText('Reasoning effort', { exact: true }) })
    await expect(effort).toContainText('Inherited from project')
    await expect(effort.getByRole('combobox', { name: 'Reasoning effort value', exact: true })).toHaveValue('high')
    await verbose.click()
    await expect(verbose).toHaveAttribute('aria-checked', 'false')
    expect(await readFile(f.settings, 'utf8')).toBe(sharedSettings)
    expect(await readFile(f.config, 'utf8')).toBe(sharedConfig)
    expect(await readFile(f.localSettings, 'utf8')).toContain('verbose: false')
    expect(await readFile(f.localSettings, 'utf8')).toContain('model: opus')
    await page.reload()
    await expect(page.getByRole('button', { name: 'Local (not committed)', exact: true })).toHaveAttribute('aria-pressed', 'true')
    await selectTab(page, 'Built-ins')
    await expect(caveman).toHaveAttribute('aria-checked', 'true')
    await selectTab(page, 'Preferences')
    await expect(verbose).toHaveAttribute('aria-checked', 'false')
    await page.getByRole('button', { name: 'Reset x-claude.verbose to the project value', exact: true }).click()
    await expect(verbose).toHaveAttribute('aria-checked', 'false')
    await expect.poll(() => readFile(f.localSettings, 'utf8')).not.toContain('verbose')
  } finally { await f.close() }
})

test('live project views, inherited settings, MCP cache, and builtin changes survive reload', async ({ page }, testInfo) => {
  const f = await fixture(false, [], true)
  const browserErrors: string[] = []
  page.on('pageerror', (error) => browserErrors.push(error.message))
  try {
    await page.emulateMedia({ colorScheme: 'light' })
    await page.goto(f.url)
    for (const name of ['Context', 'Authority', 'Tools', 'Lifecycle', 'Settings']) {
      await page.getByRole('navigation').getByRole('link', { name: new RegExp(`^${name}`) }).click()
      await expect(page.getByRole('heading', { level: 1, name, exact: true })).toBeVisible()
    }
    const memory = page.getByRole('switch', { name: 'memory built-in' })
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    await memory.click()
    const memoryPreview = page.getByRole('region', { name: 'Memory change preview' })
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    await expect(memoryPreview).toContainText('.git/info/exclude')
    await memoryPreview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(memory).toHaveAttribute('aria-checked', 'true')
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    const status = await run('git', ['status', '--porcelain', '--untracked-files=all'], { cwd: f.root, env: f.env })
    expect(status.stdout).not.toContain('settings.local.json')
    await page.reload()
    await expect(memory).toHaveAttribute('aria-checked', 'true')
    await memory.click()
    await memoryPreview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    expect(await readFile(f.config, 'utf8')).toBe(f.configBytes)

    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    await selectTab(page, 'Preferences')
    const verbose = page.getByRole('switch', { name: 'x-claude.verbose', exact: true })
    await expect(verbose).toHaveAttribute('aria-checked', 'false')
    await verbose.click()
    await expect(verbose).toHaveAttribute('aria-checked', 'true')
    await page.reload()
    await expect(verbose).toHaveAttribute('aria-checked', 'true')
    expect(await readFile(f.settings, 'utf8')).toBe(f.sharedBytes)
    expect(await readFile(f.localSettings, 'utf8')).toContain('verbose: true')
    await page.screenshot({ path: testInfo.outputPath('desktop-settings.png'), animations: 'disabled' })

    await page.getByRole('navigation').getByRole('link', { name: /^Tools/ }).click()
    await expect(page.locator('.tool-listing')).toContainText('workspace-tool')
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme: 'dark' })
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await page.screenshot({ path: testInfo.outputPath('mobile-tools.png'), animations: 'disabled' })
    expect(browserErrors).toEqual([])
  } finally {
    await f.close()
  }
})

test('live personal built-in outside the shared block goes to info/exclude and resets cleanly', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    await put(f.config, f.configBytes.replace('builtins: []', 'builtins: []\ngitignore:\n    enabled: true'))
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const git = (...args: string[]) => run('git', ['-c', 'user.name=Test', '-c', 'user.email=test@example.com', '-c', 'commit.gpgsign=false', ...args], { cwd: f.root, env: f.env })
    await git('add', '-A')
    await git('commit', '--quiet', '-m', 'Team setup')
    const exclude = join(f.root, '.git', 'info', 'exclude')
    const personalBlock = '# >>> agnostic-ai (personal)'

    await page.goto(`${f.url}?view=settings`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const caveman = page.getByRole('switch', { name: 'caveman built-in' })
    await caveman.click()
    await page.getByRole('region', { name: 'Caveman change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(caveman).toHaveAttribute('aria-checked', 'true')
    await stat(join(f.root, '.claude', 'skills', 'caveman', 'SKILL.md'))
    expect((await git('status', '--porcelain', '--untracked-files=all')).stdout).toBe('')
    expect(await readFile(exclude, 'utf8')).toContain(personalBlock)

    await page.locator('.item-row').filter({ has: caveman }).getByRole('button', { name: 'Reset caveman to the project value' }).click()
    await page.getByRole('region', { name: 'Caveman change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(caveman).toHaveAttribute('aria-checked', 'false')
    await expect(stat(join(f.root, 'agnostic-ai.local.yaml'))).rejects.toThrow()
    expect((await git('status', '--porcelain', '--untracked-files=all')).stdout).toBe('')
    expect(await readFile(exclude, 'utf8').catch(() => '')).not.toContain(personalBlock)
  } finally {
    await f.close()
  }
})

test('live personal edits stay out of Git, reach sync, and reset to the shared value', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    const shared = join(f.root, '.agnostic-ai', 'settings', 'defaults.yaml')
    const overlay = join(f.root, '.agnostic-ai', 'local', 'settings', 'defaults.yaml')
    await put(shared, 'name: defaults\ndescription: Team defaults.\nmodel: sonnet\n')
    await put(f.config, f.configBytes.replace('builtins: []', 'builtins: [handoff]\ngitignore:\n    enabled: true'))
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const git = (...args: string[]) => run('git', ['-c', 'user.name=Test', '-c', 'user.email=test@example.com', '-c', 'commit.gpgsign=false', ...args], { cwd: f.root, env: f.env })
    await git('add', '-A')
    await git('commit', '--quiet', '-m', 'Team setup')

    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const model = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    await model.getByRole('textbox', { name: 'Default model value' }).fill('opus')
    await model.getByRole('button', { name: 'Preview', exact: true }).click()
    await page.getByRole('region', { name: 'Default model change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(model.locator('.badge', { hasText: 'local' })).toBeVisible()
    expect((await git('status', '--porcelain', '--untracked-files=all')).stdout).toBe('')
    await selectTab(page, 'Built-ins')
    const handoff = page.getByRole('switch', { name: 'handoff built-in', exact: true })
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    await handoff.click()
    const preview = page.getByRole('region', { name: 'Handoff change preview' })
    await expect(preview).toContainText('agnostic-ai.local.yaml')
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(handoff).toHaveAttribute('aria-checked', 'false')
    const handoffRow = page.locator('.item-row').filter({ has: handoff })
    await expect(handoffRow.locator('.badge', { hasText: 'local' })).toBeVisible()

    expect((await git('status', '--porcelain', '--untracked-files=all')).stdout).toBe('')
    for (const personal of ['agnostic-ai.local.yaml', '.agnostic-ai/local/settings/defaults.yaml']) await git('check-ignore', '--quiet', personal)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    expect(JSON.parse(await readFile(join(f.root, '.claude', 'settings.json'), 'utf8')).model).toBe('opus')
    await expect(stat(join(f.root, '.claude', 'skills', 'handoff', 'SKILL.md'))).rejects.toThrow()
    expect(await readFile(shared, 'utf8')).toBe('name: defaults\ndescription: Team defaults.\nmodel: sonnet\n')

    await page.getByRole('button', { name: 'Project (committed)', exact: true }).click()
    await selectTab(page, 'Preferences')
    await expect(model.getByRole('textbox', { name: 'Default model value' })).toHaveValue('sonnet')
    await selectTab(page, 'Built-ins')
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    await expect(handoff).toBeDisabled()
    await selectTab(page, 'Preferences')
    await model.getByRole('button', { name: 'View local settings' }).click()
    await model.getByRole('button', { name: 'Preview local reset' }).click()
    await page.getByRole('region', { name: 'Default model change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(model.locator('.badge', { hasText: 'local' })).toHaveCount(0)
    await expect(model.getByRole('textbox', { name: 'Default model value' })).toHaveValue('sonnet')
    await expect(stat(overlay)).rejects.toThrow()
    await selectTab(page, 'Built-ins')
    await handoffRow.getByRole('button', { name: 'Reset handoff to the project value' }).click()
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    await expect(stat(join(f.root, 'agnostic-ai.local.yaml'))).rejects.toThrow()
    expect((await git('status', '--porcelain', '--untracked-files=all')).stdout).toBe('')
  } finally {
    await f.close()
  }
})

test('live first personal save before any ignore rule stays out of Git', async ({ page }) => {
  const f = await fixture(false, [], true)
  try {
    const overlay = '.agnostic-ai/local/settings/defaults.yaml'
    await rm(f.localSettings)
    await rm(join(f.root, '.gitignore'))
    await put(join(f.root, '.agnostic-ai', 'settings', 'defaults.yaml'), 'name: defaults\ndescription: Team defaults.\nmodel: sonnet\n')
    const git = (...args: string[]) => run('git', ['-c', 'user.name=Test', '-c', 'user.email=test@example.com', '-c', 'commit.gpgsign=false', ...args], { cwd: f.root, env: f.env })
    await git('add', '-A')
    await git('commit', '--quiet', '-m', 'Team setup')

    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const model = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    await model.getByRole('textbox', { name: 'Default model value' }).fill('opus')
    await model.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(stat(join(f.root, overlay))).rejects.toThrow()
    await page.getByRole('region', { name: 'Default model change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(model.locator('.badge', { hasText: 'local' })).toBeVisible()

    expect(await readFile(join(f.root, overlay), 'utf8')).toContain('model: opus')
    await git('check-ignore', '--quiet', overlay)
    await git('add', '-A')
    expect((await git('ls-files', '--', overlay)).stdout).toBe('')
  } finally {
    await f.close()
  }
})

test('live user edits keep the last local builtin disabled and enforce browser boundaries', async ({ page, request }) => {
  const f = await fixture(true)
  const nativeBefore = await projectFiles(f.userHome)
  try {
    await page.goto(`${f.url}?view=settings`)
    const memory = page.getByRole('switch', { name: 'memory built-in' })
    await expect(memory).toHaveAttribute('aria-checked', 'true')
    await expect(memory).toBeDisabled()
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    await expect(page.getByText('Saves source files. Run agnostic-ai sync --scope user to apply them to your tools.', { exact: true })).toHaveCount(1)
    await memory.click()
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    await page.reload()
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    expect(await readFile(join(f.root, 'local', 'agnostic-ai.yaml'), 'utf8')).toContain('builtins: []')
    expect(await readFile(f.config, 'utf8')).toBe(f.configBytes.replace('builtins: []', 'builtins: [memory]'))

    expect(await projectFiles(f.userHome)).toEqual(nativeBefore)
    await expect(page.getByRole('button', { name: 'Apply', exact: true })).toHaveCount(0)

    const edit = `${f.url}api/edit/builtin`
    const before = await readFile(join(f.root, 'local', 'agnostic-ai.yaml'), 'utf8')
    const foreign = await request.post(edit, { headers: { Origin: 'http://localhost:9876' }, data: { audience: 'shared', name: 'memory', enabled: true } })
    expect(foreign.status()).toBe(403)
    const wrongHost = await request.get(`${f.url}api/views/authority/schema`, { headers: { Host: 'attacker.example' } })
    expect(wrongHost.status()).toBe(421)
    const wrongType = await request.post(edit, { headers: { 'Content-Type': 'text/plain' }, data: '{}' })
    expect(wrongType.status()).toBe(415)
    const crossSite = await request.post(edit, { headers: { 'Sec-Fetch-Site': 'cross-site' }, data: { audience: 'shared', name: 'memory', enabled: true } })
    expect(crossSite.status()).toBe(403)
    const missingBoolean = await request.post(edit, { data: { audience: 'personal', name: 'memory' } })
    expect(missingBoolean.status()).toBe(400)
    expect(await readFile(join(f.root, 'local', 'agnostic-ai.yaml'), 'utf8')).toBe(before)
  } finally {
    await f.close()
  }
})

test('live Authority, overview, and edit errors redact configured credentials', async ({ request }) => {
  const f = await fixture()
  const secret = 'plain-secret-value'
  const deniedSecret = 'another-plain-value'
  const token = 'ghp_0123456789abcdefghijklmnop'
  const rule = `shell(curl --api-key ${secret}:*)`
  const deniedRule = `shell(curl --api-key ${deniedSecret}:*)`
  const permissions = join(f.root, '.agnostic-ai', 'settings', 'permissions.yaml')
  const rules = `name: permissions\npermissions:\n  allow: ['${rule}']\n  deny: ['${deniedRule}']\n`
  try {
    await put(permissions, rules)
    await put(f.settings, f.sharedBytes.replace('verbose: false\n', 'verbose: false\n    customValue: https://user:plain-url-password@host.invalid\n'))
    for (const endpoint of ['authority', 'overview']) {
      const response = await request.get(`${f.url}api/views/${endpoint}`)
      expect(response.status()).toBe(200)
      const body = JSON.stringify(await response.json())
      expect(body).not.toContain(secret)
      expect(body).not.toContain(deniedSecret)
      expect(body).not.toContain('plain-url-password')
      expect(body).toContain('redacted')
    }
    const impact = await request.post(`${f.url}api/views/authority/impact`, { data: { changes: [{ op: 'remove', list: 'allow', rule }] } })
    expect(impact.status()).toBe(200)
    const proposed = await impact.json()
    expect(proposed.valid).toBe(true)
    expect(proposed.changes).toHaveLength(1)
    expect(proposed.changes[0].declaredBefore).toBe('allowed')
    expect(proposed.changes[0].declaredAfter).toBe('default')
    expect(JSON.stringify(proposed)).not.toContain(secret)
    expect(JSON.stringify(proposed)).not.toContain(deniedSecret)
    expect(await readFile(permissions, 'utf8')).toBe(rules)
    const invalid = f.configBytes.replace('builtins: []', `builtins: [${token}]`)
    await put(f.config, invalid)
    const refused = await request.post(`${f.url}api/edit/builtin`, { data: { audience: 'shared', name: 'memory', enabled: true } })
    expect(refused.status()).toBe(422)
    expect(JSON.stringify(await refused.json())).not.toContain(token)
    expect(await readFile(f.config, 'utf8')).toBe(invalid)
  } finally {
    await f.close()
  }
})

test('live user Tools lists a server held only in ~/.claude.json and none of its values', async ({ page, request }) => {
  const f = await fixture(true)
  const token = 'ghp_live_native_token_123'
  const claudeJSON = join(f.userHome, '.claude.json')
  const bytes = JSON.stringify({
    mcpServers: {
      notion: { type: 'http', url: 'https://mcp.notion.com/mcp' },
      private: { command: 'private-mcp', args: ['--token', token], env: { API_TOKEN: token }, headers: { Authorization: `Bearer ${token}` } },
    },
    projects: { [f.root]: { mcpServers: { local: { command: 'local-mcp' } } } },
  })
  try {
    await writeFile(claudeJSON, bytes, { mode: 0o600 })
    const response = await request.get(`${f.url}api/views/overview`)
    expect(response.status()).toBe(200)
    const body = JSON.stringify(await response.json())
    expect(body).not.toContain(token)
    expect(body).not.toContain('mcp.notion.com')
    await page.goto(`${f.url}?view=tools&tab=native`)
    const block = page.getByRole('region', { name: /Found in tools/ })
    const row = block.locator('.item-row', { hasText: 'notion' })
    await expect(row.locator('.native-tools')).toHaveText('In Claude Code')
    await row.getByRole('button', { name: 'Details for notion' }).click()
    await expect(row.locator('.native-details')).toContainText('~/.claude.json')
    await expect(row.locator('.native-details')).toContainText('agnostic-ai import --scope user claude')
    await expect(block.locator('.item-row', { hasText: 'private' })).toBeVisible()
    await expect(block.locator('.item-row', { hasText: 'local' })).toHaveCount(0)
    expect(await page.locator('body').innerText()).not.toContain(token)
    expect(await readFile(claudeJSON, 'utf8')).toBe(bytes)
    expect((await stat(claudeJSON)).mode & 0o777).toBe(0o600)
  } finally {
    await f.close()
  }
})

test('live user Tools makes one native server a spec and refuses credentials it cannot rewrite', async ({ page }) => {
  const f = await fixture(true)
  const token = 'ghp_live_spec_token_123456789'
  const claudeJSON = join(f.userHome, '.claude.json')
  const bytes = JSON.stringify({ mcpServers: {
    notion: { type: 'http', url: 'https://mcp.notion.com/mcp' },
    github: { command: 'github-mcp', env: { GITHUB_TOKEN: token } },
    private: { command: 'sh', args: ['-c', `exec npx mcp-remote https://x.example/mcp?token='${token}'`] },
  } })
  try {
    await writeFile(claudeJSON, bytes, { mode: 0o600 })
    await f.unlock(page)
    await page.goto(`${f.url}?view=tools&tab=native`)
    const block = page.getByRole('region', { name: /Found in tools/ })
    const notion = block.locator('.item-row', { hasText: 'notion' })
    await notion.getByRole('button', { name: /^Import / }).click()
    const preview = notion.getByRole('region', { name: 'notion preview' })
    await expect(preview).toContainText('mcps/notion.yaml')
    await expect(preview).toContainText('url: https://mcp.notion.com/mcp')
    await expect(preview).toContainText('After sync, this server reaches')
    await expect(readFile(join(f.root, 'mcps', 'notion.yaml'))).rejects.toThrow()
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(notion).toHaveCount(0)
    await selectTab(page, 'MCP servers')
    await expect(page.getByRole('region', { name: /^MCP servers/ }).locator('.item-row', { hasText: 'notion' })).toBeVisible()
    await selectTab(page, 'Found in tools')
    const saved = await readFile(join(f.root, 'mcps', 'notion.yaml'), 'utf8')
    expect(saved).toContain('url: https://mcp.notion.com/mcp')
    expect(saved).toContain('type: http')
    expect(saved).not.toContain('command:')
    await page.reload()
    await expect(page.getByRole('status').filter({ hasText: 'Saved mcps/notion.yaml.' })).toContainText('Run agnostic-ai sync --scope user')

    const github = block.locator('.item-row', { hasText: 'github' })
    await github.getByRole('button', { name: /^Import / }).click()
    const githubPreview = github.getByRole('region', { name: 'github preview' })
    await expect(githubPreview).toContainText('GITHUB_TOKEN: ${GITHUB_TOKEN}')
    await expect(githubPreview).toContainText('Set these environment variables before syncing: GITHUB_TOKEN')
    expect(await githubPreview.innerText()).not.toContain(token)
    await githubPreview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(github).toHaveCount(0)
    const githubSpec = await readFile(join(f.root, 'mcps', 'github.yaml'), 'utf8')
    expect(githubSpec).toContain('${GITHUB_TOKEN}')
    expect(githubSpec).not.toContain(token)

    const privateRow = block.locator('.item-row', { hasText: 'private' })
    await privateRow.getByRole('button', { name: /^Import / }).click()
    await expect(privateRow.getByRole('alert')).toContainText('credential import cannot rewrite')
    await expect(privateRow.getByRole('button', { name: 'Apply', exact: true })).toHaveCount(0)
    await expect(readFile(join(f.root, 'mcps', 'private.yaml'))).rejects.toThrow()
    expect(await page.locator('body').innerText()).not.toContain(token)
    expect(await readFile(claudeJSON, 'utf8')).toBe(bytes)
    expect((await stat(claudeJSON)).mode & 0o777).toBe(0o600)
    const dryRun = await run(binary, ['sync', '--scope', 'user', '--dry-run'], { cwd: f.root, env: f.env })
    expect(dryRun.stdout).toContain('notion')
    expect(await readFile(claudeJSON, 'utf8')).toBe(bytes)
  } finally {
    await f.close()
  }
})

test('live project Tools writes a personal MCP spec and preserves native files', async ({ page }) => {
  const f = await fixture(false, [], true)
  const native = join(f.root, '.mcp.json')
  try {
    const before = await readFile(native, 'utf8')
    const contents = JSON.parse(before)
    contents.mcpServers.notion = { type: 'http', url: 'https://mcp.notion.com/mcp' }
    const bytes = JSON.stringify(contents)
    await writeFile(native, bytes)
    await page.goto(`${f.url}?view=tools&tab=native`)
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    const row = page.getByRole('region', { name: /Found in tools/ }).locator('.item-row', { hasText: 'notion' })
    await row.getByRole('button', { name: /^Import / }).click()
    const preview = row.getByRole('region', { name: 'notion preview' })
    await expect(preview).toContainText('.agnostic-ai/local/mcps/notion.yaml')
    await expect(preview).toContainText('for you only')
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(row).toHaveCount(0)
    expect(await readFile(join(f.root, '.agnostic-ai', 'local', 'mcps', 'notion.yaml'), 'utf8')).toContain('type: http')
    expect(await readFile(native, 'utf8')).toBe(bytes)
    await run('git', ['check-ignore', '-q', '.agnostic-ai/local/mcps/notion.yaml'], { cwd: f.root, env: f.env })
  } finally {
    await f.close()
  }
})

test('live Lifecycle adds a hook that validate accepts and refuses its name again', async ({ page }, testInfo) => {
  const f = await fixture()
  const file = join(f.root, '.agnostic-ai', 'hooks', 'format-on-save.yaml')
  const spec = 'name: format-on-save\non: after-edit\ncommand: npm run format -- $FILE\n'
  try {
    await page.goto(`${f.url}?view=lifecycle`)
    await page.getByRole('button', { name: 'Add hook' }).click()
    const form = page.getByRole('form', { name: 'Add a hook' })
    await expect(form.getByLabel('Name', { exact: true })).toBeFocused()
    await form.getByLabel('Name', { exact: true }).fill('format-on-save')
    await form.getByLabel('Stage').selectOption({ label: 'After a file edit' })
    await expect(form.getByLabel('Tool match')).toHaveCount(0)
    await form.getByLabel('Command').fill('npm run format -- $FILE')
    await expect(form.getByLabel('Save for')).toHaveValue('shared')
    await form.getByRole('button', { name: 'Preview' }).click()
    const preview = page.getByRole('region', { name: 'format-on-save hook preview' })
    await expect(preview).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(preview.getByLabel('Spec for format-on-save')).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(preview.getByRole('button', { name: 'Apply', exact: true })).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(preview.getByRole('button', { name: 'Edit', exact: true })).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(form.getByLabel('Name', { exact: true })).toBeFocused()
    await expect(form.getByLabel('Name', { exact: true })).toHaveValue('format-on-save')
    await page.keyboard.press('Enter')
    await expect(preview).toBeFocused()
    await expect(preview).toContainText('.agnostic-ai/hooks/format-on-save.yaml')
    await expect(preview.getByLabel('Spec for format-on-save')).toHaveText(spec)
    await expect(readFile(file, 'utf8')).rejects.toMatchObject({ code: 'ENOENT' })
    await page.screenshot({ path: testInfo.outputPath('add-hook-preview.png'), fullPage: true })
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Run agnostic-ai sync to write it to your tools' })).toBeVisible()
    expect(await readFile(file, 'utf8')).toBe(spec)
    await page.reload()
    const stage = page.locator('.stage-step').filter({ hasText: 'After a file edit' })
    await expect(stage).toContainText('1 hook')
    await stage.locator('.stage-head').click()
    await expect(stage).toContainText('format-on-save')
    const validated = await run(binary, ['validate'], { cwd: f.root, env: f.env })
    expect(validated.stdout).not.toContain('issue(s) found')
    await page.getByRole('button', { name: 'Add hook' }).click()
    await form.getByLabel('Name', { exact: true }).fill('format-on-save')
    await form.getByLabel('Command').fill('echo again')
    await form.getByRole('button', { name: 'Preview' }).click()
    await expect(form.getByRole('alert')).toContainText('A hook named format-on-save already exists')
    expect(await readFile(file, 'utf8')).toBe(spec)
  } finally {
    await f.close()
  }
})

test('the development proxy preserves real API edits with an explicitly allowed origin', async ({ page, request }) => {
  const port = await availablePort()
  const origin = `http://127.0.0.1:${port}`
  const f = await fixture(false, [origin])
  let development: ChildProcess | undefined
  try {
    development = spawn(process.execPath, [join(uiRoot, 'node_modules', 'vite', 'bin', 'vite.js'), '--host', '127.0.0.1', '--port', String(port), '--strictPort'], {
      cwd: uiRoot,
      env: { ...f.env, AGNOSTIC_AI_API_URL: f.url },
      stdio: ['ignore', 'pipe', 'pipe'],
    })
    await serverURL(development)
    const allowed = await request.get(`${f.url}api/views/overview`, { headers: { Origin: origin } })
    expect(allowed.status()).toBe(200)
    expect(allowed.headers()['access-control-allow-origin']).toBe(origin)
    await page.goto(`${origin}/?view=settings`)
    const memory = page.getByRole('switch', { name: 'memory built-in' })
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    await memory.click()
    const memoryPreview = page.getByRole('region', { name: 'Memory change preview' })
    await expect(memory).toHaveAttribute('aria-checked', 'false')
    await memoryPreview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(memory).toHaveAttribute('aria-checked', 'true')
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    await page.reload()
    await expect(memory).toHaveAttribute('aria-checked', 'true')
    expect(await readFile(f.config, 'utf8')).toContain('memory')
  } finally {
    if (development) await stop(development)
    await f.close()
  }
})

test('Handoff then Caveman apply to every target and share one undo after reload', async ({ page }, testInfo) => {
  const f = await fixture()
  try {
    const tool = join(f.root, '.agnostic-ai', 'local', 'refactor-sync-guards', 'tools', 'bashunit')
    await mkdir(dirname(tool), { recursive: true })
    const toolSource = join(f.root, 'auxiliary-tool')
    await put(toolSource, '#!/bin/sh\necho test\n')
    await symlink(toolSource, tool)
    const config = f.configBytes.replace('- claude # team tool', '- claude # team tool\n    - codex')
    await put(f.config, config)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    await page.goto(`${f.url}?view=settings`)
    const handoff = page.getByRole('switch', { name: 'handoff built-in', exact: true })
    await handoff.click()
    await page.getByRole('region', { name: 'Handoff change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    for (const file of ['.claude/skills/handoff/SKILL.md', '.agents/skills/handoff/SKILL.md']) {
      expect(await readFile(join(f.root, file), 'utf8')).toContain('handoff')
    }
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    const afterHandoff = await readFile(f.config, 'utf8')
    const caveman = page.getByRole('switch', { name: 'caveman built-in', exact: true })
    await expect(caveman).toBeEnabled()
    await caveman.click()
    const preview = page.getByRole('region', { name: 'Caveman change preview' })
    await preview.getByText('Applies to 2 coding tools', { exact: true }).click()
    const tools = preview.locator('.preview-targets .tool-avatar')
    await expect(tools).toHaveCount(2)
    await expect(tools.first()).toHaveAttribute('title', 'Claude Code')
    await expect(tools.nth(1)).toHaveAttribute('title', 'Codex')
    await expect(preview).toContainText('.claude/skills/caveman/SKILL.md')
    await expect(preview).toContainText('.agents/skills/caveman/SKILL.md')
    expect(await readFile(f.config, 'utf8')).toBe(afterHandoff)
    await expect(page.getByRole('button', { name: 'Undo last change', exact: true })).toHaveCount(1)
    await preview.getByRole('button', { name: 'Cancel', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Undo last change', exact: true })).toHaveCount(1)
    expect(await readFile(f.config, 'utf8')).toBe(afterHandoff)
    await caveman.click()
    await preview.getByText(/^Changed files \(/).click()
    await preview.locator('summary').filter({ hasText: 'agnostic-ai.yaml' }).click()
    const configDiff = preview.getByLabel('Diff for agnostic-ai.yaml', { exact: true })
    await expect(configDiff).toContainText('caveman')
    await configDiff.scrollIntoViewIfNeeded()
    await page.screenshot({ path: testInfo.outputPath('caveman-preview-desktop.png'), animations: 'disabled' })
    await page.setViewportSize({ width: 390, height: 844 })
    await configDiff.scrollIntoViewIfNeeded()
    await expect(configDiff).toBeInViewport()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await page.screenshot({ path: testInfo.outputPath('caveman-preview-mobile.png'), animations: 'disabled' })
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(caveman).toHaveAttribute('aria-checked', 'true')
    for (const file of ['.claude/skills/caveman/SKILL.md', '.agents/skills/caveman/SKILL.md']) {
      expect(await readFile(join(f.root, file), 'utf8')).toContain('caveman')
    }
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    await page.reload()
    await expect(page.getByRole('button', { name: 'Undo last change', exact: true })).toHaveCount(1)
    await page.getByRole('button', { name: 'Undo last change' }).click()
    await expect(caveman).toHaveAttribute('aria-checked', 'false')
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    await expect(page.getByRole('button', { name: 'Undo last change', exact: true })).toHaveCount(0)
    expect(await readFile(f.config, 'utf8')).toBe(afterHandoff)
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
  } finally {
    await f.close()
  }
})

test('Caveman preview repairs pending Handoff outputs and undo restores the original drift', async ({ page, request }) => {
  const f = await fixture()
  try {
    const config = f.configBytes.replace('- claude # team tool', '- claude # team tool\n    - codex')
    await put(f.config, config)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const legacy = await request.post(`${f.url}api/edit/builtin`, { data: { audience: 'shared', name: 'handoff', enabled: true } })
    expect(legacy.status()).toBe(200)
    await put(f.localSettings, f.localBytes.replace('alwaysThinkingEnabled: true', 'alwaysThinkingEnabled: false'))
    const before = await projectFiles(f.root)
    expect(before['.claude/skills/handoff/SKILL.md']).toBeUndefined()
    expect(before['.agents/skills/handoff/SKILL.md']).toBeUndefined()
    const settingsBefore = await readFile(join(f.root, '.claude/settings.json'), 'utf8')
    expect(JSON.parse(settingsBefore).alwaysThinkingEnabled).toBe(true)

    await page.goto(`${f.url}?view=settings`)
    await page.getByRole('switch', { name: 'caveman built-in', exact: true }).click()
    const preview = page.getByRole('region', { name: 'Caveman change preview' })
    await expect(preview).toContainText('pending source changes')
    for (const file of ['.claude/skills/handoff/SKILL.md', '.agents/skills/handoff/SKILL.md', '.claude/settings.json']) {
      await expect(preview).toContainText(file)
    }
    expect(await projectFiles(f.root)).toEqual(before)
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.getByRole('switch', { name: 'caveman built-in', exact: true })).toHaveAttribute('aria-checked', 'true')
    for (const tool of ['.claude', '.agents']) {
      for (const name of ['handoff', 'caveman']) {
        expect(await readFile(join(f.root, tool, 'skills', name, 'SKILL.md'), 'utf8')).toContain(name)
      }
    }
    expect(JSON.parse(await readFile(join(f.root, '.claude/settings.json'), 'utf8')).alwaysThinkingEnabled).toBe(false)
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    await page.reload()
    await page.getByRole('button', { name: 'Undo last change', exact: true }).click()
    await expect(page.getByRole('switch', { name: 'caveman built-in', exact: true })).toHaveAttribute('aria-checked', 'false')
    await expect(page.getByRole('switch', { name: 'handoff built-in', exact: true })).toHaveAttribute('aria-checked', 'true')
    expect(await projectFiles(f.root)).toEqual(before)
  } finally {
    await f.close()
  }
})

test('a cancelled preview stays cancelled and keeps the previous undo through reload, navigation, and filtering', async ({ page }) => {
  const f = await fixture()
  try {
    const before = await projectFiles(f.root)
    await page.goto(`${f.url}?view=settings`)
    const handoff = page.getByRole('switch', { name: 'handoff built-in', exact: true })
    await handoff.click()
    await page.getByRole('region', { name: 'Handoff change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(handoff).toHaveAttribute('aria-checked', 'true')
    await page.getByRole('switch', { name: 'caveman built-in', exact: true }).click()
    await page.reload()
    const preview = page.getByRole('region', { name: 'Caveman change preview' })
    await expect(preview).toBeVisible()
    await expect(page.getByRole('region', { name: 'Handoff change preview' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Undo last change', exact: true })).toHaveCount(1)
    const search = page.getByRole('searchbox', { name: 'Search settings' })
    await search.fill('handoff')
    await expect(preview).toHaveCount(0)
    await search.fill('')
    await expect(preview).toBeVisible()
    await preview.getByRole('button', { name: 'Cancel', exact: true }).click()
    await expect(preview).toHaveCount(0)
    await page.reload()
    await expect(handoff).toBeEnabled()
    await expect(preview).toHaveCount(0)
    await page.getByRole('navigation').getByRole('link', { name: /^Tools/ }).click()
    await page.getByRole('navigation').getByRole('link', { name: /^Settings/ }).click()
    await expect(handoff).toBeEnabled()
    await expect(preview).toHaveCount(0)
    await page.getByRole('button', { name: 'Undo last change', exact: true }).click()
    await expect(handoff).toHaveAttribute('aria-checked', 'false')
    expect(await projectFiles(f.root)).toEqual(before)
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
  } finally {
    await f.close()
  }
})

test('Caveman conflicts preserve later edits and explain how to recover', async ({ page }) => {
  const f = await fixture()
  try {
    await page.goto(`${f.url}?view=settings`)
    const caveman = page.getByRole('switch', { name: 'caveman built-in', exact: true })
    await expect(caveman).toBeEnabled()
    await caveman.click()
    await expect(page.getByRole('button', { name: 'Apply', exact: true })).toBeVisible()
    const changed = f.configBytes + '# An intervening edit.\n'
    await put(f.config, changed)
    await page.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.getByRole('alert')).toContainText('Files changed. Review a fresh preview.')
    expect(await readFile(f.config, 'utf8')).toBe(changed)
    await page.getByRole('button', { name: 'Reload' }).click()
    await expect(page.getByRole('button', { name: 'Apply', exact: true })).not.toBeVisible()
    await expect(caveman).toBeEnabled()
    await caveman.click()
    await page.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(caveman).toHaveAttribute('aria-checked', 'true')
    const output = join(f.root, '.claude/skills/caveman/SKILL.md')
    await put(output, 'A later manual change.\n')
    await page.getByRole('button', { name: 'Undo last change' }).click()
    await expect(page.getByRole('alert')).toContainText('Files changed. Review a fresh preview.')
    expect(await readFile(output, 'utf8')).toBe('A later manual change.\n')
  } finally {
    await f.close()
  }
})


test('Caveman reload shows an external config change instead of historical apply state', async ({ page }) => {
  const f = await fixture()
  try {
    await page.goto(`${f.url}?view=settings`)
    const caveman = page.getByRole('switch', { name: 'caveman built-in', exact: true })
    await expect(caveman).toBeEnabled()
    await caveman.click()
    await page.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(caveman).toHaveAttribute('aria-checked', 'true')
    await put(f.config, f.configBytes)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    await page.reload()
    await expect(caveman).toBeEnabled()
    await expect(caveman).toHaveAttribute('aria-checked', 'false')
    await caveman.click()
    await expect(page.getByRole('heading', { name: 'Enable Caveman', exact: true })).toBeVisible()
  } finally {
    await f.close()
  }
})

test('live Settings picks an unset effort from its levels, updates, and clears its new spec', async ({ page }) => {
  const f = await fixture()
  const created = join(f.root, '.agnostic-ai', 'settings', 'defaults.yaml')
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByText('Unconfigured fields', { exact: false }).click()
    const effort = page.locator('.field-row').filter({ has: page.getByText('Reasoning effort', { exact: true }) })
    const level = effort.getByRole('combobox', { name: 'Reasoning effort value' })
    await expect(effort.getByRole('textbox', { name: 'Reasoning effort value' })).toHaveCount(0)
    await expect(level.locator('option', { hasText: /^low$/ })).toHaveCount(1)
    await level.selectOption('high')
    await effort.getByRole('button', { name: 'Preview', exact: true }).click()
    await page.getByRole('region', { name: 'Reasoning effort change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(effort).toContainText('from .agnostic-ai/settings/defaults.yaml')
    expect(await readFile(created, 'utf8')).toContain('effort: high')
    await level.selectOption('low')
    await effort.getByRole('button', { name: 'Preview', exact: true }).click()
    await page.getByRole('region', { name: 'Reasoning effort change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(created, 'utf8')).toContain('effort: low')
    await effort.getByRole('button', { name: 'Preview removal' }).click()
    await page.getByRole('region', { name: 'Reasoning effort change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(effort).toContainText('Not set')
    await expect(readFile(created)).rejects.toThrow()
  } finally { await f.close() }
})

test('live Settings keeps a pack model visible while the editor targets the project spec', async ({ page }) => {
  const f = await fixture()
  const pack = '.agnostic-ai/packs/team/settings/team.yaml'
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    await put(join(f.root, 'agnostic.packs.lock'), 'version: 1\npacks:\n  - name: team\n')
    await put(join(f.root, pack), 'name: team\nmodel: sonnet\n')
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    const model = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    await expect(model.locator('.field-source')).toContainText('sonnet')
    await expect(model.locator('.field-source')).toContainText(`from ${pack}`)
    const input = model.getByRole('textbox', { name: 'Default model value' })
    await expect(input).toHaveValue('')
    await expect(input).toHaveAttribute('placeholder', 'Not set in this file')
    await expect(model).toContainText('Saves to .agnostic-ai/settings/defaults.yaml')
    await input.fill('opus')
    await model.getByRole('button', { name: 'Preview', exact: true }).click()
    await page.getByRole('region', { name: 'Default model change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(model.locator('.field-source')).toHaveCount(1)
    await expect(model.locator('.field-source')).toContainText(`from ${pack}`)
    await expect(input).toHaveValue('opus')
    await expect(model).toContainText('from .agnostic-ai/settings/defaults.yaml')
  } finally { await f.close() }
})

test('live Settings previews, cancels, applies, and undoes an effort change for Claude Code and Codex', async ({ page }) => {
  const f = await fixture()
  try {
    await put(f.config, f.configBytes.replace('    - claude # team tool\n', '    - claude # team tool\n    - codex\n'))
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    const before = await projectFiles(f.root)
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByText('Unconfigured fields', { exact: false }).click()
    const effort = page.locator('.field-row').filter({ has: page.getByText('Reasoning effort', { exact: true }) })
    await effort.getByRole('combobox', { name: 'Reasoning effort value' }).selectOption('high')
    await expect(effort.getByRole('button', { name: 'Apply', exact: true })).toHaveCount(0)
    await expect(effort.getByRole('button', { name: 'Clear', exact: true })).toHaveCount(0)
    await effort.getByRole('button', { name: 'Preview', exact: true }).click()
    const preview = page.getByRole('region', { name: 'Reasoning effort change preview' })
    await expect(preview).toContainText('Effort set to high')
    for (const path of ['.agnostic-ai/settings/native.yaml', '.claude/settings.json', '.codex/config.toml', '.agnostic-ai/.sync-state']) {
      await expect(preview).toContainText(path)
    }
    expect(await projectFiles(f.root)).toEqual(before)
    await preview.getByRole('button', { name: 'Cancel', exact: true }).click()
    await expect(preview).toHaveCount(0)
    expect(await projectFiles(f.root)).toEqual(before)

    await effort.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(preview).toBeVisible()
    await page.reload()
    await page.getByText('Unconfigured fields', { exact: false }).click()
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.getByText('Last applied: effort set to high.')).toBeVisible()
    await expect(effort.getByRole('combobox', { name: 'Reasoning effort value' })).toHaveValue('high')
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
    expect(await readFile(join(f.root, '.codex', 'config.toml'), 'utf8')).toContain('model_reasoning_effort = "high"')

    await page.getByRole('button', { name: 'Undo last change' }).click()
    await expect(page.getByText('Previous files restored.')).toBeVisible()
    expect(await projectFiles(f.root)).toEqual(before)
  } finally { await f.close() }
})

test('live Settings explains which model each tool gets from shared, personal, and per-tool settings', async ({ page }) => {
  const f = await fixture()
  try {
    await put(f.config, f.configBytes.replace('    - claude # team tool\n', '    - claude # team tool\n    - codex\n'))
    await put(f.settings, 'name: native\nmodel: opus\neffort: high\n')
    await put(f.localSettings, 'name: native\nmodel: sonnet\n')
    await put(join(f.root, '.agnostic-ai', 'settings', 'z-codex.yaml'), 'name: z-codex\ntargets: [codex]\nmodel: gpt-5.5\n')
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    const model = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    await model.getByText('What each tool gets').click()
    const groups = model.getByRole('list', { name: 'Default model by tool' })
    await expect(groups).toContainText('Claude Code: sonnet')
    await expect(groups).toContainText('Codex: gpt-5.5')

    const detail = model.locator('.field-resolution-detail')
    await expect(detail).toContainText('Sync writes sonnet.')
    await expect(detail).toContainText('From .agnostic-ai/local/settings/native.yaml')
    await expect(detail).toContainText('opus in .agnostic-ai/settings/native.yaml: Your local file .agnostic-ai/local/settings/native.yaml overrides it.')
    await expect(detail).toContainText('in .agnostic-ai/settings/z-codex.yaml: This spec does not apply to Claude Code.')
    await expect(detail).toContainText('Installed Claude Code files match what sync would write.')
    await expect(detail).toContainText('agnostic-ai does not see what a running tool uses.')

    await model.getByRole('combobox', { name: 'Tool' }).selectOption('codex')
    await expect(detail).toContainText('Sync writes gpt-5.5.')
    await expect(detail).toContainText('sonnet in .agnostic-ai/local/settings/native.yaml: It is a Claude model name, which Codex cannot load, so sync leaves it out.')
    await page.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    await expect(model.getByRole('button', { name: 'Preview local reset', exact: true })).toBeEnabled()

    const effort = page.locator('.field-row').filter({ has: page.getByText('Reasoning effort', { exact: true }) })
    await effort.getByText('What each tool gets').click()
    await expect(effort.getByRole('list', { name: 'Reasoning effort by tool' })).toContainText('Claude Code, Codex: high')
  } finally { await f.close() }
})

test('live Settings rejects a stale preview and keeps the draft until reloaded', async ({ page }) => {
  const f = await fixture()
  try {
    await put(f.settings, 'name: native\nmodel: sonnet\neffort: high\n')
    await rm(f.localSettings)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    const model = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    const input = model.getByRole('textbox', { name: 'Default model value' })
    await expect(input).toHaveValue('sonnet')
    await put(f.settings, 'name: native\nmodel: opus\neffort: high\n')
    await input.fill('haiku')
    await model.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(model.getByRole('alert')).toContainText('model changed after this page loaded and is now opus')
    expect(await readFile(f.settings, 'utf8')).toBe('name: native\nmodel: opus\neffort: high\n')
    await expect(input).toHaveValue('haiku')
    await page.route('**/api/views/overview', (route) => route.abort())
    await model.getByRole('button', { name: 'Reload' }).click()
    const failed = page.getByRole('alert').filter({ hasText: 'The overview could not be refreshed.' })
    await expect(failed).toBeVisible()
    await expect(failed).not.toContainText('Your change was saved')
    await expect(input).toHaveValue('haiku')
    await page.unroute('**/api/views/overview')
    await failed.getByRole('button', { name: 'Retry' }).click()
    await expect(model.getByRole('status')).toContainText('is now opus. Your draft is kept')
    await expect(input).toHaveValue('haiku')
    await model.getByRole('button', { name: 'Preview', exact: true }).click()
    const preview = page.getByRole('region', { name: 'Default model change preview' })
    await expect(preview).toBeVisible()
    expect(await readFile(f.settings, 'utf8')).toBe('name: native\nmodel: opus\neffort: high\n')
    await preview.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(f.settings, 'utf8')).toBe('name: native\nmodel: haiku\neffort: high\n')
    await run(binary, ['sync', '--check'], { cwd: f.root, env: f.env })
  } finally { await f.close() }
})

test('live Settings rejects a stale personal preview from another tab', async ({ page, browser }) => {
  const f = await fixture()
  const other = await browser.newPage()
  try {
    await put(f.settings, 'name: native\nmodel: sonnet\n')
    await rm(f.localSettings)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    for (const tab of [page, other]) {
      await tab.goto(`${f.url}?view=settings&tab=preferences`)
      await tab.getByRole('button', { name: 'Local (not committed)', exact: true }).click()
    }
    const model = (tab: typeof page) => tab.locator('.field-row').filter({ has: tab.getByText('Default model', { exact: true }) })
    await model(other).getByRole('textbox', { name: 'Default model value' }).fill('haiku')
    await model(other).getByRole('button', { name: 'Preview', exact: true }).click()
    await other.getByRole('region', { name: 'Default model change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(model(other).locator('.badge', { hasText: 'local' })).toBeVisible()
    await model(page).getByRole('textbox', { name: 'Default model value' }).fill('opus')
    await model(page).getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(model(page).getByRole('alert')).toContainText('is now haiku')
    expect(await readFile(f.localSettings, 'utf8')).toContain('model: haiku')
    await expect(model(page).getByRole('textbox', { name: 'Default model value' })).toHaveValue('opus')
  } finally { await other.close(); await f.close() }
})

test('live Settings keeps a draft when a delayed overview contains a newer value', async ({ page }) => {
  const f = await fixture()
  try {
    await put(f.settings, 'name: native\nmodel: sonnet\neffort: high\n')
    await rm(f.localSettings)
    await run(binary, ['sync'], { cwd: f.root, env: f.env })
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    const model = page.locator('.field-row').filter({ has: page.getByText('Default model', { exact: true }) })
    const input = model.getByRole('textbox', { name: 'Default model value' })
    await input.fill('haiku')
    let release = () => {}
    const held = new Promise<void>((resolve) => { release = resolve })
    await page.route('**/api/views/overview', async (route) => { await held; await route.continue() })
    const effort = page.locator('.field-row').filter({ has: page.getByText('Reasoning effort', { exact: true }) })
    await effort.getByRole('combobox', { name: 'Reasoning effort value' }).selectOption('low')
    await effort.getByRole('button', { name: 'Preview', exact: true }).click()
    await page.getByRole('region', { name: 'Reasoning effort change preview' }).getByRole('button', { name: 'Apply', exact: true }).click()
    // The server writes the source before it verifies the generated files, so an edit before this status fails the apply.
    await expect(page.getByRole('status').filter({ hasText: 'applied and verified in the generated files' })).toBeVisible()
    expect(await readFile(f.settings, 'utf8')).toBe('name: native\nmodel: sonnet\neffort: low\n')
    await put(f.settings, 'name: native\nmodel: opus\neffort: low\n')
    const refreshed = page.waitForResponse('**/api/views/overview')
    release()
    await refreshed
    await page.unroute('**/api/views/overview')
    await expect(input).toHaveValue('haiku')
    await model.getByRole('button', { name: 'Preview', exact: true }).click()
    await expect(model.getByRole('alert')).toContainText('is now opus')
    expect(await readFile(f.settings, 'utf8')).toBe('name: native\nmodel: opus\neffort: low\n')
    await expect(input).toHaveValue('haiku')
  } finally { await f.close() }
})

test('live finding opens its file on the server disk in the chosen editor', async ({ page }) => {
  const f = await fixture()
  try {
    const permissions = join(f.root, '.agnostic-ai', 'settings', 'permissions.yaml')
    await put(permissions, 'permissions:\n  allow: [read]\n')
    await page.goto(`${f.url}?view=authority`)
    const finding = page.locator('.finding', { hasText: 'LINT038' })
    await findingDetails(finding)
    const open = finding.getByRole('link', { name: /^Open .+ in Cursor$/ })
    const href = await open.getAttribute('href')
    expect(href).toMatch(/^cursor:\/\/file\/.+\/\.agnostic-ai\/settings\/permissions\.yaml$/)
    expect(await stat(fileURLToPath(`file://${new URL(href!).pathname}`))).toBeTruthy()
    await page.goto(`${f.url}?view=settings&tab=editor`)
    await page.getByRole('combobox', { name: 'Open files in' }).selectOption('vscode')
    await page.goto(`${f.url}?view=authority`)
    await findingDetails(finding)
    await expect(finding.getByRole('link', { name: /^Open .+ in VS Code$/ })).toHaveAttribute('href', href!.replace(/^cursor:/, 'vscode:'))
    await expect(finding.getByRole('button', { name: /^Copy path of / })).toBeVisible()
  } finally {
    await f.close()
  }
})

test('live Recheck tells a fixed finding from a remaining, new, or unchecked one without leaving the page', async ({ page }) => {
  const f = await fixture()
  try {
    const permissions = join(f.root, '.agnostic-ai', 'settings', 'permissions.yaml')
    await put(permissions, 'permissions:\n  allow: [read, edit]\n')
    await page.goto(`${f.url}?view=authority`)
    const finding = (word: string) => page.locator('.finding:not(.finding-rechecked)', { hasText: `bare ${word} now covers` })
    const read = finding('read')
    await findingDetails(read)
    await expect(read.getByRole('link', { name: /^Open .+ in Cursor$/ })).toBeVisible()
    await expect(read.getByRole('button', { name: 'Copy prompt' })).toBeVisible()
    await page.getByRole('searchbox').fill('permissions')
    const url = page.url()

    await put(permissions, 'permissions:\n  allow: ["read(src/**)", edit, shell]\n')
    await (await findingDetails(read)).getByRole('button', { name: 'Recheck' }).click()
    const gone = page.locator('.finding-rechecked')
    await expect(gone.getByRole('status')).toHaveText('This finding no longer appears. 1 new finding appears in .agnostic-ai/settings/permissions.yaml.')
    await expect(gone).toBeFocused()
    await expect(read).toHaveCount(0)
    await expect(finding('shell').getByText('New since recheck')).toBeVisible()
    await expect(page.getByRole('searchbox')).toHaveValue('permissions')
    expect(page.url()).toBe(url)

    const edit = finding('edit')
    await (await findingDetails(edit)).getByRole('button', { name: 'Recheck' }).click()
    await expect(edit.locator('.finding-recheck-result')).toHaveText('This finding still appears after the recheck.')
    await expect(gone).toHaveCount(0)

    await page.route('**/api/views/overview', (route) => route.abort())
    await (await findingDetails(edit)).getByRole('button', { name: 'Recheck' }).click()
    await expect(page.getByRole('alert').filter({ hasText: 'The overview could not be refreshed.' })).toBeVisible()
    await expect(edit.locator('.finding-recheck-result')).toHaveText('The recheck did not finish, so this finding may still apply.')
    await expect(edit).toContainText('bare edit now covers every file edit')

    await page.unroute('**/api/views/overview')
    await page.getByRole('alert').getByRole('button', { name: 'Retry' }).click()
    await expect(page.getByRole('alert')).toHaveCount(0)
    await expect(edit.locator('.finding-recheck-result')).toHaveText('')

    await rm(permissions)
    await (await findingDetails(edit)).getByRole('button', { name: 'Recheck' }).click()
    const other = page.locator('section.block', { has: page.getByRole('heading', { name: 'Other findings' }) })
    await expect(other.locator('.finding-rechecked .finding-recheck-result')).toHaveText('This finding no longer appears.')
    await expect(other.locator('.finding-rechecked')).toBeFocused()
  } finally { await f.close() }
})

test('live user-level voice explains a whole personal clear and refuses member edits', async ({ page, request }) => {
  const f = await fixture(true)
  try {
    const shared = 'name: native\nvoice:\n  enabled: true\n  mode: hold\n  language: es\n'
    const local = 'name: native\nvoice: null\n'
    await put(f.settings, shared)
    await put(f.localSettings, local)
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    for (const label of ['Voice dictation', 'Voice mode', 'Voice language']) {
      const row = page.locator('.field-row').filter({ has: page.getByText(label, { exact: true }) })
      await expect(row).toContainText('Remove voice: null')
      await expect(row).toContainText('local/settings/native.yaml')
      await expect(row.getByRole('button', { name: /^(Save|Update|Clear|Reset to the user value)$/ })).toHaveCount(0)
    }
    for (const audience of ['shared', 'personal']) {
      const response = await request.post(`${f.url}api/edit/field`, { data: { audience, path: 'settings/native.yaml', key: 'voice.mode', value: 'tap', expected: 'hold' } })
      expect(response.status()).toBe(400)
      expect(await response.text()).toContain('Remove voice: null')
    }
    expect(await readFile(f.settings, 'utf8')).toBe(shared)
    expect(await readFile(f.localSettings, 'utf8')).toBe(local)
  } finally { await f.close() }
})

test('live user-level voice edits comment-only and whitespace-only settings without losing bytes', async ({ request }) => {
  const f = await fixture(true)
  try {
    await rm(f.localSettings)
    for (const original of [' \n', '# My settings\n']) {
      await put(f.settings, original)
      for (const [key, value] of [['voice.enabled', true], ['voice.mode', 'hold']] as const) {
        const response = await request.post(`${f.url}api/edit/field`, { data: { audience: 'shared', path: 'settings/native.yaml', key, value, expected: null } })
        expect(response.status()).toBe(200)
      }
      expect(await readFile(f.settings, 'utf8')).toContain(original)
    }
  } finally { await f.close() }
})

test('live user-level voice edits an independent spec beside a personal clear', async ({ page }) => {
  const f = await fixture(true)
  try {
    await rm(f.settings)
    await rm(f.localSettings)
    const a = join(f.root, 'settings', 'a.yaml')
    const local = join(f.root, 'local', 'settings', 'a.yaml')
    const z = join(f.root, 'settings', 'z.yaml')
    const sharedA = 'name: a\nvoice:\n  enabled: true\n  mode: hold\n'
    const clear = 'name: a\nvoice: null\n'
    await put(a, sharedA)
    await put(local, clear)
    await put(z, 'name: z\nvoice:\n  enabled: false\n  mode: tap\n  language: es\n')
    await page.goto(`${f.url}?view=settings&tab=preferences`)
    await page.getByRole('button', { name: 'User (every project)', exact: true }).click()
    const row = page.locator('.field-row').filter({ has: page.getByText('Voice mode', { exact: true }) })
    await expect(row).not.toContainText('non-scalar')
    await row.getByRole('combobox', { name: 'Voice mode value' }).selectOption('hold')
    await row.getByRole('button', { name: 'Apply', exact: true }).click()
    await expect.poll(() => readFile(z, 'utf8')).toContain('mode: hold')
    await row.getByLabel('Save to').selectOption('settings/a.yaml')
    await expect(row).toContainText('Remove voice: null')
    await row.getByLabel('Save to').selectOption('settings/z.yaml')
    await expect(row.getByRole('combobox', { name: 'Voice mode value' })).toHaveValue('hold')
    expect(await readFile(a, 'utf8')).toBe(sharedA)
    expect(await readFile(local, 'utf8')).toBe(clear)
  } finally { await f.close() }
})

test('live Show content reads an agent and refuses files outside the configuration', async ({ page }) => {
  const f = await fixture()
  try {
    await page.goto(`${f.url}?view=context`)
    await selectTab(page, 'Agents')
    const row = page.locator('.item-row').filter({ hasText: 'reviewer' })
    await row.getByText('Show content', { exact: true }).click()
    await expect(row.getByLabel('Frontmatter')).toContainText('tools: Read')
    await expect(row.locator('.source-text')).toHaveText('Review one change.\n')
    await expect(row.getByRole('button', { name: 'Copy path of reviewer' })).toBeVisible()
    const outside = join(f.userHome, 'notes.md')
    await put(outside, 'Private notes.\n')
    for (const path of [f.config, join(f.root, 'CLAUDE.md'), outside, `${join(f.root, '.agnostic-ai', 'agents')}/../agents/reviewer.md`]) {
      const response = await page.request.get(`${f.url}api/views/source?path=${encodeURIComponent(path.replaceAll('\\', '/'))}`)
      expect(response.status(), path).toBe(404)
    }
  } finally {
    await f.close()
  }
})

async function conversationServers() {
  const temporary = await mkdtemp(join(tmpdir(), 'agnostic-ui-live-'))
  const userHome = join(temporary, 'user')
  const home = join(temporary, 'global')
  const claudeDir = join(userHome, '.claude')
  const folder = join(temporary, 'app')
  // Every store and the marks file sit in the fixture, never in the person's own folders.
  const env = {
    ...process.env,
    AGNOSTIC_AI_HOME: home,
    AGNOSTIC_AI_NO_UPDATE_CHECK: '1',
    AGNOSTIC_AI_TARGET: '',
    HOME: userHome,
    USERPROFILE: userHome,
    APPDATA: join(temporary, 'config'),
    XDG_CONFIG_HOME: join(temporary, 'config'),
    LOCALAPPDATA: join(temporary, 'cache'),
    XDG_CACHE_HOME: join(temporary, 'cache'),
    CLAUDE_CONFIG_DIR: claudeDir,
    CODEX_HOME: join(userHome, '.codex'),
    NO_COLOR: '1',
  }
  const servers: ChildProcess[] = []
  await mkdir(folder, { recursive: true })
  await put(join(home, 'agnostic-ai.yaml'), 'version: 1\ntargets:\n    - claude\nbuiltins: []\n')
  return {
    claudeDir,
    writeSession: (id: string, prompt: string, at: Date) => put(join(claudeDir, 'projects', folder.replace(/[^A-Za-z0-9]/g, '-'), `${id}.jsonl`), JSON.stringify({
      type: 'user', cwd: folder, entrypoint: 'cli', timestamp: at.toISOString(),
      message: { role: 'user', content: prompt },
    }) + '\n'),
    start: async (...args: string[]) => {
      const child = spawn(binary, ['serve', '--scope', 'user', '--addr', '127.0.0.1:0', ...args], { cwd: temporary, env, stdio: ['ignore', 'pipe', 'pipe'] })
      servers.push(child)
      return serverURL(child)
    },
    close: async () => {
      for (const server of servers) await stop(server)
      if (!temporary.startsWith(join(tmpdir(), 'agnostic-ui-live-'))) throw new Error('Unexpected fixture directory')
      await rm(temporary, { recursive: true, force: true })
    },
  }
}

function postConversation(server: string, action: 'mark' | 'rename', body: object) {
  const origin = server.replace(/\/$/, '')
  return fetch(`${origin}/api/conversations/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: origin },
    body: JSON.stringify(body),
  })
}

test('live a rename made through another server shows after a reload and in a search', async ({ page }) => {
  const f = await conversationServers()
  try {
    const id = '11111111-1111-4111-8111-111111111111'
    await f.writeSession(id, 'Fix the parser', new Date())
    // The companion's server answers the API only; the dashboard is another process.
    const companion = await f.start('--api-only')
    const dashboard = await f.start()

    await page.goto(dashboard)
    await expect(page.getByRole('heading', { level: 3, name: 'Fix the parser', exact: true })).toBeVisible()

    const renamed = await postConversation(companion, 'rename', { tool: 'claude', id, title: 'Release notes' })
    expect(renamed.status).toBe(204)

    await page.reload()
    await expect(page.getByRole('heading', { level: 3, name: 'Release notes', exact: true })).toBeVisible()
    await expect(page.getByRole('heading', { level: 3, name: 'Fix the parser', exact: true })).toHaveCount(0)
    await page.getByRole('searchbox', { name: 'Search conversations' }).fill('release notes')
    await expect(page.locator('li.conversation')).toHaveCount(1)
    await expect(page.getByRole('heading', { level: 3, name: 'Release notes', exact: true })).toBeVisible()
  } finally {
    await f.close()
  }
})

test('live an old pin is shared with the web list and can be cleared there', async ({ page }) => {
  const f = await conversationServers()
  try {
    const id = '11111111-1111-4111-8111-111111111111'
    const older = new Date(Date.now() - 35 * 24 * 60 * 60_000)
    await f.writeSession(id, 'Cut the release', older)
    await f.writeSession('22222222-2222-4222-8222-222222222222', 'Review the new changes', new Date())
    const companion = await f.start('--api-only')
    const dashboard = await f.start()
    const firstPage = async () => (await (await fetch(`${dashboard}api/views/conversations`)).json()).conversations as { id: string; pinnedAt?: string }[]
    expect((await firstPage()).map((chat) => chat.id)).not.toContain(id)

    expect((await postConversation(companion, 'mark', { tool: 'claude', id, as: 'pinned' })).status).toBe(204)
    await page.goto(dashboard)
    const pinned = page.getByRole('region', { name: /^Pinned/ })
    await expect(pinned.getByRole('heading', { level: 3, name: 'Cut the release' })).toBeVisible()
    expect((await firstPage()).find((chat) => chat.id === id)?.pinnedAt).toBeTruthy()

    await pinned.getByRole('button', { name: 'More actions for Cut the release' }).click()
    await page.getByRole('menuitem', { name: 'Unpin' }).click()
    await expect(pinned).toHaveCount(0)
    expect((await firstPage()).map((chat) => chat.id)).not.toContain(id)
  } finally {
    await f.close()
  }
})

test('live the row menu renames a chat and marks it complete through the page', async ({ page }) => {
  const f = await conversationServers()
  try {
    const id = '11111111-1111-4111-8111-111111111111'
    await f.writeSession(id, 'Fix the parser', new Date())
    const dashboard = await f.start()
    const row = (title: string) => page.locator('li.conversation').filter({ has: page.getByRole('heading', { level: 3, name: title, exact: true, includeHidden: true }) })

    await page.goto(dashboard)
    await row('Fix the parser').getByRole('button', { name: 'More actions for Fix the parser' }).click()
    await page.getByRole('menuitem', { name: 'Rename…', exact: true }).click()
    const field = page.getByRole('textbox', { name: 'New name for Fix the parser' })
    await field.fill('Release notes')
    await field.press('Enter')
    await expect(row('Release notes')).toBeVisible()
    await expect(row('Release notes').getByRole('status')).toHaveText('Renamed.')

    await row('Release notes').getByRole('button', { name: 'More actions for Release notes' }).click()
    await page.getByRole('menuitem', { name: 'Mark complete', exact: true }).click()
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Archived 1'])
    const listed = await (await fetch(`${dashboard}api/views/conversations`)).json() as { conversations: { id: string; title: string; completedAt?: string }[] }
    const chat = listed.conversations.find((c) => c.id === id)
    expect(chat?.title).toBe('Release notes')
    expect(chat?.completedAt).toBeTruthy()
  } finally {
    await f.close()
  }
})

test('live an archived session that starts working leaves Archived on another server after a reload', async ({ page }) => {
  test.skip(process.platform === 'win32', 'Claude Code reports a running session by pid; the fixture uses this process')
  const f = await conversationServers()
  try {
    const resumed = '11111111-1111-4111-8111-111111111111'
    const other = '22222222-2222-4222-8222-222222222222'
    // A minute old, so an archive made now is not overtaken by the second it was written in.
    const earlier = new Date(Date.now() - 60_000)
    await f.writeSession(resumed, 'Fix the parser', earlier)
    await f.writeSession(other, 'Review the branch', earlier)
    const companion = await f.start('--api-only')
    const dashboard = await f.start()
    for (const id of [resumed, other]) {
      expect((await postConversation(companion, 'mark', { tool: 'claude', id, as: 'completed' })).status).toBe(204)
    }
    const row = (prompt: string) => page.locator('li.conversation').filter({ has: page.getByRole('heading', { level: 3, name: prompt, exact: true, includeHidden: true }) })
    const archived = page.getByRole('region', { name: /^Archived/ })
    const archivedDetails = archived.locator('details')
    const working = page.getByRole('region', { name: /^Working/ })
    const active = page.getByRole('region', { name: /^Active/ })
    const resumedState = async () => {
      const listed = await (await fetch(`${companion}api/views/conversations`)).json() as { conversations: { id: string; state: string; completedAt?: string }[] }
      const c = listed.conversations.find((c) => c.id === resumed)
      return { state: c?.state, completedAt: c?.completedAt }
    }

    await page.goto(dashboard)
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Archived 2'])
    await expect(archived).toBeVisible()
    await expect(archivedDetails).not.toHaveAttribute('open')
    await expect(archived.locator('li.conversation')).toHaveCount(2)
    await expect(row('Fix the parser')).toBeHidden()
    await expect(row('Review the branch')).toBeHidden()
    await archivedDetails.locator('summary').click()
    await expect(archivedDetails).toHaveAttribute('open')
    await expect(archived.getByRole('heading', { level: 3 })).toHaveCount(2)
    await expect(row('Fix the parser')).toBeVisible()
    await expect(row('Review the branch')).toBeVisible()

    const session = join(f.claudeDir, 'sessions', `${process.pid}.json`)
    await put(session, JSON.stringify({ pid: process.pid, sessionId: resumed, status: 'busy' }))
    // An archive made in the second a read began stands for that read, so the next poll clears it.
    await expect.poll(resumedState, { timeout: 5_000 }).toEqual({ state: 'working', completedAt: undefined })

    await page.reload()
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Working 1', 'Archived 1'])
    await expect(working).toBeVisible()
    await expect(working.locator('details')).toHaveAttribute('open')
    await expect(working.getByRole('heading', { level: 3 })).toHaveText(['Fix the parser'])
    await expect(row('Fix the parser')).toBeVisible()
    await expect(archivedDetails).not.toHaveAttribute('open')
    await archivedDetails.locator('summary').click()
    await expect(archivedDetails).toHaveAttribute('open')
    await expect(archived.getByRole('heading', { level: 3 })).toHaveText(['Review the branch'])
    await expect(row('Review the branch')).toBeVisible()

    await put(session, JSON.stringify({ pid: process.pid, sessionId: resumed, status: 'idle' }))
    await expect.poll(resumedState, { timeout: 5_000 }).toEqual({ state: 'active', completedAt: undefined })
    await page.reload()
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Active 1', 'Archived 1'])
    await expect(working).toHaveCount(0)
    await expect(active).toBeVisible()
    await expect(active.locator('details')).toHaveAttribute('open')
    await expect(active.getByRole('heading', { level: 3 })).toHaveText(['Fix the parser'])
    await expect(row('Fix the parser')).toBeVisible()
    await expect(archivedDetails).not.toHaveAttribute('open')
    await archivedDetails.locator('summary').click()
    await expect(archivedDetails).toHaveAttribute('open')
    await expect(archived.getByRole('heading', { level: 3 })).toHaveText(['Review the branch'])
    await expect(row('Review the branch')).toBeVisible()
  } finally {
    await f.close()
  }
})
