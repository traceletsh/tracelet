import { describe, expect, it } from 'vitest'
import { orderFacets, share, standsOut, type TagFacet } from './tags'

const facet = (
  key: string,
  counts: [string, number][],
  extra: Partial<TagFacet> = {},
): TagFacet => ({
  key,
  total: counts.reduce((n, [, c]) => n + c, 0),
  distinct: counts.length,
  capped: false,
  values: counts.map(([value, count]) => ({
    value,
    count,
    first_seen_at: '2026-12-01T00:00:00Z',
    last_seen_at: '2026-12-21T00:00:00Z',
  })),
  ...extra,
})

describe('orderFacets', () => {
  it('puts the usual keys first, then the rest by name, without search-only variants', () => {
    const keys = orderFacets([
      facet('plan', [['pro', 1]]),
      facet('browser.name', [['Chrome', 1]]),
      facet('browser', [['Chrome 131', 1]]),
      facet('customer', [['acme', 1]]),
      facet('environment', [['production', 1]]),
      facet('empty', []),
    ]).map((f) => f.key)
    expect(keys).toEqual(['environment', 'browser', 'customer', 'plan'])
  })
})

describe('share', () => {
  it('rounds down', () => {
    expect(share(995, 1000)).toBe(99)
    expect(share(1, 3)).toBe(33)
    expect(share(0, 0)).toBe(0)
  })
})

describe('standsOut', () => {
  it('names values most events share', () => {
    expect(
      standsOut([
        facet('environment', [['production', 12]]),
        facet('browser', [
          ['Chrome 131', 94],
          ['Safari 18', 6],
        ]),
        facet('handled', [['no', 10]]),
        facet('plan', [['pro', 9]]),
      ]),
    ).toEqual(['only in production', 'always unhandled', '94% on Chrome 131', 'always plan pro'])
  })

  it('leaves out splits, small counts and plain keys', () => {
    expect(
      standsOut([
        facet('os', [
          ['macOS', 6],
          ['Windows', 4],
        ]),
        facet('environment', [['production', 4]]),
        facet('level', [['error', 50]]),
        facet('user', [['id:1', 50]]),
      ]),
    ).toEqual([])
  })

  it('shows at most four', () => {
    const many = ['a', 'b', 'c', 'd', 'e'].map((k) => facet(k, [['x', 10]]))
    expect(standsOut(many)).toHaveLength(4)
  })
})
