import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from './api'
import { parseList } from './issues'
import type { SetupGuide } from './sourcemaps'
import type { TraceProject } from './traces'

export type RunStatus = 'in_progress' | 'ok' | 'error' | 'missed' | 'timeout'
export type MonitorState = 'pending' | 'ok' | 'failing'
export type IntervalUnit = 'minute' | 'hour' | 'day' | 'week' | 'month' | 'year'

export interface Schedule {
  type: 'crontab' | 'interval'
  crontab?: string
  every?: number
  unit?: IntervalUnit
  timezone: string
}

export interface Monitor {
  id: number
  slug: string
  name: string
  project: TraceProject
  schedule: Schedule | null
  margin: number
  max_runtime: number
  failure_threshold: number
  recovery_threshold: number
  muted: boolean
  created_at: string
}

export interface Run {
  id: number
  check_in_id: string
  environment: string
  status: RunStatus
  started_at: string
  finished_at: string | null
  duration_ms: number | null
  expected_at: string | null
  release: string | null
  trace_id: string | null
}

export interface MonitorEnvironment {
  environment: string
  state: MonitorState
  last_check_in_at: string | null
  next_expected_at: string | null
}

export interface MonitorRow extends Monitor {
  environment: MonitorEnvironment | null
  recent: Run[]
}

export interface MonitorDetail extends Monitor {
  environments: MonitorEnvironment[]
}

export interface RunPage {
  runs: Run[]
  next_cursor: string | null
}

export interface MonitorFilters {
  projects: string[]
  environments: string[]
}

export function parseMonitorFilters(search: Record<string, unknown>): MonitorFilters {
  return { projects: parseList(search.project), environments: parseList(search.environment) }
}

const base = (orgSlug: string) => `/organizations/${orgSlug}/monitors`

export function monitorsQueryKey(orgSlug: string) {
  return ['organizations', orgSlug, 'monitors']
}

export function monitorsQuery(orgSlug: string, f: MonitorFilters) {
  const params = new URLSearchParams()
  for (const p of f.projects) params.append('project', p)
  for (const e of f.environments) params.append('environment', e)
  return queryOptions({
    queryKey: [...monitorsQueryKey(orgSlug), 'list', f],
    queryFn: () => api<MonitorRow[]>('GET', `${base(orgSlug)}?${params}`),
    refetchInterval: 30_000,
  })
}

export function monitorQuery(orgSlug: string, id: number | string) {
  return queryOptions({
    queryKey: [...monitorsQueryKey(orgSlug), String(id)],
    queryFn: () => api<MonitorDetail>('GET', `${base(orgSlug)}/${id}`),
    refetchInterval: 30_000,
  })
}

export function monitorRunsQuery(orgSlug: string, id: number | string, environment: string) {
  return infiniteQueryOptions({
    queryKey: [...monitorsQueryKey(orgSlug), String(id), 'runs', environment],
    queryFn: ({ pageParam }) => {
      const params = new URLSearchParams({ environment })
      if (pageParam) params.set('cursor', pageParam)
      return api<RunPage>('GET', `${base(orgSlug)}/${id}/runs?${params}`)
    },
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
    refetchInterval: 30_000,
  })
}

export function monitorSetupQuery(orgSlug: string, id: number | string) {
  return queryOptions({
    queryKey: [...monitorsQueryKey(orgSlug), String(id), 'setup'],
    queryFn: () => api<SetupGuide[]>('GET', `${base(orgSlug)}/${id}/setup`),
  })
}

export interface MonitorInput {
  project?: string
  slug?: string
  name?: string
  schedule?: Schedule
  clear_schedule?: boolean
  margin?: number
  max_runtime?: number
  failure_threshold?: number
  recovery_threshold?: number
  muted?: boolean
}

export function createMonitor(orgSlug: string, input: MonitorInput) {
  return api<Monitor>('POST', base(orgSlug), input)
}

export function updateMonitor(orgSlug: string, id: number, input: MonitorInput) {
  return api<Monitor>('PATCH', `${base(orgSlug)}/${id}`, input)
}

export function deleteMonitor(orgSlug: string, id: number) {
  return api<void>('DELETE', `${base(orgSlug)}/${id}`)
}

const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']

const dayNames = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']

// dayNumbers writes day names, as Celery Beat sends them, as numbers: mon-fri is 1-5.
function dayNumbers(field: string) {
  return field.toLowerCase().replace(/[a-z]{3}/g, (d) => {
    const n = dayNames.indexOf(d)
    return n < 0 ? d : String(n)
  })
}

const number = (v: string) => (/^\d+$/.test(v) ? Number(v) : null)

function clock(hour: number, minute: number) {
  return `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`
}

function ordinal(n: number) {
  const tens = n % 100
  if (tens >= 11 && tens <= 13) return `${n}th`
  return `${n}${['th', 'st', 'nd', 'rd'][n % 10] ?? 'th'}`
}

// describeCrontab names the common crontab shapes in words, and returns null for the rest.
export function describeCrontab(expr: string): string | null {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5) return null
  const [min, hour, day, month] = fields
  const weekday = dayNumbers(fields[4])
  if (month !== '*') return null
  const m = number(min)
  const h = number(hour)
  const step = /^\*\/(\d+)$/.exec(min)
  if (hour === '*' && day === '*' && weekday === '*') {
    if (min === '*') return 'Every minute'
    if (step) return `Every ${step[1]} minutes`
    if (m !== null) return m === 0 ? 'Every hour' : `Every hour at :${String(m).padStart(2, '0')}`
    return null
  }
  if (m === null) return null
  const hourStep = /^\*\/(\d+)$/.exec(hour)
  if (hourStep && day === '*' && weekday === '*') {
    return `Every ${hourStep[1]} hours${m ? ` at :${String(m).padStart(2, '0')}` : ''}`
  }
  if (h === null) return null
  const at = clock(h, m)
  if (day === '*' && weekday === '*') return `Every day at ${at}`
  if (day === '*' && weekday === '1-5') return `Weekdays at ${at}`
  const wd = number(weekday)
  if (day === '*' && wd !== null && wd <= 7) return `Every ${weekdays[wd % 7]} at ${at}`
  const d = number(day)
  if (weekday === '*' && d !== null) return `Monthly on the ${ordinal(d)} at ${at}`
  return null
}

// describeSchedule says when a job is expected to run.
export function describeSchedule(s: Schedule | null): string {
  if (!s) return 'No schedule'
  const tz =
    s.timezone && s.timezone !== 'UTC' ? ` (${s.timezone})` : s.type === 'crontab' ? ' UTC' : ''
  if (s.type === 'interval') {
    const n = s.every ?? 1
    return n === 1 ? `Every ${s.unit}` : `Every ${n} ${s.unit}s`
  }
  const words = describeCrontab(s.crontab ?? '')
  return words ? words + tz : (s.crontab ?? '') + tz
}

export const runStatusLabels: Record<RunStatus, string> = {
  in_progress: 'Running',
  ok: 'Succeeded',
  error: 'Failed',
  missed: 'Missed',
  timeout: 'Timed out',
}

export function runFailed(status: RunStatus): boolean {
  return status === 'error' || status === 'missed' || status === 'timeout'
}
