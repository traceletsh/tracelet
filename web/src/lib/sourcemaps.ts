import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from './api'

export interface Bundle {
  id: number
  bundle_id: string
  release: string
  dist: string
  file_count: number
  size: number
  debug_ids: number
  projects: number
  token_name: string | null
  created_at: string
  last_used_at: string | null
}

export interface BundlePage {
  bundles: Bundle[]
  count: number
  size: number
  next_cursor: string | null
  retention_days: number
}

export interface BundleFile {
  path: string
  url: string
  type: string
  debug_id: string | null
  size: number
}

export interface BundleFiles {
  files: BundleFile[]
  total: number
}

export interface SetupStep {
  title: string
  description?: string
  language: string
  code: string
}

export interface SetupGuide {
  id: string
  label: string
  steps: SetupStep[]
  docs_url?: string
}

const base = (orgSlug: string, projectSlug: string) =>
  `/organizations/${orgSlug}/projects/${projectSlug}/sourcemaps`

export function bundlesQueryKey(orgSlug: string, projectSlug: string) {
  return ['organizations', orgSlug, 'projects', projectSlug, 'sourcemaps']
}

export function bundlesQuery(orgSlug: string, projectSlug: string) {
  return infiniteQueryOptions({
    queryKey: [...bundlesQueryKey(orgSlug, projectSlug), 'list'],
    queryFn: ({ pageParam }) =>
      api<BundlePage>(
        'GET',
        base(orgSlug, projectSlug) + (pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''),
      ),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
  })
}

export function bundleFilesQuery(orgSlug: string, projectSlug: string, bundleID: number) {
  return queryOptions({
    queryKey: [...bundlesQueryKey(orgSlug, projectSlug), bundleID, 'files'],
    queryFn: () => api<BundleFiles>('GET', `${base(orgSlug, projectSlug)}/${bundleID}/files`),
  })
}

export function sourceMapSetupQuery(orgSlug: string, projectSlug: string) {
  return queryOptions({
    queryKey: [...bundlesQueryKey(orgSlug, projectSlug), 'setup'],
    queryFn: () => api<SetupGuide[]>('GET', `${base(orgSlug, projectSlug)}/setup`),
    staleTime: Number.POSITIVE_INFINITY,
  })
}

export function deleteBundle(orgSlug: string, projectSlug: string, bundleID: number) {
  return api<void>('DELETE', `${base(orgSlug, projectSlug)}/${bundleID}`)
}

// usesSourceMaps is whether a project's platform ships code that source maps apply to.
export function usesSourceMaps(platform: string): boolean {
  return platform === 'javascript' || platform === 'node'
}

const units = ['bytes', 'KB', 'MB', 'GB', 'TB']

// formatBytes reads like "1.4 MB", in powers of 1000 as file managers show sizes.
export function formatBytes(n: number): string {
  let i = 0
  let v = n
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  if (i === 0) return `${n.toLocaleString()} ${n === 1 ? 'byte' : 'bytes'}`
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`
}

export const fileTypeLabels: Record<string, string> = {
  minified_source: 'Minified',
  source_map: 'Source map',
}
