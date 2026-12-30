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

export function safeRedirect(target: string | undefined) {
  return target?.startsWith('/') && !target.startsWith('//') ? target : '/'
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
