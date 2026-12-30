import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import type { Organization, Role } from './auth'

export interface Member {
  user_id: number
  email: string
  name: string
  role: Role
  joined_at: string
}

export interface Invite {
  id: number
  email: string
  role: Role
  invited_by_name: string
  created_at: string
  expires_at: string
  expired: boolean
}

export function invitesQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'invites'],
    queryFn: () => api<Invite[]>('GET', `/organizations/${orgSlug}/invites`),
  })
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

export function createOrganization(body: Record<string, string>) {
  return api<Organization>('POST', '/organizations', body)
}

export function updateOrganization(orgSlug: string, body: Record<string, string>) {
  return api<Organization>('PATCH', `/organizations/${orgSlug}`, body)
}

export function completeOnboarding(orgSlug: string) {
  return api<void>('POST', `/organizations/${orgSlug}/onboarding/complete`)
}

export function setMemberRole(orgSlug: string, userId: number, role: Role) {
  return api<Member>('PATCH', `/organizations/${orgSlug}/members/${userId}`, { role })
}

export function removeMember(orgSlug: string, userId: number) {
  return api<void>('DELETE', `/organizations/${orgSlug}/members/${userId}`)
}

export function createInvite(orgSlug: string, body: Record<string, string>) {
  return api<{ invite: Invite; url: string }>('POST', `/organizations/${orgSlug}/invites`, body)
}

export function revokeInvite(orgSlug: string, id: number) {
  return api<void>('DELETE', `/organizations/${orgSlug}/invites/${id}`)
}

export interface InviteInfo {
  organization: { slug: string; name: string }
  email: string
  role: Role
  invited_by_name: string
  user_exists: boolean
}

export function inviteQuery(token: string) {
  return queryOptions({
    queryKey: ['invite', token],
    queryFn: () => api<InviteInfo>('GET', `/invites/${token}`),
    retry: false,
  })
}

// acceptInvite joins the invite's organization, signing up first when body holds a new account.
export function acceptInvite(token: string, body?: Record<string, string>) {
  return api<{ organization: { slug: string } }>('POST', `/invites/${token}/accept`, body)
}
