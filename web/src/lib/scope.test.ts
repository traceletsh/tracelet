import { beforeEach, describe, expect, it } from 'vitest'
import { rememberedScope, rememberScope } from './scope'

beforeEach(() => localStorage.clear())

describe('scope', () => {
  it('remembers the last scope per organization', () => {
    rememberScope('acme', { project: 'shop', period: '7d', status: 'resolved', query: 'x' })
    expect(rememberedScope('acme', {})).toEqual({ project: 'shop', period: '7d' })
    expect(rememberedScope('other', {})).toBeNull()
  })

  it('gives way to a scope in the link', () => {
    rememberScope('acme', { project: 'shop' })
    expect(rememberedScope('acme', { period: '24h' })).toBeNull()
    expect(rememberedScope('acme', { status: 'all' })).toEqual({ project: 'shop' })
  })

  it('forgets a scope cleared back to the defaults', () => {
    rememberScope('acme', { project: 'shop' })
    rememberScope('acme', {})
    expect(rememberedScope('acme', {})).toBeNull()
  })

  it('ignores what it did not write', () => {
    localStorage.setItem('tracelet-scope:acme', '{"project": 3, "period": "7d"}')
    expect(rememberedScope('acme', {})).toEqual({ period: '7d' })
    localStorage.setItem('tracelet-scope:acme', 'not json')
    expect(rememberedScope('acme', {})).toBeNull()
  })
})
