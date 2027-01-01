import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { UptimeStats } from '@/lib/uptime'
import { ResponseChart, slots } from './response-chart'

const now = Date.parse('2027-01-01T12:05:00Z')
const stats: UptimeStats = {
  period: '24h',
  bucket: 600,
  buckets: [
    { start: '2027-01-01T12:00:00Z', checks: 10, failures: 0, avg_ms: 80 },
    { start: '2027-01-01T11:50:00Z', checks: 10, failures: 10, avg_ms: null },
  ],
  downtimes: [],
}

describe('slots', () => {
  it('lays the period out in buckets that end now', () => {
    const list = slots(stats, now)
    expect(list).toHaveLength(144)
    expect(list.at(-1)?.start).toBe(Date.parse('2027-01-01T12:00:00Z'))
    expect(list.at(-1)?.bucket?.avg_ms).toBe(80)
    expect(list.at(-3)?.bucket).toBeUndefined()
  })
})

describe('ResponseChart', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(now)
  })
  afterEach(() => vi.useRealTimers())

  it('describes each bucket and shows it on hover', () => {
    render(<ResponseChart stats={stats} />)
    const passed = screen.getByRole('img', { name: /80ms on average, 10 checks, 0 failed$/ })
    expect(screen.getByRole('img', { name: /: 10 checks, 10 failed$/ })).toBeTruthy()
    expect(screen.getAllByRole('img', { name: /: no checks$/ })).toHaveLength(142)
    fireEvent.mouseEnter(passed)
    expect(screen.getByRole('tooltip').textContent).toContain('80ms')
    fireEvent.mouseLeave(passed)
    expect(screen.queryByRole('tooltip')).toBeNull()
  })
})
