import { describe, expect, it } from 'vitest'
import { describeExpiry, isExpired, type Token } from './tokens'

const now = new Date('2026-12-28T12:00:00Z')

describe('describeExpiry', () => {
  it('says when a token expires or expired', () => {
    expect(describeExpiry(null, now)).toBe('Never expires')
    expect(describeExpiry('2027-01-27T12:00:00Z', now)).toMatch(/^Expires /)
    expect(describeExpiry('2026-12-01T12:00:00Z', now)).toMatch(/^Expired /)
  })
})

describe('isExpired', () => {
  const token = (expires_at: string | null): Token => ({
    id: 1,
    name: 'CI',
    last_characters: 'abcd',
    scopes: ['org:ci'],
    created_by: null,
    created_at: '2026-12-01T00:00:00Z',
    last_used_at: null,
    expires_at,
  })
  it('treats a token as expired from its expiry on', () => {
    expect(isExpired(token(null), now)).toBe(false)
    expect(isExpired(token('2026-12-28T12:00:00Z'), now)).toBe(true)
    expect(isExpired(token('2026-12-29T12:00:00Z'), now)).toBe(false)
  })
})
