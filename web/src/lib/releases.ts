import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import { type IssuePage, parseList } from './issues'
import type { TraceProject } from './traces'

export interface HealthCounts {
  total: number
  errored: number
  abnormal: number
  // failed counts those that crashed or hit an unhandled error.
  failed: number
  crash_free: number | null
}

export interface ReleaseHealth {
  project: TraceProject
  version: string
  first_seen_at: string
  last_seen_at: string
  sessions: HealthCounts
  requests: HealthCounts
  users: { total: number; failed: number; crash_free: number | null }
  adoption: number | null
  new_issues: number
}

export interface HealthPoint {
  hour: string
  sessions: HealthCounts
  requests: HealthCounts
}

export interface Deploy {
  environment: string
  name: string | null
  url: string | null
  started_at: string | null
  finished_at: string
}

export interface ReleaseDetail extends ReleaseHealth {
  previous: ReleaseHealth | null
  series: HealthPoint[]
  deploys: Deploy[]
}

export type HealthPeriod = '24h' | '7d' | '14d' | '30d'

export const healthPeriods: { value: HealthPeriod; label: string }[] = [
  { value: '24h', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: '14d', label: 'Last 14 days' },
  { value: '30d', label: 'Last 30 days' },
]

export const defaultHealthPeriod: HealthPeriod = '7d'

export interface ReleaseFilters {
  projects: string[]
  environments: string[]
  period: HealthPeriod
}

export function parseReleaseFilters(search: Record<string, unknown>): ReleaseFilters {
  return {
    projects: parseList(search.project),
    environments: parseList(search.environment),
    period: healthPeriods.find((p) => p.value === search.period)?.value ?? defaultHealthPeriod,
  }
}

function scopeParams(f: Pick<ReleaseFilters, 'environments' | 'period'>) {
  const params = new URLSearchParams({ period: f.period })
  for (const e of f.environments) params.append('environment', e)
  return params
}

const key = (orgSlug: string) => ['organizations', orgSlug, 'release-health']

export function releaseHealthQuery(orgSlug: string, f: ReleaseFilters) {
  const params = scopeParams(f)
  for (const p of f.projects) params.append('project', p)
  return queryOptions({
    queryKey: [...key(orgSlug), 'list', f],
    queryFn: () =>
      api<ReleaseHealth[]>('GET', `/organizations/${orgSlug}/releases/health?${params}`),
  })
}

export function releaseDetailQuery(
  orgSlug: string,
  projectSlug: string,
  version: string,
  f: Pick<ReleaseFilters, 'environments' | 'period'>,
) {
  return queryOptions({
    queryKey: [...key(orgSlug), projectSlug, version, f],
    queryFn: () =>
      api<ReleaseDetail>(
        'GET',
        `/organizations/${orgSlug}/projects/${projectSlug}/releases/${encodeURIComponent(version)}?${scopeParams(f)}`,
      ),
  })
}

export const newIssuesShown = 10

export function newIssuesQuery(orgSlug: string, projectSlug: string, version: string) {
  const params = new URLSearchParams({
    project: projectSlug,
    first_release: version,
    status: 'all',
    sort: 'events',
    limit: String(newIssuesShown),
  })
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'first-release', projectSlug, version],
    queryFn: () => api<IssuePage>('GET', `/organizations/${orgSlug}/issues?${params}`),
  })
}

// health picks what a release is judged by: its sessions when it has any, as they are what
// users went through, else the requests its servers handled.
export function health(r: Pick<ReleaseHealth, 'sessions' | 'requests'>) {
  return r.sessions.total > 0
    ? { counts: r.sessions, unit: ['session', 'sessions'] as const }
    : { counts: r.requests, unit: ['request', 'requests'] as const }
}

// formatRate shows a share as a percentage. It never rounds up to 100%, which would hide the
// failures of a release that has a few.
export function formatRate(rate: number | null): string {
  if (rate === null) return '—'
  if (rate >= 1) return '100%'
  const pct = rate * 100
  return `${Math.min(Number(pct.toFixed(pct >= 99 ? 2 : 1)), 99.99)}%`
}

// delta compares a rate with the previous release's, in percentage points.
export function delta(rate: number | null, previous: number | null | undefined): number | null {
  if (rate === null || previous === null || previous === undefined) return null
  return (rate - previous) * 100
}

export interface HealthBar {
  start: number
  total: number
  failed: number
}

// healthBars groups the hourly series into hours or local days, filling the gaps, oldest first.
export function healthBars(
  series: HealthPoint[],
  pick: 'sessions' | 'requests',
  period: HealthPeriod,
  now: Date = new Date(),
): HealthBar[] {
  const byDay = period !== '24h'
  const count = byDay ? Number(period.replace('d', '')) : 24
  const start = (t: Date) => {
    const d = new Date(t)
    if (byDay) d.setHours(0, 0, 0, 0)
    else d.setMinutes(0, 0, 0)
    return d
  }
  const bars: HealthBar[] = []
  const last = start(now)
  for (let i = count - 1; i >= 0; i--) {
    const d = new Date(last)
    if (byDay) d.setDate(d.getDate() - i)
    else d.setHours(d.getHours() - i)
    bars.push({ start: d.getTime(), total: 0, failed: 0 })
  }
  for (const p of series) {
    const at = start(new Date(p.hour)).getTime()
    const bar = bars.find((b) => b.start === at)
    if (!bar) continue
    bar.total += p[pick].total
    bar.failed += p[pick].failed
  }
  return bars
}
