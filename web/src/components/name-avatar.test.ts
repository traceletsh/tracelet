import { describe, expect, it } from 'vitest'
import { initials } from './name-avatar'

describe('initials', () => {
  it('uses first and last name, or the first two letters of one word', () => {
    expect(initials('Ada Lovelace')).toBe('AL')
    expect(initials('Grace Brewster Hopper')).toBe('GH')
    expect(initials('default')).toBe('DE')
    expect(initials('  ')).toBe('?')
  })
})
