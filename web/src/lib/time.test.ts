import { describe, expect, it } from 'vitest'
import { timeAgo } from './time'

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
