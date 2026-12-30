import { describe, expect, it } from 'vitest'
import {
  delta,
  formatRate,
  type HealthCounts,
  health,
  healthBars,
  parseReleaseFilters,
} from './releases'

const counts = (total: number, failed = 0): HealthCounts => ({
  total,
  failed,
  errored: 0,
  abnormal: 0,
  crash_free: total ? (total - failed) / total : null,
})

describe('formatRate', () => {
  it.each([
    [null, '—'],
    [1, '100%'],
    [0, '0%'],
    [0.75, '75%'],
    [2 / 3, '66.7%'],
    [0.995, '99.5%'],
    [0.99999, '99.99%'],
  ])('%s', (rate, text) => expect(formatRate(rate)).toBe(text))
})

describe('delta', () => {
  it('compares in percentage points', () => {
    expect(delta(0.99, 0.95)).toBeCloseTo(4)
    expect(delta(0.9, null)).toBeNull()
    expect(delta(null, 0.9)).toBeNull()
  })
})

describe('health', () => {
  it('judges by sessions, else requests', () => {
    expect(health({ sessions: counts(5, 1), requests: counts(100) }).unit[1]).toBe('sessions')
    expect(health({ sessions: counts(0), requests: counts(100, 2) }).counts.failed).toBe(2)
  })
})

describe('healthBars', () => {
  const now = new Date(2026, 11, 30, 10, 30)
  const point = (d: Date, total: number, failed: number) => ({
    hour: d.toISOString(),
    sessions: counts(total, failed),
    requests: counts(0),
  })
  it('fills every hour of a day', () => {
    const bars = healthBars([point(new Date(2026, 11, 30, 9), 4, 1)], 'sessions', '24h', now)
    expect(bars).toHaveLength(24)
    expect(bars[22]).toMatchObject({ total: 4, failed: 1 })
    expect(bars[23].total).toBe(0)
  })
  it('adds hours into local days', () => {
    const series = [point(new Date(2026, 11, 30, 1), 2, 0), point(new Date(2026, 11, 30, 9), 3, 1)]
    const bars = healthBars(series, 'sessions', '7d', now)
    expect(bars).toHaveLength(7)
    expect(bars[6]).toMatchObject({ total: 5, failed: 1 })
  })
})

describe('parseReleaseFilters', () => {
  it('falls back to the default period', () => {
    expect(parseReleaseFilters({ period: '1y' }).period).toBe('7d')
    expect(parseReleaseFilters({ period: '30d', project: 'web' })).toEqual({
      projects: ['web'],
      environments: [],
      period: '30d',
    })
  })
})
