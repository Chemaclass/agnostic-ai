import { useEffect, useEffectEvent, useId, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react'
import { CONVERSATIONS_NEED_SERVER, loadConversations, findConversation, markConversation, renameConversation, deleteConversation, openConversation, stopConversationShell, type ConversationOpenOutcome, type LoadedConversations } from '../api'
import type { Conversation, ConversationHelper, ConversationOpenRequest, ConversationMarkRequest, ConversationProcessRef, ConversationRoute, ConversationSource, ConversationsView, StuckShell } from '../contract'
import { baseName } from '../model/config-switch'
import { appLabel, configDirTag, CONVERSATION_PLACES, conversationCPU, conversationCPULoad, conversationCPULoadTooltip, conversationCPUTooltip, conversationGroupOf, conversationSearchStatus, chatText, conversationsVerdict, filterConversations, groupConversations, helperDetails, helperOpenRequest, helperRows, HELPERS_SHOWN, helperTitle, helperTooltip, liveBadge, needsYouReason, conversationTokens, conversationTokensTooltip, conversationTokensTotal, conversationTokensTotalTooltip, conversationPlanLimit, conversationPlanLimitTooltip, conversationToolLabel, conversationPlaceLabel, conversationTime, mergePages, missingToolNotes, nextWorkingMinute, replyCommand, rowCommand, runsOnOf, selectedStuckShell, shellWarning, shownPrompt, stateBadge, toggleTool, toolChoices, WITHHELD_NOTE, withheldLabel, type ConversationPlacement, type ToolFilter, type PlaceFilter } from '../model/conversations'
import { planFirstPageRefresh, rowKey, type FirstPageRefresh } from '../model/conversation-list'
import type { DataSource } from '../model/url'
import { effectiveEditor } from '../model/editor'
import { formatTime, plural } from '../model/format'
import { PageHeader, useApp } from './app-context'
import { ErrorPanel, Notice } from './Banner'
import { useEditorChoice } from './EditorLink'
import { Badge, CopyButton, Icon, copyText, ToolAvatar } from './ui'

import { BLANK_NAME_MESSAGE, canComplete, canRead, CLOUD_RESUME_TOOLTIP, cloudResumeOf, conversationMenuOf, DANGER_ITEMS, deletedOf, deleteReason, MARK_ALL_COMPLETE_TOOLTIP, MARK_ALL_READ_TOOLTIP, MENU_LABELS, MENU_TOOLTIPS, NEEDS_SERVER_MESSAGE, renameOf, unchangedForMark, type ConversationMenuItem } from '../model/conversation-actions'
import { ConversationMenu, type ConversationMenuAction } from './ConversationMenu'
import { ConversationDeleteDialog } from './ConversationDeleteDialog'
import { useConversationFeedbackFocus, type ConversationFocusIntent } from './useConversationFeedbackFocus'

const TITLE = 'Conversations'
const NEEDS_SERVER = CONVERSATIONS_NEED_SERVER
const INTRO = 'Pick up where you left off, in the tool where it lives.'
const SEARCH_NOTE = 'Search covers every conversation, loaded or not.'

// How long typing pauses before the search goes to the server.
const SEARCH_PAUSE_MS = 300
const WORKING_REFRESH_MS = 30_000
const CATALOG_RETRY_MS = 3_000

const MOCK_OPEN_MESSAGE = 'Mock data: opening a conversation needs agnostic-ai view running.'

/** Where loading the week before stands. */
type Older =
  | { state: 'idle' }
  | { state: 'loading'; before: string }
  | { state: 'failed'; before: string; error: Error }

// The next week starts loading this far before the end of the list comes into view.
const LOAD_AHEAD = '0px 0px 400px 0px'

// The last first page for each source and editor, kept until the page
// reloads. A return to the page shows it at once while a fresh copy
// loads, since which chats are open changes from one minute to the next.
const firstPages = new Map<string, ConversationsView>()
const firstPageKey = (source: DataSource, editor: string) => `${JSON.stringify(source)} ${editor}`

// Chats opened from this page may run now, so they offer no resume command
// until a fresh list reports them open. Kept beside the first pages, which a return redraws.
const openedChats = new Set<string>()

const SKELETON_TOOLS = 3
const SKELETON_ROWS = 4

export function ConversationsPage() {
  const app = useApp()
  const { editor: chosen, template } = useEditorChoice()
  const editor = effectiveEditor(chosen, template)
  const cacheKey = firstPageKey(app.source, editor)
  const mountedCatalog = useRef<{ navigation: ConversationsView; full: ConversationsView }>(undefined)
  const [pages, setPages] = useState<ConversationsView[]>(() => {
    const cached = firstPages.get(cacheKey)
    return cached ? [cached] : []
  })
  const cloudNote = pages.reduce<string | undefined>((note, page) => page.cloudNote ?? note, undefined)
  const [error, setError] = useState<Error>()
  const [refresh, setRefresh] = useState(0)
  const [firstPending, setFirstPending] = useState(true)
  const [rename, setRename] = useState<ConversationPlacement & { context: string }>()
  const forceFresh = useRef(false)
  const timedRefresh = useRef<{ context: string; refresh: number }>(undefined)
  const lastFirstPage = useRef<LoadedConversations>(undefined)
  const [actionNotice, setActionNotice] = useState<(ShellFeedback & { key: string })>()
  const feedbackTarget = useRef<HTMLParagraphElement>(null)
  const [bulkPending, setBulkPending] = useState(false)
  const [bulkFeedback, setBulkFeedback] = useState('')
  const bulkTarget = useRef<HTMLParagraphElement>(null)
  const context = JSON.stringify([app.source, editor, app.state.q ?? '', app.state.place ?? 'all', app.state.tool ?? 'all'])
  const renaming = rename?.context === context ? rename : undefined
  const deferredRefresh = useRef<{ context: string; refresh: number }>(undefined)
  useEffect(() => {
    const deferred = deferredRefresh.current
    if (renaming || !deferred) return
    deferredRefresh.current = undefined
    if (deferred.context === context && deferred.refresh === refresh) setRefresh((count) => count + 1)
  }, [renaming, context, refresh])
  useEffect(() => {
    if (rename && (rename.context !== context || !pages.some((page) => page.conversations.some((row) => rowKey(row) === rename.key)))) setRename(undefined)
  }, [rename, context, pages])
  const latestContext = useRef(context)
  latestContext.current = context
  const feedbackFocus = useConversationFeedbackFocus(context, feedbackTarget, bulkTarget)
  const [shellFeedback, setShellFeedback] = useState<ReadonlyMap<string, ShellFeedback>>(() => new Map())
  const reloadAfterWrite = (focusIntent: ConversationFocusIntent | undefined, sent: boolean) => {
    if (focusIntent) feedbackFocus.schedule(focusIntent)
    if (sent) forceFresh.current = true
    setRefresh((count) => count + 1)
  }
  const updateShellFeedback = (key: string, feedback?: ShellFeedback, focusIntent?: ConversationFocusIntent, sent = true) => {
    setShellFeedback((current) => {
      if (!feedback && !current.has(key)) return current
      const next = new Map(current)
      if (feedback) next.set(key, feedback)
      else next.delete(key)
      return next
    })
    if (feedback) reloadAfterWrite(focusIntent, sent)
  }
  const [older, setOlder] = useState<Older>({ state: 'idle' })
  const tool = app.state.tool ?? 'all'
  const navigate = app.navigate
  const setTool = (value: ToolFilter) => navigate({ tool: value === 'all' ? undefined : value })
  const availableTools = pages.at(-1)?.tools
  useEffect(() => {
    if (tool !== 'all' && availableTools && !availableTools.some((source) => source.found && source.tool === tool)) {
      navigate({ tool: undefined }, { replace: true })
    }
  }, [tool, availableTools, navigate])
  const place = app.state.place ?? 'all'
  const setPlace = (place: PlaceFilter) => app.navigate({ place: place === 'all' ? undefined : place })
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set(['archived']))
  // Archived holds most chats and starts closed, so its rows are drawn when it first opens. They then stay, and keep what they show.
  const [archivedDrawn, setArchivedDrawn] = useState(false)
  const query = app.state.q ?? ''
  // The search goes to the server, which searches every conversation, once typing pauses.
  const [searched, setSearched] = useState(query.trim())
  const [displayedQuery, setDisplayedQuery] = useState('')
  const [searching, setSearching] = useState(false)
  const [opened, setOpened] = useState<ReadonlySet<string>>(() => new Set(openedChats))
  const markOpened = (key: string) => {
    openedChats.add(key)
    setOpened(new Set(openedChats))
  }
  const olderRequest = useRef<AbortController | undefined>(undefined)
  const decideFirstPage = useEffectEvent((latest: ConversationsView, refresh: FirstPageRefresh) =>
    planFirstPageRefresh(pages, latest, { ...refresh, draft: renaming?.key, olderPending: olderRequest.current !== undefined }))
  const deferFirstPage = useEffectEvent(() => { deferredRefresh.current = { context, refresh } })
  const sentinel = useRef<HTMLDivElement>(null)
  const olderButton = useRef<HTMLButtonElement>(null)
  const endNote = useRef<HTMLParagraphElement>(null)
  const focusEndNote = useRef(false)
  const needsServer = app.source.kind === 'static'
  const next = pages.at(-1)?.next

  useEffect(() => {
    const timer = window.setTimeout(() => setSearched(query.trim()), SEARCH_PAUSE_MS)
    return () => window.clearTimeout(timer)
  }, [query])

  const refreshBusy = firstPending || bulkPending || older.state === 'loading' || searching || query.trim() !== searched
  const refreshList = () => {
    if (refreshBusy) return
    setFirstPending(true)
    setRefresh((count) => count + 1)
  }
  const refreshWhileWorking = () => {
    if (document.visibilityState !== 'visible' || refreshBusy) return
    timedRefresh.current = { context, refresh: refresh + 1 }
    refreshList()
  }
  useRefreshOnReturn(app.source.kind, refreshList)

  // The first page. A new editor or search changes every row, so it starts over.
  // A kept copy shows until a fresh one with different visible content lands.
  useEffect(() => {
    if (needsServer) return
    const controller = new AbortController()
    setFirstPending(true)
    const focusForRefresh = feedbackFocus.take()
    const timed = timedRefresh.current?.context === context && timedRefresh.current.refresh === refresh
    timedRefresh.current = undefined
    const resetOlder = () => {
      olderRequest.current?.abort()
      olderRequest.current = undefined
      setOlder({ state: 'idle' })
    }
    if (!timed) {
      resetOlder()
      setError(undefined)
    }
    // Only the list without a search is kept for a quick return.
    // A write can change older weeks even when the first page still looks the same.
    const forced = forceFresh.current
    const navigationPage = searched ? undefined : firstPages.get(cacheKey)
    const mounted = mountedCatalog.current
    const cached = mounted && navigationPage === mounted.navigation ? mounted.full : navigationPage
    if (!timed && cached && !forced) setPages((current) => current[0] === cached ? current : [cached])
    if (!timed) setSearching(searched !== '')
    const previous = timed && !forced ? lastFirstPage.current : undefined
    loadConversations(app.source, editor, { query: searched || undefined }, controller.signal, previous).then(
      (loaded) => {
        if (controller.signal.aborted) return
        setFirstPending(false)
        setSearching(false)
        feedbackFocus.complete(focusForRefresh)
        if (loaded === previous) return
        setDisplayedQuery(searched)
        for (const conversation of loaded.data.conversations) {
          if (conversation.live) openedChats.delete(rowKey(conversation))
        }
        setOpened(new Set(openedChats))
        const decision = decideFirstPage(loaded.data, { timed, forced, cached })
        if (decision.kind === 'deferred') { deferFirstPage(); return }
        lastFirstPage.current = loaded
        if (decision.kind === 'unchanged') return
        if (forced) forceFresh.current = false
        deferredRefresh.current = undefined
        const [page] = decision.pages
        if (!searched) {
          const navigation = page.openCodeCatalog ? { ...page, openCodeCatalog: undefined } : page
          mountedCatalog.current = page.openCodeCatalog ? { navigation, full: page } : undefined
          firstPages.set(cacheKey, navigation)
        }
        if (decision.kind === 'reset') resetOlder()
        setPages(decision.kind === 'keep-weeks' ? decision.withOlderWeeks : decision.pages)
      },
      (failure: Error) => {
        if (controller.signal.aborted || failure.name === 'AbortError') return
        setFirstPending(false)
        setSearching(false)
        feedbackFocus.complete(focusForRefresh)
        if (!timed) setError(failure)
      },
    )
    return () => { controller.abort(); feedbackFocus.abandon(focusForRefresh) }
  }, [needsServer, app.source, editor, cacheKey, searched, refresh])

  useEffect(() => () => olderRequest.current?.abort(), [])

  // One week at a time: while a request runs, every other ask is ignored.
  const loadOlder = (before: string) => {
    if (olderRequest.current) return
    const controller = new AbortController()
    olderRequest.current = controller
    setOlder({ state: 'loading', before })
    loadConversations(app.source, editor, { query: searched || undefined, before }, controller.signal).then(
      (loaded) => {
        if (controller.signal.aborted) return
        olderRequest.current = undefined
        focusEndNote.current = document.activeElement === olderButton.current && loaded.data.next === undefined
        setPages((current) => [...current, loaded.data])
        setOlder({ state: 'idle' })
      },
      (failure: Error) => {
        if (controller.signal.aborted || failure.name === 'AbortError') return
        olderRequest.current = undefined
        setOlder({ state: 'failed', before, error: failure })
      },
    )
  }

  // The button that loaded the last week goes away with it, so focus moves to the note that replaces it.
  useEffect(() => {
    if (!focusEndNote.current) return
    focusEndNote.current = false
    endNote.current?.focus()
  }, [pages])

  // Scrolling near the end loads the week before. The observer reads the
  // latest state through this ref; a failed week waits for Try again.
  const nearEnd = useRef(() => {})
  nearEnd.current = () => {
    if (next && older.state === 'idle') loadOlder(next)
  }
  const loaded = pages.length > 0
  useEffect(() => {
    const element = sentinel.current
    if (!element || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) nearEnd.current()
    }, { rootMargin: LOAD_AHEAD })
    observer.observe(element)
    return () => observer.disconnect()
  }, [loaded])

  const bulkMark = async (shown: Conversation[], as: 'seen' | 'completed') => {
    if (bulkPending || searching || query.trim() !== searched || query.trim() !== displayedQuery) return
    const focusIntent = feedbackFocus.start('bulk')
    if (app.source.kind !== 'api') { setBulkFeedback(NEEDS_SERVER_MESSAGE); feedbackFocus.complete(focusIntent); return }
    const selected = shown.filter(as === 'seen' ? canRead : canComplete)
    const depth = pages.length
    const startedIn = latestContext.current
    let saved = 0
    let skipped = 0
    let failure = ''
    let sent = false
    setBulkPending(true)
    setBulkFeedback('')
    try {
      for (const original of selected) {
        if (latestContext.current !== startedIn) { failure = 'The search or place changed. Remaining conversations were not changed.'; break }
        const current = await findConversation(app.source, editor, depth, original, searched || undefined)
        if (latestContext.current !== startedIn) { failure = 'The search or place changed. Remaining conversations were not changed.'; break }
        if (!current || filterConversations([current], '', tool, place).length === 0 || !unchangedForMark(original, current, as)) { skipped++; continue }
        try {
          sent = true
          await markConversation({ tool: original.tool, id: original.id, as })
          saved++
        } catch (error) {
          const message = error instanceof Error ? error.message : 'Could not change the conversation.'
          setShellFeedback((current) => new Map(current).set(rowKey(original), { failed: true, message }))
          failure = `${original.title || 'Untitled conversation'}: ${message}`
          break
        }
      }
    } catch (error) {
      failure = error instanceof Error ? error.message : 'Could not change the conversation.'
    } finally {
      setBulkPending(false)
      setBulkFeedback(`${saved} ${saved === 1 ? 'conversation' : 'conversations'} ${as === 'seen' ? 'marked as read' : 'marked complete'}.${skipped ? ` ${skipped} changed and skipped.` : ''}${failure ? ` ${failure}` : ''}`)
      reloadAfterWrite(focusIntent, sent)
    }
  }

  const rows = mergePages(pages)
  const now = new Date()
  // The server searched every week; place and tool narrow the loaded rows.
  const matching = filterConversations(rows, '', tool, place)
  useConversationTimers(app.source.kind, pages[0], matching, now, firstPending, refreshWhileWorking)

  if (needsServer) {
    return (
      <>
        <PageHeader title={TITLE} verdict={NEEDS_SERVER}>
          <p className="page-facts">A static snapshot has no chats to list.</p>
        </PageHeader>
      </>
    )
  }
  const setQuery = (value: string) => app.navigate({ q: value || undefined }, { replace: true })
  if (!loaded && error) {
    return (
      <>
        <PageHeader title={TITLE} subtitle={INTRO} />
        <ErrorPanel error={error} title="Could not load conversations" onRetry={() => setRefresh((count) => count + 1)} />
      </>
    )
  }

  // Until the first page arrives, placeholders hold the places of the
  // verdict, facts, chips and rows. The heading and search box are the
  // same elements before and after, so focus and typing carry over.
  const names = new Map(rows.map((row) => [rowKey(row), row.title]))
  const groups = groupConversations(matching, now, renaming)
  const matches = pages[0]?.matches
  const cpuLoad = query.trim() === '' ? conversationCPULoad(pages[0]) : undefined
  const tokensToday = query.trim() === '' ? conversationTokensTotal(pages[0]) : undefined
  const planLimit = query.trim() === '' ? conversationPlanLimit(pages[0], now) : undefined
  const filtered = tool !== 'all' || place !== 'all'
  const queryMatchesPage = query.trim() === displayedQuery
  const searchFailed = error !== undefined && searched === query.trim()
  const pendingSearch = !searchFailed && (searching || !queryMatchesPage)
  const bulkReady = queryMatchesPage && query.trim() === searched && !searching
  const catalog = tool === 'all' && place !== 'cloud' ? pages[0]?.openCodeCatalog : undefined
  const catalogCount = catalog?.sessions.length ?? 0
  const loadedCount = rows.length + (pages[0]?.openCodeCatalog?.sessions.length ?? 0)
  const status = searchFailed && !queryMatchesPage ? 'Search could not finish.' : conversationSearchStatus(pendingSearch, matches === undefined ? undefined : matches + catalogCount, matching.length + catalogCount, loadedCount, filtered)
  const emptyMessage = next && (filtered || matches !== 0) ? 'No matches in the loaded weeks. Load the week before to check older conversations.' : 'No conversation matches.'
  const noMatches = catalogCount === 0 && loaded && queryMatchesPage && !pendingSearch && groups.length === 0
  const emptyList = noMatches && !filtered && !query.trim()
  const notes = missingToolNotes(pages.at(-1)?.tools ?? [])
  const missingSources = notes.length > 0 && <ul className="conversation-source-notes">{notes.map((note) => <li key={note}>{note}</li>)}</ul>
  const showEndNote = cloudNote || (!next && groups.length > 0)
  const emptyFocus = showEndNote ? undefined : endNote
  const canOpen = app.source.kind === 'api'
  const loading = older.state === 'loading'
  const noticeGroup = actionNotice && groups.find((group) => group.conversations.some((row) => rowKey(row) === actionNotice.key))
  const noticeOutside = actionNotice && (!noticeGroup || collapsed.has(noticeGroup.id))

  const verdict = loaded ? conversationsVerdict(rows, now, next !== undefined, pages[0]?.needsYou) : <span aria-hidden="true">{skeletonBar('conversations-skeleton-verdict')}</span>
  return (
    <>
      <PageHeader title={TITLE} verdict={emptyList || (rows.length === 0 && catalogCount > 0) ? undefined : verdict}>
        <p className="page-facts">
          {loaded ? <>
            <span className="page-fact">{plural(loadedCount, 'conversation')} loaded{next ? ' so far' : ''}</span>
            <span className="page-fact">{INTRO}</span>
          </> : skeletonBar('conversations-skeleton-facts')}
          {canOpen && <button type="button" className="button" aria-disabled={refreshBusy || undefined} aria-busy={firstPending || undefined} onClick={refreshList}>Refresh</button>}
        </p>
      </PageHeader>
      {error && <ErrorPanel error={error} title="Could not load conversations" onRetry={() => setRefresh((count) => count + 1)} />}
      <Search
        query={query}
        onQuery={setQuery}
        status={loaded ? status : ''}
        place={place}
        onPlace={setPlace}
        tools={loaded
          ? <ToolFilterButtons sources={pages.at(-1)!.tools} tool={tool} onChoose={setTool} />
          : <ToolFilterSkeleton />}
      />
      {!emptyList && missingSources}
      {noticeOutside && <p ref={feedbackTarget} tabIndex={-1} role="status" className="conversation-action-feedback">{actionNotice.message}</p>}
      {bulkFeedback && <p ref={bulkTarget} tabIndex={-1} role="status" className="conversation-action-feedback">{bulkFeedback}</p>}
      {!loaded && <ListSkeleton />}
      {emptyList && <div className="empty-state">
        <p className="empty-state-title" ref={emptyFocus} tabIndex={-1}>{next ? 'No conversations in the loaded weeks.' : 'No conversations yet.'}</p>
        <p className="empty-state-text">{next ? 'Load the week before to check older conversations.' : 'Start a chat in your coding tool, then return here.'}</p>
        {missingSources}
      </div>}
      {noMatches && !emptyList && <p className="muted empty-matches" ref={emptyFocus} tabIndex={-1}>{emptyMessage}</p>}
      {groups.map((group) => {
        const headingId = `conversations-${group.id}`
        return (
          <section className="block conversation-group" aria-labelledby={headingId} key={group.id}>
            {((group.id === 'needs-you' && !collapsed.has(group.id)) || group.id === 'active') && <div className="conversation-group-actions"><button type="button" className="button" title={group.id === 'needs-you' ? MARK_ALL_READ_TOOLTIP : MARK_ALL_COMPLETE_TOOLTIP} disabled={bulkPending || !bulkReady || !group.conversations.some(group.id === 'needs-you' ? canRead : canComplete)} onClick={() => bulkMark(group.conversations, group.id === 'needs-you' ? 'seen' : 'completed')}>{group.id === 'needs-you' ? 'Mark all as read' : 'Mark all complete'}</button></div>}
            <details open={!collapsed.has(group.id)} onToggle={(event) => {
              const closed = !event.currentTarget.open
              if (!closed && group.id === 'archived') setArchivedDrawn(true)
              setCollapsed((current) => {
                if (current.has(group.id) === closed) return current
                const next = new Set(current)
                if (closed) next.add(group.id)
                else next.delete(group.id)
                return next
              })
            }}>
              <summary className="conversation-group-heading" onClick={group.id === 'archived' ? () => setArchivedDrawn(true) : undefined}><h2 id={headingId}>{group.label} <span className="muted kind-count">{group.conversations.length}</span></h2></summary>
              <ul className="conversation-list">
              {(group.id !== 'archived' || archivedDrawn) && group.conversations.map((conversation) => {
                const key = rowKey(conversation)
                const onRename = (open: boolean) => {
                  if (open) setRename({ key, group: group.id, context })
                  else setRename((current) => current === renaming ? undefined : current)
                }
                return <ConversationRow key={key} conversation={conversation} renaming={renaming?.key === key} onRename={onRename} inPinnedGroup={group.id === 'pinned'} reason={needsYouReason(conversation, now, (ref) => names.get(rowKey(ref)))} under={group.under.get(key)} now={now} cpuCores={pages[0]?.cpuCores} editor={editor} canOpen={canOpen} opened={opened.has(key)} onOpened={() => markOpened(key)} onMutationStart={() => feedbackFocus.start('row')} feedbackRef={!noticeOutside && actionNotice?.key === key ? feedbackTarget : undefined} onMutation={(feedback, focusIntent, sent = true) => { setActionNotice({ ...feedback, key: key }); updateShellFeedback(key, feedback, focusIntent, sent) }} shellFeedback={shellFeedback.get(key)} onShellFeedback={(feedback) => updateShellFeedback(key, feedback)} />
              })}
              </ul>
            </details>
          </section>
        )
      })}
      {catalog && <OpenCodeCatalog catalog={catalog} />}
      {loaded && <div className="conversations-more">
        <div ref={sentinel} className="conversations-sentinel" aria-hidden="true" />
        {older.state === 'failed' && <Notice tone="error" title="Could not load the week before." details={older.error.message} />}
        {next && (
          <button
            ref={olderButton}
            type="button"
            className="button"
            aria-disabled={loading || undefined}
            aria-busy={loading || undefined}
            onClick={() => loadOlder(older.state === 'failed' ? older.before : next)}
          >
            {loading ? 'Loading the week before…' : older.state === 'failed' ? 'Try again' : 'Load the week before'}
          </button>
        )}
        {showEndNote && (
          <p ref={endNote} className="muted conversations-end" tabIndex={-1}>{cloudNote || "That's every conversation."}</p>
        )}
        {(cpuLoad || tokensToday || planLimit) && <div className="conversations-usage">
          {cpuLoad && <p className="conversations-end conversation-cpu-total" title={conversationCPULoadTooltip(pages[0])}>{cpuLoad}</p>}
          {tokensToday && <p className="conversations-end conversation-tokens-total" title={conversationTokensTotalTooltip(pages[0])}>{tokensToday}<span className="sr-only">. {conversationTokensTotalTooltip(pages[0])}</span></p>}
          {planLimit && <p className="conversations-end conversation-plan-limit" title={conversationPlanLimitTooltip(pages[0], now)}>{planLimit}<span className="sr-only">. {conversationPlanLimitTooltip(pages[0], now)}</span></p>}
        </div>}
      </div>}
    </>
  )
}

function OpenCodeCatalog({ catalog }: { catalog: NonNullable<ConversationsView['openCodeCatalog']> }) {
  const count = catalog.sessions.length
  return (
    <section className="block conversation-group" aria-labelledby="opencode-catalog-title">
      <h2 id="opencode-catalog-title">Saved OpenCode sessions <span className="muted kind-count">{count}</span></h2>
      <p className="muted">OpenCode lists up to 100 sessions from its current project.</p>
      {catalog.note ? <p>{catalog.note}</p> : count === 0 ? <p>No matching OpenCode sessions.</p> :
        <ul className="conversation-list">{catalog.sessions.map((session) => <li key={session.sessionId}>
          <strong>{session.title || session.sessionId}</strong>
          <div className="muted">{session.cwd}{session.title && <> · <code>{session.sessionId}</code></>}
            {session.updatedAt && <> · <time dateTime={session.updatedAt}>{formatTime(session.updatedAt)}</time></>}
          </div>
        </li>)}</ul>}
    </section>
  )
}

function useRefreshOnReturn(sourceKind: DataSource['kind'], refresh: () => void) {
  const refreshOnReturn = useEffectEvent(() => {
    if (document.visibilityState === 'visible') refresh()
  })
  useEffect(() => {
    if (sourceKind !== 'api') return
    document.addEventListener('visibilitychange', refreshOnReturn)
    window.addEventListener('focus', refreshOnReturn)
    return () => {
      document.removeEventListener('visibilitychange', refreshOnReturn)
      window.removeEventListener('focus', refreshOnReturn)
    }
  }, [sourceKind])
}

function useConversationTimers(
  sourceKind: DataSource['kind'], first: ConversationsView | undefined, matching: Conversation[],
  now: Date, firstPending: boolean, refresh: () => void,
) {
  const refreshWhileWorking = useEffectEvent(refresh)
  const nextMinute = nextWorkingMinute(matching, now)
  const [, setClockTick] = useState(0)
  useEffect(() => {
    if (nextMinute === undefined) return
    const timer = window.setTimeout(() => setClockTick((tick) => tick + 1), Math.max(0, nextMinute - Date.now()))
    return () => window.clearTimeout(timer)
  }, [nextMinute])
  const liveLocal = matching.some(({ live, tool, app }) => live &&
    (tool === 'claude' || tool === 'codex') && app !== 'cloud' && app !== 'chat' && app !== 'cowork')
  const refreshWorking = sourceKind === 'api' && (nextMinute !== undefined || liveLocal)
  const cpuRefreshSeconds = sourceKind === 'api' ? first?.cpuRefreshSeconds : undefined
  const refreshInterval = cpuRefreshSeconds ? cpuRefreshSeconds * 1000 : refreshWorking ? WORKING_REFRESH_MS : undefined
  const retryPending = cpuRefreshSeconds === 30 && firstPending
  useEffect(() => {
    if (refreshInterval === undefined || retryPending) return
    const timer = window.setInterval(refreshWhileWorking, refreshInterval)
    return () => window.clearInterval(timer)
  }, [refreshInterval, retryPending])
  const catalogLoading = sourceKind === 'api' && first?.openCodeCatalog?.loading === true
  useEffect(() => {
    if (!catalogLoading) return
    const timer = window.setInterval(refreshWhileWorking, CATALOG_RETRY_MS)
    return () => window.clearInterval(timer)
  }, [catalogLoading])
}

// The first load ever shows placeholder bars, each one line of the text
// that replaces it, so nothing moves when the list arrives.
function skeletonBar(className = '') {
  return <span className={`skeleton skeleton-line ${className}`.trim()} />
}

const skeletonAvatar = <span className="skeleton conversations-skeleton-avatar" />

function ToolFilterSkeleton() {
  return (
    <div className="segmented conversation-tools" aria-hidden="true">
      {Array.from({ length: SKELETON_TOOLS }, (_, index) => <span key={index} className="conversations-skeleton-tool">{skeletonBar()}</span>)}
    </div>
  )
}

function ListSkeleton() {
  return (
    <section className="block conversation-group conversations-skeleton" aria-busy="true" aria-label="Loading conversations">
      <p className="sr-only">Loading conversations…</p>
      <h2 aria-hidden="true">{skeletonBar('conversations-skeleton-heading')}</h2>
      <ul className="conversation-list" aria-hidden="true">
        {Array.from({ length: SKELETON_ROWS }, (_, index) => (
          <li key={index} className="conversation">
            {skeletonAvatar}
            <div className="conversation-body">
              <p className="conversation-title">{skeletonBar('conversations-skeleton-title')}</p>
              <p className="conversation-meta">{skeletonBar('conversations-skeleton-meta')}</p>
              <p className="conversation-prompt">{skeletonBar()}</p>
            </div>
            <span className="button conversations-skeleton-button">{skeletonBar()}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function ToolFilterButtons({ sources, tool, onChoose }: { sources: ConversationSource[]; tool: ToolFilter; onChoose: (tool: ToolFilter) => void }) {
  const choices = toolChoices(sources)
  if (choices.length === 0) return null
  return (
    <div className="segmented conversation-tools" role="group" aria-label="Filter by tool">
      {choices.map((choice) => (
        <button key={choice.tool} type="button" data-tool={choice.tool} aria-pressed={tool === choice.tool} title={choice.description} onClick={() => onChoose(toggleTool(tool, choice.tool))}>
          {choice.label}
        </button>
      ))}
    </div>
  )
}

function Search({ query, onQuery, status, tools, place, onPlace }: { query: string; onQuery: (value: string) => void; status: string; tools: ReactNode; place: PlaceFilter; onPlace: (place: PlaceFilter) => void }) {
  const searchId = useId()
  const input = useRef<HTMLInputElement>(null)
  return (
    <div className="section-search conversations-search" role="search" aria-label="Search conversations">
      <label htmlFor={searchId} className="sr-only">Search conversations</label>
      <div className="section-search-input">
        <Icon name="search" />
        <input ref={input} id={searchId} type="search" value={query} onChange={(event) => onQuery(event.target.value)} placeholder="Search every conversation" title={SEARCH_NOTE} aria-describedby={`${searchId}-status ${searchId}-note`} />
        {query && <button type="button" className="conversation-clear" aria-label="Clear search" title="Clear search" onClick={() => {
          onQuery('')
          input.current?.focus()
        }}><Icon name="close" /></button>}
      </div>
      <div className="conversation-filters">
        <div className="segmented conversation-places" role="group" aria-label="Filter by place">
          {CONVERSATION_PLACES.map((choice) => <button key={choice.id} type="button" aria-pressed={place === choice.id} title={choice.title} onClick={() => onPlace(choice.id)}>{choice.label}</button>)}
        </div>
        {tools}
      </div>
      <p id={`${searchId}-status`} className="section-search-status" role="status">{status}</p>
      <p id={`${searchId}-note`} className="sr-only">{SEARCH_NOTE}</p>
    </div>
  )
}

interface OpenStatus {
  tone: 'opened' | 'not-opened' | 'failed'
  message: string
  /** A command to resume it by hand that the row does not already offer. */
  command?: string
  /** What the command resumes: the row, or a Codex subagent that opens on its own. */
  subject: string
}

function openStatus(outcome: ConversationOpenOutcome, route: ConversationRoute, subject: string): OpenStatus {
  if (outcome.kind === 'failed') return { tone: 'failed', message: outcome.message, subject }
  const { reply } = outcome
  return { tone: reply.opened ? 'opened' : 'not-opened', message: reply.message, command: replyCommand(reply, route), subject }
}

interface ShellFeedback {
  message: string
  failed: boolean
}

function ConversationRow({ conversation, renaming, onRename, inPinnedGroup, reason, under, now, cpuCores, editor, canOpen, opened, onOpened, shellFeedback, onShellFeedback, onMutation, onMutationStart, feedbackRef }: { conversation: Conversation; renaming: boolean; onRename: (open: boolean) => void; inPinnedGroup: boolean; reason?: string; under?: Conversation; now: Date; cpuCores?: number; editor: string; canOpen: boolean; opened: boolean; onOpened: () => void; shellFeedback?: ShellFeedback; onShellFeedback: (feedback?: ShellFeedback) => void; onMutation: (feedback: ShellFeedback, focusIntent?: ConversationFocusIntent, sent?: boolean) => void; onMutationStart: () => ConversationFocusIntent; feedbackRef?: RefObject<HTMLParagraphElement | null> }) {
  const [pending, setPending] = useState(false)
  const [status, setStatus] = useState<OpenStatus>()
  const [shellSelection, setShellSelection] = useState<StuckShell>()
  const [deleting, setDeleting] = useState(false)
  const mutationBusy = useRef(false)
  const refocusMore = useRef(false)
  const openButton = useRef<HTMLButtonElement>(null)
  const actions = useRef<HTMLDivElement>(null)
  const title = chatText(conversation.title || 'Untitled')
  const withheld = conversation.withheld ?? []
  const prompt = withheld.includes('prompt') ? undefined : shownPrompt(title, conversation.prompt)
  const route = conversation.open
  const command = opened || pending ? undefined : rowCommand(route)
  const shells = conversation.stuckShells ?? []
  const chooseShell = (shell: StuckShell) => {
    setStatus(undefined)
    onShellFeedback()
    setShellSelection(shell)
  }

  const open = async (request: ConversationOpenRequest = { tool: conversation.tool, id: conversation.id, editor }, ownRow = true, subject = title.text) => {
    if (pending) return
    if (!canOpen) {
      onShellFeedback()
      setStatus({ tone: 'not-opened', message: MOCK_OPEN_MESSAGE, subject })
      return
    }
    setPending(true)
    setStatus(undefined)
    onShellFeedback()
    const outcome = await openConversation(request)
    setStatus(openStatus(outcome, route, subject))
    setPending(false)
    if (ownRow && outcome.kind === 'reply' && outcome.reply.opened && !outcome.reply.guessed) {
      // The command it hides may hold the focus.
      if (actions.current?.contains(document.activeElement) && document.activeElement !== openButton.current) openButton.current?.focus()
      onOpened()
    }
  }

  const focusMore = () => actions.current?.querySelector<HTMLButtonElement>('.row-menu-button')?.focus()
  const change = async (as: ConversationMarkRequest['as']) => {
    if (mutationBusy.current) return
    const focusIntent = onMutationStart()
    if (!canOpen) { onMutation({ failed: true, message: NEEDS_SERVER_MESSAGE }, focusIntent, false); return }
    mutationBusy.current = true
    try {
      await markConversation({ tool: conversation.tool, id: conversation.id, as })
      onMutation({ failed: false, message: MARKED[as] }, focusIntent)
    } catch (error) { onMutation({ failed: true, message: error instanceof Error ? error.message : 'Could not change the conversation.' }, focusIntent) }
    finally { mutationBusy.current = false }
  }
  const copy = async (text: string, what: string) => {
    onShellFeedback()
    const ok = await copyText(text)
    setStatus({ tone: ok ? 'opened' : 'failed', message: ok ? `${what} copied.` : 'Copy failed.', subject: title.text })
  }
  const startRename = () => {
    if (!canOpen) { onMutation({ failed: true, message: NEEDS_SERVER_MESSAGE }, onMutationStart(), false); return }
    onRename(true)
  }
  const saveRename = async (name: string): Promise<string | undefined> => {
    const origin = document.activeElement
    try {
      await renameConversation({ tool: conversation.tool, id: conversation.id, title: name })
    } catch (error) {
      return error instanceof Error ? error.message : 'Could not rename the conversation.'
    }
    const focusIntent = document.activeElement === origin ? onMutationStart() : undefined
    onRename(false)
    onMutation({ failed: false, message: 'Renamed.' }, focusIntent)
    return undefined
  }
  const startDelete = () => {
    if (!canOpen) { onMutation({ failed: true, message: NEEDS_SERVER_MESSAGE }, onMutationStart(), false); return }
    const refusal = deleteReason(conversation)
    if (refusal) { onMutation({ failed: true, message: refusal }, onMutationStart(), false); return }
    setDeleting(true)
  }
  useEffect(() => {
    if (!deleting) return
    const refusal = deleteReason(conversation)
    if (!refusal) return
    setDeleting(false)
    onShellFeedback()
    setStatus({ tone: 'failed', message: refusal, subject: title.text })
    refocusMore.current = true
  }, [deleting, conversation])
  useEffect(() => {
    if (deleting || !refocusMore.current) return
    refocusMore.current = false
    focusMore()
  }, [deleting])
  const localResume = command
  const resume = cloudResumeOf(conversation) ?? localResume
  const run: Record<ConversationMenuItem, () => void> = {
    read: () => { void change('seen') },
    rename: startRename,
    pin: () => { void change('pinned') },
    unpin: () => { void change('unpinned') },
    complete: () => { void change('completed') },
    reopen: () => { void change('open') },
    hide: () => { void change('hidden') },
    web: () => { if (conversation.cloud) void open({ tool: conversation.tool, id: conversation.cloud.id, editor }, false) },
    'copy-session-id': () => { void copy(conversation.id, 'Session ID') },
    'copy-resume': () => { if (resume) void copy(resume, 'Resume command') },
    delete: startDelete,
    'stop-shell': () => {},
  }
  const menu: ConversationMenuAction[] = conversationMenuOf(conversation, { localResume, server: canOpen }).flatMap((item): ConversationMenuAction[] => {
    if (item === 'stop-shell') return shells.map((shell) => ({ id: shellKey(shell), label: shells.length === 1 ? MENU_LABELS[item] : `Stop shell (PID ${shell.pid})…`, description: MENU_TOOLTIPS[item], danger: true, run: () => chooseShell(shell) }))
    const description = item === 'copy-resume' ? (cloudResumeOf(conversation) ? CLOUD_RESUME_TOOLTIP : `Copies the command that resumes ${title.text}`) : MENU_TOOLTIPS[item]
    return [{ id: item, label: MENU_LABELS[item], description, danger: DANGER_ITEMS.has(item), run: run[item] }]
  })

  const statusTone = shellFeedback ? (shellFeedback.failed ? 'failed' : 'opened') : status?.tone

  const place = conversationPlaceLabel(conversation)
  const toolLabel = conversationToolLabel(conversation)
  const ran = runsOnOf(conversation)
  const configDir = configDirTag(conversation)
  const time = conversationTime(conversation, now)
  const cpu = conversationCPU(conversation, cpuCores)
  const tokens = conversationTokens(conversation)
  const activityBadge = conversation.live && !conversation.state && !reason ? liveBadge(conversation, now) : undefined
  const originalGroup = inPinnedGroup && !reason ? conversationGroupOf(conversation) : undefined
  const showState = originalGroup !== undefined || (conversation.state === 'active' && conversation.unread)
  const badge = activityBadge ?? (showState ? stateBadge(conversation.state, conversation.unread, originalGroup) : undefined)
  return (
    <li className={`conversation row-hover${conversation.live ? ' is-live' : ''}${under ? ' is-nested' : ''}`} data-tool={conversation.tool}>
      <span aria-hidden="true"><ToolAvatar target={conversation.tool} /></span>
      <div className="conversation-body">
        <h3 className="conversation-title">{title.shell ? <code>{title.text}</code> : title.text}</h3>
        {renaming && <RenameField shown={conversation.title} subject={title.text} onSave={saveRename} onClose={(refocus) => { onRename(false); if (refocus) focusMore() }} />}
        {reason && <p className="conversation-reason">{reason}</p>}
        {under && <p className="sr-only">Started from {chatText(under.title || 'Untitled').text}</p>}
        {withheld.includes('title') && <Withheld label={withheldLabel('title')} />}
        {withheld.includes('reply')
          ? <Withheld label={withheldLabel('reply')} />
          : conversation.reply && <ConversationExcerpt kind="reply" text={conversation.reply} />}
        <p className="conversation-meta">
          {badge && <Badge tone={badge.tone} className={activityBadge ? 'conversation-live' : 'conversation-state'} title={badge.description}>
            <span aria-hidden="true">{badge.label}</span>
            <span className="sr-only">{badge.description}</span>
          </Badge>}
          <span className="conversation-tool" title={`${toolLabel}, ${appLabel(conversation.app)}`}>{toolLabel}<span className="sr-only">, {appLabel(conversation.app)}</span></span>
          {ran && <span className="conversation-model" title={ran.full}><span aria-hidden="true">{ran.short && <span className="conversation-model-label">{ran.short}</span>}{ran.short && ran.effort && ' · '}{ran.effort}</span><span className="sr-only">{ran.full}</span></span>}
          {place && <span className="conversation-place">{place}</span>}
          {conversation.folder && <span className="conversation-folder" title={conversation.folder}>{baseName(conversation.folder)}</span>}
          {conversation.branch && <span className="conversation-branch">{conversation.branch}</span>}
          {configDir && <span className="conversation-config-dir" title={configDir.title}>{configDir.text}</span>}
          <time dateTime={time.dateTime} title={formatTime(time.dateTime)}>{time.label}</time>
          {cpu && <span className="conversation-cpu" title={conversationCPUTooltip(conversation, cpuCores)}>{cpu}</span>}
          {tokens && <span className="conversation-tokens" title={conversationTokensTooltip(conversation)}>{tokens}<span className="sr-only">. {conversationTokensTooltip(conversation)}</span></span>}
        </p>
        {withheld.includes('prompt')
          ? <Withheld label={withheldLabel('prompt')} />
          : prompt && <ConversationExcerpt kind="prompt" text={prompt.text} shell={prompt.shell} />}
        {shells.map((shell) => (
          <p className="conversation-shell-warning" key={shellKey(shell)}>
            {shellWarning(shell, now)}. <ShellCommand command={shell.command} />
            {shells.length > 1 && <> (PID {shell.pid})</>}
          </p>
        ))}
      </div>
      <div className="conversation-actions" ref={actions}>
        <button ref={openButton} type="button" className={`button conversation-open${conversation.live ? ' button-primary' : ''}`} aria-disabled={pending || undefined} aria-label={`${route.label}: ${title.text}`} onClick={() => open()}>
          {route.label}
        </button>
        <ConversationMenu title={title.text} actions={menu} />
      </div>
      <Helpers conversation={conversation} now={now} pending={pending} onOpen={(helper) => {
        const request = helperOpenRequest(conversation, helper, editor)
        const ownRow = request.id === conversation.id
        // A Codex subagent opens its own thread, which is not this row.
        open(request, ownRow, ownRow ? title.text : helperTitle(helper))
      }} />
      <div className="conversation-result">
        <p ref={feedbackRef} tabIndex={-1} className={`conversation-status${statusTone ? ` is-${statusTone}` : ''}`} role="status">{pending ? 'Opening…' : shellFeedback?.message ?? status?.message ?? ''}</p>
        {status?.command && <CopyButton text={status.command} label="Copy command" ariaLabel={`Copy command for ${status.subject}`} />}
      </div>
      {deleting && <ConversationDeleteDialog row={conversation} onClose={(confirmed) => { setDeleting(false); if (!confirmed) focusMore() }} onConfirm={async () => {
        const focusIntent = onMutationStart()
        try {
          const reply = await deleteConversation({ tool: conversation.tool, id: conversation.id })
          onMutation({ failed: false, message: deletedOf(reply) }, focusIntent)
        } catch (error) { onMutation({ failed: true, message: error instanceof Error ? error.message : 'Could not delete the conversation.' }, focusIntent) }
      }} />}
      {shellSelection && (
        <StopShellDialog
          conversation={conversation}
          shell={canOpen ? selectedStuckShell(shells, shellSelection) : undefined}
          now={now}
          onClose={() => setShellSelection(undefined)}
          onResult={(feedback) => {
            // Unmount with the same render that shows the result: the
            // dialog's close event comes a task later, and until then the
            // closed dialog still holds the shell command.
            setShellSelection(undefined)
            onShellFeedback(feedback)
            openButton.current?.focus()
          }}
        />
      )}
    </li>
  )
}

const MARKED: Readonly<Record<ConversationMarkRequest['as'], string>> = {
  seen: 'Marked as read.',
  completed: 'Marked complete.',
  pinned: 'Pinned.',
  unpinned: 'Unpinned.',
  open: 'Completion undone.',
  hidden: 'Hidden from agnostic-ai. The transcript stays.',
}

function RenameField({ shown, subject, onSave, onClose }: { shown: string; subject: string; onSave(name: string): Promise<string | undefined>; onClose(refocus: boolean): void }) {
  const [draft, setDraft] = useState(shown)
  const [problem, setProblem] = useState<string>()
  const [saving, setSaving] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const problemId = useId()
  useEffect(() => {
    input.current?.focus()
    input.current?.select()
  }, [])
  const save = async () => {
    if (saving) return
    const decision = renameOf(draft, shown)
    if ('keep' in decision) { onClose(true); return }
    if ('empty' in decision) { setProblem(BLANK_NAME_MESSAGE); return }
    setSaving(true)
    const refusal = await onSave(decision.title)
    setSaving(false)
    if (refusal) { setProblem(refusal); input.current?.focus() }
  }
  return (
    <div className="conversation-rename">
      <input ref={input} className="conversation-rename-input" aria-label={`New name for ${subject}`} aria-describedby={problem ? problemId : undefined} aria-invalid={problem ? true : undefined} value={draft} readOnly={saving} onChange={(event) => { setDraft(event.target.value); setProblem(undefined) }} onBlur={(event) => { if (document.hasFocus() && !saving && !problem && !event.currentTarget.parentElement?.contains(event.relatedTarget)) onClose(false) }} onKeyDown={(event) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return
        if (event.key === 'Enter') { event.preventDefault(); void save() }
        if (event.key === 'Escape' && !saving) { event.preventDefault(); event.stopPropagation(); onClose(true) }
      }} />
      {problem && <p id={problemId} className="conversation-rename-problem" role="alert">{problem}</p>}
    </div>
  )
}

function shellKey(shell: ConversationProcessRef): string {
  return `${shell.pid}:${shell.procStart}`
}

function ShellCommand({ command }: { command: string }) {
  return command ? <code title={command}>{command}</code> : <span>Command hidden</span>
}

function StopShellDialog({ conversation, shell, now, onClose, onResult }: { conversation: Conversation; shell?: StuckShell; now: Date; onClose: () => void; onResult: (feedback: ShellFeedback) => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const title = useId()
  const summary = useId()
  const [stopping, setStopping] = useState(false)

  useEffect(() => {
    dialog.current?.showModal()
    cancel.current?.focus()
  }, [])

  const stop = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!shell || stopping) return
    setStopping(true)
    let message: string
    let failed = false
    try {
      const { stillRunning } = await stopConversationShell({ tool: conversation.tool, id: conversation.id, pid: shell.pid, procStart: shell.procStart })
      message = stillRunning?.length
        ? `Stop signal sent. Processes still running (PID${stillRunning.length === 1 ? '' : 's'} ${stillRunning.map(({ pid }) => pid).join(', ')}).`
        : 'Shell stopped.'
    } catch (error) {
      failed = true
      message = error instanceof Error ? error.message : 'Could not stop the shell.'
    }
    dialog.current?.close()
    onResult({ message, failed })
  }

  return (
    <dialog ref={dialog} className="support-dialog conversation-shell-dialog" aria-labelledby={title} aria-describedby={summary} onClose={onClose} onCancel={(event) => { if (stopping) event.preventDefault() }}>
      <form className="support-dialog-body" onSubmit={stop}>
        <div className="support-dialog-head"><h2 id={title}>Stop this shell?</h2></div>
        <div id={summary}>
          {shell ? <>
            <p>{shellWarning(shell, now)}. <ShellCommand command={shell.command} /></p>
            <p>Send a stop signal to {plural(shell.processCount, 'process', 'processes')} in this group.</p>
          </> : <p>The shell details changed. Close this dialog to choose again.</p>}
        </div>
        <div className="conversation-shell-dialog-actions">
          <button ref={cancel} type="button" className="button" disabled={stopping} onClick={() => dialog.current?.close()}>Cancel</button>
          <button type="submit" className="button button-primary" disabled={!shell || stopping}>{stopping ? 'Stopping…' : 'Stop shell'}</button>
        </div>
      </form>
    </dialog>
  )
}

// Subagents that work, or wait on their own background work, sit under their chat, newest first. Showing the rest
// moves the focus to the first one it shows, as its button goes away.
function Helpers({ conversation, now, pending, onOpen }: { conversation: Conversation; now: Date; pending: boolean; onOpen: (helper: ConversationHelper) => void }) {
  const [showAll, setShowAll] = useState(false)
  const firstShown = useRef<HTMLButtonElement>(null)
  const focusShown = useRef(false)
  const { rows, more } = helperRows(conversation, showAll)
  useEffect(() => {
    if (!focusShown.current) return
    focusShown.current = false
    firstShown.current?.focus()
  }, [showAll])
  if (rows.length === 0) return null
  return (
    <div className="conversation-helpers">
      <ul aria-label="Subagents">
        {rows.map((helper, index) => (
          <li key={`${helper.tool}:${helper.id}`}>
            <button ref={index === HELPERS_SHOWN ? firstShown : undefined} type="button" className="conversation-helper" title={helperTooltip(helper)} aria-disabled={pending || undefined} onClick={() => onOpen(helper)}>
              <span className="conversation-helper-title">{helperTitle(helper)}</span>
              <span className="conversation-helper-meta">{helperDetails(helper, now)}</span>
            </button>
          </li>
        ))}
      </ul>
      {more > 0 && (
        <button type="button" className="button conversation-helpers-more" onClick={() => {
          focusShown.current = true
          setShowAll(true)
        }}>
          Show {more} more {more === 1 ? 'subagent' : 'subagents'}
        </button>
      )}
    </div>
  )
}

function ConversationExcerpt({ kind, text, shell }: { kind: 'reply' | 'prompt'; text: string; shell?: boolean }) {
  const id = useId()
  const paragraph = useRef<HTMLParagraphElement>(null)
  const [expanded, setExpanded] = useState(false)
  const [clipped, setClipped] = useState(false)
  useEffect(() => {
    const element = paragraph.current
    if (!element || expanded) return
    const measure = () => setClipped(element.scrollWidth > element.clientWidth)
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    document.fonts.addEventListener('loadingdone', measure)
    return () => {
      observer.disconnect()
      document.fonts.removeEventListener('loadingdone', measure)
    }
  }, [text, expanded])
  return (
    <>
      <p className={`conversation-${kind}${expanded ? ' is-expanded' : ''}`} ref={paragraph} id={id}>
        {kind === 'reply' ? <span className="sr-only">Latest reply: </span> : <span className="conversation-label">Last prompt: </span>}
        {shell ? <code>{text}</code> : text}
      </p>
      {(expanded || clipped) && <button type="button" className="finding-expand" aria-expanded={expanded} aria-controls={id} onClick={() => setExpanded(!expanded)}>
        {expanded ? 'Show less' : `Show full ${kind}`}
      </button>}
    </>
  )
}

function Withheld({ label }: { label: string }) {
  return <p className="conversation-withheld"><span className="conversation-label">{label}: </span>{WITHHELD_NOTE}</p>
}
