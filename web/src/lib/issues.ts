import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from './api'

export type IssueStatus = 'unresolved' | 'resolved' | 'ignored'
export type IssueSort = 'last_seen' | 'first_seen' | 'events' | 'users'
export type Level = 'fatal' | 'error' | 'warning' | 'info' | 'debug'
export type IssuePriority = 'high' | 'medium' | 'low'

export interface Issue {
  id: number
  short_id: string
  number: number
  project: { id: number; slug: string; name: string; platform: string }
  type: 'error' | 'default'
  title: string
  culprit: string
  level: Level
  priority: IssuePriority
  platform: string
  metadata: { type?: string; value?: string; filename?: string; function?: string }
  status: IssueStatus
  resolved_at: string | null
  resolved_in_release: string | null
  // Events from releases first seen after resolving reopen it.
  resolved_in_next_release: boolean
  regressed_at: string | null
  assignee: Assignee | null
  // On an ignored issue that comes back on its own: at a time, or once it has this many events
  // or users in all, whichever comes first.
  snooze: { until: string | null; events: number | null; users: number | null } | null
  first_seen_at: string
  last_seen_at: string
  events: number
  users: number
  first_release: string | null
  last_release: string | null
  stats_24h: number[]
  // With a list's period other than all time: events and users within it, and events per hour
  // over it, oldest first, ending with the current hour.
  period_events?: number
  period_users?: number
  period_hourly?: number[]
  // Only on a single issue: events per hour over the last 30 days, oldest first, ending with
  // the current hour.
  hourly_30d?: number[]
}

export interface Assignee {
  id: number
  name: string
  email: string
}

export interface IssuePage {
  issues: Issue[]
  next_cursor: string | null
  // Only on the first page: how many issues each status tab holds under the other filters.
  counts?: Record<IssueStatus, number>
}

export type Period = '24h' | '7d' | '14d' | '30d' | '90d' | 'all'

export const periods: { value: Period; label: string; days: number }[] = [
  { value: '24h', label: 'Last 24 hours', days: 1 },
  { value: '7d', label: 'Last 7 days', days: 7 },
  { value: '14d', label: 'Last 14 days', days: 14 },
  { value: '30d', label: 'Last 30 days', days: 30 },
  { value: '90d', label: 'Last 90 days', days: 90 },
  { value: 'all', label: 'All time', days: 0 },
]

export const defaultPeriod: Period = '14d'

// IssueFilters are a list's filters. The scope (projects, environments, releases and period)
// says where and when to look and is shared by pages; the rest picks issues within it.
// Empty lists mean no filter.
export interface IssueFilters {
  projects: string[]
  environments: string[]
  releases: string[]
  period: Period
  status: IssueStatus | 'all'
  priorities: IssuePriority[]
  // "me", "none" or a member's user ID; absent for anyone.
  assignee?: string
  sort: IssueSort
  query?: string
}

export const scopeKeys = ['project', 'environment', 'release', 'period'] as const

// In the URL, lists are one comma-separated value, as in project=shop,worker.
export function parseList(value: unknown): string[] {
  if (typeof value === 'number') return [String(value)]
  if (typeof value !== 'string') return []
  return [
    ...new Set(
      value
        .split(',')
        .map((v) => v.trim())
        .filter(Boolean),
    ),
  ]
}

export function listParam(values: string[]): string | undefined {
  return values.length ? values.join(',') : undefined
}

export const statusFilters: { value: IssueFilters['status']; label: string }[] = [
  { value: 'unresolved', label: 'Unresolved' },
  { value: 'resolved', label: 'Resolved' },
  { value: 'ignored', label: 'Ignored' },
  { value: 'all', label: 'All' },
]

export const priorities: { value: IssuePriority; label: string }[] = [
  { value: 'high', label: 'High' },
  { value: 'medium', label: 'Medium' },
  { value: 'low', label: 'Low' },
]

const priorityOrder = priorities.map((p) => p.value)

// New issues take their priority from their level, so low priority is mostly info and debug
// messages: rarely problems to fix, and the list starts without them.
export const defaultPriorities: IssuePriority[] = ['high', 'medium']

// In the URL, priorities are one comma-separated value ("high,medium"), "all" once cleared, or
// absent for the default.
export function parsePriorities(value: unknown): IssuePriority[] {
  if (value === 'all') return []
  if (typeof value !== 'string') return defaultPriorities
  const picked = priorityOrder.filter((p) => value.split(',').includes(p))
  return picked.length ? picked : defaultPriorities
}

export function prioritiesParam(picked: IssuePriority[]): string | undefined {
  if (picked.join() === defaultPriorities.join()) return undefined
  return picked.length ? picked.join(',') : 'all'
}

export const sorts: { value: IssueSort; label: string }[] = [
  { value: 'last_seen', label: 'Last seen' },
  { value: 'first_seen', label: 'First seen' },
  { value: 'events', label: 'Events' },
  { value: 'users', label: 'Users' },
]

// parseIssueFilters reads the list's filters from the URL, falling back to defaults for
// anything missing or unknown, so an old or hand-edited link still opens.
export function parseIssueFilters(search: Record<string, unknown>): IssueFilters {
  const text = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : undefined)
  const status = statusFilters.find((s) => s.value === search.status)?.value ?? 'unresolved'
  const sort = sorts.find((s) => s.value === search.sort)?.value ?? 'last_seen'
  return {
    projects: parseList(search.project),
    environments: parseList(search.environment),
    releases: parseList(search.release),
    period: periods.find((p) => p.value === search.period)?.value ?? defaultPeriod,
    status,
    priorities: parsePriorities(search.priority),
    assignee: parseAssignee(search.assignee),
    sort,
    query: text(search.query),
  }
}

function parseAssignee(value: unknown): string | undefined {
  const v = typeof value === 'number' ? String(value) : value
  if (v === 'me' || v === 'none') return v
  return typeof v === 'string' && /^[1-9]\d*$/.test(v) ? v : undefined
}

export function issuesQuery(orgSlug: string, filters: IssueFilters) {
  return infiniteQueryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'list', filters],
    queryFn: ({ pageParam }) => {
      const params = new URLSearchParams({ status: filters.status, sort: filters.sort })
      for (const [name, values] of [
        ['project', filters.projects],
        ['environment', filters.environments],
        ['release', filters.releases],
        ['priority', filters.priorities],
      ] as const) {
        for (const v of values) params.append(name, v)
      }
      if (filters.period !== 'all') params.set('period', filters.period)
      if (filters.assignee) params.set('assignee', filters.assignee)
      if (filters.query) params.set('query', filters.query)
      if (pageParam) params.set('cursor', pageParam)
      return api<IssuePage>('GET', `/organizations/${orgSlug}/issues?${params}`)
    },
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
  })
}

export function issueQuery(orgSlug: string, issueId: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'detail', issueId],
    queryFn: () => api<Issue>('GET', `/organizations/${orgSlug}/issues/${issueId}`),
  })
}

export interface Frame {
  filename?: string
  abs_path?: string
  module?: string
  function?: string
  package?: string
  lineno?: number
  colno?: number
  in_app?: boolean
  context_line?: string
  pre_context?: string[]
  post_context?: string[]
  vars?: Record<string, unknown>
  source_map?: { status: SourceMapStatus; url?: string }
}

export type SourceMapStatus =
  'resolved' | 'not_found' | 'map_missing' | 'map_invalid' | 'no_mapping' | 'no_location' | 'error'

export interface Stacktrace {
  frames: Frame[]
  // raw_frames are the frames as the SDK sent them, kept when source maps changed some.
  raw_frames?: Frame[]
}

const unmapped: Record<Exclude<SourceMapStatus, 'resolved'>, { label: string; reason: string }> = {
  not_found: {
    label: 'No source map',
    reason: "No uploaded file matches this frame's debug ID, or its release and URL.",
  },
  map_missing: {
    label: 'Map missing',
    reason: 'The minified file was uploaded without its source map.',
  },
  map_invalid: { label: 'Map unreadable', reason: 'The uploaded source map could not be read.' },
  no_mapping: {
    label: 'Not in map',
    reason: 'The source map has no mapping for this line and column.',
  },
  no_location: { label: 'No position', reason: 'The frame has no line and column to look up.' },
  error: {
    label: 'Lookup failed',
    reason: 'Uploaded files could not be read when this event was processed.',
  },
}

// unmappedFrame says why a source map did not map the frame, for frames one was looked up for.
export function unmappedFrame(frame: Frame): { label: string; reason: string } | null {
  const status = frame.source_map?.status
  if (!status || status === 'resolved') return null
  return unmapped[status] ?? null
}

export interface Exception {
  type?: string
  value?: string
  module?: string
  mechanism?: { type?: string; handled?: boolean; synthetic?: boolean }
  stacktrace?: Stacktrace
}

export interface Breadcrumb {
  timestamp: string
  type?: string
  category?: string
  message?: string
  level?: Level
  data?: Record<string, unknown>
}

export interface EventData {
  event_id: string
  timestamp: string
  received: string
  platform: string
  level: Level
  logger?: string
  message?: string
  exceptions?: Exception[]
  // root_cause names the event by its first exception, what went wrong; the others wrap it.
  root_cause?: boolean
  stacktrace?: Stacktrace
  release?: string
  environment?: string
  server_name?: string
  transaction?: string
  user?: {
    id?: string
    email?: string
    username?: string
    name?: string
    ip_address?: string
    segment?: string
    data?: Record<string, unknown>
  }
  tags?: Record<string, string>
  contexts?: Record<string, unknown>
  request?: {
    url?: string
    method?: string
    query_string?: string
    headers?: Record<string, string>
    cookies?: string
    data?: unknown
    env?: Record<string, string>
  }
  breadcrumbs?: Breadcrumb[]
  fingerprint?: string[]
  trace_id?: string
  span_id?: string
  sdk?: { name?: string; version?: string }
  extra?: Record<string, unknown>
}

export interface IssueEvent {
  id: string
  issue_id: number
  received_at: string
  older_id: string | null
  newer_id: string | null
  position: number
  total: number
  event: EventData
}

export function issueEventQuery(orgSlug: string, issueId: string, eventId: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'detail', issueId, 'events', eventId],
    queryFn: () =>
      api<IssueEvent>('GET', `/organizations/${orgSlug}/issues/${issueId}/events/${eventId}`),
  })
}

export interface Release {
  version: string
  first_seen_at: string
  last_seen_at: string
}

export function releasesQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug, 'releases'],
    queryFn: () =>
      api<Release[]>('GET', `/organizations/${orgSlug}/projects/${projectSlug}/releases`),
  })
}

export function environmentsQuery(orgSlug: string, projects: string[]) {
  const params = new URLSearchParams()
  for (const p of projects) params.append('project', p)
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'environments', projects],
    queryFn: () => api<string[]>('GET', `/organizations/${orgSlug}/environments?${params}`),
  })
}

export function organizationReleasesQuery(orgSlug: string, projects: string[], query: string) {
  const params = new URLSearchParams({ query })
  for (const p of projects) params.append('project', p)
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'releases', projects, query],
    queryFn: () => api<Release[]>('GET', `/organizations/${orgSlug}/releases?${params}`),
  })
}

export interface ProjectOverview {
  unresolved: number
  high_priority: number
  regressed: number
  // Issues first seen in the last 7 days, whatever their status.
  new_7d: number
  // Events per hour over the last 14 days, oldest first, ending with the current hour.
  hourly_14d: number[]
}

export function projectOverviewQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug, 'overview'],
    queryFn: () =>
      api<ProjectOverview>('GET', `/organizations/${orgSlug}/projects/${projectSlug}/overview`),
  })
}

export const topIssuesShown = 5

// topIssuesQuery fetches the project's most recently seen unresolved issues of high and medium
// priority, for its overview.
export function topIssuesQuery(orgSlug: string, projectSlug: string) {
  const params = new URLSearchParams({ project: projectSlug, limit: String(topIssuesShown) })
  for (const p of defaultPriorities) params.append('priority', p)
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'top', projectSlug],
    queryFn: () => api<IssuePage>('GET', `/organizations/${orgSlug}/issues?${params}`),
  })
}

// IssueChange changes the status, priority or assignee; what is left out stays as it is.
export interface IssueChange {
  status?: IssueStatus
  resolved_in_release?: string
  resolved_in_next_release?: boolean
  // With status ignored: bring the issue back at a time, or after this many more events or
  // users.
  snooze?: Snooze
  priority?: IssuePriority
  // A member's user ID, or null to unassign.
  assignee?: number | null
}

export interface Snooze {
  until?: string
  events?: number
  users?: number
}

// snoozes are the ways offered to ignore an issue for a while.
export const snoozes: { label: string; hours?: number; events?: number; users?: number }[] = [
  { label: 'For an hour', hours: 1 },
  { label: 'For a day', hours: 24 },
  { label: 'For a week', hours: 24 * 7 },
  { label: 'Until 10 more events', events: 10 },
  { label: 'Until 100 more events', events: 100 },
  { label: 'Until 10 more users', users: 10 },
]

export function snoozeFrom(choice: (typeof snoozes)[number], now: Date = new Date()): Snooze {
  if (choice.hours)
    return { until: new Date(now.getTime() + choice.hours * 3_600_000).toISOString() }
  return { events: choice.events, users: choice.users }
}

// snoozeText says when an ignored issue comes back, as in "until 3 more events or Fri 14:00".
export function snoozeText(issue: Pick<Issue, 'snooze' | 'events' | 'users'>): string | null {
  const s = issue.snooze
  if (!s) return null
  const parts: string[] = []
  if (s.events) {
    const left = Math.max(1, s.events - issue.events)
    parts.push(`${left.toLocaleString()} more ${left === 1 ? 'event' : 'events'}`)
  }
  if (s.users) {
    const left = Math.max(1, s.users - issue.users)
    parts.push(`${left.toLocaleString()} more ${left === 1 ? 'user' : 'users'}`)
  }
  if (s.until) {
    parts.push(
      new Date(s.until).toLocaleString(undefined, {
        weekday: 'short',
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      }),
    )
  }
  return parts.length ? `until ${parts.join(' or ')}` : null
}

export function updateIssue(orgSlug: string, issueId: number, change: IssueChange) {
  return api<Issue>('PATCH', `/organizations/${orgSlug}/issues/${issueId}`, change)
}

export function updateIssues(orgSlug: string, ids: number[], change: IssueChange) {
  return api<{ updated: number }>('PATCH', `/organizations/${orgSlug}/issues`, {
    ids,
    ...change,
  })
}

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })

// formatCount keeps counts short in lists: 999, 1.2K, 3.4M.
export function formatCount(n: number): string {
  return n < 1000 ? String(n) : compact.format(n)
}

// splitTitle separates an error title into its type and message, "TypeError" and "x is not a
// function", so the type can stand out.
export function splitTitle(issue: Pick<Issue, 'type' | 'title' | 'metadata'>): {
  type: string
  message: string
} {
  const type = issue.metadata.type
  if (issue.type === 'error' && type && issue.title.startsWith(`${type}: `)) {
    return { type, message: issue.title.slice(type.length + 2) }
  }
  if (issue.type === 'error' && type && issue.title === type) return { type, message: '' }
  return { type: '', message: issue.title }
}

export type FrameRow =
  | { kind: 'frame'; frame: Frame; index: number }
  | { kind: 'library'; frames: { frame: Frame; index: number }[] }

// stackRows lists frames most recent call first, the way people read a stack trace. When the
// trace has frames of the app's own code, runs of library frames fold into one row each;
// without any, every frame shows, since library code is then all there is to see.
export function stackRows(frames: Frame[], showAll = false): FrameRow[] {
  const ordered = frames.map((frame, index) => ({ frame, index })).reverse()
  const hasInApp = frames.some((f) => f.in_app)
  if (showAll || !hasInApp) return ordered.map((f) => ({ kind: 'frame', ...f }))
  const rows: FrameRow[] = []
  for (const f of ordered) {
    const prev = rows[rows.length - 1]
    if (f.frame.in_app) rows.push({ kind: 'frame', ...f })
    else if (prev?.kind === 'library') prev.frames.push(f)
    else rows.push({ kind: 'library', frames: [f] })
  }
  return rows
}

// frameLocation names where a frame is: its file, or its module when there is no file.
export function frameLocation(frame: Frame): string {
  return frame.filename || frame.abs_path || frame.module || frame.package || '<unknown>'
}

export function hasContext(frame: Frame): boolean {
  return !!frame.context_line || !!frame.vars
}

// contextLines numbers a frame's source lines around the one that ran.
export function contextLines(
  frame: Frame,
): { number: number | null; text: string; current: boolean }[] {
  if (frame.context_line === undefined) return []
  const pre = frame.pre_context ?? []
  const post = frame.post_context ?? []
  const at = frame.lineno ?? null
  const number = (offset: number) => (at === null ? null : at + offset)
  return [
    ...pre.map((text, i) => ({ number: number(i - pre.length), text, current: false })),
    { number: at, text: frame.context_line, current: true },
    ...post.map((text, i) => ({ number: number(i + 1), text, current: false })),
  ]
}

// formatValue shows any JSON value in one line: strings as they are, the rest as JSON.
export function formatValue(value: unknown): string {
  if (typeof value === 'string') return value
  if (value === null || value === undefined) return ''
  return JSON.stringify(value)
}

export interface DayCount {
  day: Date
  count: number
}

// localDays adds up hourly counts, the last of them for the hour containing now, into the
// viewer's calendar days, oldest first and ending today. The first day may be partly covered.
export function localDays(hourly: number[], days: number, now: Date = new Date()): DayCount[] {
  const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate())
  const today = startOfDay(now)
  const out: DayCount[] = []
  for (let i = days - 1; i >= 0; i--) {
    out.push({
      day: new Date(today.getFullYear(), today.getMonth(), today.getDate() - i),
      count: 0,
    })
  }
  const currentHour = new Date(now)
  currentHour.setMinutes(0, 0, 0)
  hourly.forEach((count, i) => {
    if (!count) return
    const at = new Date(currentHour.getTime() - (hourly.length - 1 - i) * 3600_000)
    const day = startOfDay(at).getTime()
    const bucket = out.find((d) => d.day.getTime() === day)
    if (bucket) bucket.count += count
  })
  return out
}

export function dayLabel(day: Date, daysAgo: number): string {
  if (daysAgo === 0) return 'today'
  if (daysAgo === 1) return 'yesterday'
  return day.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' })
}

// beforeEvent says how long before the event something happened, e.g. "2.1s before", or after
// it for breadcrumbs an SDK recorded late.
export function beforeEvent(at: string, event: string): string {
  const ms = new Date(event).getTime() - new Date(at).getTime()
  const abs = Math.abs(ms)
  let span: string
  if (abs < 1000) span = `${abs}ms`
  else if (abs < 60_000) span = `${(abs / 1000).toFixed(abs < 10_000 ? 1 : 0)}s`
  else if (abs < 3600_000)
    span = `${Math.floor(abs / 60_000)}m ${Math.floor((abs % 60_000) / 1000)}s`
  else span = `${Math.floor(abs / 3600_000)}h ${Math.floor((abs % 3600_000) / 60_000)}m`
  if (ms === 0) return 'at the event'
  return `${span} ${ms > 0 ? 'before' : 'after'}`
}

const extensionLanguages: Record<string, string> = {
  py: 'python',
  go: 'go',
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'javascript',
  ts: 'javascript',
  tsx: 'javascript',
}

const platformLanguages: Record<string, string> = {
  python: 'python',
  go: 'go',
  javascript: 'javascript',
  node: 'javascript',
}

// frameLanguage picks the grammar to color a frame's source with: from its file's extension,
// else from the event's platform.
export function frameLanguage(frame: Frame, platform: string): string {
  const file = frame.filename || frame.abs_path || ''
  const ext = file.includes('.') ? file.slice(file.lastIndexOf('.') + 1).toLowerCase() : ''
  return extensionLanguages[ext] ?? platformLanguages[platform] ?? 'text'
}

// mainException is the exception an event is named after: the one raised, the last of the
// chain, or the first cause for events named by their root cause.
export function mainException(event: EventData): Exception | undefined {
  const exceptions = event.exceptions ?? []
  return event.root_cause ? exceptions[0] : exceptions[exceptions.length - 1]
}

// mainFrames are the frames of the main exception. A root cause without any takes those of the
// nearest exception wrapping it, raised where the cause was caught.
export function mainFrames(event: EventData): Frame[] {
  let frames = mainException(event)?.stacktrace?.frames ?? []
  if (frames.length === 0 && event.root_cause) {
    const wrapper = event.exceptions?.slice(1).find((x) => x.stacktrace?.frames?.length)
    frames = wrapper?.stacktrace?.frames ?? []
  }
  return frames.length > 0 ? frames : (event.stacktrace?.frames ?? [])
}
