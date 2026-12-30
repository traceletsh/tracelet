import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { EmptyNote } from '@/components/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { maxTraceLogs, traceLogsQuery } from '@/lib/logs'
import { cn } from '@/lib/utils'
import { LogList } from './log-list'

// TraceLogs shows the records written during a trace, earliest first. Given a span, it shows only
// those of the span and the spans below it. It shows nothing when the trace has no logs, so pages
// without logs stay as they were.
export function TraceLogs({
  orgSlug,
  traceId,
  spanId,
  marker,
  showTrace = false,
  className,
}: {
  orgSlug: string
  traceId: string
  spanId?: string
  marker?: { time: string; label: string }
  showTrace?: boolean
  className?: string
}) {
  const all = useQuery(traceLogsQuery(orgSlug, traceId))
  const ofSpan = useQuery({
    ...traceLogsQuery(orgSlug, traceId, spanId),
    enabled: !!spanId && !!all.data?.logs.length,
    placeholderData: keepPreviousData,
  })
  const logs = spanId ? ofSpan : all
  if (all.isPending || (spanId && ofSpan.isPending)) {
    return <Skeleton className={cn('h-24', className)} />
  }
  if (!all.data?.logs.length) return null
  const shown = logs.data?.logs ?? []
  const projects = new Set(all.data.logs.map((l) => l.project.id))
  return (
    <section className={cn('grid gap-3', className)}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold tracking-tight">
          Logs{' '}
          <span className="font-normal text-muted-foreground tabular-nums">
            {shown.length.toLocaleString()}
            {shown.length >= maxTraceLogs && '+'}
          </span>
        </h2>
        <Link
          to="/o/$orgSlug/logs"
          params={{ orgSlug }}
          search={{ trace: traceId }}
          className="text-sm text-muted-foreground hover:text-foreground"
        >
          Open in Logs
        </Link>
      </div>
      {shown.length ? (
        <div className="overflow-hidden rounded-xl border">
          <LogList
            logs={shown}
            orgSlug={orgSlug}
            showProject={projects.size > 1}
            showTrace={showTrace}
            marker={marker}
          />
        </div>
      ) : (
        <EmptyNote className="rounded-xl border">
          No logs from this span or the spans below it.
        </EmptyNote>
      )}
    </section>
  )
}
