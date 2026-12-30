import { describe, expect, it } from 'vitest'
import { logTime } from '@/components/logs/log-list'
import {
  aroundRange,
  attributeValue,
  defaultLogPeriod,
  levelTotals,
  parseLogFilters,
  termFor,
} from './logs'

describe('parseLogFilters', () => {
  it('falls back to defaults', () => {
    expect(parseLogFilters({})).toEqual({
      projects: [],
      environments: [],
      releases: [],
      period: defaultLogPeriod,
      since: undefined,
      until: undefined,
      trace: undefined,
      level: undefined,
      query: undefined,
      pattern: undefined,
      view: 'logs',
    })
  })

  it('reads every filter', () => {
    const f = parseLogFilters({
      project: 'web,api',
      period: '7d',
      level: 'warn',
      query: '  order_id:42 ',
      pattern: 'Order {} placed',
      view: 'patterns',
    })
    expect(f).toMatchObject({
      projects: ['web', 'api'],
      period: '7d',
      level: 'warn',
      query: 'order_id:42',
      pattern: 'Order {} placed',
      view: 'patterns',
    })
  })

  it('keeps only a valid trace ID', () => {
    const trace = 'C9130A79F3614868B21E883BAFE185EA'
    expect(parseLogFilters({ trace }).trace).toBe(trace.toLowerCase())
    expect(parseLogFilters({ trace: 'nope' }).trace).toBeUndefined()
  })

  it('keeps a range only when both ends are valid and in order', () => {
    const since = '2026-12-30T09:00:00.000Z'
    const until = '2026-12-30T09:02:00.000Z'
    expect(parseLogFilters({ since, until })).toMatchObject({ since, until })
    expect(parseLogFilters({ since: until, until: since }).since).toBeUndefined()
    expect(parseLogFilters({ since, until: 'soon' }).since).toBeUndefined()
    expect(parseLogFilters({ since }).since).toBeUndefined()
    expect(parseLogFilters({ level: 'loud', period: '1y' })).toMatchObject({
      level: undefined,
      period: defaultLogPeriod,
    })
  })
})

describe('terms', () => {
  it('quotes values a search would split', () => {
    expect(termFor('order_id', 42)).toBe('order_id:42')
    expect(termFor('plan', 'pro max')).toBe('plan:"pro max"')
    expect(termFor('note', 'say "hi"')).toBe('note:"say hi"')
    expect(termFor('empty', '')).toBe('empty:""')
    expect(termFor('retry', false)).toBe('retry:false')
  })

  it('shows lists and objects as text', () => {
    expect(attributeValue(['a', 1])).toBe('a, 1')
    expect(attributeValue({ a: 1 })).toBe('{"a":1}')
    expect(attributeValue(null)).toBe('')
  })
})

describe('aroundRange', () => {
  it('spans the minutes on both sides', () => {
    expect(aroundRange('2026-12-30T09:00:00.000Z')).toEqual({
      since: '2026-12-30T08:59:00.000Z',
      until: '2026-12-30T09:01:00.001Z',
    })
  })
})

describe('levelTotals', () => {
  it('groups levels the way the chart stacks them', () => {
    expect(levelTotals({ trace: 1, debug: 2, info: 3, warn: 4, error: 5, fatal: 6 })).toEqual({
      errors: 11,
      warnings: 4,
      other: 6,
    })
  })
})

describe('logTime', () => {
  it('shows the date with the time to the millisecond', () => {
    const t = logTime(new Date(2026, 11, 30, 9, 5, 7, 42).toISOString())
    expect(t).toMatch(/30/)
    expect(t).toMatch(/09:05:07[.,]042$/)
  })
})
