import { queryOptions } from '@tanstack/react-query'
import { api } from './api'

export interface Token {
  id: number
  name: string
  last_characters: string
  scopes: string[]
  created_by: { id: number; name: string } | null
  created_at: string
  last_used_at: string | null
  expires_at: string | null
  token?: string
  env?: string
}

export function tokensQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'tokens'],
    queryFn: () => api<Token[]>('GET', `/organizations/${orgSlug}/tokens`),
  })
}

export const expiryOptions: { value: string; label: string; days: number | null }[] = [
  { value: '30', label: '30 days', days: 30 },
  { value: '90', label: '90 days', days: 90 },
  { value: '365', label: '1 year', days: 365 },
  { value: 'never', label: 'No expiry', days: null },
]

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

export function describeExpiry(expiresAt: string | null, now: Date = new Date()): string {
  if (!expiresAt) return 'Never expires'
  const at = new Date(expiresAt)
  return `${at <= now ? 'Expired' : 'Expires'} ${dateFormat.format(at)}`
}

export function isExpired(t: Token, now: Date = new Date()): boolean {
  return t.expires_at !== null && new Date(t.expires_at) <= now
}

export function createToken(orgSlug: string, name: string, expiresInDays: number | null) {
  return api<Token>('POST', `/organizations/${orgSlug}/tokens`, {
    name,
    expires_in_days: expiresInDays,
  })
}

export function revokeToken(orgSlug: string, id: number) {
  return api<void>('DELETE', `/organizations/${orgSlug}/tokens/${id}`)
}
