import { Events } from '/wails/runtime.js'
import { CallError, askApprovals, checkForUpdates, hideCompanion, openReleasePage, readAppearance, readMenu, readMailboxSettings, readPreferences, readUpdate, saveAnimate, saveCheckForUpdates, saveDimWhenIdle, saveMailboxSettings, saveSendShortcut, saveShortcut, saveSmallCompanion, saveStartAtLogin, startUpdate } from '/api.js'
import { companionApprovalsNeedSetup, installedVersionOf, keycapsOf, menuRowsOf, offersUpdate, refusedAltGrOf, refusedShortcutOf, shortcutHelpRowsOf, shortcutOf, updateBadgeOf, updateConfirmOf, updateFeed, updateMessageOf } from '/model.js'
import { approvalsMenu } from '/panel-approvals.js'
import { holdTab } from '/panel-confirm.js'

export function menuPanel({ element, icon, isMac, packaged, queryInput, list, afterChange, say, sayFailure, openQuitConfirm, dismissRowMenuOutside }) {
  const menu = document.getElementById('menu')
  const menuButton = document.getElementById('menu-button')
  const permissions = document.getElementById('permissions')
  const menuProblem = document.getElementById('menu-problem')

  const settings = {
    /** menu.json, read on the first open. */
    items: undefined,
    metadata: undefined,
    sections: new Map(),
    updates: undefined,
    /** Each row's control by its id in menu.json. */
    controls: new Map(),
    /** Each row's placed element by its id, to hide a row whose value could not be read. */
    rows: new Map(),
    /** What the shell last said: {shortcut, shortcutProblem?, startAtLogin, startAtLoginProblem?, checkForUpdates}. */
    preferences: undefined,
    /** How the pages look: {animate, dimWhenIdle, smallCompanion, presence}. */
    appearance: undefined,
    /** The server's mailbox settings: {approveAgentSends}. */
    mailbox: undefined,
    /** The server's settings document, which the approvals rows read; undefined when it could not be read. */
    approvals: undefined,
    /** Whether this is the disk image app. */
    packaged,
    /** The update entry: {state, version?}. */
    update: { state: 'unavailable' },
    /** The id of the shortcut the next key press becomes; undefined otherwise. */
    recording: undefined,
    /** Why the last change was refused; shown until the next change. */
    refusal: undefined,
  }

  /** A setting the server keeps, such as mailbox approval, hides its row when it cannot be read. */
  function unreadSetting(error) {
    if (!(error instanceof CallError)) throw error
    return undefined
  }

  /** Saves one setting and shows what the shell now holds, or why it refused. */
  async function change(key, save) {
    try {
      settings[key] = await save()
      settings.refusal = undefined
    } catch (error) {
      if (!(error instanceof CallError)) throw error
      settings.refusal = error.message
    }
    drawSettings()
  }

  const flip = (id) => !menuRowsOf(settings.items, settings).find((row) => row.id === id).value

  const SAVE_SHORTCUT = { shortcut: saveShortcut, sendShortcut: saveSendShortcut }

  const fallback = element('div', 'menu-approvals')
  fallback.hidden = true
  const ask = element('button', 'menu-approvals-apply')
  ask.type = 'button'
  fallback.append(element('p', '', 'Could not load permission settings.'), ask)
  ask.addEventListener('click', async () => {
    ask.disabled = true
    try {
      const { version } = await askApprovals()
      closeMenu()
      say('Permission requests come to you again. Your tool may still use its own reviewer.')
      await afterChange(version)
    } catch (error) {
      sayFailure(error)
    } finally {
      ask.disabled = false
    }
  })

  const checkedMode = () => settings.controls.get('approvalsMode')?.querySelector('[aria-checked="true"]')
  const approvalsRows = approvalsMenu({
    changed: (doc) => {
      settings.approvals = doc
      fallback.hidden = menu.hidden || Boolean(doc?.approvals)
      if (!menu.hidden && settings.items) drawSettings()
    },
    listChanged: afterChange,
    row: (id) => (id === 'approvalsMode' ? checkedMode() : settings.controls.get(id)),
  })

  /** A click on a shortcut starts taking its new keys, or stops when it was already. */
  function record(id) {
    settings.recording = settings.recording === id ? undefined : id
    drawSettings()
  }

  const MENU_ACTIONS = {
    animate: () => change('appearance', () => saveAnimate(flip('animate'))),
    dimWhenIdle: () => change('appearance', () => saveDimWhenIdle(flip('dimWhenIdle'))),
    smallCompanion: () => change('appearance', () => saveSmallCompanion(flip('smallCompanion'))),
    startAtLogin: () => change('preferences', () => saveStartAtLogin(flip('startAtLogin'))),
    approveAgentSends: () => change('mailbox', () => saveMailboxSettings({ approveAgentSends: flip('approveAgentSends') })),
    approvalsMode: (event) => approvalsRows.choose(event.target.closest('[data-value]')?.dataset.value, checkedMode, permissions.dataset.mode),
    approvalsCompanion: () => approvalsRows.save('approvals.companion', flip('approvalsCompanion'), !flip('approvalsCompanion')),
    checkForUpdates: () => change('preferences', () => saveCheckForUpdates(flip('checkForUpdates'))),
    shortcut: () => record('shortcut'),
    sendShortcut: () => record('sendShortcut'),
    keyboardShortcuts: (event) => openShortcutHelp(event.currentTarget).catch(sayFailure),
    update: () => {
      closeMenu()
      // After a failed update a newer release may be out, so the check comes first and then asks.
      if (settings.update.state === 'available') openUpdateConfirm()
      else checkForUpdates().catch(sayFailure)
    },
    hide: () => hideCompanion().catch(sayFailure),
    quit: () => {
      closeMenu()
      openQuitConfirm()
    },
  }

  const levelDetails = element('div', 'choice-details')
  const levelStatus = element('p', 'choice-status')

  function showLevel(option) {
    for (const description of levelDetails.children) description.hidden = description.dataset.value !== option?.dataset.value
  }

  function updateLevelStatus() {
    const current = permissions.dataset.mode
    ask.hidden = !['edits', 'review', 'yolo'].includes(current)
    const control = settings.controls.get('approvalsMode')
    if (!control) return
    const active = [...control.children].find((option) => option.dataset.value === current)
    const saved = checkedMode()
    levelStatus.hidden = !active || !saved || active === saved
    if (!levelStatus.hidden) levelStatus.textContent = `Default: ${saved.getAttribute('aria-label')}. Shield: ${active.getAttribute('aria-label')}.`
  }

  function buildApprovalLevels(row, placed) {
    const control = element('div', 'choices')
    control.setAttribute('role', 'radiogroup')
    control.setAttribute('aria-label', row.label)
    for (const choice of row.choices) {
      const option = element('button', 'choice')
      option.type = 'button'
      option.setAttribute('role', 'radio')
      option.setAttribute('aria-label', choice.label)
      option.dataset.value = choice.value
      option.append(icon(choice.icon, '0 0 16 16'))
      control.append(option)
      const description = element('div', 'choice-description')
      const hint = element('p', '', choice.hint)
      hint.id = `approval-hint-${choice.value}`
      option.setAttribute('aria-describedby', hint.id)
      description.dataset.value = choice.value
      description.append(element('strong', '', choice.label), hint)
      levelDetails.append(description)
      if (choice.value === 'ask') ask.textContent = choice.label
    }
    control.addEventListener('keydown', moveChoice)
    control.addEventListener('pointerover', (event) => showLevel(event.target.closest('.choice') ?? checkedMode()))
    control.addEventListener('pointerleave', () => showLevel(control.querySelector(':focus') ?? checkedMode()))
    control.addEventListener('focusin', (event) => showLevel(event.target))
    control.addEventListener('focusout', (event) => {
      if (control.contains(event.relatedTarget)) return
      for (const option of control.children) option.tabIndex = option === checkedMode() ? 0 : -1
      showLevel(checkedMode())
    })
    placed.append(control, levelDetails, levelStatus)
    return control
  }

  /** Builds the rows once, in menu.json order; drawSettings fills in their values. */
  function buildMenu(metadata) {
    for (const section of metadata.sections) {
      const group = element('div', 'menu-section')
      const heading = element('h2', 'menu-heading', section.label)
      heading.id = `menu-section-${section.id}`
      group.setAttribute('role', 'group')
      group.setAttribute('aria-labelledby', heading.id)
      group.append(heading)
      settings.sections.set(section.id, group)
      menu.insertBefore(group, menuProblem)
    }
    for (const row of metadata.items) {
      const act = MENU_ACTIONS[row.id]
      if (!act) throw new Error(`the menu item ${row.id} has no action here`)
      let control
      let placed
      if (row.kind === 'action') {
        control = element('button', 'menu-item', row.label)
        placed = control
      } else if (row.kind === 'choice') {
        placed = element('div', 'menu-row menu-choice')
        control = buildApprovalLevels(row, placed)
      } else {
        const labelId = `menu-${row.id}-label`
        const label = element('span', 'menu-label', row.label)
        label.id = labelId
        control = element('button', row.kind === 'switch' ? 'switch' : 'shortcut')
        control.setAttribute('aria-labelledby', labelId)
        if (row.kind === 'switch') {
          control.setAttribute('role', 'switch')
          control.append(element('span', ''))
        }
        placed = element('div', 'menu-row')
        placed.append(label, control)
      }
      if (row.kind !== 'choice') control.type = 'button'
      if (row.id === 'approvalsCompanion') {
        const hint = element('p', 'menu-hint', row.hint)
        hint.id = 'menu-approvals-companion-hint'
        const status = element('span', 'menu-setup-state', 'Setup required')
        status.id = 'menu-approvals-companion-state'
        status.hidden = true
        placed.classList.add('menu-row-with-hint')
        placed.append(status, hint)
        control.setAttribute('aria-describedby', hint.id)
      } else if (row.hint) control.title = row.hint
      control.addEventListener('click', act)
      settings.controls.set(row.id, control)
      settings.rows.set(row.id, placed)
      const section = settings.sections.get(row.section)
      if (row.id === 'update' || row.id === 'checkForUpdates') {
        if (!settings.updates) {
          const box = element('div', 'menu-updates')
          const toggle = element('button', 'menu-item menu-updates-toggle', metadata.updatesLabel)
          toggle.type = 'button'
          toggle.setAttribute('aria-expanded', 'false')
          const body = element('div', 'menu-updates-body')
          body.id = 'menu-updates-body'
          body.hidden = true
          toggle.setAttribute('aria-controls', body.id)
          toggle.append(icon('chevron', '0 0 8 8'))
          toggle.addEventListener('click', () => {
            body.hidden = !body.hidden
            toggle.setAttribute('aria-expanded', String(!body.hidden))
          })
          box.append(toggle, body)
          section.append(menuProblem, box)
          settings.updates = { box, toggle, body }
        }
        settings.updates.body.append(placed)
      } else {
        section.append(placed)
      }
      if (row.id === 'approvalsCompanion') section.append(approvalsRows.box, fallback)
    }
  }

  function drawSettings() {
    const rows = menuRowsOf(settings.items, settings, isMac())
    const visible = new Set(rows.filter((row) => !row.unavailable).map((row) => row.id))
    for (const [id, placed] of settings.rows) placed.hidden = !visible.has(id)
    for (const row of rows) {
      const control = settings.controls.get(row.id)
      if (!control) continue
      if (row.unavailable) continue
      if (row.kind === 'action') control.textContent = row.label
      control.disabled = Boolean(row.disabled)
      if (row.kind === 'switch') control.setAttribute('aria-checked', String(row.value))
      if (row.id === 'approvalsCompanion') {
        const pending = companionApprovalsNeedSetup(settings.approvals)
        const status = document.getElementById('menu-approvals-companion-state')
        status.hidden = !pending
        const hint = 'menu-approvals-companion-hint'
        control.setAttribute('aria-describedby', pending ? `${status.id} ${hint}` : hint)
      }
      if (row.kind === 'choice') {
        const changed = checkedMode()?.dataset.value !== row.value
        for (const option of control.children) {
          const chosen = option.dataset.value === row.value
          option.setAttribute('aria-checked', String(chosen))
          // One Tab stop for the group, on the chosen radio; the arrows move between them.
          if (changed) option.tabIndex = chosen ? 0 : -1
        }
        if (changed || !control.matches(':hover, :focus-within')) showLevel(checkedMode())
      }
      if (row.kind !== 'shortcut') continue
      const recording = settings.recording === row.id
      control.classList.toggle('is-recording', recording)
      if (recording) {
        control.replaceChildren('Press the new keys')
      } else {
        control.replaceChildren(...keycapsOf(row.value, isMac()).map((keycap) => element('kbd', '', keycap)))
      }
    }
    updateLevelStatus()
    for (const [id, section] of settings.sections) {
      section.hidden = !(id === 'permissions' && !fallback.hidden) && !rows.some((row) => row.section === id && !row.unavailable)
    }
    if (settings.updates) settings.updates.box.hidden = !rows.some((row) => row.id === 'update')
    const preferences = settings.preferences
    const problems = settings.refusal !== undefined ? [settings.refusal] : [preferences.shortcutProblem, preferences.sendShortcutProblem, preferences.startAtLoginProblem].filter(Boolean)
    menuProblem.hidden = problems.length === 0
    menuProblem.textContent = problems.join('. ')
  }

  /** The arrow keys move the focus between a choice row's radios, as in any radio group; Space or Enter picks one. */
  function moveChoice(event) {
    const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[event.key]
    if (!step) return
    const options = [...event.currentTarget.children]
    const next = options[(options.indexOf(document.activeElement) + step + options.length) % options.length]
    event.preventDefault()
    event.stopPropagation()
    for (const option of options) option.tabIndex = option === next ? 0 : -1
    next.focus()
  }

  let menuRequest

  function closeMenu() {
    menuRequest = undefined
    menu.hidden = true
    approvalsRows.closed()
    settings.recording = undefined
    settings.mailbox = undefined
    menuButton.setAttribute('aria-expanded', 'false')
    permissions.setAttribute('aria-expanded', 'false')
  }

  async function openMenu(focus, refusal) {
    if (menuRequest) return
    const request = menuRequest = {}
    const readVersion = preferencesVersion
    try {
      const showRead = updates.since()
      const [items, preferences, appearance, update] = await Promise.all([settings.metadata ?? readMenu(), readPreferences(), readAppearance(), readUpdate()])
      if (request !== menuRequest) return
      if (!settings.items) {
        settings.metadata = items
        settings.items = items.items
        buildMenu(items)
      }
      if (readVersion === preferencesVersion) settings.preferences = preferences
      settings.appearance = appearance
      showRead(update)
      settings.refusal = refusal
      drawSettings()
      menu.hidden = false
      menuButton.setAttribute('aria-expanded', 'true')
      if (focus === 'approvalsMode') permissions.setAttribute('aria-expanded', 'true')
      else if (refusal) menuProblem.focus()
      else if (focus) settings.controls.get(focus)?.focus()

      await Promise.all([
        readMailboxSettings().catch(unreadSetting).then((mailbox) => {
          if (request !== menuRequest) return
          settings.mailbox = mailbox
          drawSettings()
        }),
        approvalsRows.read().then(() => {
          if (request !== menuRequest) return
          approvalsRows.opened()
          if (focus === 'approvalsMode' && !menu.contains(document.activeElement)) {
            const section = settings.sections.get('permissions')
            section.scrollIntoView({ block: 'start' })
            const target = fallback.hidden ? checkedMode() : ask
            target?.focus({ preventScroll: true })
          }
        }),
      ])
    } catch (error) {
      if (request !== menuRequest) return
      if (menu.hidden) menuRequest = undefined
      sayFailure(error)
    }
  }

  const shortcutHelp = document.getElementById('shortcut-help')
  const shortcutHelpClose = document.getElementById('shortcut-help-close')
  let shortcutHelpOpener
  let shortcutHelpRequest = 0
  let preferencesVersion = 0

  function helpRows(target, rows) {
    target.replaceChildren(...rows.map((row) => {
      const item = element('div', '')
      const keys = element('span', 'shortcut-help-keys')
      keys.append(...row.keys.map((key) => element('kbd', '', key)))
      const label = element('dt', '', row.label)
      label.append(keys)
      item.append(label, element('dd', '', row.description))
      return item
    }))
  }

  function drawShortcutHelp() {
    if (!settings.metadata || !settings.preferences) return
    const globals = ['shortcut', 'sendShortcut'].map((id) => {
      const label = settings.metadata.items.find((item) => item.id === id).label
      const problem = settings.preferences[`${id}Problem`]
      return {
        label: problem ? `${label} (not active)` : label,
        description: problem || (id === 'shortcut' ? 'Open the companion conversation list from another app.' : 'Open the conversation picker to send copied text from another app.'),
        keys: keycapsOf(settings.preferences[id], isMac()),
      }
    })
    helpRows(document.getElementById('shortcut-help-global'), globals)
    helpRows(document.getElementById('shortcut-help-panel'), shortcutHelpRowsOf(settings.metadata.shortcutHelp, isMac()))
  }

  async function openShortcutHelp(opener = document.activeElement) {
    const row = opener.closest('.row[data-key]')
    const request = ++shortcutHelpRequest
    const readVersion = preferencesVersion
    shortcutHelpOpener = { node: opener, key: row?.dataset.key }
    shortcutHelp.hidden = false
    shortcutHelp.showModal()
    shortcutHelpClose.focus()
    try {
      const [metadata, preferences] = await Promise.all([settings.metadata ?? readMenu(), readPreferences()])
      if (request !== shortcutHelpRequest) return
      settings.metadata = metadata
      if (readVersion === preferencesVersion) settings.preferences = preferences
      drawShortcutHelp()
    } catch (error) {
      if (request !== shortcutHelpRequest) return
      closeShortcutHelp()
      throw error
    }
  }

  function closeShortcutHelp(restore = true) {
    shortcutHelpRequest += 1
    const opener = shortcutHelpOpener
    shortcutHelpOpener = undefined
    shortcutHelp.close()
    shortcutHelp.hidden = true
    if (!restore || !opener) return
    const row = opener.key && list.querySelector(`.row[data-key="${CSS.escape(opener.key)}"]`)
    const target = opener.node.isConnected ? opener.node : row ?? queryInput
    target.focus({ preventScroll: true })
    target.scrollIntoView({ block: 'nearest' })
  }

  shortcutHelpClose.addEventListener('click', () => closeShortcutHelp())
  shortcutHelp.addEventListener('cancel', (event) => {
    event.preventDefault()
    closeShortcutHelp()
  })
  holdTab(shortcutHelp)

  // Update: the question before it restarts, and each step after.

  const companionVersion = document.getElementById('companion-version')
  const companionVersionText = document.getElementById('companion-version-text')
  const companionVersionMark = document.getElementById('companion-version-mark')
  const companionVersionSpoken = document.getElementById('companion-version-spoken')
  const updateConfirm = document.getElementById('update-confirm')
  const updateCancel = document.getElementById('update-cancel')
  const updateStatus = document.getElementById('update-status')
  const updateText = document.getElementById('update-text')
  const updateLog = document.getElementById('update-log')
  const updateRetry = document.getElementById('update-retry')
  /** The status whose message was dismissed; a new status shows again. */
  let updateDismissed
  let updateCopyFallback

  const updateGo = document.getElementById('update-go')
  const updateCommand = document.getElementById('update-command')
  const updateStatusCommand = document.getElementById('update-status-command')
  const updateCopy = document.getElementById('update-copy')
  const updateRelease = document.getElementById('update-release')
  const updateStatusRelease = document.getElementById('update-status-release')

  let confirmedUpdate

  function openUpdateConfirm() {
    confirmedUpdate = settings.update
    const question = updateConfirmOf(confirmedUpdate)
    document.getElementById('update-title').textContent = question.title
    document.getElementById('update-body').textContent = question.body
    updateCommand.hidden = !question.command
    updateCommand.textContent = question.command ?? ''
    updateGo.hidden = !question.go
    updateGo.textContent = question.go ?? ''
    updateRelease.hidden = !question.releasePage
    updateConfirm.hidden = false
    updateCancel.focus()
  }

  async function copyUpdateCommand(command, shell = 'a terminal') {
    const update = JSON.stringify(settings.update)
    try {
      await navigator.clipboard.writeText(command)
    } catch {
      if (JSON.stringify(settings.update) !== update) return
      const status = updateMessageOf(settings.update)
      updateCopyFallback = status?.command === command ? status : { text: `Run this in ${shell} to update.`, command }
      updateDismissed = undefined
      drawUpdateStatus()
      say('Could not copy it. Select the update command above and copy it by hand.', 'error')
      return
    }
    say(`Copied ${command}. Paste it in ${shell}.`)
  }

  function closeUpdateConfirm() {
    confirmedUpdate = undefined
    updateConfirm.hidden = true
    queryInput.focus()
  }

  function drawUpdateStatus() {
    const message = updateCopyFallback ?? updateMessageOf(settings.update)
    updateStatus.hidden = !message || JSON.stringify(settings.update) === updateDismissed
    if (!message) return
    updateText.textContent = message.text
    updateLog.hidden = !message.log
    updateLog.textContent = message.log ? `Details: ${message.log}` : ''
    updateRetry.hidden = !message.retry
    updateStatusCommand.hidden = updateCopy.hidden = !message.command
    updateStatusCommand.textContent = message.command ?? ''
    updateStatusRelease.hidden = !message.releasePage
  }

  updateCancel.addEventListener('click', closeUpdateConfirm)
  updateGo.addEventListener('click', () => {
    const offered = confirmedUpdate
    if (!offered) return
    const { command, go } = updateConfirmOf(offered)
    if (!go) return
    closeUpdateConfirm()
    if (command) copyUpdateCommand(command, offered.commandShell)
    else startUpdate(offered.version).catch(sayFailure)
  })
  updateCopy.addEventListener('click', () => {
    const command = updateStatusCommand.textContent
    if (command) copyUpdateCommand(command, settings.update.commandShell)
  })
  updateRetry.addEventListener('click', () => startUpdate(settings.update.version).catch(sayFailure))
  updateRelease.addEventListener('click', () => {
    closeUpdateConfirm()
    openReleasePage().catch(sayFailure)
  })
  updateStatusRelease.addEventListener('click', () => openReleasePage().catch(sayFailure))
  document.getElementById('update-dismiss').addEventListener('click', () => {
    updateDismissed = JSON.stringify(settings.update)
    drawUpdateStatus()
  })
  document.addEventListener('mousedown', (event) => {
    if (!updateConfirm.hidden && !updateConfirm.contains(event.target)) closeUpdateConfirm()
  })
  holdTab(updateConfirm)

  /** Updates the installed version, settings button, and update notice. */
  function showUpdate(update) {
    if (confirmedUpdate && ['version', 'state', 'manual', 'command', 'commandShell', 'terminal'].some((key) => confirmedUpdate[key] !== update[key])) {
      closeUpdateConfirm()
    }
    if (JSON.stringify(update) !== JSON.stringify(settings.update)) updateCopyFallback = undefined
    settings.update = update
    const installed = installedVersionOf(update)
    companionVersionText.textContent = installed.text
    companionVersionMark.textContent = installed.mark ?? ''
    companionVersionMark.hidden = !installed.mark
    companionVersionSpoken.textContent = installed.spoken
    companionVersion.title = installed.title ?? ''
    companionVersion.hidden = false
    if (JSON.stringify(update) !== updateDismissed) updateDismissed = undefined
    drawUpdateStatus()
    const badge = updateBadgeOf(update)
    menuButton.setAttribute('aria-label', badge ?? 'Settings')
    menuButton.title = badge ?? 'Settings'
    if (badge) menuButton.dataset.update = update.version
    else delete menuButton.dataset.update
  }

  const updates = updateFeed(showUpdate)

  /** A change made in the right-click menu shows in an open menu at once. */
  function heard(key, value) {
    if (key === 'preferences') preferencesVersion += 1
    settings[key] = value
    if (!menu.hidden) drawSettings()
    if (key === 'preferences' && shortcutHelp.open) drawShortcutHelp()
  }

  permissions.addEventListener('click', () => (menu.hidden ? openMenu('approvalsMode') : closeMenu()))
  menuButton.addEventListener('click', () => (menu.hidden ? openMenu() : closeMenu()))
  document.addEventListener('mousedown', (event) => {
    if (shortcutHelp.open) return
    dismissRowMenuOutside(event)
    if (!menuRequest || menu.contains(event.target) || menuButton.contains(event.target) || permissions.contains(event.target)) return
    closeMenu()
  })
  Events.On('appearance', (event) => heard('appearance', event.data))
  Events.On('preferences', (event) => heard('preferences', event.data))
  Events.On('update', (event) => {
    updates.event(event.data)
    if (!menu.hidden && settings.items) drawSettings()
  })
  readUpdate().then(updates.since(), sayFailure)

  function recordShortcut(event) {
    // Every key belongs to the new shortcut until one is complete.
    event.preventDefault()
    const refusedAltGr = refusedAltGrOf(event)
    const shortcut = shortcutOf(event, isMac())
    if (shortcut === undefined && !refusedAltGr) return
    const save = SAVE_SHORTCUT[settings.recording]
    settings.recording = undefined
    const refused = refusedAltGr ?? refusedShortcutOf(shortcut, isMac())
    if (refused) {
      settings.refusal = refused
      drawSettings()
      return
    }
    change('preferences', () => save(shortcut))
    return
  }

  async function offerUpdate() {
    const showRead = updates.since()
    try {
      showRead(await readUpdate())
    } catch (error) {
      sayFailure(error)
      return
    }
    if (offersUpdate(settings.update)) openUpdateConfirm()
  }

  return {
    open: openMenu,
    updateLevelStatus,
    close: closeMenu,
    get requested() { return Boolean(menuRequest) },
    get visible() { return !menu.hidden },
    get recording() { return settings.recording !== undefined },
    get shortcutHelpOpen() { return shortcutHelp.open },
    openShortcutHelp,
    closeShortcutHelp,
    recordShortcut,
    get updateConfirmOpen() { return !updateConfirm.hidden },
    closeUpdateConfirm,
    hideUpdateConfirm() { updateConfirm.hidden = true },
    offerUpdate,
  }
}
