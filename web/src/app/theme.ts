import { useSyncExternalStore } from 'react'

/** Theme store (Design3 dual theme, Design4 modes): the user's
 * choice is a MODE — 'light' | 'dark' | 'system' — persisted per
 * browser in localStorage ("scp_theme"). The RESOLVED theme lives
 * on <html data-theme="...">; index.html's pre-paint script applies
 * the same rule before first paint so there is no flash. In system
 * mode the resolved theme follows the OS and updates live when the
 * OS preference changes. The control lives on the Settings page
 * (Design4) — there is no toggle in the app chrome anymore. */
export type ThemeName = 'dark' | 'light'
export type ThemeMode = ThemeName | 'system'

export const THEME_KEY = 'scp_theme'
const KEY = THEME_KEY
const META: Record<ThemeName, string> = { dark: '#111318', light: '#f4f5f7' }
const listeners = new Set<() => void>()

function current(): ThemeName {
  return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark'
}

export function getThemeMode(): ThemeMode {
  try {
    const v = localStorage.getItem(KEY)
    if (v === 'light' || v === 'dark' || v === 'system') return v
  } catch {
    /* private mode */
  }
  return 'system'
}

export function resolveTheme(mode: ThemeMode): ThemeName {
  if (mode === 'light' || mode === 'dark') return mode
  try {
    return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  } catch {
    return 'dark'
  }
}

function applyResolved(name: ThemeName) {
  document.documentElement.dataset.theme = name
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.setAttribute('content', META[name])
  for (const fn of listeners) fn()
}

export function setThemeMode(mode: ThemeMode) {
  try {
    localStorage.setItem(KEY, mode)
  } catch {
    /* private mode — the theme still applies for this session */
  }
  applyResolved(resolveTheme(mode))
}

/** Pin an explicit resolved theme (stores the matching mode). */
export function setTheme(next: ThemeName) {
  setThemeMode(next)
}

export function toggleTheme() {
  setTheme(current() === 'dark' ? 'light' : 'dark')
}

// In system mode, follow live OS preference changes.
if (typeof window !== 'undefined' && window.matchMedia) {
  const mq = window.matchMedia('(prefers-color-scheme: light)')
  mq.addEventListener?.('change', () => {
    if (getThemeMode() === 'system') applyResolved(resolveTheme('system'))
  })
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/** [theme, toggle] — the resolved theme; every subscriber stays in sync. */
export function useTheme(): [ThemeName, () => void] {
  const theme = useSyncExternalStore(subscribe, current, () => 'dark' as ThemeName)
  return [theme, toggleTheme]
}

/** [mode, setMode] — the stored preference (light/dark/system). */
export function useThemeMode(): [ThemeMode, (m: ThemeMode) => void] {
  const mode = useSyncExternalStore(subscribe, getThemeMode, () => 'system' as ThemeMode)
  return [mode, setThemeMode]
}
