import { queryOptions } from '@tanstack/react-query'
import { api } from './api'

export type Platform = 'javascript' | 'node' | 'python' | 'go' | 'other'

export interface Project {
  id: number
  slug: string
  name: string
  platform: Platform
  created_at: string
}

export interface ProjectKey {
  id: number
  label: string
  public_key: string
  dsn: string
  is_active: boolean
  created_at: string
}

export const platforms: { value: Platform; label: string; description: string }[] = [
  { value: 'javascript', label: 'JavaScript', description: 'Browser apps' },
  { value: 'node', label: 'Node.js', description: 'Servers and scripts' },
  { value: 'python', label: 'Python', description: 'Any Python app' },
  { value: 'go', label: 'Go', description: 'Services and CLIs' },
  { value: 'other', label: 'Other', description: 'Any Sentry SDK' },
]

export function platformLabel(platform: string) {
  return platforms.find((p) => p.value === platform)?.label ?? platform
}

export function projectsQuery(orgSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects'],
    queryFn: () => api<Project[]>('GET', `/organizations/${orgSlug}/projects`),
  })
}

export function projectQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug],
    queryFn: () => api<Project>('GET', `/organizations/${orgSlug}/projects/${projectSlug}`),
  })
}

export function projectKeysQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'projects', projectSlug, 'keys'],
    queryFn: () =>
      api<ProjectKey[]>('GET', `/organizations/${orgSlug}/projects/${projectSlug}/keys`),
  })
}
