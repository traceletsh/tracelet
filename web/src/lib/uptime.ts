import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api } from './api'
import { parseList } from './issues'
import type { TraceProject } from './traces'

export type UptimeState = 'pending' | 'ok' | 'failing'
export type UptimeReason =
  'timeout' | 'dns' | 'tls' | 'connection' | 'status' | 'content' | 'blocked'
export type UptimePeriod = '24h' | '7d' | '30d'

export const uptimePeriods: UptimePeriod[] = ['24h', '7d', '30d']

// ChartPeriod is a time the response chart can show.
export type ChartPeriod = '6h' | UptimePeriod
export const chartPeriods: ChartPeriod[] = ['6h', ...uptimePeriods]

export interface UptimeCheck {
  id: number
  name: string
  project: TraceProject
  url: string
  method: 'GET' | 'HEAD'
  interval: number
  timeout: number
  expected_status: string
  body_contains: string
  environment: string
  trace_requests: boolean
  failure_threshold: number
  recovery_threshold: number
  muted: boolean
  paused: boolean
  created_at: string
  state: UptimeState
  since: string | null
  last_checked_at: string | null
  next_check_at: string | null
  cert_expires_at: string | null
}

export interface UptimeResult {
  id: number
  checked_at: string
  ok: boolean
  status_code: number | null
  duration_ms: number
  reason: UptimeReason | null
  detail: string | null
  trace_id: string | null
}

// UptimeCount's avg_ms, like a bucket's, averages only the checks that passed.
export interface UptimeCount {
  uptime: number | null
  checks: number
  failures: number
  avg_ms: number | null
}

export interface UptimeRow extends UptimeCheck {
  periods: Record<UptimePeriod, UptimeCount>
  recent: UptimeResult[]
}

export interface UptimeBucket {
  start: string
  checks: number
  failures: number
  // avg_ms is the average response time of the checks that passed, null when none did.
  avg_ms: number | null
}

export interface Downtime {
  started_at: string
  ended_at: string | null
  reason: UptimeReason
}

export interface UptimeStats {
  period: ChartPeriod
  bucket: number
  buckets: UptimeBucket[]
  downtimes: Downtime[]
}

export interface UptimeResultPage {
  results: UptimeResult[]
  page: number
  pages: number
  total: number
}

export const uptimeResultsPageSize = 20

export interface UptimeFilters {
  projects: string[]
  environments: string[]
}

export function parseUptimeFilters(search: Record<string, unknown>): UptimeFilters {
  return { projects: parseList(search.project), environments: parseList(search.environment) }
}

const base = (orgSlug: string) => `/organizations/${orgSlug}/uptime`

export function uptimeQueryKey(orgSlug: string) {
  return ['organizations', orgSlug, 'uptime']
}

export function uptimeChecksQuery(orgSlug: string, f: UptimeFilters) {
  const params = new URLSearchParams()
  for (const p of f.projects) params.append('project', p)
  for (const e of f.environments) params.append('environment', e)
  return queryOptions({
    queryKey: [...uptimeQueryKey(orgSlug), 'list', f],
    queryFn: () => api<UptimeRow[]>('GET', `${base(orgSlug)}?${params}`),
    refetchInterval: 30_000,
  })
}

export function uptimeCheckQuery(orgSlug: string, id: number | string) {
  return queryOptions({
    queryKey: [...uptimeQueryKey(orgSlug), String(id)],
    queryFn: () => api<UptimeRow>('GET', `${base(orgSlug)}/${id}`),
    refetchInterval: 30_000,
  })
}

export function uptimeStatsQuery(orgSlug: string, id: number | string, period: ChartPeriod) {
  return queryOptions({
    queryKey: [...uptimeQueryKey(orgSlug), String(id), 'stats', period],
    queryFn: () => api<UptimeStats>('GET', `${base(orgSlug)}/${id}/stats?period=${period}`),
    refetchInterval: 30_000,
  })
}

export function uptimeResultsQuery(
  orgSlug: string,
  id: number | string,
  failed: boolean,
  page: number,
) {
  return queryOptions({
    queryKey: [...uptimeQueryKey(orgSlug), String(id), 'results', failed, page],
    queryFn: () => {
      const params = new URLSearchParams({ page: String(page) })
      if (failed) params.set('failed', 'true')
      return api<UptimeResultPage>('GET', `${base(orgSlug)}/${id}/results?${params}`)
    },
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  })
}

export interface UptimeInput {
  project?: string
  name?: string
  url?: string
  method?: 'GET' | 'HEAD'
  interval?: number
  timeout?: number
  expected_status?: string
  body_contains?: string
  environment?: string
  trace_requests?: boolean
  failure_threshold?: number
  recovery_threshold?: number
  muted?: boolean
  paused?: boolean
}

export function createUptimeCheck(orgSlug: string, input: UptimeInput) {
  return api<UptimeCheck>('POST', base(orgSlug), input)
}

export function updateUptimeCheck(orgSlug: string, id: number, input: UptimeInput) {
  return api<UptimeCheck>('PATCH', `${base(orgSlug)}/${id}`, input)
}

export function deleteUptimeCheck(orgSlug: string, id: number) {
  return api<void>('DELETE', `${base(orgSlug)}/${id}`)
}

export function testUptimeCheck(orgSlug: string, input: UptimeInput) {
  return api<UptimeResult>('POST', `${base(orgSlug)}/test`, input)
}

export type IntervalUnit = 'second' | 'minute' | 'hour'
export const intervalUnits: Record<IntervalUnit, number> = { second: 1, minute: 60, hour: 3600 }

// splitInterval writes an interval in seconds in the largest unit that divides it.
export function splitInterval(seconds: number): { every: number; unit: IntervalUnit } {
  if (seconds % 3600 === 0) return { every: seconds / 3600, unit: 'hour' }
  if (seconds % 60 === 0) return { every: seconds / 60, unit: 'minute' }
  return { every: seconds, unit: 'second' }
}

// describeInterval reads like "Every minute" or "Every 5 minutes".
export function describeInterval(seconds: number): string {
  const units: [number, string][] = [
    [86400, 'day'],
    [3600, 'hour'],
    [60, 'minute'],
    [1, 'second'],
  ]
  for (const [size, unit] of units) {
    if (seconds % size === 0) {
      const n = seconds / size
      return n === 1 ? `Every ${unit}` : `Every ${n} ${unit}s`
    }
  }
  return `Every ${seconds} seconds`
}

// formatUptime shows a percentage to two decimals, rounded down so that anything failed never
// reads as 100%.
export function formatUptime(pct: number | null): string {
  if (pct === null) return '—'
  const shown = Math.floor(pct * 100 + 1e-9) / 100
  return `${shown.toFixed(2).replace(/\.?0+$/, '')}%`
}

export const reasonLabels: Record<UptimeReason, string> = {
  timeout: 'Timed out',
  dns: 'DNS failed',
  tls: 'TLS failed',
  connection: 'Connection failed',
  status: 'Wrong status',
  content: 'Text missing',
  blocked: 'Private address',
}

// certificateSoon is how close to expiry a certificate is flagged, matching the server's
// default warning.
export const certificateSoonDays = 14

export function daysUntil(iso: string, now: Date = new Date()): number {
  return Math.floor((Date.parse(iso) - now.getTime()) / 86_400_000)
}

// statusPresets are the expected statuses the form offers without typing codes.
export const statusPresets = { '2xx': '200-299', '2xx-3xx': '200-399' } as const
export type StatusChoice = keyof typeof statusPresets | 'custom'

export function statusChoice(expected: string): StatusChoice {
  const preset = Object.entries(statusPresets).find(([, v]) => v === expected)
  return preset ? (preset[0] as StatusChoice) : 'custom'
}
