import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import type { Project } from './projects'

export type ChannelKind = 'slack' | 'discord' | 'email' | 'webhook'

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
  on_spike: boolean
  spike_events: number | null
  spike_minutes: number | null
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
    value: 'discord',
    label: 'Discord',
    urlLabel: 'Webhook URL',
    placeholder: 'https://discord.com/api/webhooks/…',
    hint: "In Discord, open the channel's settings, create a webhook under Integrations and paste its URL here.",
  },
  {
    value: 'email',
    label: 'Email',
    urlLabel: 'Recipients',
    placeholder: 'sam@example.com, oncall@example.com',
    hint: 'Tracelet emails each alert to these addresses, up to 10.',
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
  return channelKinds.find((k) => k.value === kind) ?? channelKinds[channelKinds.length - 1]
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

// Email channels keep their recipients as a mailto: URL, which people never need to see.
export function recipients(url: string): string[] {
  if (!url.startsWith('mailto:')) return []
  return decodeURIComponent(url.slice('mailto:'.length))
    .split(',')
    .map((a) => a.trim())
    .filter(Boolean)
}

export function mailtoURL(input: string): string {
  const list = input
    .split(/[\s,;]+/)
    .map((a) => a.trim())
    .filter(Boolean)
  return `mailto:${list.join(',')}`
}

// channelTarget shows where a channel sends: the recipients of an email channel, or the host of
// any other, leaving out the secret path.
export function channelTarget(c: Pick<Channel, 'kind' | 'url'>): string {
  return c.kind === 'email' ? recipients(c.url).join(', ') : urlHost(c.url)
}

// describeTriggers reads like "New issues, regressions and spikes of 100 events in 10 minutes".
export function describeTriggers(
  rule: Pick<
    Rule,
    'on_new_issue' | 'on_regression' | 'on_spike' | 'spike_events' | 'spike_minutes'
  >,
): string {
  const parts: string[] = []
  if (rule.on_new_issue) parts.push('new issues')
  if (rule.on_regression) parts.push('regressions')
  if (rule.on_spike) {
    parts.push(
      `spikes of ${plural(rule.spike_events ?? 0, 'event')} in ${plural(rule.spike_minutes ?? 0, 'minute')}`,
    )
  }
  if (!parts.length) return 'Nothing'
  const text =
    parts.length === 1 ? parts[0] : `${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}`
  return text[0].toUpperCase() + text.slice(1)
}

function plural(n: number, word: string): string {
  return `${n.toLocaleString('en')} ${word}${n === 1 ? '' : 's'}`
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

const alertsBase = (orgSlug: string) => `/organizations/${orgSlug}/alerts`

export function createChannel(orgSlug: string, body: Record<string, unknown>) {
  return api<Channel>('POST', `${alertsBase(orgSlug)}/channels`, body)
}

export function updateChannel(orgSlug: string, id: number, body: Record<string, unknown>) {
  return api<Channel>('PATCH', `${alertsBase(orgSlug)}/channels/${id}`, body)
}

export function testChannel(orgSlug: string, id: number) {
  return api<TestResult>('POST', `${alertsBase(orgSlug)}/channels/${id}/test`)
}

export function deleteChannel(orgSlug: string, id: number) {
  return api<void>('DELETE', `${alertsBase(orgSlug)}/channels/${id}`)
}

export function createRule(orgSlug: string, body: Record<string, unknown>) {
  return api<Rule>('POST', `${alertsBase(orgSlug)}/rules`, body)
}

export function updateRule(orgSlug: string, id: number, body: Record<string, unknown>) {
  return api<Rule>('PATCH', `${alertsBase(orgSlug)}/rules/${id}`, body)
}

export function deleteRule(orgSlug: string, id: number) {
  return api<void>('DELETE', `${alertsBase(orgSlug)}/rules/${id}`)
}
