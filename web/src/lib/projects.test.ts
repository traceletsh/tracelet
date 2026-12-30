import { describe, expect, it } from 'vitest'
import { describeEventCount, describeRateLimit, platformLabel, platforms } from './projects'
import { guide } from './snippets'

const dsn = 'https://abc123@ingest.tracelet.test/42'

describe('guide', () => {
  it.each(platforms.map((p) => p.value))('puts the DSN into the %s setup', (platform) => {
    const g = guide(platform, dsn)
    expect(g.steps.length).toBeGreaterThan(0)
    expect(g.steps.some((s) => s.code.includes(dsn))).toBe(true)
    expect(g.docsUrl).toMatch(/^https:\/\/docs\.sentry\.io\//)
  })
})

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

describe('describeEventCount', () => {
  it('counts events', () => {
    expect(describeEventCount(0)).toBe('No events yet')
    expect(describeEventCount(1)).toBe('1 event')
    expect(describeEventCount(12345)).toBe('12,345 events')
  })
})
