import { queryOptions } from '@tanstack/react-query'
import { api } from './api'

export interface TagValue {
  value: string
  count: number
  first_seen_at: string
  last_seen_at: string
}

// TagFacet is how an issue's events split over the values of one tag.
export interface TagFacet {
  key: string
  // total is how many events carried the tag; distinct how many values it has.
  total: number
  distinct: number
  // capped: the tag reached the values an issue keeps, so the shares are approximate.
  capped: boolean
  // values are the most common first.
  values: TagValue[]
}

export function issueTagsQuery(orgSlug: string, issueId: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'detail', issueId, 'tags'],
    queryFn: () => api<TagFacet[]>('GET', `/organizations/${orgSlug}/issues/${issueId}/tags`),
  })
}

export function issueTagValuesQuery(orgSlug: string, issueId: string, key: string) {
  return queryOptions({
    queryKey: ['organizations', orgSlug, 'issues', 'detail', issueId, 'tags', key],
    queryFn: () =>
      api<TagFacet>(
        'GET',
        `/organizations/${orgSlug}/issues/${issueId}/tags/${encodeURIComponent(key)}`,
      ),
  })
}

// Keys come in the order people look for them; others follow by name. The .name and family
// variants repeat browser, os, runtime and device, and are there to search by, not to read.
const keyOrder = [
  'environment',
  'release',
  'handled',
  'browser',
  'os',
  'runtime',
  'device',
  'transaction',
  'url',
  'user',
  'server_name',
  'level',
  'mechanism',
  'logger',
]
const searchOnly = new Set(['browser.name', 'os.name', 'runtime.name', 'device.family'])

export function orderFacets(facets: TagFacet[]): TagFacet[] {
  const rank = (key: string) => {
    const i = keyOrder.indexOf(key)
    return i < 0 ? keyOrder.length : i
  }
  return facets
    .filter((f) => !searchOnly.has(f.key) && f.values.length > 0)
    .sort((a, b) => rank(a.key) - rank(b.key) || a.key.localeCompare(b.key))
}

// share is a value's part of the tag's events, rounded down, so 99.6% never reads as all.
export function share(count: number, total: number): number {
  return total ? Math.floor((count / total) * 100) : 0
}

// A value stands out once it covers this much of a tag's events, over enough events to mean
// something.
const standsOutShare = 0.8
const standsOutEvents = 5
const standsOutShown = 4
const plainKeys = new Set(['level', 'mechanism', 'logger', 'user', 'url'])

// standsOut picks the tag values most of an issue's events share, as short phrases such as
// "only in production" or "94% on Chrome 131", so where an issue happens is clear at a
// glance.
export function standsOut(facets: TagFacet[]): string[] {
  const out: string[] = []
  for (const f of orderFacets(facets)) {
    const top = f.values[0]
    if (plainKeys.has(f.key) || f.total < standsOutEvents || top.count < f.total * standsOutShare) {
      continue
    }
    const all = top.count === f.total
    const pct = `${share(top.count, f.total)}%`
    switch (f.key) {
      case 'environment':
        out.push(all ? `only in ${top.value}` : `${pct} in ${top.value}`)
        break
      case 'release':
        out.push(all ? `only in release ${top.value}` : `${pct} in release ${top.value}`)
        break
      case 'handled': {
        const how = top.value === 'no' ? 'unhandled' : 'handled'
        out.push(all ? `always ${how}` : `${pct} ${how}`)
        break
      }
      case 'browser':
      case 'os':
      case 'runtime':
      case 'device':
        out.push(all ? `only on ${top.value}` : `${pct} on ${top.value}`)
        break
      default:
        out.push(all ? `always ${f.key} ${top.value}` : `${pct} ${f.key} ${top.value}`)
    }
  }
  return out.slice(0, standsOutShown)
}
