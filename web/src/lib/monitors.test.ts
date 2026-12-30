import { describe, expect, it } from 'vitest'
import { describeCrontab, describeSchedule } from './monitors'

describe('describeCrontab', () => {
  it.each([
    ['* * * * *', 'Every minute'],
    ['*/5 * * * *', 'Every 5 minutes'],
    ['0 * * * *', 'Every hour'],
    ['15 * * * *', 'Every hour at :15'],
    ['0 */6 * * *', 'Every 6 hours'],
    ['30 3 * * *', 'Every day at 03:30'],
    ['0 9 * * 1-5', 'Weekdays at 09:00'],
    ['0 9 * * 1', 'Every Monday at 09:00'],
    ['0 9 * * mon-fri', 'Weekdays at 09:00'],
    ['0 9 * * TUE', 'Every Tuesday at 09:00'],
    ['0 9 * * 7', 'Every Sunday at 09:00'],
    ['0 0 1 * *', 'Monthly on the 1st at 00:00'],
    ['0 0 22 * *', 'Monthly on the 22nd at 00:00'],
    ['0 0 13 * *', 'Monthly on the 13th at 00:00'],
  ])('%s', (expr, words) => expect(describeCrontab(expr)).toBe(words))

  it('leaves the rest alone', () => {
    expect(describeCrontab('0 0 1 1 *')).toBeNull()
    expect(describeCrontab('0,30 * * * *')).toBeNull()
    expect(describeCrontab('@daily')).toBeNull()
  })
})

describe('describeSchedule', () => {
  it('describes each kind', () => {
    expect(describeSchedule(null)).toBe('No schedule')
    expect(describeSchedule({ type: 'interval', every: 1, unit: 'day', timezone: 'UTC' })).toBe(
      'Every day',
    )
    expect(describeSchedule({ type: 'interval', every: 2, unit: 'hour', timezone: 'UTC' })).toBe(
      'Every 2 hours',
    )
    expect(describeSchedule({ type: 'crontab', crontab: '0 3 * * *', timezone: 'UTC' })).toBe(
      'Every day at 03:00 UTC',
    )
    expect(
      describeSchedule({ type: 'crontab', crontab: '0 0 1 1 *', timezone: 'Europe/Amsterdam' }),
    ).toBe('0 0 1 1 * (Europe/Amsterdam)')
  })
})
