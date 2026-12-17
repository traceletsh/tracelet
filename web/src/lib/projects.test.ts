import { describe, expect, it } from 'vitest'
import { platformLabel, platforms } from './projects'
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
