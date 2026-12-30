import { describe, expect, it } from 'vitest'
import { formatDateTime, timeAgo, timeUntil } from './time'

describe('timeAgo', () => {
  const now = new Date('2026-12-17T12:00:00Z')
  const ago = (seconds: number) =>
    timeAgo(new Date(now.getTime() - seconds * 1000).toISOString(), now)

  it('says just now within a minute, and for clocks slightly ahead', () => {
    expect(ago(0)).toBe('just now')
    expect(ago(59)).toBe('just now')
    expect(ago(-5)).toBe('just now')
  })

  it('uses the largest whole unit', () => {
    expect(ago(60)).toMatch(/1 minute ago/)
    expect(ago(5 * 60 + 30)).toMatch(/5 minutes ago/)
    expect(ago(2 * 3600)).toMatch(/2 hours ago/)
    expect(ago(24 * 3600)).toMatch(/yesterday|1 day ago/)
    expect(ago(14 * 24 * 3600)).toMatch(/2 weeks ago/)
    expect(ago(400 * 24 * 3600)).toMatch(/last year|1 year ago/)
  })
})

describe('formatDateTime', () => {
  it('pads to a fixed width, in local time', () => {
    expect(formatDateTime(new Date(2026, 0, 5, 9, 4, 7).getTime())).toBe('2026-01-05 09:04:07')
    expect(formatDateTime(new Date(2026, 11, 29, 21, 26, 31).toISOString())).toBe(
      '2026-12-29 21:26:31',
    )
  })
})

describe('timeUntil', () => {
  const now = new Date('2026-12-30T10:00:00Z')
  it('names the coming moment', () => {
    expect(timeUntil('2026-12-30T10:00:30Z', now)).toBe('in under a minute')
    expect(timeUntil('2026-12-30T10:05:00Z', now)).toBe('in 5 minutes')
    expect(timeUntil('2026-12-30T13:00:00Z', now)).toBe('in 3 hours')
  })
  it('marks a passed moment as overdue', () => {
    expect(timeUntil('2026-12-30T09:59:00Z', now)).toBe('overdue')
  })
})
