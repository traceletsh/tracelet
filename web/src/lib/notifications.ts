import { queryOptions } from '@tanstack/react-query'
import type { TestResult } from './alerts'
import { api } from './api'
import type { Weekday } from './auth'

export interface Notifications {
  weekly_summary: boolean
}

export function notificationsQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'notifications'],
    queryFn: () => api<Notifications>('GET', `/organizations/${orgSlug}/notifications`),
  })
}

const weekdays: Weekday[] = [
  'sunday',
  'monday',
  'tuesday',
  'wednesday',
  'thursday',
  'friday',
  'saturday',
]

// describeSchedule reads like "Mondays at 09:00 UTC", adding the reader's own time when their
// clock differs: "Mondays at 09:00 UTC (Monday 10:00 your time)".
export function describeSchedule(
  day: Weekday,
  hour: number,
  timeZone?: string,
  now: Date = new Date(),
): string {
  const at = new Date(now)
  at.setUTCHours(hour, 0, 0, 0)
  at.setUTCDate(at.getUTCDate() + ((weekdays.indexOf(day) - at.getUTCDay() + 7) % 7))
  const zone = timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone
  const time = (tz: string) =>
    new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: tz }).format(
      at,
    )
  const weekday = (tz: string) =>
    new Intl.DateTimeFormat('en-US', { weekday: 'long', timeZone: tz }).format(at)
  const utc = `${weekday('UTC')}s at ${time('UTC')} UTC`
  const local = `${weekday(zone)} ${time(zone)}`
  return local === `${weekday('UTC')} ${time('UTC')}` ? utc : `${utc} (${local} your time)`
}

export function setWeeklySummary(orgSlug: string, on: boolean) {
  return api<Notifications>('PATCH', `/organizations/${orgSlug}/notifications`, {
    weekly_summary: on,
  })
}

// previewWeeklySummary sends last week's summary to the signed-in user.
export function previewWeeklySummary(orgSlug: string) {
  return api<TestResult>('POST', `/organizations/${orgSlug}/notifications/weekly-summary/preview`)
}
