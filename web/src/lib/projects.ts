import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import type { SetupGuide } from './sourcemaps'

export type Platform = 'javascript' | 'node' | 'python' | 'go' | 'java' | 'other'

export interface Project {
  id: number
  slug: string
  name: string
  platform: Platform
  scrub_data: boolean
  created_at: string
  received_events: number
  first_event_at: string | null
  last_event_at: string | null
}

export interface RateLimit {
  count: number
  window_seconds: number
}

export interface ProjectKey {
  id: number
  label: string
  public_key: string
  dsn: string
  is_active: boolean
  rate_limit: RateLimit | null
  // null leaves spans and logs to the server's default.
  span_rate_limit: RateLimit | null
  log_rate_limit: RateLimit | null
  created_at: string
}

export type RateLimitField = 'rate_limit' | 'span_rate_limit' | 'log_rate_limit'

export const rateLimitKinds: { field: RateLimitField; label: string; unit: [string, string] }[] = [
  { field: 'rate_limit', label: 'Errors', unit: ['error', 'errors'] },
  { field: 'span_rate_limit', label: 'Spans', unit: ['span', 'spans'] },
  { field: 'log_rate_limit', label: 'Logs', unit: ['log', 'logs'] },
]

export const rateLimitWindows: { seconds: number; label: string }[] = [
  { seconds: 60, label: 'minute' },
  { seconds: 300, label: '5 minutes' },
  { seconds: 900, label: '15 minutes' },
  { seconds: 3600, label: 'hour' },
  { seconds: 86400, label: 'day' },
]

// describeRateLimit reads like "1,000 events per hour".
export function describeRateLimit(
  limit: RateLimit | null,
  [one, many]: [string, string] = ['event', 'events'],
): string {
  if (!limit) return 'No rate limit'
  const window =
    rateLimitWindows.find((w) => w.seconds === limit.window_seconds)?.label ??
    `${limit.window_seconds.toLocaleString()} seconds`
  return `${limit.count.toLocaleString()} ${limit.count === 1 ? one : many} per ${window}`
}

export interface Activity {
  errors: number
  traces: number
  logs: number
}

// describeActivity reads like "2 errors · 44 traces in 24h", leaving out what wasn't sent.
export function describeActivity(a: Activity): string {
  const parts = (
    [
      [a.errors, 'error', 'errors'],
      [a.traces, 'trace', 'traces'],
      [a.logs, 'log', 'logs'],
    ] as const
  )
    .filter(([n]) => n > 0)
    .map(([n, one, many]) => `${n.toLocaleString()} ${n === 1 ? one : many}`)
  return parts.length ? `${parts.join(' · ')} in 24h` : 'Nothing in 24h'
}

export const platforms: { value: Platform; label: string; description: string }[] = [
  { value: 'javascript', label: 'JavaScript', description: 'Browser apps' },
  { value: 'node', label: 'Node.js', description: 'Servers and scripts' },
  { value: 'python', label: 'Python', description: 'Any Python app' },
  { value: 'go', label: 'Go', description: 'Services and CLIs' },
  { value: 'java', label: 'Java', description: 'JVM services' },
  { value: 'other', label: 'Other', description: 'Any Sentry SDK' },
]

export function platformLabel(platform: string) {
  return platforms.find((p) => p.value === platform)?.label ?? platform
}

export function projectsQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects'],
    queryFn: () => api<Project[]>('GET', `/organizations/${orgSlug}/projects`),
  })
}

// projectsActivityQuery lists the projects with what each sent in the last 24 hours.
export function projectsActivityQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', 'activity'],
    queryFn: () =>
      api<(Project & { activity_24h: Activity })[]>(
        'GET',
        `/organizations/${orgSlug}/projects?activity=true`,
      ),
    refetchInterval: 60_000,
  })
}

export function projectQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug],
    queryFn: () => api<Project>('GET', `/organizations/${orgSlug}/projects/${projectSlug}`),
  })
}

export function sdkSetupQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug, 'sdk', 'setup'],
    queryFn: () =>
      api<SetupGuide[]>('GET', `/organizations/${orgSlug}/projects/${projectSlug}/sdk/setup`),
  })
}

export function projectKeysQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug, 'keys'],
    queryFn: () =>
      api<ProjectKey[]>('GET', `/organizations/${orgSlug}/projects/${projectSlug}/keys`),
  })
}

const projectBase = (orgSlug: string, projectSlug: string) =>
  `/organizations/${orgSlug}/projects/${projectSlug}`

export function createProject(orgSlug: string, body: Record<string, string>) {
  return api<Project>('POST', `/organizations/${orgSlug}/projects`, body)
}

export function updateProject(orgSlug: string, projectSlug: string, body: Record<string, unknown>) {
  return api<Project>('PATCH', projectBase(orgSlug, projectSlug), body)
}

export function deleteProject(orgSlug: string, projectSlug: string) {
  return api<void>('DELETE', projectBase(orgSlug, projectSlug))
}

export function createProjectKey(orgSlug: string, projectSlug: string, label: string) {
  return api<ProjectKey>('POST', `${projectBase(orgSlug, projectSlug)}/keys`, { label })
}

export function updateProjectKey(
  orgSlug: string,
  projectSlug: string,
  id: number,
  change: Partial<Pick<ProjectKey, 'label' | 'is_active' | RateLimitField>>,
) {
  return api<ProjectKey>('PATCH', `${projectBase(orgSlug, projectSlug)}/keys/${id}`, change)
}

export function deleteProjectKey(orgSlug: string, projectSlug: string, id: number) {
  return api<void>('DELETE', `${projectBase(orgSlug, projectSlug)}/keys/${id}`)
}
