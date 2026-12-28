import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { FormError } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { issueTagsQuery, issueTagValuesQuery, orderFacets, share, type TagFacet } from '@/lib/tags'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

// A tag's top values take the series colours in order, most common first; the rest share grey.
const shades = ['bg-series-1', 'bg-series-2', 'bg-series-3', 'bg-series-4', 'bg-series-5']
const otherShade = 'bg-muted-foreground/25'

const events = (n: number) => `${n.toLocaleString()} ${n === 1 ? 'event' : 'events'}`

// TagFacets shows how an issue's events split over each tag: a bar per tag, opening into its
// most common values.
export function TagFacets({ orgSlug, issueId }: { orgSlug: string; issueId: string }) {
  const tags = useQuery(issueTagsQuery(orgSlug, issueId))
  if (tags.isPending) return <Skeleton className="h-48 rounded-xl" />
  if (tags.error) return <FormError error={tags.error} />
  const facets = orderFacets(tags.data)
  if (!facets.length) return null
  return (
    <Card className="gap-0 py-0">
      <CardContent className="grid gap-1 p-3">
        <h2 className="px-2 pt-1 pb-2 text-sm font-semibold tracking-tight">Tags</h2>
        {facets.map((f) => (
          <FacetRow key={f.key} orgSlug={orgSlug} issueId={issueId} facet={f} />
        ))}
      </CardContent>
    </Card>
  )
}

function FacetRow({
  orgSlug,
  issueId,
  facet,
}: {
  orgSlug: string
  issueId: string
  facet: TagFacet
}) {
  const [open, setOpen] = useState(false)
  const top = facet.values[0]
  const rest = facet.total - facet.values.reduce((n, v) => n + v.count, 0)
  return (
    <div className="grid">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="grid gap-1.5 rounded-md px-2 py-1.5 text-left hover:bg-muted/60"
      >
        <span className="flex items-center gap-2 text-xs">
          <ChevronRight
            className={cn(
              'size-3 shrink-0 text-muted-foreground transition-transform',
              open && 'rotate-90',
            )}
          />
          <span className="shrink-0 text-muted-foreground">{facet.key}</span>
          <span className="flex min-w-0 flex-1 items-center justify-end gap-1.5">
            <span className={cn('size-2 shrink-0 rounded-sm', shades[0])} />
            <span className="truncate font-mono" title={top.value}>
              {top.value}
            </span>
          </span>
          <span className="w-9 shrink-0 text-right text-muted-foreground tabular-nums">
            {share(top.count, facet.total)}%
          </span>
        </span>
        <span className="ml-5 flex h-1.5 gap-0.5 overflow-hidden rounded-full">
          {facet.values.map((v, i) => (
            <span
              key={v.value}
              className={shades[i]}
              style={{ flex: `${v.count} 1 0` }}
              title={`${v.value} · ${share(v.count, facet.total)}% · ${events(v.count)}`}
            />
          ))}
          {rest > 0 && (
            <span
              className={otherShade}
              style={{ flex: `${rest} 1 0` }}
              title={`other values · ${share(rest, facet.total)}% · ${events(rest)}`}
            />
          )}
        </span>
      </button>
      {open && (
        <div className="ml-7 grid gap-1 pt-1 pr-2 pb-2">
          <ul className="grid gap-1 text-xs">
            {facet.values.map((v, i) => (
              <li key={v.value} className="flex items-center gap-2">
                <span className={cn('size-2 shrink-0 rounded-sm', shades[i])} />
                <span className="min-w-0 flex-1 truncate font-mono" title={v.value}>
                  {v.value}
                </span>
                <span className="text-muted-foreground tabular-nums" title={events(v.count)}>
                  {share(v.count, facet.total)}%
                </span>
              </li>
            ))}
            {rest > 0 && (
              <li className="flex items-center gap-2 text-muted-foreground">
                <span className={cn('size-2 shrink-0 rounded-sm', otherShade)} />
                <span className="flex-1">
                  {(facet.distinct - facet.values.length).toLocaleString()} other values
                </span>
                <span className="tabular-nums" title={events(rest)}>
                  {share(rest, facet.total)}%
                </span>
              </li>
            )}
          </ul>
          <p className="text-xs text-muted-foreground">
            {events(facet.total)}
            {facet.capped && ' · approximate, too many values to count them all'}
          </p>
          {facet.distinct > facet.values.length && (
            <AllValues orgSlug={orgSlug} issueId={issueId} facet={facet} />
          )}
        </div>
      )}
    </div>
  )
}

function AllValues({
  orgSlug,
  issueId,
  facet,
}: {
  orgSlug: string
  issueId: string
  facet: TagFacet
}) {
  const [open, setOpen] = useState(false)
  const all = useQuery({ ...issueTagValuesQuery(orgSlug, issueId, facet.key), enabled: open })
  const values = all.data?.values ?? []
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="link" size="sm" className="h-auto w-fit p-0 text-xs">
          Show all {facet.distinct.toLocaleString()} values
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] grid-rows-[auto_minmax(0,1fr)] sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="font-mono">{facet.key}</DialogTitle>
          <DialogDescription>
            {facet.distinct.toLocaleString()} values over {events(facet.total)}
            {facet.capped && '; there were more than could be counted, so shares are approximate'}
            {all.data && all.data.distinct > values.length && (
              <>, showing the {values.length.toLocaleString()} most common</>
            )}
            .
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 overflow-auto">
          {all.isPending ? (
            <Skeleton className="h-40" />
          ) : all.error ? (
            <FormError error={all.error} />
          ) : (
            <table className="w-full text-sm">
              <thead className="sticky top-0 bg-background text-xs text-muted-foreground">
                <tr className="border-b">
                  <th className="py-2 text-left font-medium">Value</th>
                  <th className="w-20 py-2 text-right font-medium">Events</th>
                  <th className="w-14 py-2 text-right font-medium">Share</th>
                  <th className="w-28 py-2 text-right font-medium">Last seen</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {values.map((v) => (
                  <tr key={v.value}>
                    <td className="max-w-0 truncate py-1.5 pr-3 font-mono text-xs" title={v.value}>
                      {v.value}
                    </td>
                    <td className="py-1.5 text-right tabular-nums">{v.count.toLocaleString()}</td>
                    <td className="py-1.5 text-right text-muted-foreground tabular-nums">
                      {share(v.count, facet.total)}%
                    </td>
                    <td
                      className="py-1.5 text-right text-muted-foreground"
                      title={new Date(v.last_seen_at).toLocaleString()}
                    >
                      {timeAgo(v.last_seen_at)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

// StandsOut names what most of the issue's events share, such as "only in production".
export function StandsOut({ phrases }: { phrases: string[] }) {
  if (!phrases.length) return null
  return (
    <p className="flex flex-wrap items-center gap-x-1.5 gap-y-1 pl-5 text-sm">
      <span className="text-muted-foreground">Mostly:</span>
      {phrases.map((p, i) => (
        <span key={p} className="flex items-center gap-1.5">
          {i > 0 && <span className="text-muted-foreground">·</span>}
          {p}
        </span>
      ))}
    </p>
  )
}
