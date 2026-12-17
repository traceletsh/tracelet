import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import type { Role } from './auth'

export interface Member {
  user_id: number
  email: string
  name: string
  role: Role
  joined_at: string
}

export function membersQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'members'],
    queryFn: () => api<Member[]>('GET', `/organizations/${orgSlug}/members`),
  })
}

// isOnlyOwner mirrors the server rule that an organization always keeps an owner.
export function isOnlyOwner(members: Member[], userId: number) {
  const owners = members.filter((m) => m.role === 'owner')
  return owners.length === 1 && owners[0].user_id === userId
}
