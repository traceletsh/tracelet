import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resolveDark, setTheme, storedTheme, themeStorageKey, useTheme, watchTheme } from './theme'

// A stand-in for the browser's dark mode setting, which jsdom does not have.
let systemDark = false
const mediaListeners = new Set<() => void>()

function setSystemDark(dark: boolean) {
  systemDark = dark
  for (const l of mediaListeners) l()
}

beforeEach(() => {
  systemDark = false
  mediaListeners.clear()
  localStorage.clear()
  vi.stubGlobal('matchMedia', (query: string) => ({
    get matches() {
      return query === '(prefers-color-scheme: dark)' && systemDark
    },
    addEventListener: (_: string, l: () => void) => mediaListeners.add(l),
    removeEventListener: (_: string, l: () => void) => mediaListeners.delete(l),
  }))
  watchTheme()
})

afterEach(() => vi.unstubAllGlobals())

const isDark = () => document.documentElement.classList.contains('dark')

describe('theme', () => {
  it("follows the browser's setting until the viewer chooses", () => {
    expect(storedTheme()).toBe('system')
    expect(isDark()).toBe(false)
    act(() => setSystemDark(true))
    expect(isDark()).toBe(true)
    expect(document.documentElement.style.colorScheme).toBe('dark')
  })

  it('keeps a chosen theme whatever the browser says, and forgets it for system', () => {
    setTheme('light')
    expect(localStorage.getItem(themeStorageKey)).toBe('light')
    setSystemDark(true)
    expect(isDark()).toBe(false)

    setTheme('dark')
    setSystemDark(false)
    expect(isDark()).toBe(true)

    setTheme('system')
    expect(localStorage.getItem(themeStorageKey)).toBeNull()
    expect(isDark()).toBe(false)
  })

  it('ignores values it does not know', () => {
    localStorage.setItem(themeStorageKey, 'purple')
    expect(storedTheme()).toBe('system')
  })

  it('lets components follow changes', () => {
    const { result } = renderHook(() => useTheme())
    expect(result.current).toEqual({ theme: 'system', dark: false })
    act(() => setTheme('dark'))
    expect(result.current).toEqual({ theme: 'dark', dark: true })
    act(() => {
      setTheme('system')
      setSystemDark(true)
    })
    expect(result.current).toEqual({ theme: 'system', dark: true })
  })

  it('resolves each choice', () => {
    expect(resolveDark('dark', false)).toBe(true)
    expect(resolveDark('light', true)).toBe(false)
    expect(resolveDark('system', true)).toBe(true)
    expect(resolveDark('system', false)).toBe(false)
  })
})
