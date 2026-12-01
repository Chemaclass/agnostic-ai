// Small presentational pieces shared by every screen.

import { useEffect, useId, useLayoutEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent, type ReactNode, type Ref, type SelectHTMLAttributes } from 'react'
import claudeIcon from '../assets/tools/claude.svg'
import codexIcon from '../assets/tools/codex.svg'
import cursorIcon from '../assets/tools/cursor.svg'
import geminiIcon from '../assets/tools/gemini.svg'
import qwenIcon from '../assets/tools/qwen.svg'
import copilotIcon from '../assets/tools/copilot.svg'
import aiderIcon from '../assets/tools/aider.png'
import clineIcon from '../assets/tools/cline.svg'
import windsurfIcon from '../assets/tools/windsurf.svg'
import continueIcon from '../assets/tools/continue.svg'
import ampIcon from '../assets/tools/amp.svg'
import zedIcon from '../assets/tools/zed.svg'
import warpIcon from '../assets/tools/warp.svg'
import opencodeIcon from '../assets/tools/opencode.svg'
import antigravityIcon from '../assets/tools/antigravity.svg'
import junieIcon from '../assets/tools/junie.svg'
import kiroIcon from '../assets/tools/kiro.svg'
import crushIcon from '../assets/tools/crush.svg'
import traeIcon from '../assets/tools/trae.svg'
import julesIcon from '../assets/tools/jules.svg'
import gooseIcon from '../assets/tools/goose.svg'
import grokIcon from '../assets/tools/grok.svg'
import augmentIcon from '../assets/tools/augment.svg'
import qoderIcon from '../assets/tools/qoder.svg'
import vibeIcon from '../assets/tools/vibe.svg'
import kimiIcon from '../assets/tools/kimi.svg'
import piIcon from '../assets/tools/pi.svg'
import openhandsIcon from '../assets/tools/openhands.svg'
import factoryIcon from '../assets/tools/factory.svg'
import kiloIcon from '../assets/tools/kilo.svg'
import ellipsisIcon from '../assets/tools/ellipsis.svg'
import codebuddyIcon from '../assets/tools/codebuddy.svg'

export const APPLE_PLATFORM = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

export type Tone = 'permitted' | 'approval' | 'blocked' | 'info' | 'neutral' | 'accent'

export function Badge({ tone, children, muted, title, className }: { tone: Tone; children: ReactNode; muted?: boolean; title?: string; className?: string }) {
  return (
    <span className={`badge badge-${tone}${muted ? ' badge-muted' : ''}${className ? ` ${className}` : ''}`} title={title}>
      {children}
    </span>
  )
}

/** A read-only on/off switch: it shows a boolean setting, it does not change it. */
export function Switch({ on, label }: { on: boolean; label?: string }) {
  return (
    <span className={`switch${on ? ' is-on' : ''}`}>
      <span className="switch-track" aria-hidden="true">
        <span className="switch-thumb" />
      </span>
      <span className="switch-text">{label ?? (on ? 'On' : 'Off')}</span>
    </span>
  )
}

const TOOL_ICONS: Record<string, { icon: string; name: string }> = {
  claude: { icon: claudeIcon, name: 'Claude Code' },
  codex: { icon: codexIcon, name: 'Codex' },
  cursor: { icon: cursorIcon, name: 'Cursor' },
  gemini: { icon: geminiIcon, name: 'Gemini CLI' },
  qwen: { icon: qwenIcon, name: 'Qwen Code' },
  copilot: { icon: copilotIcon, name: 'GitHub Copilot' },
  aider: { icon: aiderIcon, name: 'Aider' },
  cline: { icon: clineIcon, name: 'Cline' },
  windsurf: { icon: windsurfIcon, name: 'Windsurf / Devin' },
  continue: { icon: continueIcon, name: 'Continue' },
  amp: { icon: ampIcon, name: 'Amp' },
  zed: { icon: zedIcon, name: 'Zed' },
  warp: { icon: warpIcon, name: 'Warp' },
  opencode: { icon: opencodeIcon, name: 'OpenCode' },
  antigravity: { icon: antigravityIcon, name: 'Google Antigravity' },
  junie: { icon: junieIcon, name: 'Junie' },
  kiro: { icon: kiroIcon, name: 'Kiro' },
  crush: { icon: crushIcon, name: 'Crush' },
  trae: { icon: traeIcon, name: 'Trae' },
  jules: { icon: julesIcon, name: 'Jules' },
  goose: { icon: gooseIcon, name: 'Goose' },
  grok: { icon: grokIcon, name: 'Grok Build' },
  augment: { icon: augmentIcon, name: 'Augment' },
  qoder: { icon: qoderIcon, name: 'Qoder' },
  vibe: { icon: vibeIcon, name: 'Mistral Vibe' },
  kimi: { icon: kimiIcon, name: 'Kimi Code CLI' },
  pi: { icon: piIcon, name: 'Pi' },
  openhands: { icon: openhandsIcon, name: 'OpenHands' },
  factory: { icon: factoryIcon, name: 'Factory' },
  kilo: { icon: kiloIcon, name: 'Kilo Code' },
  ellipsis: { icon: ellipsisIcon, name: 'Ellipsis' },
  codebuddy: { icon: codebuddyIcon, name: 'CodeBuddy Code' },
}

export function toolName(target: string): string {
  return Object.hasOwn(TOOL_ICONS, target) ? TOOL_ICONS[target].name : target
}

export function ToolAvatar({ target, label }: { target: string; label?: string }) {
  const tool = Object.hasOwn(TOOL_ICONS, target) ? TOOL_ICONS[target] : undefined
  const name = label ?? tool?.name ?? target
  return (
    <span className="tool-avatar" data-target={target} role="img" aria-label={name} title={name}>
      {tool ? <img src={tool.icon} alt="" width={18} height={18} /> : <span aria-hidden="true">{target.charAt(0).toUpperCase()}</span>}
    </span>
  )
}

/** An on/off switch that changes a setting; pending while the change saves. */
export function Toggle({ on, label, describedBy, disabled, pending, focusableWhenDisabled, onToggle, ref }: { on: boolean; label: string; describedBy?: string; disabled?: boolean; pending?: boolean; focusableWhenDisabled?: boolean; onToggle: () => void; ref?: Ref<HTMLButtonElement> }) {
  return (
    <button
      ref={ref}
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      aria-describedby={describedBy}
      aria-busy={pending || undefined}
      className={`switch switch-control${on ? ' is-on' : ''}${pending ? ' is-pending' : ''}`}
      disabled={!focusableWhenDisabled && (disabled || pending)}
      aria-disabled={focusableWhenDisabled ? disabled || pending : undefined}
      onClick={disabled || pending ? undefined : onToggle}
    >
      <span className="switch-track" aria-hidden="true">
        <span className="switch-thumb" />
      </span>
      <span className="switch-text">{on ? 'On' : 'Off'}</span>
    </button>
  )
}

export function Chip({ children, title, tone = 'neutral' }: { children: ReactNode; title?: string; tone?: Tone }) {
  return (
    <span className={`chip chip-${tone}`} title={title}>
      {children}
    </span>
  )
}

export function Code({ children }: { children: ReactNode }) {
  return <code className="code">{children}</code>
}

/** Copies text with the Clipboard API, falling back to a hidden textarea. */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fall back below.
  }
  try {
    const area = document.createElement('textarea')
    area.value = text
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.opacity = '0'
    document.body.appendChild(area)
    area.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(area)
    return ok
  } catch {
    return false
  }
}

export function CopyButton({ text, label, copiedLabel = 'Copied', onCopied, className, ariaLabel }: { text: string; label: string; copiedLabel?: string; onCopied?: (ok: boolean) => void; className?: string; ariaLabel?: string }) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const timer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  return (
    <button
      type="button"
      className={`button button-quiet${className ? ` ${className}` : ''}`}
      aria-label={state === 'idle' ? ariaLabel : undefined}
      onClick={async () => {
        const ok = await copyText(text)
        setState(ok ? 'copied' : 'failed')
        onCopied?.(ok)
        window.clearTimeout(timer.current)
        timer.current = window.setTimeout(() => setState('idle'), 2000)
      }}
    >
      {state === 'copied' ? copiedLabel : state === 'failed' ? 'Copy failed' : label}
    </button>
  )
}

type SelectProps = SelectHTMLAttributes<HTMLSelectElement>

// Chromium styles the open list itself (base-select). Other browsers get a
// listbox drawn here; forced colors keep the system control.
const pickerKind: 'base' | 'custom' | 'native' = (() => {
  if (typeof window === 'undefined' || typeof CSS === 'undefined' || typeof CSS.supports !== 'function' || typeof window.matchMedia !== 'function') return 'native'
  if (window.matchMedia('(forced-colors: active)').matches) return 'native'
  return CSS.supports('appearance', 'base-select') ? 'base' : 'custom'
})()

export function Select({ children, ...props }: SelectProps) {
  if (pickerKind === 'custom') return <SelectPicker {...props}>{children}</SelectPicker>
  return (
    <span className="select-control" data-picker={pickerKind === 'base' ? 'panel' : undefined}>
      <select {...props}>{children}</select>
      <Icon name="chevron" className="select-chevron" />
    </span>
  )
}

interface PickerOption { value: string; text: string; disabled: boolean }

function readOptions(select: HTMLSelectElement): { options: PickerOption[]; selected: number } {
  return {
    options: Array.from(select.options, (option) => ({ value: option.value, text: option.text, disabled: option.disabled })),
    selected: select.selectedIndex,
  }
}

// The text of the button's label, without the picker a wrapping label holds.
function labelText(button: HTMLButtonElement | null): string | undefined {
  const label = button?.labels?.[0]?.cloneNode(true) as HTMLElement | undefined
  label?.querySelectorAll('.select-control').forEach((control) => control.remove())
  return label?.textContent?.trim() || undefined
}

const PAGE_STEP = 10
const VIEWPORT_GAP = 8
const PANEL_GAP = 4

// The APG select-only combobox. The hidden native select stays the source of
// truth: choosing sets it and dispatches a real change event, so callers keep
// reading event.target.value.
function SelectPicker({ children, id, className, disabled, 'aria-label': ariaLabel, 'aria-labelledby': ariaLabelledBy, 'aria-describedby': ariaDescribedBy, ...props }: SelectProps) {
  const selectRef = useRef<HTMLSelectElement>(null)
  const buttonRef = useRef<HTMLButtonElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const typed = useRef({ text: '', at: 0 })
  const listId = useId()
  const [state, setState] = useState<{ options: PickerOption[]; selected: number }>({ options: [], selected: -1 })
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const [keyboard, setKeyboard] = useState(false)
  const { options, selected } = state

  useLayoutEffect(() => {
    const select = selectRef.current
    if (!select) return
    const next = readOptions(select)
    setState((current) => JSON.stringify(current) === JSON.stringify(next) ? current : next)
  })

  useLayoutEffect(() => {
    const list = listRef.current
    const button = buttonRef.current
    if (!open || !list || !button) return
    const place = () => {
      const anchor = button.getBoundingClientRect()
      const below = window.innerHeight - anchor.bottom - PANEL_GAP - VIEWPORT_GAP
      const above = anchor.top - PANEL_GAP - VIEWPORT_GAP
      list.style.minWidth = `${anchor.width}px`
      list.style.maxWidth = `${window.innerWidth - 2 * VIEWPORT_GAP}px`
      list.style.maxHeight = ''
      const wanted = list.offsetHeight
      const up = wanted > below && above > below
      list.style.maxHeight = `${Math.min(wanted, up ? above : below)}px`
      const height = list.offsetHeight
      list.style.top = `${up ? anchor.top - PANEL_GAP - height : anchor.bottom + PANEL_GAP}px`
      list.style.left = `${Math.max(VIEWPORT_GAP, Math.min(anchor.left, window.innerWidth - VIEWPORT_GAP - list.offsetWidth))}px`
    }
    place()
    const labels = Array.from(button.labels ?? [])
    const onLabel = (target: Node) => !list.contains(target) && !button.contains(target) && labels.some((label) => label.contains(target))
    const close = (event: Event) => {
      const target = event.target as Node
      if (!list.contains(target) && !button.contains(target) && !onLabel(target)) setOpen(false)
    }
    // A label click reaches the button, which toggles; keep focus so blur does not close first.
    const keepFocus = (event: MouseEvent) => { if (onLabel(event.target as Node)) event.preventDefault() }
    const follow = (event: Event) => { if (event.target !== list) place() }
    window.addEventListener('resize', place)
    window.addEventListener('scroll', follow, true)
    document.addEventListener('pointerdown', close)
    document.addEventListener('mousedown', keepFocus)
    return () => {
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', follow, true)
      document.removeEventListener('pointerdown', close)
      document.removeEventListener('mousedown', keepFocus)
    }
  }, [open])

  useEffect(() => {
    if (open && active >= 0) listRef.current?.children[active]?.scrollIntoView({ block: 'nearest' })
  }, [open, active])

  const show = (index = selected) => {
    setActive(index >= 0 ? index : step(0, 1))
    setOpen(true)
  }

  const choose = (index: number) => {
    setOpen(false)
    const select = selectRef.current
    if (!select || index < 0 || options[index]?.disabled || select.selectedIndex === index) return
    select.selectedIndex = index
    select.dispatchEvent(new Event('change', { bubbles: true }))
  }

  // The nearest enabled option from start, walking by direction; start itself counts.
  const step = (start: number, direction: 1 | -1) => {
    for (let index = start; index >= 0 && index < options.length; index += direction) {
      if (!options[index].disabled) return index
    }
    return -1
  }
  const move = (target: number, direction: 1 | -1) => {
    const clamped = Math.max(0, Math.min(options.length - 1, target))
    const found = step(clamped, direction)
    return found >= 0 ? found : step(clamped, direction === 1 ? -1 : 1)
  }

  const typeahead = (key: string) => {
    const now = Date.now()
    const text = now - typed.current.at > 500 ? key : typed.current.text + key
    typed.current = { text, at: now }
    const from = open ? active : selected
    const repeat = text.length > 1 && [...text].every((char) => char === text[0])
    const needle = (repeat ? text[0] : text).toLowerCase()
    const offset = text.length === 1 || repeat ? 1 : 0
    for (let n = 0; n < options.length; n++) {
      const index = (Math.max(from, 0) + offset + n) % options.length
      if (!options[index].disabled && options[index].text.trim().toLowerCase().startsWith(needle)) return index
    }
    return -1
  }

  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    const { key, altKey } = event
    setKeyboard(true)
    if (key.length === 1 && key !== ' ' && !event.ctrlKey && !event.metaKey && !altKey) {
      const index = typeahead(key)
      if (index >= 0) open ? setActive(index) : show(index)
      else if (!open) show()
      event.preventDefault()
      return
    }
    if (!open) {
      if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(key)) show()
      else if (key === 'Home') show(step(0, 1))
      else if (key === 'End') show(step(options.length - 1, -1))
      else return
      event.preventDefault()
      return
    }
    switch (key) {
      case 'ArrowDown': setActive(move(active + 1, 1)); break
      case 'ArrowUp': if (altKey) choose(active); else setActive(move(active - 1, -1)); break
      case 'Home': setActive(step(0, 1)); break
      case 'End': setActive(step(options.length - 1, -1)); break
      case 'PageDown': setActive(move(active + PAGE_STEP, 1)); break
      case 'PageUp': setActive(move(active - PAGE_STEP, -1)); break
      case 'Enter': case ' ': choose(active); break
      case 'Escape': setOpen(false); break
      case 'Tab': choose(active); return
      default: return
    }
    event.preventDefault()
  }

  return (
    <span className="select-control" data-picker="custom">
      <button
        ref={buttonRef}
        type="button"
        id={id}
        className={className ? `select-button ${className}` : 'select-button'}
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={open && active >= 0 ? `${listId}-${active}` : undefined}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-describedby={ariaDescribedBy}
        disabled={disabled}
        onClick={(event) => {
          event.currentTarget.focus()
          setKeyboard(event.detail === 0)
          if (open) setOpen(false)
          else show()
        }}
        onKeyDown={onKeyDown}
        onBlur={(event) => { if (!listRef.current?.contains(event.relatedTarget)) setOpen(false) }}
      >
        <span className="select-value">{options[selected]?.text ?? ''}</span>
      </button>
      <Icon name="chevron" className="select-chevron" />
      <select ref={selectRef} {...props} disabled={disabled} hidden aria-hidden="true" tabIndex={-1}>{children}</select>
      {open && (
        <div
          ref={listRef}
          id={listId}
          className="select-listbox"
          role="listbox"
          aria-label={ariaLabel ?? (ariaLabelledBy ? undefined : labelText(buttonRef.current))}
          aria-labelledby={ariaLabelledBy}
          data-keyboard={keyboard || undefined}
          tabIndex={-1}
          onMouseDown={(event) => event.preventDefault()}
          // A wrapping label would otherwise forward clicks in here to the button.
          onClick={(event) => event.preventDefault()}
        >
          {options.map((option, index) => (
            <div
              key={index}
              id={`${listId}-${index}`}
              role="option"
              className={`select-option${index === active ? ' is-active' : ''}`}
              aria-selected={index === active}
              aria-disabled={option.disabled || undefined}
              data-current={index === selected || undefined}
              onClick={() => { if (!option.disabled) choose(index) }}
            >
              <Icon name="check" className="select-check" />
              {option.text}
            </div>
          ))}
        </div>
      )}
    </span>
  )
}

const ICON_PATHS: Record<string, ReactNode> = {
  conversations: <path d="M15 9V6a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v5a2 2 0 0 0 2 2h1v3l3-3 M11 9h8a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-1v3l-3-3h-4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2Z" />,
  context: <path d="M12 3 21 12 12 21 3 12Z M12 8 16 12 12 16 8 12Z" />,
  authority: <path d="M12 3 21 12 12 21 3 12Z" />,
  tools: <path d="M9 9h6v6H9Z M9 9V6.5A2.5 2.5 0 1 0 6.5 9H9 M15 9V6.5A2.5 2.5 0 1 1 17.5 9H15 M9 15v2.5A2.5 2.5 0 1 1 6.5 15H9 M15 15v2.5a2.5 2.5 0 1 0 2.5-2.5H15" />,
  lifecycle: <path d="M19 12a7 7 0 1 1-2.05-4.95 M19 4v4h-4" />,
  settings: <path d="M4 7h10 M18 7h2 M4 17h4 M12 17h8 M14 5v4 M10 15v4" />,
  warning: <path d="M12 4 21 20H3Z M12 10v4 M12 17h.01" />,
  health: <path d="M3 12h4l2-5 4 10 2-5h6" />,
  sun: <path d="M12 8a4 4 0 1 1 0 8 4 4 0 0 1 0-8Z M12 2v2 M12 20v2 M4.9 4.9l1.4 1.4 M17.7 17.7l1.4 1.4 M2 12h2 M20 12h2 M4.9 19.1l1.4-1.4 M17.7 6.3l1.4-1.4" />,
  moon: <path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5Z" />,
  edit: <path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16Z M13.5 6.5l4 4" />,
  chevron: <path d="m6 9 6 6 6-6" />,
  check: <path d="m5 12 5 5 9-10" />,
  arrow: <path d="M7 17 17 7 M9 7h8v8" />,
  code: <path d="M9 5C7 5 7 6.5 7 8.5S6 12 4.5 12C6 12 7 13.5 7 15.5S7 19 9 19 M15 5c2 0 2 1.5 2 3.5s1 3.5 2.5 3.5C18 12 17 13.5 17 15.5S17 19 15 19" />,
  swap: <path d="M4 8h14 M15 4.5 18.5 8 15 11.5 M20 16H6 M9 12.5 5.5 16 9 19.5" />,
  search: <path d="M10.5 4a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13Z M15.3 15.3 20 20" />,
  menu: <path d="M4 7h16 M4 12h16 M4 17h16" />,
  close: <path d="M6 6l12 12 M18 6 6 18" />,
  more: <path strokeWidth="2.6" d="M5.5 12h.01 M12 12h.01 M18.5 12h.01" />,
  github: <path transform="translate(2 2) scale(1.25)" fill="currentColor" stroke="none" d="M8 0c4.42 0 8 3.58 8 8a8.013 8.013 0 0 1-5.45 7.59c-.4.08-.55-.17-.55-.38 0-.27.01-1.13.01-2.2 0-.75-.25-1.23-.54-1.48 1.78-.2 3.65-.88 3.65-3.95 0-.88-.31-1.59-.82-2.15.08-.2.36-1.02-.08-2.12 0 0-.67-.22-2.2.82-.64-.18-1.32-.27-2-.27-.68 0-1.36.09-2 .27-1.53-1.03-2.2-.82-2.2-.82-.44 1.1-.16 1.92-.08 2.12-.51.56-.82 1.28-.82 2.15 0 3.06 1.86 3.75 3.64 3.95-.23.2-.44.55-.51 1.07-.46.21-1.61.55-2.33-.66-.15-.24-.6-.83-1.23-.82-.67.01-.27.38.01.53.34.19.73.9.82 1.13.16.45.68 1.31 2.69.94 0 .67.01 1.3.01 1.49 0 .21-.15.45-.55.38A7.995 7.995 0 0 1 0 8c0-4.42 3.58-8 8-8Z" />,
}

export function Icon({ name, className }: { name: string; className?: string }) {
  return (
    <svg className={`icon${className ? ` ${className}` : ''}`} viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" focusable="false">
      <g fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
        {ICON_PATHS[name] ?? ICON_PATHS.authority}
      </g>
    </svg>
  )
}

// Touch screens have no hover, and phones have no room, so both put a row's secondary actions behind a menu.
const ROW_MENU = '(hover: none), (max-width: 760px)'

function subscribeRowMenu(listener: () => void) {
  const query = window.matchMedia?.(ROW_MENU)
  query?.addEventListener('change', listener)
  return () => query?.removeEventListener('change', listener)
}

function rowMenuWanted() {
  return window.matchMedia?.(ROW_MENU).matches ?? false
}

/** A row's secondary actions. They show on row hover and keyboard focus, in a parent marked
    `row-hover`; on touch screens and phones they sit behind a ⋯ menu instead. */
export function RowActions({ label, children }: { label: string; children: ReactNode }) {
  const menu = useSyncExternalStore(subscribeRowMenu, rowMenuWanted, () => false)
  if (!menu) return <span className="row-actions">{children}</span>
  return <RowMenu label={label}>{children}</RowMenu>
}

function RowMenu({ label, children }: { label: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [place, setPlace] = useState({ start: false, up: false })
  const root = useRef<HTMLSpanElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLSpanElement>(null)
  const panelId = useId()
  // The menu opens under its button, right-aligned. Near the left edge it aligns left, and
  // above a clipping list's end or the window's bottom it opens upward.
  useLayoutEffect(() => {
    if (!open || !button.current || !panel.current) return
    const rect = button.current.getBoundingClientRect()
    let floor = window.innerHeight
    for (let node = root.current?.parentElement; node; node = node.parentElement) {
      if (getComputedStyle(node).overflowY !== 'visible') floor = Math.min(floor, node.getBoundingClientRect().bottom)
    }
    const height = panel.current.offsetHeight + 8
    setPlace({ start: rect.right < panel.current.offsetWidth + 8, up: rect.bottom + height > floor && rect.top - height >= 0 })
  }, [open])
  useEffect(() => {
    if (!open) return
    const outside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'Escape' || !open) return
    event.stopPropagation()
    setOpen(false)
    button.current?.focus()
  }
  return (
    <span ref={root} className="row-menu" onKeyDown={onKeyDown}>
      <button ref={button} type="button" className="button button-icon row-menu-button" aria-label={`More actions for ${label}`} aria-expanded={open} aria-controls={panelId} onClick={() => setOpen(!open)}>
        <Icon name="more" />
      </button>
      <span ref={panel} id={panelId} className={`row-menu-panel${place.start ? ' is-start' : ''}${place.up ? ' is-up' : ''}`} hidden={!open}>{children}</span>
    </span>
  )
}

/** A row's Details button: it folds open the row's technical names, paths and commands. */
export function DetailsToggle({ open, controls, label, onToggle }: { open: boolean; controls: string; label: string; onToggle: () => void }) {
  return (
    <button type="button" className="button details-toggle" aria-expanded={open} aria-controls={controls} aria-label={`Details for ${label}`} onClick={onToggle}>
      <Icon name="chevron" />Details
    </button>
  )
}
