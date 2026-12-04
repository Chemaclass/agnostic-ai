import { CallError, deleteConversation, hideCompanion, quitCompanion, stopSession, stopShell } from '/api.js'
import { NOTICES, currentShellOf, deleteConfirmOf, deletedOf, folderNamesOf, keyOf, rowMenuOf, shellCommandOf, shellWarningOf, stopSessionConfirmOf, stopShellDetailsOf, stopShellWarningOf, stoppedSessionOf, stoppedShellOf, stuckShellsOf } from '/model.js'

/** A question keeps the keys: Tab goes round its controls. */
export function holdTab(dialog) {
  dialog.addEventListener('keydown', (event) => {
    if (event.key !== 'Tab') return
    event.preventDefault()
    const controls = [...dialog.querySelectorAll(':is(button, select, [tabindex="0"]):not(:disabled, [hidden])')]
    const at = controls.indexOf(document.activeElement)
    const next = event.shiftKey ? (at <= 0 ? controls.length - 1 : at - 1) : (at + 1) % controls.length
    controls[next]?.focus()
  })
}

export function confirmPanel({ focusSearch, rows, afterChange, say, sayFailure, showOpenFailure, cancelPinMove, shellKeyOf, shellStops, redraw, forgetStoppedShell }) {
  // Quit asks first: it ends the program, and the shortcut with it.

  const quitConfirm = document.getElementById('quit-confirm')
  const quitCancel = document.getElementById('quit-cancel')

  function openQuitConfirm() {
    quitConfirm.hidden = false
    quitCancel.focus()
  }

  function closeQuitConfirm() {
    quitConfirm.hidden = true
    focusSearch()
  }

  quitCancel.addEventListener('click', closeQuitConfirm)
  document.getElementById('quit-hide').addEventListener('click', () => {
    closeQuitConfirm()
    hideCompanion().catch(sayFailure)
  })
  // The app can end before its answer arrives.
  document.getElementById('quit-go').addEventListener('click', () => quitCompanion().catch(() => {}))
  document.addEventListener('mousedown', (event) => {
    if (!quitConfirm.hidden && !quitConfirm.contains(event.target)) closeQuitConfirm()
  })
  holdTab(quitConfirm)

  // Delete permanently

  const deleteConfirm = document.getElementById('delete-confirm')
  const deleteTitle = document.getElementById('delete-title')
  const deleteDetails = document.getElementById('delete-details')
  const deleteBody = document.getElementById('delete-body')
  const deleteCancel = document.getElementById('delete-cancel')
  const deleteGo = document.getElementById('delete-go')
  /** The conversation the confirmation asks about; undefined while none shows. */
  let deleteFor

  function openDeleteConfirm(conversation) {
    const confirm = deleteConfirmOf(conversation, Date.now(), folderNamesOf(rows().map((row) => row.folder)))
    if (confirm.unsupported) {
      // Nothing is sent: the server already said this chat cannot be deleted from here.
      showOpenFailure({ message: confirm.unsupported }, NOTICES.cannotDelete)
      focusSearch()
      return
    }
    deleteFor = conversation
    deleteTitle.textContent = confirm.title
    deleteDetails.textContent = confirm.details
    deleteBody.textContent = confirm.body
    deleteGo.disabled = false
    deleteConfirm.hidden = false
    deleteCancel.focus()
  }

  function closeDeleteConfirm() {
    deleteConfirm.hidden = true
    deleteFor = undefined
    focusSearch()
  }

  /** A new list that no longer offers Delete for the row, such as one where it was written in again, closes the confirmation. */
  function keepDeleteConfirmCurrent() {
    if (deleteConfirm.hidden || !deleteFor || deleteGo.disabled) return
    const key = keyOf(deleteFor)
    const current = rows()?.find((conversation) => keyOf(conversation) === key)
    if (current && rowMenuOf(current).includes('delete') && !current.deleteUnsupported) return
    closeDeleteConfirm()
  }

  deleteCancel.addEventListener('click', closeDeleteConfirm)
  document.addEventListener('mousedown', (event) => {
    if (!deleteConfirm.hidden && !deleteConfirm.contains(event.target)) closeDeleteConfirm()
  })
  holdTab(deleteConfirm)
  deleteGo.addEventListener('click', async () => {
    const conversation = deleteFor
    if (!conversation) return
    deleteGo.disabled = true
    cancelPinMove(keyOf(conversation))
    let reply
    let version
    try {
      ({ body: reply, version } = await deleteConversation(conversation))
    } catch (error) {
      if (!(error instanceof CallError)) throw error
      closeDeleteConfirm()
      // A refusal can list what is still on disk.
      showOpenFailure({ message: error.message }, NOTICES.notDeleted)
      await afterChange()
      return
    }
    closeDeleteConfirm()
    const { message, note: problem } = deletedOf(reply)
    if (problem) showOpenFailure({ message: message + ' ' + problem }, NOTICES.notTidied)
    else say(message)
    await afterChange(version)
  })

  const stopShellDialog = document.getElementById('stop-shell-dialog')
  const stopShellChoice = document.getElementById('stop-shell-choice')
  const stopShellCommand = document.getElementById('stop-shell-command')
  const stopShellDetails = document.getElementById('stop-shell-details')
  const stopShellCancel = document.getElementById('stop-shell-cancel')
  const stopShellGo = document.getElementById('stop-shell-go')
  let stopShellFor
  let stoppingShell = false

  const stopShellWorking = document.getElementById('stop-shell-working')

  /** The stop confirm, on the shell a line's Stop chose, or with a picker when the row has several and none was chosen. */
  function openStopShell(conversation, chosen) {
    if (stoppingShell) return
    const shells = stuckShellsOf(conversation)
    const now = Date.now()
    stopShellFor = { conversation, shells }
    stopShellChoice.replaceChildren(new Option('Choose a shell', ''))
    shells.forEach((shell, index) => {
      stopShellChoice.add(new Option(shellWarningOf(shell, now) + ' (PID ' + shell.pid + ')', String(index)))
    })
    const selected = chosen ?? (shells.length === 1 ? shells[0] : undefined)
    stopShellChoice.hidden = selected !== undefined
    const working = stopShellWarningOf(conversation)
    stopShellWorking.hidden = !working
    stopShellWorking.textContent = working ?? ''
    showShellChoice(selected)
    stopShellDialog.hidden = false
    stopShellCancel.focus()
  }

  function showShellChoice(shell) {
    stopShellFor.selected = shell
    stopShellCommand.hidden = !shell
    stopShellCommand.textContent = shell ? shellCommandOf(shell) : ''
    stopShellDetails.hidden = !shell
    stopShellDetails.textContent = shell ? stopShellDetailsOf(shell, Date.now()) : ''
    stopShellGo.disabled = !shell
  }

  function closeStopShell() {
    stopShellDialog.hidden = true
    stopShellFor = undefined
    focusSearch()
  }

  function stopShellRow() {
    const key = keyOf(stopShellFor.conversation)
    return rows()?.find((conversation) => keyOf(conversation) === key)
  }

  function shellChanged() {
    closeStopShell()
    showOpenFailure({ message: 'The shell changed. Check the list and choose it again.' }, NOTICES.shellNotStopped)
  }

  function keepStopShellCurrent() {
    if (!stopShellFor || stoppingShell) return
    const row = stopShellRow()
    const { selected, shells } = stopShellFor
    if (selected ? currentShellOf(row, selected) : shells.some((shell) => currentShellOf(row, shell))) return
    shellChanged()
  }

  stopShellChoice.addEventListener('change', () => {
    if (!stopShellFor) return
    const choice = stopShellChoice.value
    const shell = choice === '' ? undefined : stopShellFor.shells[Number(choice)]
    if (shell && !currentShellOf(stopShellRow(), shell)) {
      shellChanged()
      return
    }
    showShellChoice(shell)
  })
  stopShellCancel.addEventListener('click', closeStopShell)
  document.addEventListener('mousedown', (event) => {
    if (!stopShellDialog.hidden && !stopShellDialog.contains(event.target)) closeStopShell()
  })
  holdTab(stopShellDialog)
  stopShellGo.addEventListener('click', async () => {
    if (!stopShellFor?.selected || stoppingShell) return
    const { conversation, selected } = stopShellFor
    if (!currentShellOf(stopShellRow(), selected)) {
      shellChanged()
      return
    }
    stoppingShell = true
    stopShellGo.disabled = true
    stopShellChoice.disabled = true
    const shellKey = shellKeyOf(selected)
    const key = keyOf(conversation)
    shellStops.set(shellKey, { key, stopping: true })
    redraw()
    let result
    try {
      result = await stopShell(conversation, selected)
    } catch (error) {
      if (!(error instanceof CallError)) throw error
      showOpenFailure({ message: error.message }, NOTICES.shellNotStopped)
    } finally {
      stoppingShell = false
      stopShellChoice.disabled = false
      shellStops.delete(shellKey)
      if (stopShellFor) closeStopShell()
    }
    if (result) {
      const message = stoppedShellOf(result.body)
      const problem = Boolean(result.body.stillRunning?.length)
      shellStops.set(shellKey, { key, text: message, problem, version: result.version })
      // A stopped shell is done with, even where the next list cannot say it is gone.
      forgetStoppedShell(shellKey)
      if (problem) showOpenFailure({ message }, NOTICES.shellProcessesLeft)
      else say(message)
    }
    redraw()
    await afterChange(result?.version)
  })

  // Stop chat ends a live local Claude Code chat's process, after a question.

  const stopSessionConfirm = document.getElementById('stop-session-confirm')
  const stopSessionCancel = document.getElementById('stop-session-cancel')
  const stopSessionGo = document.getElementById('stop-session-go')
  /** Each question has its own identity while a stop reply is on its way. */
  let stopSessionFor

  function openStopSession(conversation) {
    const { title, body } = stopSessionConfirmOf(conversation)
    stopSessionFor = { conversation }
    document.getElementById('stop-session-title').textContent = title
    document.getElementById('stop-session-body').textContent = body
    stopSessionGo.disabled = false
    stopSessionConfirm.hidden = false
    stopSessionCancel.focus()
  }

  function closeStopSession() {
    stopSessionConfirm.hidden = true
    stopSessionFor = undefined
    focusSearch()
  }

  const sameProcess = (a, b) => a?.pid === b?.pid && a?.procStart === b?.procStart

  /** A new list where the chat no longer runs here, or runs in another process, closes the question. */
  function keepStopSessionCurrent() {
    if (stopSessionConfirm.hidden || !stopSessionFor || stopSessionGo.disabled) return
    const { conversation } = stopSessionFor
    const key = keyOf(conversation)
    const current = rows()?.find((conversation) => keyOf(conversation) === key)
    if (current?.live && current.stoppable && sameProcess(current.stoppable, conversation.stoppable)) return
    closeStopSession()
  }

  stopSessionCancel.addEventListener('click', closeStopSession)
  document.addEventListener('mousedown', (event) => {
    if (!stopSessionConfirm.hidden && !stopSessionConfirm.contains(event.target)) closeStopSession()
  })
  holdTab(stopSessionConfirm)
  stopSessionGo.addEventListener('click', async () => {
    keepStopSessionCurrent()
    const confirmation = stopSessionFor
    if (!confirmation || stopSessionGo.disabled) return
    const { conversation } = confirmation
    stopSessionGo.disabled = true
    let result
    let version
    try {
      const response = await stopSession(conversation, conversation.stoppable)
      result = stoppedSessionOf(response.body ?? {})
      version = response.version
    } catch (error) {
      if (!(error instanceof CallError)) throw error
      result = { message: error.message, problem: true }
    } finally {
      if (stopSessionFor === confirmation) closeStopSession()
    }
    const { message, problem } = result
    if (problem) showOpenFailure({ message }, NOTICES.sessionNotStopped)
    else say(message)
    await afterChange(version)
  })

  return {
    openQuitConfirm,
    openDeleteConfirm,
    openStopShell,
    openStopSession,
    closeQuitConfirm,
    closeDeleteConfirm,
    closeStopShell,
    closeStopSession,
    get open() {
      return !deleteConfirm.hidden || !stopShellDialog.hidden || !stopSessionConfirm.hidden || !quitConfirm.hidden
    },
    escapeState() {
      return {
        quitConfirmOpen: !quitConfirm.hidden,
        deleteConfirmOpen: !deleteConfirm.hidden,
        stopShellOpen: !stopShellDialog.hidden,
        stopSessionOpen: !stopSessionConfirm.hidden,
      }
    },
    keepCurrent() {
      keepDeleteConfirmCurrent()
      keepStopSessionCurrent()
      keepStopShellCurrent()
    },
    reset() {
      deleteConfirm.hidden = true
      deleteFor = undefined
      stopShellDialog.hidden = true
      stopShellFor = undefined
      stopSessionConfirm.hidden = true
      stopSessionFor = undefined
      quitConfirm.hidden = true
    },
  }
}
