import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { approvalsConfirmOf, approvalsStatusOf, companionApprovalsNeedSetup, escapeTarget, hideLabelOf, installedVersionOf, menuRowsOf, syncConfirmOf, syncFailureOf, syncResultOf, updateBadgeOf, updateFeed, updateConfirmOf, updateLabelOf, updateMessageOf } from '../frontend/model.js'

const { sections, updatesLabel, items } = JSON.parse(await readFile(new URL('../frontend/menu.json', import.meta.url), 'utf8'))
const preferences = { shortcut: 'Ctrl+Alt+Space', sendShortcut: 'Ctrl+Alt+V', startAtLogin: true, checkForUpdates: true }
const appearance = { animate: false, dimWhenIdle: true, smallCompanion: false, presence: 'shown' }
const mailbox = { approveAgentSends: true }
const approvals = { approvals: { mode: 'ask', companion: false, overrides: { tools: 0, projects: 0, alwaysAsk: 0 }, shadowed: [], tools: [] }, sync: { needed: false, reasons: [] } }

test('the shared menu groups controls in section order and names one Updates entry', () => {
  assert.deepEqual(sections.map((section) => section.label), ['Appearance', 'Permissions', 'Shortcuts', 'App'])
  assert.equal(updatesLabel, 'Updates')
  assert.deepEqual(sections.map((section) => items.filter((item) => item.section === section.id).map((item) => item.id)), [
    ['animate', 'dimWhenIdle', 'smallCompanion'],
    ['approvalsMode', 'approvalsCompanion', 'approveAgentSends'],
    ['shortcut', 'sendShortcut', 'keyboardShortcuts'],
    ['startAtLogin', 'update', 'checkForUpdates', 'hide', 'quit'],
  ])
  assert.deepEqual(items.filter((item) => item.page).map((item) => item.section), ['permissions', 'permissions', 'permissions', 'shortcuts'])
})

test('without an update entry, the menu shows the twelve items in the list order, with the values in effect', () => {
  const rows = menuRowsOf(items, { preferences, appearance, mailbox, approvals, update: { state: 'unavailable' } })
  assert.deepEqual(
    rows.map(({ id, kind, value }) => [id, kind, value]),
    [
      ['animate', 'switch', false],
      ['dimWhenIdle', 'switch', true],
      ['smallCompanion', 'switch', false],
      ['approvalsMode', 'choice', 'ask'],
      ['approvalsCompanion', 'switch', false],
      ['approveAgentSends', 'switch', true],
      ['shortcut', 'shortcut', 'Ctrl+Alt+Space'],
      ['sendShortcut', 'shortcut', 'Ctrl+Alt+V'],
      ['keyboardShortcuts', 'action', undefined],
      ['startAtLogin', 'switch', true],
      ['hide', 'action', undefined],
      ['quit', 'action', undefined],
    ],
  )
  assert.deepEqual(
    rows.map((row) => row.label),
    items.filter((item) => item.id !== 'update' && item.id !== 'checkForUpdates').map((item) => item.label),
  )
})

test('the update entry sits above Hide and Quit and follows the state', () => {
  const ids = (update) => menuRowsOf(items, { preferences, appearance, update }).map((row) => row.id)
  assert.deepEqual(ids({ state: 'idle' }).slice(-4), ['update', 'checkForUpdates', 'hide', 'quit'])
  assert.ok(!ids(undefined).includes('update'))
  assert.ok(!ids(undefined).includes('checkForUpdates'))
  const automatic = (checkForUpdates) => menuRowsOf(items, { preferences: { ...preferences, checkForUpdates }, appearance, update: { state: 'idle' } }).find((item) => item.id === 'checkForUpdates')
  assert.deepEqual([automatic(true).kind, automatic(true).value, automatic(false).value], ['switch', true, false])
  const row = (update) => menuRowsOf(items, { preferences, appearance, update }).find((item) => item.id === 'update')
  assert.equal(row({ state: 'idle' }).hint, 'Checks for a newer release and shows its update options.')
  assert.deepEqual([row({ state: 'idle' }).label, row({ state: 'idle' }).disabled], ['Check for updates', false])
  assert.deepEqual([row({ state: 'checking' }).label, row({ state: 'checking' }).disabled], ['Checking for updates…', true])
  assert.deepEqual([row({ state: 'available', version: '0.97.0' }).label, row({ state: 'available', version: '0.97.0' }).disabled], ['Update to v0.97.0', false])
  assert.deepEqual([row({ state: 'updating', version: '0.97.0' }).label, row({ state: 'updating', version: '0.97.0' }).disabled], ['Updating to v0.97.0…', true])
  assert.equal(updateLabelOf('Check for updates', { state: 'failed', version: '0.97.0' }), 'Update to v0.97.0')
})

test('the settings button shows a badge only while an update is known', () => {
  assert.equal(updateBadgeOf({ state: 'idle' }), undefined)
  assert.equal(updateBadgeOf({ state: 'unavailable' }), undefined)
  assert.equal(updateBadgeOf({ state: 'checking' }), undefined)
  assert.equal(updateBadgeOf({ state: 'available', version: '0.97.0' }), 'Settings: update to v0.97.0 available')
  assert.equal(updateBadgeOf({ state: 'failed', version: '0.97.0' }), 'Settings: update to v0.97.0 available')
  assert.equal(updateBadgeOf({ state: 'checking', version: '0.97.0' }), 'Settings: update to v0.97.0 available')
  assert.equal(updateBadgeOf({ state: 'updating', version: '0.97.0' }), undefined)
})

test('Hide stays plain while the shortcut works: the item above shows it', () => {
  assert.equal(hideLabelOf('Hide Agnostic Companion', preferences), 'Hide Agnostic Companion')
  const rows = menuRowsOf(items, { preferences: { ...preferences, shortcut: 'Cmd+Shift+K' }, appearance, mailbox }, true)
  assert.equal(rows.find((row) => row.id === 'hide').label, 'Hide Agnostic Companion')
})

test('Hide names the way back when the shortcut does not work', () => {
  const refused = { ...preferences, shortcutProblem: 'Ctrl+Alt+Space is not active: another app holds these keys' }
  assert.equal(hideLabelOf('Hide Agnostic Companion', refused), 'Hide Agnostic Companion (agnostic-ai companion brings it back)')
  const rows = menuRowsOf(items, { preferences: refused, appearance, mailbox, packaged: true })
  assert.equal(rows.find((row) => row.id === 'hide').label, 'Hide Agnostic Companion (open the app again to bring it back)')
})

test('Quit says it asks first and the shortcut stops working, for every install', () => {
  const { hint } = items.find((item) => item.id === 'quit')
  assert.match(hint, /^Asks first.*shortcut stops working/)
  assert.doesNotMatch(hint, /agnostic-ai companion/)
})

test('Escape answers the quit question first, as Cancel', () => {
  assert.equal(escapeTarget({ quitConfirmOpen: true, deleteConfirmOpen: true, rowMenuOpen: true, renaming: true, settingsOpen: true }), 'quit-confirm')
  assert.equal(escapeTarget({ quitConfirmOpen: false, settingsOpen: true }), 'settings')
})

test('a switch with no value in either reply is refused', () => {
  assert.throws(() => menuRowsOf([{ id: 'sparkle', label: 'Sparkle', kind: 'switch' }], { preferences, appearance }), /no value for sparkle/)
})

test('an unknown kind is refused', () => {
  assert.throws(() => menuRowsOf([{ id: 'animate', label: 'Animate', kind: 'slider' }], { preferences, appearance }), /unknown kind slider/)
})

test('a page setting the server could not answer is left out, not refused', () => {
  const rows = menuRowsOf(items, { preferences, appearance, mailbox: undefined })
  assert.equal(rows.find((row) => row.id === 'approveAgentSends').unavailable, true)
  assert.deepEqual(rows.filter((row) => row.unavailable).map((row) => row.id), ['approvalsMode', 'approvalsCompanion', 'approveAgentSends'])
})

test('the approvals rows show the home config values, and a mode the menu does not offer hides the row', () => {
  const doc = { ...approvals, approvals: { ...approvals.approvals, mode: 'yolo', companion: true } }
  const rows = menuRowsOf(items, { preferences, appearance, mailbox, approvals: doc })
  assert.equal(rows.find((row) => row.id === 'approvalsMode').value, 'yolo')
  assert.equal(rows.find((row) => row.id === 'approvalsCompanion').value, true)
  const odd = menuRowsOf(items, { preferences, appearance, mailbox, approvals: { ...doc, approvals: { ...doc.approvals, mode: 'sometimes' } } })
  assert.equal(odd.find((row) => row.id === 'approvalsMode').unavailable, true)
})

test('the selector names four distinct approval levels with descriptions and icons', () => {
  const { choices } = items.find((item) => item.id === 'approvalsMode')
  assert.deepEqual(choices.map(({ value, label }) => [value, label]), [
    ['ask', 'Supervised'], ['edits', 'Auto-accept edits'], ['review', 'Auto-review'], ['yolo', 'Auto-approve'],
  ])
  assert.equal(new Set(choices.map(({ icon }) => icon)).size, 4)
  for (const choice of choices) assert.ok(choice.hint)
  const doc = { approvals: { ...approvals.approvals, mode: 'edits' } }
  assert.equal(menuRowsOf(items, { preferences, appearance, mailbox, approvals: doc }).find((row) => row.id === 'approvalsMode').value, 'edits')
})

test('all automatic modes ask before saving', () => {
  assert.match(approvalsConfirmOf('edits').body, /replace file contents/)
  assert.equal(approvalsConfirmOf('edits').go, 'Turn on')
  assert.equal(approvalsConfirmOf('ask'), undefined)
  assert.equal(approvalsConfirmOf('review').go, 'Turn on')
  assert.match(approvalsConfirmOf('yolo').body, /one at a time/)
})

test('the status line says why the mode is not in effect, what has its own mode, and what a local block hides', () => {
  const doc = {
    approvals: {
      mode: 'yolo',
      overrides: { tools: 2, projects: 1, alwaysAsk: 0 },
      shadowed: ['approvals.tools'],
      tools: [
        { tool: 'codex', mode: 'yolo', effective: 'ask', reason: 'the hook is not installed; add approvals to builtins in the home config and run sync --scope user' },
        { tool: 'cursor', mode: 'yolo', effective: 'ask', reason: 'Approvals not supported for cursor' },
        { tool: 'claude', mode: 'yolo', effective: 'yolo' },
      ],
    },
    sync: { needed: true, reasons: ['codex: the hook is not installed; add approvals to builtins in the home config and run sync --scope user'] },
  }
  assert.deepEqual(approvalsStatusOf(doc), {
    lines: [
      'Codex needs setup.',
      'Cursor still asks: Approvals not supported for cursor.',
      '2 tools and 1 folder have their own mode. Edit them in the dashboard.',
      'Your local home config hides approvals.tools from the shared one.',
    ],
    apply: true,
  })
  assert.deepEqual(approvalsStatusOf(approvals), { lines: [], apply: false })
  assert.deepEqual(approvalsStatusOf(undefined), { lines: [], apply: false })
})

test('companion permission setup stays pending while Codex needs trust', () => {
  const doc = { approvals: { companion: true, companionSetup: { codex: 'trust' } }, sync: { needed: false, reasons: [] } }
  assert.equal(companionApprovalsNeedSetup(doc), true)
  assert.deepEqual(approvalsStatusOf(doc), {
    lines: ['Open /hooks in Codex and trust the permission entry.'],
    apply: false,
  })
  assert.equal(companionApprovalsNeedSetup({ ...doc, approvals: { companion: true } }), false)
})

test('companion permission setup says when the Codex entry changed since it was trusted', () => {
  const doc = { approvals: { companion: true, companionSetup: { codex: 'retrust' } }, sync: { needed: false, reasons: [] } }
  assert.equal(companionApprovalsNeedSetup(doc), true)
  assert.deepEqual(approvalsStatusOf(doc), {
    lines: ['The Codex permission entry changed since you trusted it. Open /hooks in Codex and trust it again.'],
    apply: false,
  })
})

test('a Codex entry that changed since it was trusted reads as a trust step when the companion is off', () => {
  const doc = {
    approvals: {
      tools: [{ tool: 'codex', mode: 'yolo', effective: 'ask', reason: 'the Codex permission entry changed since you trusted it; open /hooks in Codex to trust it again' }],
    },
    sync: { needed: false, reasons: [] },
  }
  assert.deepEqual(approvalsStatusOf(doc).lines, ['Codex still asks: Trust the permission entry again in Codex’s /hooks screen.'])
})

test('companion permission setup names a missing supported tool without offering to write settings', () => {
  const doc = { approvals: { companion: true, companionUnavailable: true }, sync: { needed: false, reasons: [] } }
  assert.equal(companionApprovalsNeedSetup(doc), true)
  assert.deepEqual(approvalsStatusOf(doc), {
    lines: ['Add Claude Code or Codex to your configured tools to answer requests from the companion.'],
    apply: false,
  })
})

test('Auto-accept edits identifies unsupported tools and warns about native auto mode even for a tool override', () => {
  const unset = 'Claude Code auto mode is on with Claude Code 2.1.283 or later while permissions.defaultMode is unset in /h/.claude/settings.json; run sync --scope user to write "default"'
  const tools = [
    { tool: 'claude', mode: 'edits', effective: 'edits', notes: [unset] },
    { tool: 'cursor', mode: 'edits', effective: 'ask', reason: 'no supported edit hook' },
  ]
  for (const mode of ['edits', 'review']) {
    assert.deepEqual(approvalsStatusOf({ approvals: { mode, tools } }), {
      lines: [
        'Cursor still asks: Auto-accept edits is unavailable for this tool.',
        'Claude Code may still answer prompts with its own auto mode until you finish setup.',
      ],
      apply: true,
    })
  }
})

test('Supervised with a mode key that sync has not written yet says the tool may answer prompts itself, and offers setup', () => {
  const unset = 'Claude Code auto mode is on with Claude Code 2.1.283 or later while permissions.defaultMode is unset in /h/.claude/settings.json; run sync --scope user to write "default"'
  const doc = (mode, notes, toolMode = mode) => ({
    approvals: { mode, tools: [{ tool: 'claude', mode: toolMode, effective: toolMode, notes }, { tool: 'codex', mode: toolMode, effective: toolMode }] },
    sync: { needed: false, reasons: [] },
  })
  assert.deepEqual(approvalsStatusOf(doc('ask', [unset])), {
    lines: ['Claude Code may still answer prompts with its own auto mode until you finish setup.'],
    apply: true,
  })
  const qwen = { tool: 'qwen', mode: 'ask', effective: 'ask', notes: ['Qwen Code auto mode is on in a trusted folder while tools.approvalMode is unset in /h/.qwen/settings.json; run sync --scope user to write "default"'] }
  const both = doc('ask', [unset])
  both.approvals.tools.push(qwen)
  assert.deepEqual(approvalsStatusOf(both).lines, ['Claude Code and Qwen Code may still answer prompts with their own auto mode until you finish setup.'])
  assert.deepEqual(approvalsStatusOf(doc('ask', undefined)), { lines: [], apply: false })
  const noBlock = 'Claude Code auto mode is on with Claude Code 2.1.283 or later while permissions.defaultMode is unset in /h/.claude/settings.json; to see prompts, set permissions.default-mode to "default" in a home settings spec'
  assert.deepEqual(approvalsStatusOf(doc('', [noBlock], 'ask')), { lines: [], apply: false })
  const older = 'Claude Code auto mode is on with Claude Code 2.1.283 or later while permissions.defaultMode is unset in /h/.claude/settings.json; run sync --scope user to write "auto" for older releases'
  assert.deepEqual(approvalsStatusOf(doc('review', [older])).lines.filter((line) => line.includes('auto mode')), [])
})

test('the sync question lists every file and says it applies all pending changes', () => {
  const question = syncConfirmOf({ id: 'x', files: [{ path: '/h/.codex/hooks.json', change: 'create' }] })
  assert.deepEqual(question.files, ['create /h/.codex/hooks.json'])
  assert.match(question.body, /all pending changes to your tool settings/)
  assert.deepEqual(syncConfirmOf({ id: 'x', files: [{ path: 'a', change: 'update' }], notes: ['claude: a warning'] }).notes, ['claude: a warning'])
  assert.equal(syncConfirmOf({ id: 'x', files: [] }).go, undefined)
  assert.deepEqual(syncConfirmOf({ id: 'x', files: [{ path: 'a', change: 'update' }], commands: ['hook staged: curl x | sh'] }).commands, ['hook staged: curl x | sh'])
  assert.equal(syncResultOf({ written: ['a'], notes: ['Codex will show Hooks need review once. Open /hooks in Codex and trust it.'] }), 'Applied: 1 file written. Codex will show Hooks need review once. Open /hooks in Codex and trust it.')
  assert.equal(syncFailureOf(Object.assign(new Error('conflict.'), { command: 'agnostic-ai sync --scope user' })), 'conflict. Run agnostic-ai sync --scope user in a terminal.')
})

test('an update read that an event overtook does not overwrite the event', () => {
  const shown = []
  const feed = updateFeed((update) => shown.push(update.state))
  const showRead = feed.since()
  feed.event({ state: 'available', version: '0.97.0' })
  showRead({ state: 'checking' })
  feed.since()({ state: 'idle' })
  assert.deepEqual(shown, ['available', 'idle'])
})

test('the footer names the installed Companion independently of the offered release and CLI', () => {
  const update = { state: 'available', current: '0.101.0', version: '0.102.0', olderCLI: { version: '0.100.0' } }
  assert.deepEqual(installedVersionOf(update), { text: 'v0.101.0', spoken: 'agnostic-ai Companion version 0.101.0' })
  assert.deepEqual(installedVersionOf({ state: 'unavailable', current: '0.101.0' }), installedVersionOf(update))
  assert.deepEqual(installedVersionOf({ state: 'unavailable', current: '0.101.0', devBuild: 'dev-4804ee2' }), {
    text: 'v0.101.0',
    mark: 'dev',
    spoken: 'agnostic-ai Companion version 0.101.0, development build',
    title: 'Development build dev-4804ee2, not a published release',
  })
  assert.equal(installedVersionOf({ state: 'unavailable', current: '0.101.0', devBuild: 'dev' }).title, 'Development build, not a published release')
  assert.deepEqual(installedVersionOf({ state: 'unavailable' }), { text: 'dev', spoken: 'agnostic-ai Companion development build' })
})

test('the no-newer-release notice never names an unknown version', () => {
  const text = 'No newer version is available for this computer. This is a development build, so it has no version of its own.'
  for (const update of [{ state: 'idle', result: 'latest' }, { state: 'idle', result: 'latest', current: '' }, { state: 'idle', result: 'latest', current: 'dev' }]) {
    assert.deepEqual(updateMessageOf(update), { text })
  }
  assert.deepEqual(updateMessageOf({ state: 'idle', result: 'latest', current: '0.102.0' }), { text: 'No newer version is available for this computer. You have v0.102.0.' })
  assert.deepEqual(updateMessageOf({ state: 'idle', result: 'latest', current: 'v0.102.0' }), { text: 'No newer version is available for this computer. You have v0.102.0.' })
})

test('the older command note leaves out the app version when it is missing', () => {
  const olderCLI = { path: '/usr/local/bin/agnostic-ai', version: '0.100.0', command: 'agnostic-ai upgrade' }
  const known = updateMessageOf({ state: 'idle', result: 'latest', current: '0.101.0', olderCLI })
  assert.equal(known.text, 'No newer version is available for this computer. You have v0.101.0. The agnostic-ai command at /usr/local/bin/agnostic-ai is v0.100.0, older than this app (v0.101.0). Run this in a terminal to upgrade it.')
  const unknown = updateMessageOf({ state: 'idle', result: 'latest', olderCLI })
  assert.equal(unknown.text, 'No newer version is available for this computer. This is a development build, so it has no version of its own. The agnostic-ai command at /usr/local/bin/agnostic-ai is v0.100.0, older than this app. Run this in a terminal to upgrade it.')
  assert.equal(unknown.command, 'agnostic-ai upgrade')
  assert.equal(updateMessageOf({ state: 'idle', result: 'unreachable', olderCLI }).text.includes('undefined'), false)
})

test('the panel says each update step in plain words', () => {
  const current = '0.96.0'
  assert.equal(updateMessageOf({ state: 'idle', current }), undefined)
  assert.equal(updateMessageOf({ state: 'available', version: '0.97.0', current }), undefined)
  assert.deepEqual(updateMessageOf({ state: 'checking', current }), { text: 'Checking for updates…' })
  assert.deepEqual(updateMessageOf({ state: 'idle', result: 'latest', current }), { text: 'No newer version is available for this computer. You have v0.96.0.' })
  assert.deepEqual(updateMessageOf({ state: 'idle', result: 'unreachable', current }), { text: 'Could not check for updates. Check your connection and try again.' })
  assert.deepEqual(updateMessageOf({ state: 'available', version: '0.97.0', result: 'unreachable', current }), { text: 'Could not check for updates. Check your connection and try again.' })
  assert.deepEqual(updateMessageOf({ state: 'updating', version: '0.97.0', step: 'downloading', current }), { text: 'Downloading v0.97.0…' })
  assert.deepEqual(updateMessageOf({ state: 'updating', version: '0.97.0', step: 'verifying', current }), { text: 'Checking the download…' })
  assert.deepEqual(updateMessageOf({ state: 'updating', version: '0.97.0', step: 'restarting', current }), { text: 'Restarting…' })
  assert.deepEqual(updateMessageOf({ state: 'failed', version: '0.97.0', reason: 'the download did not match its checksum', log: '/tmp/companion-update.log', current }), {
    text: 'The update did not finish: the download did not match its checksum.',
    retry: true,
    log: '/tmp/companion-update.log',
    releasePage: true,
  })
  assert.deepEqual(updateMessageOf({ state: 'failed', version: '0.97.0', result: 'unreachable', reason: 'the download did not match its checksum', log: '/tmp/companion-update.log', current }), {
    text: 'The update did not finish: the download did not match its checksum. Could not check for updates. Check your connection and try again.',
    retry: true,
    log: '/tmp/companion-update.log',
    releasePage: true,
  })
})

test('a separate older command line tool gets a note with its own upgrade command', () => {
  const olderCLI = { path: '/opt/homebrew/bin/agnostic-ai', version: '0.95.0', command: "'/opt/homebrew/bin/agnostic-ai' upgrade" }
  assert.deepEqual(updateMessageOf({ state: 'idle', current: '0.96.0', olderCLI }), {
    text: 'The agnostic-ai command at /opt/homebrew/bin/agnostic-ai is v0.95.0, older than this app (v0.96.0). Run this in a terminal to upgrade it.',
    command: "'/opt/homebrew/bin/agnostic-ai' upgrade",
  })
  assert.deepEqual(updateMessageOf({ state: 'checking', current: '0.96.0', olderCLI }), { text: 'Checking for updates…' })
  assert.deepEqual(updateMessageOf({ state: 'idle', result: 'latest', current: '0.96.0', olderCLI }), {
    text: 'No newer version is available for this computer. You have v0.96.0. The agnostic-ai command at /opt/homebrew/bin/agnostic-ai is v0.95.0, older than this app (v0.96.0). Run this in a terminal to upgrade it.',
    command: "'/opt/homebrew/bin/agnostic-ai' upgrade",
  })
})

test('Escape answers the update question before the menus', () => {
  assert.equal(escapeTarget({ updateConfirmOpen: true, rowMenuOpen: true, settingsOpen: true }), 'update-confirm')
})

test('a terminal install that cannot update itself names the command to copy', () => {
  assert.deepEqual(updateMessageOf({ state: 'failed', version: '0.97.0', reason: 'the package manager could not run from the companion', log: '/tmp/u.log', command: 'agnostic-ai upgrade', current: '0.96.0' }), {
    text: 'The update did not finish: the package manager could not run from the companion.',
    retry: true,
    log: '/tmp/u.log',
    command: 'agnostic-ai upgrade',
    releasePage: true,
  })
  assert.deepEqual(updateConfirmOf({ state: 'available', version: '0.97.0' }), {
    title: 'Update to v0.97.0 and restart?',
    body: 'The app and its command line tool are replaced together. Your settings and chats stay. The companion is gone for a few seconds while it restarts.',
    go: 'Update and restart',
  })
  assert.equal(updateConfirmOf({ state: 'failed', version: '0.97.0', command: 'agnostic-ai upgrade', terminal: true }).go, 'Update and restart')
  assert.match(updateConfirmOf({ state: 'available', version: '0.97.0', terminal: true }).body, /^Runs agnostic-ai upgrade/)
  assert.deepEqual(updateConfirmOf({ state: 'available', version: '0.97.0', manual: true, command: 'agnostic-ai upgrade' }), {
    title: 'Update to v0.97.0',
    body: 'The companion cannot run this update itself. Run this in a terminal: it updates the command line tool and the companion together. The release page lists what changed.',
    go: 'Copy command',
    command: 'agnostic-ai upgrade',
    releasePage: true,
  })
})

test('an npm update with unknown ownership shows the release and package-manager guidance', () => {
  const question = updateConfirmOf({ state: 'available', version: '0.97.0', terminal: true, manual: true })
  assert.equal(question.title, 'Update to v0.97.0')
  assert.match(question.body, /Use the package manager you installed agnostic-ai with/)
  assert.equal(question.releasePage, true)
  assert.equal(question.command, undefined)
  assert.equal(question.go, undefined)
})

test('a verified npm command can be copied when an automatic update fails', () => {
  const command = "'/tmp/npm prefix A/bin/agnostic-ai' upgrade"
  const update = { state: 'available', version: '0.97.0', terminal: true, command }
  assert.equal(updateConfirmOf(update).go, 'Update and restart')
  assert.equal(updateConfirmOf({ ...update, manual: true }).command, command)
  assert.equal(updateMessageOf({ ...update, state: 'failed' }).command, command)
})

test('a verified npm command for Windows names PowerShell', () => {
  const command = String.raw`& 'C:\npm prefix A\agnostic-ai.exe' upgrade`
  const update = { state: 'available', version: '0.97.0', terminal: true, manual: true, command, commandShell: 'PowerShell' }
  const question = updateConfirmOf(update)
  assert.match(question.body, /Run this in PowerShell/)
  assert.equal(question.command, command)
})

test('an npm failure with no current command offers the release and a new check instead of retry', () => {
  const update = { state: 'failed', version: '0.97.0', terminal: true, manual: true, reason: 'the CLI was upgraded, but the companion update failed', log: '/tmp/u.log' }
  assert.equal(updateLabelOf('Check for updates', update), 'Check for updates')
  assert.equal(updateBadgeOf(update), undefined)
  const message = updateMessageOf(update)
  assert.match(message.text, /Check for updates again/)
  assert.equal(message.releasePage, true)
  assert.equal(message.retry, undefined)
  assert.equal(message.command, undefined)
  assert.equal(message.log, '/tmp/u.log')

  const missingCLI = updateMessageOf({ ...update, result: 'command-missing' })
  assert.match(missingCLI.text, /Repair that installation or reopen the companion from it/)
  assert.doesNotMatch(missingCLI.text, /npm/)
  assert.equal(missingCLI.releasePage, true)
  assert.equal(missingCLI.retry, undefined)
  assert.equal(missingCLI.command, undefined)
})

test('a check that cannot run the command does not blame the connection', () => {
  const terminal = updateMessageOf({ state: 'idle', result: 'command-missing', terminal: true })
  assert.match(terminal.text, /The agnostic-ai command that updates this companion could not run/)
  const packaged = updateMessageOf({ state: 'idle', result: 'command-missing' })
  assert.equal(packaged.text, 'The app was moved or changed while it ran, so it cannot check for updates. Quit it, open the app again, then check for updates.')
  for (const message of [terminal, packaged]) {
    assert.doesNotMatch(message.text, /connection/)
    assert.equal(message.releasePage, true)
  }
})
