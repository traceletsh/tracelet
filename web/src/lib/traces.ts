import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from './api'
import { parseList } from './issues'
import type { SetupGuide } from './sourcemaps'

export type SpanStatus = 'unset' | 'ok' | 'error'
export type SpanKind = 'internal' | 'server' | 'client' | 'producer' | 'consumer'

export interface TraceProject {
  id: number
  slug: string
  name: string
  platform: string
}

// TraceRow is one segment: a service's part of a trace, such as one request or page load.
export interface TraceRow {
  trace_id: string
  span_id: string
  name: string
  op: string | null
  status: SpanStatus
  status_message: string | null
  start: string
  duration_ms: number
  release: string | null
  environment: string | null
  spans: number
  errors: number
  project: TraceProject
}

export interface TracePage {
  traces: TraceRow[]
  next_cursor: string | null
}

export interface Span {
  span_id: string
  parent_span_id: string | null
  segment_id: string | null
  is_segment: boolean
  project_id: number
  name: string
  kind: SpanKind
  op: string | null
  status: SpanStatus
  status_message: string | null
  start: string
  duration_ms: number
  service: string | null
  release: string | null
  environment: string | null
  attributes: Record<string, unknown>
  events: { name: string; time: string; attributes?: Record<string, unknown> }[] | null
  links: { trace_id: string; span_id: string; attributes?: Record<string, unknown> }[] | null
  resource: Record<string, unknown> | null
  source: 'sentry' | 'otlp'
}

export interface TraceError {
  event_id: string
  issue_id: number
  short_id: string
  project_id: number
  span_id: string | null
  title: string
  level: string
  timestamp: string
}

export interface Trace {
  trace_id: string
  truncated: boolean
  spans: Span[]
  errors: TraceError[]
  projects: TraceProject[]
}

export type TracePeriod = '1h' | '24h' | '7d' | '14d' | '30d'

export const tracePeriods: { value: TracePeriod; label: string }[] = [
  { value: '1h', label: 'Last hour' },
  { value: '24h', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: '14d', label: 'Last 14 days' },
  { value: '30d', label: 'Last 30 days' },
]

export const defaultTracePeriod: TracePeriod = '24h'

export type TraceSort = 'start' | 'duration'

// Thresholds a list can start from, in milliseconds.
export const minDurations = [0, 100, 500, 1000, 3000] as const

export interface TraceFilters {
  projects: string[]
  environments: string[]
  releases: string[]
  period: TracePeriod
  status?: 'ok' | 'error'
  minDuration: number
  sort: TraceSort
  query?: string
}

export function parseTraceFilters(search: Record<string, unknown>): TraceFilters {
  const period = tracePeriods.find((p) => p.value === search.period)?.value ?? defaultTracePeriod
  const min = Number(search.min_duration)
  return {
    projects: parseList(search.project),
    environments: parseList(search.environment),
    releases: parseList(search.release),
    period,
    status: search.status === 'ok' || search.status === 'error' ? search.status : undefined,
    minDuration: (minDurations as readonly number[]).includes(min) ? min : 0,
    sort: search.sort === 'duration' ? 'duration' : 'start',
    query:
      typeof search.query === 'string' && search.query.trim() ? search.query.trim() : undefined,
  }
}

function traceParams(f: TraceFilters, cursor: string | null): URLSearchParams {
  const params = new URLSearchParams({ period: f.period, sort: f.sort })
  for (const p of f.projects) params.append('project', p)
  for (const e of f.environments) params.append('environment', e)
  for (const r of f.releases) params.append('release', r)
  if (f.status) params.set('status', f.status)
  if (f.minDuration) params.set('min_duration_ms', String(f.minDuration))
  if (f.query) params.set('query', f.query)
  if (cursor) params.set('cursor', cursor)
  return params
}

export function tracesQuery(orgSlug: string, filters: TraceFilters) {
  return infiniteQueryOptions({
    queryKey: ['organizations', orgSlug, 'traces', 'list', filters],
    queryFn: ({ pageParam }) =>
      api<TracePage>('GET', `/organizations/${orgSlug}/traces?${traceParams(filters, pageParam)}`),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
  })
}

export function traceQuery(orgSlug: string, traceId: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'traces', traceId],
    queryFn: () => api<Trace>('GET', `/organizations/${orgSlug}/traces/${traceId}`),
  })
}

// formatDuration keeps three significant digits at most, in the largest unit that fits.
export function formatDuration(ms: number): string {
  if (ms <= 0) return '0ms'
  if (ms < 1) return `${Math.round(ms * 1000)}µs`
  if (ms < 1000) return `${trim(ms)}ms`
  if (ms < 60_000) return `${trim(ms / 1000)}s`
  const minutes = Math.floor(ms / 60_000)
  const seconds = Math.round((ms % 60_000) / 1000)
  return seconds ? `${minutes}m ${seconds}s` : `${minutes}m`
}

// durationScale places a duration on a fixed logarithmic scale from 1ms to 10s, as a
// fraction of it: each tenfold step gets the same length, so fast and slow rows stay readable
// side by side, and a duration has the same length wherever it shows.
export const durationScaleMax = 10_000

export function durationScale(ms: number): number {
  const top = Math.log10(durationScaleMax)
  return Math.min(Math.max(Math.log10(Math.max(ms, 1)) / top, 0), 1)
}

function trim(n: number): string {
  return Number(n.toPrecision(n < 10 ? 2 : 3)).toString()
}

export interface WaterfallRow {
  span: Span
  depth: number
  // offset and width place the span's bar against the whole trace, as fractions of it.
  offset: number
  width: number
  children: number
}

export interface Waterfall {
  rows: WaterfallRow[]
  start: number
  durationMs: number
}

// waterfall orders spans as a tree, each followed by its children by start time. Spans whose
// parent is missing, such as one not sampled or from a service that sends nothing, start their
// own branch at the top level.
export function waterfall(spans: Span[]): Waterfall {
  if (!spans.length) return { rows: [], start: 0, durationMs: 0 }
  const starts = new Map(spans.map((s) => [s.span_id, new Date(s.start).getTime()]))
  const start = Math.min(...starts.values())
  const end = Math.max(...spans.map((s) => (starts.get(s.span_id) ?? 0) + s.duration_ms))
  const total = Math.max(end - start, 0.001)
  const byId = new Map(spans.map((s) => [s.span_id, s]))
  const children = new Map<string, Span[]>()
  const roots: Span[] = []
  for (const s of spans) {
    const parent = s.parent_span_id && s.parent_span_id !== s.span_id ? s.parent_span_id : null
    if (parent && byId.has(parent)) {
      const list = children.get(parent) ?? []
      list.push(s)
      children.set(parent, list)
    } else {
      roots.push(s)
    }
  }
  const byStart = (a: Span, b: Span) =>
    (starts.get(a.span_id) ?? 0) - (starts.get(b.span_id) ?? 0) ||
    a.span_id.localeCompare(b.span_id)
  const rows: WaterfallRow[] = []
  const seen = new Set<string>()
  const walk = (s: Span, depth: number) => {
    if (seen.has(s.span_id)) return
    seen.add(s.span_id)
    const kids = (children.get(s.span_id) ?? []).sort(byStart)
    rows.push({
      span: s,
      depth,
      offset: ((starts.get(s.span_id) ?? start) - start) / total,
      width: s.duration_ms / total,
      children: kids.length,
    })
    for (const k of kids) walk(k, depth + 1)
  }
  for (const r of roots.sort(byStart)) walk(r, 0)
  // Spans in a parent cycle have no root; they still show, at the top level.
  for (const s of [...spans].sort(byStart)) walk(s, 0)
  return { rows, start, durationMs: end - start }
}

// visibleRows leaves out the descendants of collapsed spans.
export function visibleRows(rows: WaterfallRow[], collapsed: Set<string>): WaterfallRow[] {
  const out: WaterfallRow[] = []
  let hideBelow = Number.POSITIVE_INFINITY
  for (const row of rows) {
    if (row.depth > hideBelow) continue
    hideBelow = Number.POSITIVE_INFINITY
    out.push(row)
    if (collapsed.has(row.span.span_id) && row.children) hideBelow = row.depth
  }
  return out
}

export interface FailureMark {
  // origin marks where a failure starts: a span errors were reported in, or a failed span none
  // of whose descendants failed. Its failed ancestors are left unmarked.
  origin: boolean
  // inside says a descendant failed or reported an error, for when the span is collapsed.
  inside: boolean
}

export function failureMarks(
  rows: WaterfallRow[],
  errorSpans: Set<string>,
): Map<string, FailureMark> {
  const marks = new Map<string, FailureMark>()
  // Rows are in depth-first order, so walking them backwards meets a span's subtree just
  // before the span. below[d] holds whether anything at depth d or deeper, in the subtree
  // being gathered, failed.
  const below: boolean[] = []
  for (let i = rows.length - 1; i >= 0; i--) {
    const { span, depth } = rows[i]
    const inside = below[depth + 1] ?? false
    below.length = depth + 1
    const reported = errorSpans.has(span.span_id)
    const failed = reported || span.status === 'error'
    marks.set(span.span_id, { origin: reported || (failed && !inside), inside })
    below[depth] = (below[depth] ?? false) || failed || inside
  }
  return marks
}

// Colors tell a trace's projects apart, in the order they first appear; the same series colors
// as tag breakdowns.
export const projectColors = [
  'bg-series-1',
  'bg-series-2',
  'bg-series-3',
  'bg-series-4',
  'bg-series-5',
]

export function projectColor(projects: TraceProject[], projectId: number): string {
  const i = projects.findIndex((p) => p.id === projectId)
  return projectColors[Math.max(i, 0) % projectColors.length]
}

// OtelTransport is how to send over one OTLP transport, with a guide for each language.
export interface OtelTransport {
  id: string
  label: string
  guides: SetupGuide[]
}

export interface OtelSetup {
  transports: OtelTransport[]
}

export function otelSetupQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug, 'otel', 'setup'],
    queryFn: () =>
      api<OtelSetup>('GET', `/organizations/${orgSlug}/projects/${projectSlug}/otel/setup`),
  })
}
