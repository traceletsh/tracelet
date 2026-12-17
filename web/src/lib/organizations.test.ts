import { describe, expect, it } from 'vitest'
import { isOnlyOwner, type Member } from './organizations'

const member = (user_id: number, role: Member['role']): Member => ({
  user_id,
  role,
  email: `${user_id}@example.com`,
  name: String(user_id),
  joined_at: '',
})

describe('isOnlyOwner', () => {
  it('is true for the single owner, alone or with others', () => {
    expect(isOnlyOwner([member(1, 'owner')], 1)).toBe(true)
    expect(isOnlyOwner([member(1, 'owner'), member(2, 'admin')], 1)).toBe(true)
  })

  it('is false when another owner exists or the user is not an owner', () => {
    expect(isOnlyOwner([member(1, 'owner'), member(2, 'owner')], 1)).toBe(false)
    expect(isOnlyOwner([member(1, 'owner'), member(2, 'member')], 2)).toBe(false)
  })
})
