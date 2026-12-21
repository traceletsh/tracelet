import { scopeKeys } from './issues'

export type ScopeSearch = Partial<Record<(typeof scopeKeys)[number], string>>

const storageKey = (orgSlug: string) => `tracelet-scope:${orgSlug}`

// rememberScope keeps the viewer's last scope for an organization in this browser, so pages
// opened without one, as from the sidebar, start where they left off.
export function rememberScope(orgSlug: string, search: Record<string, unknown>) {
  const scope: ScopeSearch = {}
  for (const k of scopeKeys) {
    if (typeof search[k] === 'string' && search[k]) scope[k] = search[k]
  }
  try {
    if (Object.keys(scope).length) localStorage.setItem(storageKey(orgSlug), JSON.stringify(scope))
    else localStorage.removeItem(storageKey(orgSlug))
  } catch {
    // Without storage, pages simply start from the defaults.
  }
}

// rememberedScope returns the last scope, if the search names none of its own.
export function rememberedScope(
  orgSlug: string,
  search: Record<string, unknown>,
): ScopeSearch | null {
  if (scopeKeys.some((k) => search[k] !== undefined)) return null
  try {
    const raw = JSON.parse(localStorage.getItem(storageKey(orgSlug)) ?? 'null')
    if (!raw || typeof raw !== 'object') return null
    const scope: ScopeSearch = {}
    for (const k of scopeKeys) {
      if (typeof raw[k] === 'string' && raw[k]) scope[k] = raw[k]
    }
    return Object.keys(scope).length ? scope : null
  } catch {
    return null
  }
}
