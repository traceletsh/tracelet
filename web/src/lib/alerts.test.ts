import { describe, expect, it } from 'vitest'
import {
  type Channel,
  channelKind,
  channelNames,
  describeScope,
  describeTriggers,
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
  it('names what a rule alerts on', () => {
    expect(describeTriggers({ on_new_issue: true, on_regression: true })).toBe(
      'New issues and regressions',
    )
    expect(describeTriggers({ on_new_issue: true, on_regression: false })).toBe('New issues')
    expect(describeTriggers({ on_new_issue: false, on_regression: true })).toBe('Regressions')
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
  })
})
