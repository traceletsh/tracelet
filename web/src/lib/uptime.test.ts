import { describe, expect, it } from 'vitest'
import { daysUntil, describeInterval, formatUptime, splitInterval, statusChoice } from './uptime'

describe('describeInterval', () => {
  it('names the largest whole unit', () => {
    expect(describeInterval(30)).toBe('Every 30 seconds')
    expect(describeInterval(60)).toBe('Every minute')
    expect(describeInterval(300)).toBe('Every 5 minutes')
    expect(describeInterval(3600)).toBe('Every hour')
    expect(describeInterval(90)).toBe('Every 90 seconds')
    expect(describeInterval(86400)).toBe('Every day')
  })
})

describe('formatUptime', () => {
  it('never rounds a failure up to 100%', () => {
    expect(formatUptime(100)).toBe('100%')
    expect(formatUptime(99.999)).toBe('99.99%')
    expect(formatUptime(99.95)).toBe('99.95%')
    expect(formatUptime(99.5)).toBe('99.5%')
    expect(formatUptime(0)).toBe('0%')
    expect(formatUptime(null)).toBe('—')
  })
})

describe('daysUntil', () => {
  it('counts whole days left', () => {
    const now = new Date('2027-01-01T12:00:00Z')
    expect(daysUntil('2027-01-11T13:00:00Z', now)).toBe(10)
    expect(daysUntil('2026-12-31T12:00:00Z', now)).toBe(-1)
  })
})

describe('splitInterval', () => {
  it('uses the largest unit that divides the interval', () => {
    expect(splitInterval(30)).toEqual({ every: 30, unit: 'second' })
    expect(splitInterval(90)).toEqual({ every: 90, unit: 'second' })
    expect(splitInterval(300)).toEqual({ every: 5, unit: 'minute' })
    expect(splitInterval(7200)).toEqual({ every: 2, unit: 'hour' })
  })
})

describe('statusChoice', () => {
  it('finds the preset a saved status matches', () => {
    expect(statusChoice('200-299')).toBe('2xx')
    expect(statusChoice('200-399')).toBe('2xx-3xx')
    expect(statusChoice('200, 301')).toBe('custom')
  })
})
