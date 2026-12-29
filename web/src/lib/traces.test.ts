import { describe, expect, it } from 'vitest'
import {
  durationScale,
  failureMarks,
  formatDuration,
  parseTraceFilters,
  projectColor,
  type Span,
  visibleRows,
  waterfall,
} from './traces'

function span(id: string, parent: string | null, startMs: number, durationMs: number): Span {
  return {
    span_id: id,
    parent_span_id: parent,
    segment_id: null,
    is_segment: parent === null,
    project_id: 1,
    name: id,
    kind: 'internal',
    op: null,
    status: 'ok',
    status_message: null,
    start: new Date(Date.UTC(2026, 0, 1) + startMs).toISOString(),
    duration_ms: durationMs,
    service: null,
    release: null,
    environment: null,
    attributes: {},
    events: null,
    links: null,
    resource: null,
    source: 'sentry',
  }
}

describe('parseTraceFilters', () => {
  it('falls back to defaults', () => {
    expect(parseTraceFilters({})).toEqual({
      projects: [],
      environments: [],
      releases: [],
      period: '24h',
      status: undefined,
      minDuration: 0,
      sort: 'start',
      query: undefined,
    })
  })

  it('reads known values and drops the rest', () => {
    expect(
      parseTraceFilters({
        project: 'shop,api',
        period: '7d',
        status: 'error',
        min_duration: 500,
        sort: 'duration',
        query: '  checkout ',
      }),
    ).toMatchObject({
      projects: ['shop', 'api'],
      period: '7d',
      status: 'error',
      minDuration: 500,
      sort: 'duration',
      query: 'checkout',
    })
    expect(
      parseTraceFilters({
        period: '2y',
        status: 'slow',
        min_duration: 42,
        sort: 'name',
        query: ' ',
      }),
    ).toMatchObject({
      period: '24h',
      status: undefined,
      minDuration: 0,
      sort: 'start',
      query: undefined,
    })
  })
})

describe('formatDuration', () => {
  it.each([
    [0, '0ms'],
    [0.25, '250µs'],
    [1.234, '1.2ms'],
    [12.34, '12.3ms'],
    [999, '999ms'],
    [1500, '1.5s'],
    [59_000, '59s'],
    [60_000, '1m'],
    [125_000, '2m 5s'],
  ])('formats %s ms as %s', (ms, text) => {
    expect(formatDuration(ms)).toBe(text)
  })
})

describe('waterfall', () => {
  it('orders spans as a tree by start time', () => {
    const spans = [
      span('c', 'a', 50, 10),
      span('b', 'a', 10, 20),
      span('a', null, 0, 100),
      span('d', 'b', 15, 5),
    ]
    const { rows, durationMs } = waterfall(spans)
    expect(durationMs).toBe(100)
    expect(rows.map((r) => [r.span.span_id, r.depth, r.children])).toEqual([
      ['a', 0, 2],
      ['b', 1, 1],
      ['d', 2, 0],
      ['c', 1, 0],
    ])
    expect(rows[1]).toMatchObject({ offset: 0.1, width: 0.2 })
  })

  it('leaves its input alone', () => {
    const spans = [span('b', 'a', 10, 1), span('a', null, 0, 20)]
    waterfall(spans)
    expect(spans.map((s) => s.span_id)).toEqual(['b', 'a'])
  })

  it('starts a branch for spans whose parent is missing', () => {
    const { rows } = waterfall([
      span('a', null, 0, 100),
      span('x', 'gone', 20, 10),
      span('y', 'x', 25, 1),
    ])
    expect(rows.map((r) => [r.span.span_id, r.depth])).toEqual([
      ['a', 0],
      ['x', 0],
      ['y', 1],
    ])
  })

  it('shows spans in a parent cycle once', () => {
    const { rows } = waterfall([span('a', 'b', 0, 10), span('b', 'a', 5, 10)])
    expect(rows.map((r) => r.span.span_id).sort()).toEqual(['a', 'b'])
  })

  it('is empty without spans', () => {
    expect(waterfall([])).toEqual({ rows: [], start: 0, durationMs: 0 })
  })
})

describe('visibleRows', () => {
  const { rows } = waterfall([
    span('a', null, 0, 100),
    span('b', 'a', 10, 20),
    span('d', 'b', 15, 5),
    span('c', 'a', 50, 10),
  ])
  const ids = (collapsed: string[]) =>
    visibleRows(rows, new Set(collapsed)).map((r) => r.span.span_id)

  it('hides the descendants of collapsed spans', () => {
    expect(ids([])).toEqual(['a', 'b', 'd', 'c'])
    expect(ids(['b'])).toEqual(['a', 'b', 'c'])
    expect(ids(['a'])).toEqual(['a'])
    expect(ids(['d'])).toEqual(['a', 'b', 'd', 'c'])
  })
})

describe('projectColor', () => {
  const projects = [1, 2].map((id) => ({ id, slug: `p${id}`, name: `P${id}`, platform: 'go' }))
  it('follows the project, not the span', () => {
    expect(projectColor(projects, 1)).toBe('bg-series-1')
    expect(projectColor(projects, 2)).toBe('bg-series-2')
    expect(projectColor(projects, 9)).toBe('bg-series-1')
  })
})

describe('failureMarks', () => {
  const failed = (s: Span): Span => ({ ...s, status: 'error' })
  // a → b → c failed all the way down; d is a healthy sibling of b; e has a reported error.
  const { rows } = waterfall([
    failed(span('a', null, 0, 100)),
    failed(span('b', 'a', 10, 50)),
    failed(span('c', 'b', 20, 10)),
    span('d', 'a', 70, 10),
    span('e', 'd', 72, 2),
  ])
  const marks = failureMarks(rows, new Set(['e']))
  const at = (id: string) => marks.get(id)

  it('marks only where a failure starts', () => {
    expect(at('c')).toEqual({ origin: true, inside: false })
    expect(at('b')).toEqual({ origin: false, inside: true })
    expect(at('a')).toEqual({ origin: false, inside: true })
    expect(at('e')).toEqual({ origin: true, inside: false })
  })

  it('tells healthy parents about failures below them', () => {
    expect(at('d')).toEqual({ origin: false, inside: true })
  })

  it('leaves healthy branches unmarked', () => {
    const { rows } = waterfall([span('a', null, 0, 10), span('b', 'a', 1, 1)])
    expect([...failureMarks(rows, new Set()).values()]).toEqual([
      { origin: false, inside: false },
      { origin: false, inside: false },
    ])
  })
})

describe('durationScale', () => {
  it('gives each tenfold step the same length, from 1ms to 10s', () => {
    expect(durationScale(1)).toBe(0)
    expect(durationScale(10)).toBeCloseTo(0.25)
    expect(durationScale(100)).toBeCloseTo(0.5)
    expect(durationScale(1000)).toBeCloseTo(0.75)
    expect(durationScale(10_000)).toBe(1)
  })

  it('stays within the bar', () => {
    expect(durationScale(0)).toBe(0)
    expect(durationScale(0.2)).toBe(0)
    expect(durationScale(60_000)).toBe(1)
  })
})
