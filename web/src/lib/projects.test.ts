import { describe, expect, it } from 'vitest'
import { describeActivity, describeRateLimit, platformLabel } from './projects'

describe('platformLabel', () => {
  it('names known platforms and passes unknown ones through', () => {
    expect(platformLabel('node')).toBe('Node.js')
    expect(platformLabel('cobol')).toBe('cobol')
  })
})

describe('describeRateLimit', () => {
  it('reads as a sentence', () => {
    expect(describeRateLimit(null)).toBe('No rate limit')
    expect(describeRateLimit({ count: 1000, window_seconds: 3600 })).toBe('1,000 events per hour')
    expect(describeRateLimit({ count: 1, window_seconds: 60 })).toBe('1 event per minute')
    expect(describeRateLimit({ count: 5, window_seconds: 300 })).toBe('5 events per 5 minutes')
  })

  it('handles windows the UI does not offer, set through the API', () => {
    expect(describeRateLimit({ count: 10, window_seconds: 7 })).toBe('10 events per 7 seconds')
    expect(describeRateLimit({ count: 1, window_seconds: 60 }, ['span', 'spans'])).toBe(
      '1 span per minute',
    )
  })
})

describe('describeActivity', () => {
  it('names what a project sent', () => {
    expect(describeActivity({ errors: 0, traces: 0, logs: 0 })).toBe('Nothing in 24h')
    expect(describeActivity({ errors: 1, traces: 44, logs: 0 })).toBe('1 error · 44 traces in 24h')
    expect(describeActivity({ errors: 0, traces: 1, logs: 12345 })).toBe(
      '1 trace · 12,345 logs in 24h',
    )
  })
})
