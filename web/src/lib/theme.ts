import { useSyncExternalStore } from 'react'

// Theme is the viewer's choice; "system" follows the browser's light or dark setting, and is
// what everyone starts with.
export type Theme = 'light' | 'dark' | 'system'

export const themes: { value: Theme; label: string }[] = [
  { value: 'system', label: 'System' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
]

// The inline script in index.html reads the same key to set the theme before the first paint.
export const themeStorageKey = 'tracelet-theme'
const darkQuery = '(prefers-color-scheme: dark)'

export function storedTheme(): Theme {
  try {
    const value = localStorage.getItem(themeStorageKey)
    if (value === 'light' || value === 'dark') return value
  } catch {
    // Storage can be off, e.g. in some private windows; the browser's setting still applies.
  }
  return 'system'
}

export function resolveDark(theme: Theme, systemDark: boolean): boolean {
  return theme === 'dark' || (theme === 'system' && systemDark)
}

function systemDark(): boolean {
  return window.matchMedia(darkQuery).matches
}

function apply() {
  const dark = resolveDark(storedTheme(), systemDark())
  const root = document.documentElement
  root.classList.toggle('dark', dark)
  // Native parts such as scrollbars and form controls follow too.
  root.style.colorScheme = dark ? 'dark' : 'light'
}

const listeners = new Set<() => void>()

function changed() {
  apply()
  for (const l of listeners) l()
}

export function setTheme(theme: Theme) {
  try {
    if (theme === 'system') localStorage.removeItem(themeStorageKey)
    else localStorage.setItem(themeStorageKey, theme)
  } catch {
    // Without storage the choice lasts until the page reloads.
  }
  changed()
}

// watchTheme keeps the page in step with the browser's setting while it is followed, and with
// choices made in other tabs.
export function watchTheme() {
  window.matchMedia(darkQuery).addEventListener('change', changed)
  window.addEventListener('storage', (e) => {
    if (e.key === themeStorageKey || e.key === null) changed()
  })
  apply()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

// useTheme returns the viewer's choice and whether the page is dark as a result.
export function useTheme(): { theme: Theme; dark: boolean } {
  const snapshot = useSyncExternalStore(
    subscribe,
    () => `${storedTheme()}:${document.documentElement.classList.contains('dark')}`,
  )
  const [theme, dark] = snapshot.split(':')
  return { theme: theme as Theme, dark: dark === 'true' }
}
