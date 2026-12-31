import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from './api'
import { parseList } from './issues'
import type { SetupGuide } from './sourcemaps'
import type { OtelTransport, TraceProject } from './traces'

export type LogLevel = 'trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal'

// logLevels runs from least to most severe, as the API counts them.
export const logLevels: LogLevel[] = ['trace', 'debug', 'info', 'warn', 'error', 'fatal']

export const levelLabels: Record<LogLevel, string> = {
  trace: 'Trace',
  debug: 'Debug',
  info: 'Info',
  warn: 'Warning',
  error: 'Error',
  fatal: 'Fatal',
}

export interface LogRecord {
  id: number
  time: string
  level: LogLevel
  severity: number
  severity_text: string | null
  body: string
  template: string | null
  pattern: string
  trace_id: string | null
  span_id: string | null
  // has_spans says the trace has spans to show; SDKs give every record a trace ID, also when
  // tracing is off.
  has_spans: boolean
  service: string | null
  release: string | null
  environment: string | null
  logger: string | null
  attributes: Record<string, unknown>
  // resource describes what sent the record, such as its SDK, host and runtime.
  resource: Record<string, unknown> | null
  source: 'sentry' | 'otlp'
  project: TraceProject
}

export interface LogPage {
  logs: LogRecord[]
  next_cursor: string | null
}

export interface LogVolume {
  // has_logs says whether the searched projects ever sent a record, also outside the window.
  has_logs: boolean
  bucket_seconds: number
  buckets: { start: string; counts: Record<LogLevel, number> }[]
}

export interface LogPattern {
  pattern: string
  count: number
  level: LogLevel
  last_seen: string
  sample: string
  series: number[]
  project: TraceProject
}

export interface LogPatterns {
  start: string | null
  bucket_seconds: number
  patterns: LogPattern[]
}

export type LogPeriod = '1h' | '24h' | '7d' | '14d'

export const logPeriods: { value: LogPeriod; label: string }[] = [
  { value: '1h', label: 'Last hour' },
  { value: '24h', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: '14d', label: 'Last 14 days' },
]

export const defaultLogPeriod: LogPeriod = '24h'

export type LogView = 'logs' | 'patterns'

export interface LogFilters {
  projects: string[]
  environments: string[]
  releases: string[]
  period: LogPeriod
  // since and until replace the period with a range, such as the minutes around a record.
  since?: string
  until?: string
  // trace keeps one trace's records, whenever they were written, unless a range is also set.
  trace?: string
  level?: LogLevel
  query?: string
  pattern?: string
  view: LogView
}

function isTime(v: unknown): v is string {
  return typeof v === 'string' && v !== '' && !Number.isNaN(Date.parse(v))
}

export function parseLogFilters(search: Record<string, unknown>): LogFilters {
  const range = isTime(search.since) && isTime(search.until) && search.since < search.until
  const text = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : undefined)
  return {
    projects: parseList(search.project),
    environments: parseList(search.environment),
    releases: parseList(search.release),
    period: logPeriods.find((p) => p.value === search.period)?.value ?? defaultLogPeriod,
    since: range ? (search.since as string) : undefined,
    until: range ? (search.until as string) : undefined,
    trace:
      typeof search.trace === 'string' && /^[0-9a-f]{32}$/i.test(search.trace)
        ? search.trace.toLowerCase()
        : undefined,
    level: logLevels.find((l) => l === search.level),
    query: text(search.query),
    pattern: typeof search.pattern === 'string' && search.pattern ? search.pattern : undefined,
    view: search.view === 'patterns' ? 'patterns' : 'logs',
  }
}

function logParams(f: LogFilters, cursor?: string | null): URLSearchParams {
  const params = new URLSearchParams()
  if (f.since && f.until) {
    params.set('since', f.since)
    params.set('until', f.until)
  } else if (!f.trace) {
    params.set('period', f.period)
  }
  if (f.trace) params.set('trace', f.trace)
  for (const p of f.projects) params.append('project', p)
  for (const e of f.environments) params.append('environment', e)
  for (const r of f.releases) params.append('release', r)
  if (f.level) params.set('level', f.level)
  if (f.query) params.set('query', f.query)
  if (f.pattern) params.set('pattern', f.pattern)
  if (cursor) params.set('cursor', cursor)
  return params
}

// The view decides only what is shown, so it stays out of the queries' keys.
function scope(f: LogFilters): Omit<LogFilters, 'view'> {
  const { view: _, ...rest } = f
  return rest
}

export function logsQuery(orgSlug: string, filters: LogFilters) {
  return infiniteQueryOptions({
    queryKey: ['organizations', orgSlug, 'logs', 'list', scope(filters)],
    queryFn: ({ pageParam }) =>
      api<LogPage>('GET', `/organizations/${orgSlug}/logs?${logParams(filters, pageParam)}`),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
  })
}

export function logVolumeQuery(orgSlug: string, filters: LogFilters) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'logs', 'volume', scope(filters)],
    queryFn: () =>
      api<LogVolume>('GET', `/organizations/${orgSlug}/logs/volume?${logParams(filters)}`),
  })
}

export function logPatternsQuery(orgSlug: string, filters: LogFilters) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'logs', 'patterns', scope(filters)],
    queryFn: () =>
      api<LogPatterns>('GET', `/organizations/${orgSlug}/logs/patterns?${logParams(filters)}`),
  })
}

// maxTraceLogs is as many records as a trace's page shows, the earliest first.
export const maxTraceLogs = 1000

// traceLogsQuery lists a trace's records, or, given a span, those of the span and the spans below
// it.
export function traceLogsQuery(orgSlug: string, traceId: string, spanId?: string) {
  const params = new URLSearchParams({ trace: traceId, order: 'oldest', limit: `${maxTraceLogs}` })
  if (spanId) params.set('span', spanId)
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'logs', 'trace', traceId, spanId ?? null],
    queryFn: () => api<LogPage>('GET', `/organizations/${orgSlug}/logs?${params}`),
  })
}

// LogSetup is how to send logs, with a Sentry SDK or with OpenTelemetry.
export interface LogSetup {
  sentry: SetupGuide[]
  otel: OtelTransport[]
}

export function logSetupQuery(orgSlug: string, project?: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'logs', 'setup', project ?? null],
    queryFn: () =>
      api<LogSetup>(
        'GET',
        `/organizations/${orgSlug}/logs/setup${project ? `?project=${encodeURIComponent(project)}` : ''}`,
      ),
  })
}

// aroundRange is the minutes on both sides of a moment, for the records written near one.
export function aroundRange(time: string, minutes = 1): { since: string; until: string } {
  const t = Date.parse(time)
  return {
    since: new Date(t - minutes * 60_000).toISOString(),
    until: new Date(t + minutes * 60_000 + 1).toISOString(),
  }
}

// attributeValue shows an attribute as text, lists joined.
export function attributeValue(v: unknown): string {
  if (Array.isArray(v)) return v.map(attributeValue).join(', ')
  if (v === null || v === undefined) return ''
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}

// termFor quotes a value with spaces or quotes, so a search for it reads as one term.
export function termFor(key: string, value: unknown): string {
  const v = attributeValue(value)
  return /[\s"]/.test(v) || v === '' ? `${key}:"${v.replaceAll('"', '')}"` : `${key}:${v}`
}

// levelTotals adds up a bucket's counts in the groups a chart stacks: errors (error and
// fatal), warnings, and everything else.
export function levelTotals(counts: Record<LogLevel, number>): {
  errors: number
  warnings: number
  other: number
} {
  return {
    errors: (counts.error ?? 0) + (counts.fatal ?? 0),
    warnings: counts.warn ?? 0,
    other: (counts.trace ?? 0) + (counts.debug ?? 0) + (counts.info ?? 0),
  }
}
