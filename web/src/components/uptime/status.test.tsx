import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { UptimeResult } from '@/lib/uptime'
import { ResultLabel, ResultTimeline, resultTitle, UptimeStateBadge } from './status'

const result = (id: number, ok: boolean, extra: Partial<UptimeResult> = {}): UptimeResult => ({
  id,
  checked_at: '2027-01-01T10:00:00Z',
  ok,
  status_code: ok ? 200 : 503,
  duration_ms: 120,
  reason: ok ? null : 'status',
  detail: null,
  trace_id: null,
  ...extra,
})

describe('resultTitle', () => {
  it('names the outcome, status and response time', () => {
    expect(resultTitle(result(1, true))).toMatch(/^OK · .+ · 200 · 120ms$/)
    expect(resultTitle(result(2, false, { status_code: null, reason: 'timeout' }))).toMatch(
      /^Failed · Timed out · .+ · 120ms$/,
    )
  })
})

describe('ResultTimeline', () => {
  it('counts the failures it shows', () => {
    render(<ResultTimeline results={[result(1, false), result(2, true), result(3, true)]} />)
    expect(screen.getByRole('img', { name: 'Last 3 checks, 1 failed' })).toBeTruthy()
  })

  it('says when nothing ran yet', () => {
    render(<ResultTimeline results={[]} />)
    expect(screen.getByRole('img', { name: 'Not checked yet' })).toBeTruthy()
  })
})

describe('ResultLabel', () => {
  it('says whether the check passed', () => {
    render(<ResultLabel result={result(1, false)} />)
    expect(screen.getByText('Failed')).toBeTruthy()
  })
})

describe('UptimeStateBadge', () => {
  it('shows the state', () => {
    render(<UptimeStateBadge state="failing" muted />)
    expect(screen.getByText('Down')).toBeTruthy()
    expect(screen.getByLabelText('Muted')).toBeTruthy()
  })

  it('shows a paused check as paused whatever its state', () => {
    render(<UptimeStateBadge state="ok" paused />)
    expect(screen.getByText('Paused')).toBeTruthy()
    expect(screen.queryByText('Up')).toBeNull()
  })
})
