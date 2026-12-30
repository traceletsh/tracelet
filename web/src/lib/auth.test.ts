import { describe, expect, it } from 'vitest'
import { canAssign, canManage, safeRedirect } from './auth'

describe('roles', () => {
  it('lets owners and admins manage', () => {
    expect(canManage('owner')).toBe(true)
    expect(canManage('admin')).toBe(true)
    expect(canManage('member')).toBe(false)
  })

  it('keeps admins away from ownership', () => {
    expect(canAssign('owner', 'owner', 'member')).toBe(true)
    expect(canAssign('admin', 'member', 'admin')).toBe(true)
    expect(canAssign('admin', 'member', 'owner')).toBe(false)
    expect(canAssign('admin', 'owner', 'admin')).toBe(false)
    expect(canAssign('member', 'member', 'admin')).toBe(false)
  })
})

describe('safeRedirect', () => {
  it('only allows same-site paths', () => {
    expect(safeRedirect('/o/acme')).toBe('/o/acme')
    expect(safeRedirect('//evil.example')).toBe('/')
    expect(safeRedirect('https://evil.example')).toBe('/')
    expect(safeRedirect(undefined)).toBe('/')
    expect(safeRedirect('/\\evil.example')).toBe('/')
    expect(safeRedirect('/\t/evil.example')).toBe('/')
    expect(safeRedirect('/o/acme/issues?project=web#top')).toBe('/o/acme/issues?project=web#top')
  })
})
