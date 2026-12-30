import { describe, expect, it } from 'vitest'
import {
  beforeEvent,
  contextLines,
  type Frame,
  formatCount,
  formatValue,
  frameLanguage,
  type Issue,
  listParam,
  localDays,
  mainException,
  mainFrames,
  parseIssueFilters,
  parseList,
  parsePriorities,
  prioritiesParam,
  snoozeFrom,
  snoozes,
  snoozeText,
  splitTitle,
  stackRows,
} from './issues'

function issue(over: Partial<Issue> = {}): Issue {
  return {
    id: 1,
    short_id: 'SHOP-1',
    number: 1,
    project: { id: 1, slug: 'shop', name: 'Shop', platform: 'python' },
    type: 'error',
    title: 'ValueError: bad coupon',
    culprit: 'app in checkout',
    level: 'error',
    priority: 'high',
    platform: 'python',
    metadata: { type: 'ValueError', value: 'bad coupon' },
    status: 'unresolved',
    resolved_at: null,
    resolved_in_release: null,
    resolved_in_next_release: false,
    regressed_at: null,
    assignee: null,
    snooze: null,
    first_seen_at: '2026-12-17T12:00:00Z',
    last_seen_at: '2026-12-20T11:55:00Z',
    events: 42,
    users: 7,
    first_release: null,
    last_release: null,
    stats_24h: [],
    ...over,
  }
}

describe('splitTitle', () => {
  it('separates the error type from its message', () => {
    expect(splitTitle(issue())).toEqual({ type: 'ValueError', message: 'bad coupon' })
    expect(splitTitle(issue({ title: 'ValueError' }))).toEqual({ type: 'ValueError', message: '' })
  })

  it('keeps messages and unusual titles whole', () => {
    expect(
      splitTitle(issue({ type: 'default', title: 'User 41 not found', metadata: {} })),
    ).toEqual({
      type: '',
      message: 'User 41 not found',
    })
    expect(splitTitle(issue({ title: 'something else' }))).toEqual({
      type: '',
      message: 'something else',
    })
  })
})

describe('priority filter', () => {
  it('reads priorities from the URL in order', () => {
    expect(parsePriorities(undefined)).toEqual(['high', 'medium'])
    expect(parsePriorities('low')).toEqual(['low'])
    expect(parsePriorities('low,high,urgent')).toEqual(['high', 'low'])
    expect(parsePriorities('urgent')).toEqual(['high', 'medium'])
    expect(parsePriorities('all')).toEqual([])
  })

  it('keeps the default out of the URL', () => {
    expect(prioritiesParam(['high', 'medium'])).toBeUndefined()
    expect(prioritiesParam(['medium'])).toBe('medium')
    expect(prioritiesParam([])).toBe('all')
  })
})

describe('lists in the URL', () => {
  it('reads comma-separated values once each', () => {
    expect(parseList('shop, worker,,shop')).toEqual(['shop', 'worker'])
    expect(parseList(2)).toEqual(['2'])
    expect(parseList(undefined)).toEqual([])
  })

  it('leaves an empty list out', () => {
    expect(listParam(['shop', 'worker'])).toBe('shop,worker')
    expect(listParam([])).toBeUndefined()
  })
})

describe('snoozes', () => {
  it('turns a choice into a time or counts', () => {
    const now = new Date('2026-12-20T12:00:00Z')
    expect(snoozeFrom(snoozes[1], now)).toEqual({ until: '2026-12-21T12:00:00.000Z' })
    expect(snoozeFrom(snoozes[3], now)).toEqual({ events: 10, users: undefined })
  })

  it('says how much is left before an issue comes back', () => {
    expect(snoozeText(issue())).toBeNull()
    expect(snoozeText(issue({ snooze: { until: null, events: 52, users: 8 } }))).toBe(
      'until 10 more events or 1 more user',
    )
    // Counts reached between refreshes still read as one more.
    expect(snoozeText(issue({ snooze: { until: null, events: 40, users: null } }))).toBe(
      'until 1 more event',
    )
    expect(
      snoozeText(issue({ snooze: { until: '2026-12-21T12:00:00Z', events: null, users: null } })),
    ).toMatch(/^until \S/)
  })
})

describe('parseIssueFilters', () => {
  const defaults = {
    projects: [],
    environments: [],
    releases: [],
    period: '14d',
    status: 'unresolved',
    priorities: ['high', 'medium'],
    sort: 'last_seen',
  }

  it('falls back to defaults for missing or unknown values', () => {
    expect(parseIssueFilters({})).toEqual(defaults)
    expect(
      parseIssueFilters({
        status: 'open',
        priority: 'loud',
        sort: 'title',
        query: '  ',
        period: '1y',
      }),
    ).toEqual(defaults)
  })

  it('reads the scope and the rest', () => {
    expect(
      parseIssueFilters({
        project: 'shop,worker',
        environment: 'production',
        release: '1.2',
        period: '24h',
        status: 'all',
        priority: 'all',
        sort: 'events',
        query: ' cart ',
        assignee: 'me',
      }),
    ).toEqual({
      projects: ['shop', 'worker'],
      environments: ['production'],
      releases: ['1.2'],
      period: '24h',
      status: 'all',
      priorities: [],
      sort: 'events',
      assignee: 'me',
      query: 'cart',
    })
  })

  it('takes me, none or a user ID as the assignee', () => {
    expect(parseIssueFilters({ assignee: 'none' }).assignee).toBe('none')
    expect(parseIssueFilters({ assignee: 7 }).assignee).toBe('7')
    expect(parseIssueFilters({ assignee: 'dana' }).assignee).toBeUndefined()
    expect(parseIssueFilters({ assignee: '0' }).assignee).toBeUndefined()
  })
})

describe('stackRows', () => {
  const app = (fn: string): Frame => ({ function: fn, in_app: true })
  const lib = (fn: string): Frame => ({ function: fn, in_app: false })

  it('lists the most recent call first and folds runs of library frames', () => {
    const rows = stackRows([lib('main'), lib('run'), app('handler'), lib('json'), lib('decode')])
    expect(rows.map((r) => (r.kind === 'frame' ? r.frame.function : r.frames.length))).toEqual([
      2,
      'handler',
      2,
    ])
  })

  it("shows every frame when asked or when none is the app's own", () => {
    expect(stackRows([lib('a'), app('b'), lib('c')], true)).toHaveLength(3)
    expect(stackRows([lib('a'), lib('b')]).every((r) => r.kind === 'frame')).toBe(true)
  })
})

describe('contextLines', () => {
  it('numbers the lines around the one that ran', () => {
    const lines = contextLines({
      lineno: 10,
      pre_context: ['a', 'b'],
      context_line: 'boom()',
      post_context: ['c'],
    })
    expect(lines).toEqual([
      { number: 8, text: 'a', current: false },
      { number: 9, text: 'b', current: false },
      { number: 10, text: 'boom()', current: true },
      { number: 11, text: 'c', current: false },
    ])
    expect(contextLines({ lineno: 3 })).toEqual([])
  })
})

describe('formatCount and formatValue', () => {
  it('keeps counts short', () => {
    expect(formatCount(999)).toBe('999')
    expect(formatCount(1234)).toBe('1.2K')
    expect(formatCount(3_400_000)).toBe('3.4M')
  })

  it('shows strings as they are and anything else as JSON', () => {
    expect(formatValue('x')).toBe('x')
    expect(formatValue({ a: [1] })).toBe('{"a":[1]}')
    expect(formatValue(null)).toBe('')
  })
})

describe('localDays', () => {
  it('adds hours up into the viewer\u2019s days, ending today', () => {
    const at = new Date(2026, 11, 20, 1, 30)
    const hourly = new Array(72).fill(0)
    hourly[71] = 2 // this hour, today
    hourly[70] = 3 // 00:00 today
    hourly[69] = 4 // 23:00 yesterday
    hourly[0] = 1 // 71 hours ago
    const days = localDays(hourly, 4, at)
    expect(days.map((d) => d.day.getDate())).toEqual([17, 18, 19, 20])
    expect(days.map((d) => d.count)).toEqual([1, 0, 4, 5])
  })
})

describe('beforeEvent', () => {
  const event = '2026-12-20T12:00:00.000Z'
  it('times breadcrumbs from the event', () => {
    expect(beforeEvent('2026-12-20T11:59:59.880Z', event)).toBe('120ms before')
    expect(beforeEvent('2026-12-20T11:59:57.900Z', event)).toBe('2.1s before')
    expect(beforeEvent('2026-12-20T11:59:15.000Z', event)).toBe('45s before')
    expect(beforeEvent('2026-12-20T11:56:55.000Z', event)).toBe('3m 5s before')
    expect(beforeEvent('2026-12-20T10:58:00.000Z', event)).toBe('1h 2m before')
    expect(beforeEvent('2026-12-20T12:00:01.500Z', event)).toBe('1.5s after')
    expect(beforeEvent(event, event)).toBe('at the event')
  })
})

describe('frameLanguage', () => {
  it('goes by file extension, then by platform', () => {
    expect(frameLanguage({ filename: 'src/App.tsx' }, 'python')).toBe('javascript')
    expect(frameLanguage({ filename: 'shop/views.py' }, 'other')).toBe('python')
    expect(frameLanguage({ module: 'main' }, 'go')).toBe('go')
    expect(frameLanguage({ filename: 'Main.java' }, 'java')).toBe('text')
  })
})

describe('mainException', () => {
  const exceptions = [{ type: 'Cause' }, { type: 'Raised' }]
  const event = {
    event_id: 'x',
    timestamp: '',
    received: '',
    platform: 'go',
    level: 'error' as const,
    exceptions,
  }

  it('names an event after the raised exception, or its root cause when it asks', () => {
    expect(mainException(event)?.type).toBe('Raised')
    expect(mainException({ ...event, root_cause: true })?.type).toBe('Cause')
    expect(mainException({ ...event, exceptions: undefined })).toBeUndefined()
  })
})

describe('mainFrames', () => {
  const at = (fn: string) => ({ stacktrace: { frames: [{ function: fn }] } })
  const event = {
    event_id: 'x',
    timestamp: '',
    received: '',
    platform: 'go',
    level: 'error' as const,
  }

  it('takes the main exception frames, or a bare root cause from its nearest wrapper', () => {
    const exceptions = [
      { type: 'Cause' },
      { type: 'Wrap', ...at('wrap') },
      { type: 'Outer', ...at('outer') },
    ]
    expect(mainFrames({ ...event, exceptions, root_cause: true }).map((f) => f.function)).toEqual([
      'wrap',
    ])
    expect(mainFrames({ ...event, exceptions }).map((f) => f.function)).toEqual(['outer'])
    expect(mainFrames({ ...event, exceptions: [{ type: 'Cause' }], root_cause: true })).toEqual([])
  })
})
