import { useSyncExternalStore } from 'react'

/** Dual-theme store (Design3 "silk glass"): the active theme lives
 * on <html data-theme="...">, is persisted per browser in
 * localStorage ("scp_theme"), and defaults to the OS preference —
 * resolved pre-paint by the inline script in index.html so there is
 * no flash of the wrong theme. This module is the runtime half:
 * read, toggle, subscribe. */
export type ThemeName = 'dark' | 'light'

const KEY = 'scp_theme'
const META: Record<ThemeName, string> = { dark: '#0a0a10', light: '#f2f2f6' }
const listeners = new Set<() => void>()

function current(): ThemeName {
  return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark'
}

export function setTheme(next: ThemeName) {
  document.documentElement.dataset.theme = next
  try {
    localStorage.setItem(KEY, next)
  } catch {
    /* private mode — the theme still applies for this session */
  }
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.setAttribute('content', META[next])
  for (const fn of listeners) fn()
}

export function toggleTheme() {
  setTheme(current() === 'dark' ? 'light' : 'dark')
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/** [theme, toggle] — every toggle instance stays in sync. */
export function useTheme(): [ThemeName, () => void] {
  const theme = useSyncExternalStore(subscribe, current, () => 'dark' as ThemeName)
  return [theme, toggleTheme]
}
