import { describe, expect, it } from 'vitest'
import { describeSchedule } from './notifications'

describe('describeSchedule', () => {
  const now = new Date('2026-12-28T12:00:00Z')
  it('gives the time in UTC and in the reader’s time zone', () => {
    expect(describeSchedule('monday', 9, 'UTC', now)).toBe('Mondays at 09:00 UTC')
    expect(describeSchedule('monday', 9, 'Europe/Amsterdam', now)).toBe(
      'Mondays at 09:00 UTC (Monday 10:00 your time)',
    )
    expect(describeSchedule('monday', 2, 'America/New_York', now)).toBe(
      'Mondays at 02:00 UTC (Sunday 21:00 your time)',
    )
  })
})
