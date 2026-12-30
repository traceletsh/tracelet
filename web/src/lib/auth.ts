import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, api } from './api'

export type Role = 'owner' | 'admin' | 'member'

export interface User {
  id: number
  email: string
  name: string
  is_superuser: boolean
}

export interface Organization {
  id: number
  slug: string
  name: string
  role: Role
  onboarding_done: boolean
  /** Days events are kept; null uses the server's default. */
  retention_days: number | null
  trace_retention_days: number | null
  log_retention_days: number | null
}

export interface Me {
  user: User
  organizations: Organization[]
}

export interface Instance {
  needs_setup: boolean
  signup_enabled: boolean
  password_min_length: number
  email_enabled: boolean
  /** When the weekly summary email goes out, in UTC; enabled needs SMTP. */
  weekly_summary: { enabled: boolean; day: Weekday; hour: number }
}

export type Weekday =
  'sunday' | 'monday' | 'tuesday' | 'wednesday' | 'thursday' | 'friday' | 'saturday'

export const instanceQuery = queryOptions({
  queryKey: ['instance'],
  queryFn: () => api<Instance>('GET', '/instance'),
})

// meQuery resolves to null when nobody is logged in, so guards can branch on it without
// treating "logged out" as an error.
export const meQuery = queryOptions({
  queryKey: ['me'],
  queryFn: async () => {
    try {
      return await api<Me>('GET', '/me')
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return null
      throw err
    }
  },
})

export function canManage(role: Role) {
  return role === 'owner' || role === 'admin'
}

// Mirrors the server's rule; the server enforces it, this only hides controls.
export function canAssign(actor: Role, target: Role, next: Role) {
  if (actor === 'owner') return true
  if (actor === 'admin') return target !== 'owner' && next !== 'owner'
  return false
}

// safeRedirect keeps a redirect on this site. It resolves the target as the browser would, which
// reads a backslash as a slash and drops tabs, so "/\host" points at another site too.
export function safeRedirect(target: string | undefined) {
  if (!target?.startsWith('/')) return '/'
  const base = 'http://tracelet.invalid'
  const url = new URL(target, base)
  return url.origin === base ? url.pathname + url.search + url.hash : '/'
}

// useMe is for components under the /_app layout, which renders nothing until someone is
// logged in.
export function useMe(): Me {
  const { data } = useQuery(meQuery)
  if (!data) throw new Error('useMe used outside the logged-in layout')
  return data
}

export function usePasswordHint() {
  const { data } = useQuery(instanceQuery)
  return data ? `At least ${data.password_min_length} characters.` : undefined
}

export function logIn(body: Record<string, string>) {
  return api<Me>('POST', '/auth/login', body)
}

export function signUp(body: Record<string, string>) {
  return api<Me>('POST', '/auth/signup', body)
}

export function logout() {
  return api<void>('POST', '/auth/logout')
}

// setUpInstance creates the first account and organization of a new instance.
export function setUpInstance(body: Record<string, string>) {
  return api<Me>('POST', '/setup', body)
}
