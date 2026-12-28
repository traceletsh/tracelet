import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import type { Project } from './projects'

export type ChannelKind = 'slack' | 'webhook'

export interface Delivery {
  status: 'sent' | 'failed'
  error?: string
  at: string
}

export interface Channel {
  id: number
  name: string
  kind: ChannelKind
  url: string
  secret?: string
  created_at: string
  last_delivery: Delivery | null
}

export interface Rule {
  id: number
  name: string
  project_id: number | null
  on_new_issue: boolean
  on_regression: boolean
  enabled: boolean
  channel_ids: number[]
  created_at: string
}

export interface TestResult {
  ok: boolean
  error?: string
}

export interface WebhookVerification {
  signature_header: string
  delivery_header: string
  tolerance_seconds: number
  snippets: { language: string; label: string; code: string }[]
}

export const webhookVerificationQuery = queryOptions({
  queryKey: ['alerts', 'webhook-verification'],
  queryFn: () => api<WebhookVerification>('GET', '/alerts/webhook-verification'),
  staleTime: Number.POSITIVE_INFINITY,
})

export const channelKinds: {
  value: ChannelKind
  label: string
  urlLabel: string
  placeholder: string
  hint: string
}[] = [
  {
    value: 'slack',
    label: 'Slack',
    urlLabel: 'Incoming webhook URL',
    placeholder: 'https://hooks.slack.com/services/…',
    hint: 'In Slack, add the Incoming Webhooks app to a channel and paste its URL here.',
  },
  {
    value: 'webhook',
    label: 'Webhook',
    urlLabel: 'Endpoint URL',
    placeholder: 'https://example.com/tracelet',
    hint: 'Tracelet POSTs signed JSON here for every alert.',
  },
]

export function channelKind(kind: ChannelKind) {
  return channelKinds.find((k) => k.value === kind) ?? channelKinds[1]
}

export function channelsQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'alerts', 'channels'],
    queryFn: () => api<Channel[]>('GET', `/organizations/${orgSlug}/alerts/channels`),
  })
}

export function rulesQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'alerts', 'rules'],
    queryFn: () => api<Rule[]>('GET', `/organizations/${orgSlug}/alerts/rules`),
  })
}

// urlHost shows where a channel points without its secret path.
export function urlHost(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

// describeTriggers reads like "New issues and regressions".
export function describeTriggers(rule: Pick<Rule, 'on_new_issue' | 'on_regression'>): string {
  if (rule.on_new_issue && rule.on_regression) return 'New issues and regressions'
  if (rule.on_new_issue) return 'New issues'
  if (rule.on_regression) return 'Regressions'
  return 'Nothing'
}

// describeScope names the project a rule covers, or says it covers them all.
export function describeScope(projectId: number | null, projects: Project[]): string {
  if (projectId === null) return 'all projects'
  return projects.find((p) => p.id === projectId)?.name ?? 'a deleted project'
}

// channelNames lists a rule's channels, leaving out any since deleted.
export function channelNames(ids: number[], channels: Channel[]): string {
  const names = ids.flatMap((id) => channels.find((c) => c.id === id)?.name ?? [])
  return names.length ? names.join(', ') : 'no channels'
}
