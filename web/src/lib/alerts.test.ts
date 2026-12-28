import { describe, expect, it } from 'vitest'
import {
  type Channel,
  channelKind,
  channelNames,
  channelTarget,
  describeScope,
  describeTriggers,
  mailtoURL,
  recipients,
  urlHost,
} from './alerts'
import type { Project } from './projects'

const channel = (id: number, name: string): Channel => ({
  id,
  name,
  kind: 'slack',
  url: 'https://hooks.slack.com/services/T/B/x',
  created_at: '2026-12-28T00:00:00Z',
  last_delivery: null,
})

describe('describeTriggers', () => {
  const rule = { on_spike: false, spike_events: null, spike_minutes: null }
  it('names what a rule alerts on', () => {
    expect(describeTriggers({ ...rule, on_new_issue: true, on_regression: true })).toBe(
      'New issues and regressions',
    )
    expect(describeTriggers({ ...rule, on_new_issue: true, on_regression: false })).toBe(
      'New issues',
    )
    expect(describeTriggers({ ...rule, on_new_issue: false, on_regression: true })).toBe(
      'Regressions',
    )
  })
  it('gives the spike threshold', () => {
    const spike = { on_spike: true, spike_events: 1000, spike_minutes: 1 }
    expect(describeTriggers({ ...spike, on_new_issue: true, on_regression: true })).toBe(
      'New issues, regressions and spikes of 1,000 events in 1 minute',
    )
    expect(describeTriggers({ ...spike, on_new_issue: false, on_regression: false })).toBe(
      'Spikes of 1,000 events in 1 minute',
    )
  })
})

describe('email recipients', () => {
  it('turns typed addresses into a mailto URL and back', () => {
    const url = mailtoURL(' sam@example.com, ops@example.com;dev@example.com\n')
    expect(url).toBe('mailto:sam@example.com,ops@example.com,dev@example.com')
    expect(recipients(url)).toEqual(['sam@example.com', 'ops@example.com', 'dev@example.com'])
    expect(recipients('mailto:sam@example.com,%20ops@example.com')).toEqual([
      'sam@example.com',
      'ops@example.com',
    ])
    expect(recipients('https://example.com')).toEqual([])
  })
  it('shows recipients instead of a host for email channels', () => {
    expect(channelTarget({ kind: 'email', url: 'mailto:a@x.io,b@x.io' })).toBe('a@x.io, b@x.io')
    expect(channelTarget({ kind: 'discord', url: 'https://discord.com/api/webhooks/1/x' })).toBe(
      'discord.com',
    )
  })
})

describe('describeScope', () => {
  const projects = [{ id: 1, name: 'Shop' }] as Project[]
  it('names the project or says all of them', () => {
    expect(describeScope(null, projects)).toBe('all projects')
    expect(describeScope(1, projects)).toBe('Shop')
    expect(describeScope(9, projects)).toBe('a deleted project')
  })
})

describe('channelNames', () => {
  it('lists the channels that still exist', () => {
    const channels = [channel(1, '#alerts'), channel(2, 'Pager')]
    expect(channelNames([1, 2], channels)).toBe('#alerts, Pager')
    expect(channelNames([2, 3], channels)).toBe('Pager')
    expect(channelNames([3], channels)).toBe('no channels')
  })
})

describe('urlHost', () => {
  it('hides the secret path of a channel URL', () => {
    expect(urlHost('https://hooks.slack.com/services/T/B/secret')).toBe('hooks.slack.com')
    expect(urlHost('http://10.0.0.5:8000/hook')).toBe('10.0.0.5:8000')
    expect(urlHost('not a url')).toBe('not a url')
  })
})

describe('channelKind', () => {
  it('describes each kind', () => {
    expect(channelKind('slack').label).toBe('Slack')
    expect(channelKind('webhook').urlLabel).toBe('Endpoint URL')
    expect(channelKind('discord').label).toBe('Discord')
    expect(channelKind('email').urlLabel).toBe('Recipients')
  })
})
