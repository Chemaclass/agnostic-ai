import { useEffect, useRef } from 'react'

export function useOpenerFocus(open: boolean) {
  const opener = useRef<HTMLButtonElement>(null)
  const wasOpen = useRef(false)
  useEffect(() => {
    if (!open && wasOpen.current && document.activeElement === document.body) opener.current?.focus()
    wasOpen.current = open
  }, [open])
  return opener
}

export function usePreviewFocus(open: boolean) {
  const panel = useRef<HTMLElement>(null)
  const opener = useOpenerFocus(open)
  useEffect(() => {
    if (open && (document.activeElement === document.body || document.activeElement === opener.current)) panel.current?.focus()
  }, [open, opener])
  return { panel, opener }
}

// A successful import or move can remove its opener when the overview refreshes.
export function useSavedNoticeFocus(saved: unknown, revision: object | undefined) {
  const notice = useRef<HTMLDivElement>(null)
  const previous = useRef(saved)
  const refreshed = useRef(revision)
  const fresh = useRef(false)
  useEffect(() => {
    if (previous.current !== saved) fresh.current = !!saved
    if (fresh.current && document.activeElement === document.body) notice.current?.focus()
    if (refreshed.current !== revision) fresh.current = false
    previous.current = saved
    refreshed.current = revision
  }, [saved, revision])
  return notice
}
