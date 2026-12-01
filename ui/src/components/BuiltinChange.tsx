import { createContext, useContext, useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { builtinChange, BuiltinChangeError, type BuiltinChange as Change, type BuiltinChangeAction as Action } from '../builtin-change'
import { useApp } from './app-context'
import { Notice } from './Banner'
import { FileDiff } from './PermissionEditor'
import { useEditAudience, useUserLevel, useLevelName, type EditAudience } from './EditAudience'
import { addressKey } from '../model/field-address'
import { Code, CopyButton, Switch, Toggle, ToolAvatar, toolName } from './ui'

type Pending = 'loading' | 'preparing' | 'applying' | 'undoing' | 'cancelling'
/** A model or effort edit, sent as /api/edit/field takes it. */
export interface SettingPreview { path?: string; key: 'model' | 'effort'; target?: string; value: string | null; expected: string | null }
interface PreviewOrigin {
  opener: HTMLElement | null
  fallback?: () => HTMLElement | null
}

interface Controller {
  status: RefObject<HTMLDivElement | null>
  localPreview: boolean
  change?: Change
  pending?: Pending
  /** A change was applied and the overview it reloads has not arrived yet. */
  settling: boolean
  pendingName?: string
  error?: { message: string; conflict: boolean; field?: string; setting?: boolean; action?: Action; title?: string; retryCancel?: boolean }
  proposal: boolean
  notice?: string
  request: (action?: Action, name?: string, enabled?: boolean, audience?: EditAudience, origin?: PreviewOrigin) => Promise<boolean>
  resetList: (opener: HTMLButtonElement) => Promise<boolean>
  previewSetting: (setting: SettingPreview, audience: EditAudience, origin: PreviewOrigin) => Promise<boolean>
  cancel: () => Promise<boolean>
}

const BuiltinChanges = createContext<Controller | null>(null)
const pendingSourceFinding = 'This preview also applies pending source changes.'

/** The notes worth listing: not the pending-source line, shown on its own, nor a note the server redacted whole, nor an undo's cleanup failure, which stays in view. */
function reviewNotes(findings: string[]): string[] {
  return findings.filter((finding) => finding !== pendingSourceFinding && finding.trim() !== '<redacted>' && !cleanupNote(finding))
}

function cleanupNote(finding: string): boolean {
  return finding.startsWith('Files restored; directory cleanup:')
}

function useBuiltinChanges(): Controller {
  const value = useContext(BuiltinChanges)
  if (!value) throw new Error('Built-in controls need a BuiltinChangeProvider')
  return value
}

// A proposal restored from the server is shown only on the audience it saves to.
function otherAudience(change: Change, audience: EditAudience): boolean {
  return change.status === 'proposed' && change.audience !== undefined && change.audience !== audience
}

export function BuiltinChangeProvider({ active, children }: { active: boolean; children: ReactNode }) {
  const app = useApp()
  const [change, setChange] = useState<Change>()
  const [pending, setPending] = useState<Pending>()
  const [pendingName, setPendingName] = useState<string>()
  const [error, setError] = useState<Controller['error']>()
  const [cancelledId, setCancelledId] = useState<string>()
  const [notice, setNotice] = useState<string>()
  const [settling, setSettling] = useState(false)
  const settleFrom = useRef<object | null>(null)
  const busy = useRef(false)
  const api = app.source.kind === 'api'
  const pageAudience = useEditAudience()
  const shownAudience = useRef(pageAudience)
  const status = useRef<HTMLDivElement>(null)
  const previewOrigin = useRef<PreviewOrigin | undefined>(undefined)

  // Controls read the overview, so they stay off until the reload a change started arrives.
  useEffect(() => {
    if (settleFrom.current && app.overviewRevision !== settleFrom.current) {
      settleFrom.current = null
      setSettling(false)
    }
  }, [app.overviewRevision])
  const reloadOverview = (saved: boolean) => {
    settleFrom.current = app.overviewRevision ?? null
    setSettling(true)
    app.reload(saved)
  }

  const discard = async (id?: string) => {
    if (!id) return
    setPending('cancelling')
    try {
      setChange(await builtinChange('cancel', { id }))
    } catch (err) {
      setError({ action: 'cancel', retryCancel: true, conflict: err instanceof BuiltinChangeError && err.conflict, message: err instanceof Error ? err.message : 'The change failed.' })
    }
  }

  useEffect(() => {
    if (shownAudience.current === pageAudience) return
    shownAudience.current = pageAudience
    previewOrigin.current = undefined
    if (busy.current || change?.status !== 'proposed' || change.id === cancelledId) return
    setCancelledId(change.id)
    busy.current = true
    void discard(change.id).finally(() => { busy.current = false; setPending(undefined) })
  }, [pageAudience, change, cancelledId])

  useEffect(() => {
    if (!api || !active) return
    let current = true
    busy.current = true
    setPending('loading')
    setError(undefined)
    builtinChange().then((value) => {
      if (!current) return
      setChange(value)
      if (otherAudience(value, shownAudience.current)) setCancelledId(value.id)
    }).catch((err: unknown) => {
      if (current) setError({ message: err instanceof Error ? err.message : 'Could not load the change.', conflict: false })
    }).finally(() => {
      if (current) {
        busy.current = false
        setPending(undefined)
      }
    })
    return () => { current = false; busy.current = false }
  }, [api, active])

  const proposal = change?.status === 'proposed' && change.id !== cancelledId && !error
  useEffect(() => {
    if (proposal || pending || settling) return
    const origin = previewOrigin.current
    previewOrigin.current = undefined
    if (!origin || document.activeElement !== document.body) return
    const { opener } = origin
    if (opener?.isConnected && !opener.matches(':disabled')) opener.focus()
    else origin.fallback?.()?.focus()
  }, [proposal, pending, settling])
  // Resolves true when the server refused the request as a conflict.
  const request = async (action?: Action, name?: string, enabled?: boolean, audience: EditAudience = pageAudience, origin?: PreviewOrigin, reset = false, setting?: SettingPreview) => {
    if (busy.current || settleFrom.current) return false
    if (action === 'preview') previewOrigin.current = origin
    busy.current = true
    setPending(action === 'preview' ? 'preparing' : action === 'apply' ? 'applying' : action === 'undo' ? 'undoing' : action === 'cancel' ? 'cancelling' : 'loading')
    setPendingName(name)
    setError(undefined)
    setNotice(undefined)
    const requestedIn = shownAudience.current
    try {
      const value = await builtinChange(action, action === 'preview' ? (setting ? { audience, setting } : reset ? { audience: 'personal', reset } : { audience, name, enabled }) : action ? { id: action === 'undo' ? change?.undoId : change?.id } : undefined)
      setChange(value)
      // A preview that answers after the page switched audience targets the old files.
      const stale = action === 'preview' ? shownAudience.current !== requestedIn : !action && otherAudience(value, shownAudience.current)
      setCancelledId(stale ? value.id : undefined)
      if (stale && action === 'preview') await discard(value.id)
      if (action === 'cancel') setNotice('Preview discarded.')
      if (action === 'apply' || action === 'undo' || !action) reloadOverview(!!action)
      return false
    } catch (err) {
      const conflict = err instanceof BuiltinChangeError && err.conflict
      const owner = { field: setting ? addressKey(setting.key, setting.target) : action === 'apply' && change?.key ? addressKey(change.key, change.target) : undefined, setting: !!setting || (action !== 'preview' && !!change?.key), action }
      if (action === 'cancel' && conflict) {
        const now = await builtinChange().catch(() => undefined)
        if (now) {
          const applied = now.status === 'applied' && now.id === change?.id
          setChange(now)
          reloadOverview(applied)
          if (now.status === 'proposed') setError({ ...owner, title: 'Another tab opened a newer preview.', message: 'Reload the change state to review it.', conflict })
          else setNotice(applied ? 'Another tab applied this preview.' : 'Preview discarded.')
          return conflict
        }
      }
      setError({ ...owner, message: err instanceof Error ? err.message : 'The change failed.', conflict })
      return conflict
    } finally {
      busy.current = false
      setPending(undefined)
      setPendingName(undefined)
    }
  }

  const resetList = (opener: HTMLButtonElement) => request('preview', undefined, undefined, 'personal', { opener, fallback: () => status.current }, true)
  const previewSetting = (setting: SettingPreview, audience: EditAudience, origin: PreviewOrigin) => request('preview', addressKey(setting.key, setting.target), undefined, audience, origin, false, setting)
  return <BuiltinChanges.Provider value={{ status, change, pending, settling, pendingName, error, proposal, localPreview: !!previewOrigin.current, notice, request, resetList, previewSetting, cancel: () => request('cancel') }}>{children}</BuiltinChanges.Provider>
}

function capitalized(text: string) {
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/** Undo, progress, and errors shared by built-in and settings changes. */
// A section with built-ins shows the status there, unless the latest change is a setting.
export function ChangeStatus({ labels, settings, builtins }: { labels: { name: string; label: string }[]; settings: boolean; builtins: boolean }) {
  const app = useApp()
  const { status, change, pending, settling, error: anyError, proposal, notice, request } = useBuiltinChanges()
  if (app.source.kind !== 'api' || (change && !change.supported)) return null
  const settingChange = anyError && !anyError.field ? !!anyError.setting : !!change?.key
  if (settings ? builtins && !settingChange : settingChange) return null
  const error = anyError?.field ? undefined : anyError
  const label = (name?: string) => name ? labels.find((item) => item.name === name)?.label ?? name : 'Built-in list'
  const undoTitle = change?.undoTitle ?? (change?.undoName ? label(change.undoName) : undefined)
  return <div className="builtin-change change-status">
    {change?.undoAvailable && !error && <div className="builtin-change-controls">
      <button className="button button-quiet" type="button" disabled={!!pending || settling} onClick={() => { void request('undo') }}>Undo last change</button>
      {undoTitle && <span className="muted">Last applied: {undoTitle}.</span>}
    </div>}
    <div ref={status} tabIndex={-1} className="builtin-change-status" role="status" aria-live="polite">
      {pending === 'preparing' && 'Preparing preview…'}
      {pending === 'applying' && 'Applying to all configured tools…'}
      {pending === 'undoing' && 'Restoring the previous files…'}
      {pending === 'cancelling' && 'Discarding the preview…'}
      {pending === 'loading' && 'Checking the server…'}
      {!pending && !error && notice}
      {!pending && !error && !notice && change?.status === 'applied' && `${change.title ? capitalized(change.title) : `${label(change.name)} change`}: applied and verified in the generated files. Undo is available until this server stops or the files change.`}
      {!pending && !error && !notice && change?.status === 'undone' && 'Previous files restored.'}
    </div>
    {error && <ChangeError />}
    {!proposal && !error && change?.status === 'undone' && change.findings.filter(cleanupNote).map((finding) => <Notice key={finding} tone="warning" title={finding} />)}
    {!proposal && !error && change?.status === 'undone' && reviewNotes(change.findings).length > 0 && <PreviewNotes findings={reviewNotes(change.findings)} targets={change.targets} />}
  </div>
}

export function ChangeError() {
  const { pending, settling, error, request } = useBuiltinChanges()
  if (!error) return null
  const busy = !!pending || settling
  return <div className="builtin-change-error">
    <Notice
      tone="error"
      title={error.title ?? (error.action === 'cancel' ? 'Preview could not be cancelled.' : error.conflict ? 'Files changed. Review a fresh preview.' : 'Change could not be completed.')}
      actions={<>
        {error.retryCancel && <button className="button" type="button" disabled={busy} onClick={() => { void request('cancel') }}>Retry</button>}
        <button className="button" type="button" disabled={busy} onClick={() => { void request() }}>Reload</button>
      </>}
    >
      <p>{error.message}</p>
    </Notice>
  </div>
}

export function BuiltinChangeControls({ local, resetSource }: { local: boolean; resetSource: ReactNode }) {
  const app = useApp()
  const level = useLevelName()
  const { change, pending, settling, proposal, resetList } = useBuiltinChanges()
  if (app.source.kind !== 'api') return null
  if (change && !change.supported) return <><p className="muted">Saves source files. Run <Code>agnostic-ai sync --scope user</Code> to apply them to your tools.</p>{local && resetSource}</>
  return <div className="builtin-change">
    <div className="builtin-change-controls">
      {!proposal && <span className="muted">Ready-made features. Turning one on shows a preview before anything changes.</span>}
      {local && <button className="button button-quiet" type="button" disabled={!change || !!pending || settling || proposal} onClick={(event) => { void resetList(event.currentTarget) }}>Reset built-ins to the {level} list</button>}
    </div>
    {proposal && change?.reset && <Preview change={change} title="Built-in list reset" heading={`Reset the built-in list to the ${level} list`} />}
  </div>
}

/**
 * The preview flow for one model or effort field, for every tool or for one
 * target. supported is false in the user-level view, where a field save only
 * writes its source file.
 */
export function useSettingChange(key: string, target?: string) {
  const app = useApp()
  const { change, pending, settling, pendingName, error, proposal, previewSetting } = useBuiltinChanges()
  const address = addressKey(key, target)
  return {
    supported: app.source.kind === 'api' && (key === 'model' || key === 'effort') && change?.supported !== false,
    ready: !!change && !pending && !settling && !proposal,
    preparing: pending === 'preparing' && pendingName === address,
    proposal: proposal && change?.key === key && change.target === target ? change : undefined,
    error: error?.field === address,
    previewSetting,
  }
}

export function SettingChangePreview({ change, label }: { change: Change; label: string }) {
  return <Preview change={change} title={`${label} change`} heading={capitalized(change.title ?? label)} />
}

function Preview({ change, title, heading }: { change: Change; title: string; heading: string }) {
  const { pending, request, cancel, localPreview } = useBuiltinChanges()
  const userLevel = useUserLevel()
  const preview = useRef<HTMLElement>(null)
  useEffect(() => {
    if (localPreview && document.activeElement === document.body) preview.current?.focus({ preventScroll: true })
    preview.current?.scrollIntoView({ block: 'start' })
  }, [change.id, localPreview])
  const findings = reviewNotes(change.findings)
  return <section ref={preview} tabIndex={-1} className="builtin-change builtin-change-preview" aria-label={`${title} preview`} aria-busy={!!pending}>
    <div className="builtin-change-preview-head">
      <h3>{heading}</h3>
      <div className="builtin-change-actions">
        <button className="button button-primary" type="button" disabled={!!pending} onClick={() => { void request('apply') }}>Apply</button>
        <button className="button" type="button" disabled={!!pending} onClick={() => { void cancel() }}>Cancel</button>
      </div>
    </div>
    <p>Update <Code>{change.config}</Code> {change.audience === 'personal' ? 'for you only' : userLevel ? 'for every project' : 'for everyone'}.</p>
    {change.findings.includes(pendingSourceFinding) && <p className="builtin-change-pending" role="note"><strong>{pendingSourceFinding}</strong> They were not synced yet; the changed files list them.</p>}
    <p className="muted">{change.changes.length === 1 ? '1 file' : `${change.changes.length} files`} will change. Secret values are hidden in the preview.</p>
    {change.targets.length > 0 && <details className="preview-disclosure">
      <summary>Applies to {change.targets.length} coding tool{change.targets.length === 1 ? '' : 's'}</summary>
      <ul className="preview-targets">{change.targets.map((target) => <li key={target}><ToolAvatar target={target} /><span>{toolName(target)}</span></li>)}</ul>
    </details>}
    {change.changes.length > 0 && <details className="preview-disclosure">
      <summary>Changed files ({change.changes.length})</summary>
      <div className="builtin-change-files" role="region" aria-label="Changed files" tabIndex={0}>
        {change.changes.map((file) => <details key={file.path}>
          <summary><span className="builtin-change-action">{file.action}</span> <Code>{file.path}</Code></summary>
          {file.diff ? <FileDiff label={`Diff for ${file.path}`} diff={file.diff} /> : <p className="muted">File permissions will change.</p>}
        </details>)}
      </div>
    </details>}
    {findings.length > 0 && <PreviewNotes findings={findings} targets={change.targets} />}
  </section>
}

function PreviewNotes({ findings, targets }: { findings: string[]; targets: string[] }) {
  const groups = new Map<string, string[]>()
  for (const finding of findings) {
    const target = targets.find((name) => finding.startsWith(`${name}:`)) ?? ''
    const notes = groups.get(target) ?? []
    notes.push(finding)
    groups.set(target, notes)
  }
  return <details className="preview-disclosure">
    <summary>Review notes ({findings.length})</summary>
    <div className="preview-notes-toolbar"><span className="muted">Grouped by coding tool.</span><CopyButton text={findings.join('\n')} label="Copy notes" copiedLabel="Notes copied" /></div>
    <div className="preview-notes-body" role="region" aria-label="Review notes" tabIndex={0}>
      {[...groups].map(([target, notes]) => <details className="preview-note-group" key={target}>
        <summary><span className="preview-note-heading">{target ? <><ToolAvatar target={target} /><span>{toolName(target)}</span></> : <span>Other notes</span>}<span className="muted">{notes.length} note{notes.length === 1 ? '' : 's'}</span></span></summary>
        <ul className="builtin-change-findings">{notes.map((finding, index) => <li key={index}>{finding}</li>)}</ul>
      </details>)}
    </div>
  </details>
}

export function BuiltinChange({ name, label, on, local, fallback, renderHeading }: {
  name: string
  label: string
  on: boolean
  local: boolean
  fallback: ReactNode
  renderHeading: (control: ReactNode) => ReactNode
}) {
  const app = useApp()
  const level = useLevelName()
  const { change, pending, settling, pendingName, error, proposal, request } = useBuiltinChanges()
  const toggleButton = useRef<HTMLButtonElement>(null)
  const blocked = !!error && !error.field && !error.setting
  if (app.source.kind !== 'api') return renderHeading(<Switch on={on} />)
  if (change && !change.supported) return renderHeading(fallback)
  const selected = proposal && change?.name === name
  const title = label.charAt(0).toUpperCase() + label.slice(1)
  return <>
    {renderHeading(<>
      <Toggle ref={toggleButton} on={on} label={`${name} built-in`} disabled={!change || !!pending || settling || proposal || blocked} pending={pending === 'preparing' && pendingName === name} onToggle={() => { void request('preview', name, !on, undefined, { opener: toggleButton.current }) }} />
      {local && <button type="button" className="button button-quiet" aria-label={`Reset ${name} to the ${level} value`} disabled={!change || !!pending || settling || proposal} onClick={(event) => { void request('preview', name, !on, 'personal', { opener: event.currentTarget, fallback: () => toggleButton.current }) }}>Reset to the {level} value</button>}
    </>)}
    {selected && change && <Preview change={change} title={`${title} change`} heading={`${change.enabled ? 'Enable' : 'Disable'} ${title}`} />}
  </>
}
