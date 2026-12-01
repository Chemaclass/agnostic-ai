// Navigation and app-wide services, shared through React context so
// pages do not thread them through every prop list.

import { createContext, useContext, type AnchorHTMLAttributes, type MouseEvent, type ReactNode } from 'react'
import type { OverviewView } from '../contract'
import type { DataSource, UrlState } from '../model/url'

export interface AppApi {
  state: UrlState
  source: DataSource
  userLevel?: boolean
  navigate(patch: Partial<UrlState>, options?: { replace?: boolean }): void
  href(patch: Partial<UrlState>): string
  /** Loads the overview again, after an edit. */
  reload(saved?: boolean): void
  overviewRevision?: object
  /** The loaded overview, for pages that read another section's data. */
  overview?: OverviewView
  /** Counts navigations that name an entry, so following the same link again reveals it again. */
  reveals?: number
}

export const AppContext = createContext<AppApi | null>(null)

export function useApp(): AppApi {
  const app = useContext(AppContext)
  if (!app) throw new Error('useApp needs an AppContext provider')
  return app
}

function isPlainClick(event: MouseEvent): boolean {
  return !event.defaultPrevented && event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey
}

/** An in-app link: a real href for new tabs, client navigation for plain clicks. */
export function AppLink({ to, children, onNavigate, ...rest }: { to: Partial<UrlState>; children: ReactNode; onNavigate?: () => void } & Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'>) {
  const app = useApp()
  return (
    <a
      {...rest}
      href={app.href(to)}
      onClick={(event) => {
        rest.onClick?.(event)
        if (!isPlainClick(event)) return
        event.preventDefault()
        onNavigate?.()
        app.navigate(to)
      }}
    >
      {children}
    </a>
  )
}

/** The top of a page: the section name as a small label, then, on a section page, its verdict sentence and a facts line. */
export function PageHeader({ title, verdict, subtitle, children }: { title: ReactNode; verdict?: ReactNode; subtitle?: ReactNode; children?: ReactNode }) {
  return (
    <header className={`page-header${verdict ? ' has-verdict' : ''}`}>
      {/* With a verdict the rail already names the page, so the name stays for screen readers only. */}
      <h1 id="page-title" tabIndex={-1} className={verdict ? 'sr-only' : undefined}>
        {title}
      </h1>
      {verdict && <p className="page-verdict">{verdict}</p>}
      {subtitle && <p className="page-subtitle">{subtitle}</p>}
      {children}
    </header>
  )
}
