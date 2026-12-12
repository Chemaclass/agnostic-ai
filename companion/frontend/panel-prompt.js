import { sendPrompt } from '/api.js'
import { detailsOf, folderNamesOf, keyOf, takesText, titleOf } from '/model.js'

function unavailable(chat) {
  if (chat?.promptReady === true) return ''
  if (chat?.state === 'blocked' || chat?.activity === 'waiting') return 'Needs input'
  if (chat?.state === 'working' || chat?.activity === 'working') return 'Working'
  return 'Not ready'
}

async function submit(chat, text) {
  try {
    const reply = await sendPrompt(chat, text)
    if (reply.sent === true) return { status: 'Sent' }
    if (reply.sent === false && !reply.uncertain) return { status: 'Not sent', message: reply.message }
  } catch (error) {
    if ([400, 403, 404, 413].includes(error.status)) return { status: 'Not sent', message: error.message }
    // A lost reply can mean the prompt already arrived.
  }
  return { status: 'Check chat', message: 'Delivery unknown. Check the chat before sending again.' }
}

export function promptPanel({ element, rows }) {
  const panel = document.getElementById('prompt-panel')
  const select = document.getElementById('prompt-select')
  const heading = document.getElementById('prompt-heading')
  const close = document.getElementById('prompt-close')
  const search = document.getElementById('prompt-search')
  const count = document.getElementById('prompt-count')
  const clear = document.getElementById('prompt-clear')
  const list = document.getElementById('prompt-rows')
  const editor = document.getElementById('prompt-editor')
  const text = document.getElementById('prompt-text')
  const hint = document.getElementById('prompt-hint')
  const action = document.getElementById('prompt-action')
  const selected = new Map()
  const results = new Map()
  let chats = new Map()
  let step = 'select'
  let suspended = false

  function update() {
    const n = selected.size
    const choosing = step === 'select'
    const composing = step === 'compose'
    const sending = step === 'sending'
    const delivered = [...results.values()].filter(result => result.status === 'Sent').length
    const retry = [...results.values()].filter(result => result.status === 'Not sent').length
    const stale = [...selected.keys()].some(key => unavailable(chats.get(key)))
    heading.textContent = choosing ? 'Select chats' : composing ? 'New prompt' : sending ? 'Sending…' : 'Delivery results'
    close.textContent = choosing ? 'Cancel' : composing ? 'Edit chats' : 'Done'
    close.hidden = sending
    search.hidden = !choosing
    count.textContent = choosing || composing ? n + ' selected' : delivered + ' of ' + n + ' sent'
    clear.hidden = !choosing || n === 0
    editor.hidden = !composing
    if (choosing || composing) {
      const tooLong = composing && new TextEncoder().encode(text.value).length > 256 * 1024
      if (stale) hint.textContent = 'Remove unavailable chats or wait for them to be ready.'
      else if (tooLong) hint.textContent = 'Shorten the prompt to 256 KiB or less.'
      else if (choosing) hint.textContent = 'Choose idle local Codex chats or idle Claude Code chats in Ghostty on macOS.'
      else if ([...selected.values()].some(chat => chat.tool === 'claude')) hint.textContent = 'Sends immediately. Clear drafts in Claude Code first so they won’t be sent with your prompt.'
      else hint.textContent = 'Sends immediately to each selected chat.'
      action.textContent = choosing ? 'Write prompt' : 'Send to ' + n + (n === 1 ? ' chat' : ' chats')
      action.disabled = !n || stale || tooLong || (composing && !text.value.trim())
    } else {
      hint.textContent = retry ? 'Retry skips sent chats and chats with unknown delivery.' : ''
      action.textContent = 'Retry ' + retry + ' unsent'
      action.disabled = sending
    }
    hint.hidden = !hint.textContent
    action.hidden = sending || (step === 'results' && !retry)
  }

  function draw() {
    const focus = document.activeElement.closest('.prompt-row')?.dataset.key
    const choosing = step === 'select'
    const shown = choosing ? new Map([...chats, ...selected]) : selected
    const titles = new Map()
    const values = [...shown.values()]
    for (const chat of values) titles.set(titleOf(chat), (titles.get(titleOf(chat)) ?? 0) + 1)
    const names = folderNamesOf(values.map(chat => chat.folder))
    const query = choosing ? search.value.trim().toLowerCase() : ''
    const nodes = []
    for (const [key, chat] of shown) {
      const title = titleOf(chat)
      let details = detailsOf(chat, Date.now(), names, { includeTime: false })
      if (titles.get(title) > 1) details += ' · ' + chat.id.slice(-8)
      if (query && !(title + ' ' + details).toLowerCase().includes(query)) continue
      const row = element(choosing ? 'label' : 'div', 'prompt-row')
      row.dataset.key = key
      const copy = element('span', 'prompt-copy')
      copy.append(element('strong', '', title), element('span', '', details))
      row.append(copy)
      const reason = unavailable(chats.get(key))
      if (choosing) {
        const input = element('input', '')
        input.type = 'checkbox'
        input.setAttribute('aria-label', title + ' · ' + details)
        input.checked = selected.has(key)
        input.disabled = Boolean(reason && !input.checked)
        input.addEventListener('change', () => {
          if (input.checked) selected.set(key, chat)
          else selected.delete(key)
          input.disabled = Boolean(reason && !input.checked)
          update()
        })
        row.prepend(input)
      } else if (step === 'compose') {
        const remove = element('button', 'prompt-remove', '×')
        remove.type = 'button'
        remove.setAttribute('aria-label', 'Remove ' + title + ' · ' + details)
        remove.addEventListener('click', () => {
          selected.delete(key)
          if (!selected.size) editChats()
          else {
            draw()
            text.focus()
          }
        })
        row.append(remove)
      }
      const result = results.get(key)
      const status = result?.status ?? (step === 'sending' ? 'Queued' : reason)
      if (status) {
        const badge = element('span', 'prompt-status', status)
        if (result) badge.classList.add(status === 'Sent' ? 'is-sent' : 'is-unsent')
        row.insertBefore(badge, row.querySelector('button'))
      }
      if (result?.message) copy.append(element('span', 'prompt-message', result.message))
      nodes.push(row)
    }
    if (choosing && !query && ![...chats.values()].some(chat => chat.promptReady === true)) {
      nodes.unshift(element('p', 'prompt-empty', 'No chats are ready for a prompt.'))
    } else if (!nodes.length) nodes.push(element('p', 'prompt-empty', 'No matching chats.'))
    list.replaceChildren(...nodes)
    update()
    if (focus) nodes.find(node => node.dataset.key === focus)?.querySelector('input, button')?.focus({ preventScroll: true })
  }

  function refresh() {
    if (!panel.open) return
    chats = new Map(rows().filter(takesText).map(chat => [keyOf(chat), chat]))
    if (step === 'select' || step === 'compose') draw()
  }

  function editChats() {
    step = 'select'
    refresh()
    search.focus()
  }

  function back() {
    if (step === 'sending') return
    if (step === 'compose') return editChats()
    panel.close()
    text.value = ''
    select.focus()
  }

  select.addEventListener('click', () => {
    if (suspended) {
      suspended = false
      panel.showModal()
      refresh()
      if (step === 'compose') text.focus()
      return
    }
    search.value = ''
    selected.clear()
    results.clear()
    panel.showModal()
    editChats()
  })
  search.addEventListener('input', draw)
  clear.addEventListener('click', () => {
    selected.clear()
    editChats()
  })
  close.addEventListener('click', back)
  panel.addEventListener('cancel', event => {
    event.preventDefault()
    back()
  })
  text.addEventListener('input', update)
  action.addEventListener('click', async () => {
    if (step === 'select') {
      step = 'compose'
      draw()
      text.focus()
      return
    }
    if (step === 'sending') return
    const prompt = text.value
    const queue = [...selected].filter(([key]) => !results.has(key) || results.get(key).status === 'Not sent')
    step = 'sending'
    for (const [key] of queue) results.delete(key)
    draw()
    for (const [key, chat] of queue) {
      const result = unavailable(chats.get(key))
        ? { status: 'Not sent', message: 'This chat is no longer ready.' }
        : await submit(chat, prompt)
      results.set(key, result)
      draw()
    }
    step = 'results'
    update()
    close.focus()
  })

  function suspend() {
    if (!panel.open) return
    suspended = true
    panel.close()
  }

  return { refresh, suspend, get open() { return panel.open } }
}
