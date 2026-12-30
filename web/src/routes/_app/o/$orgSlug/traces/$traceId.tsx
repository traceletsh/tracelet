import { useSuspenseQuery } from '@tanstack/react-query'
import { createFileRoute, Link, redirect, useNavigate } from '@tanstack/react-router'
import { ArrowLeft, Check, CircleAlert, Copy, TriangleAlert } from 'lucide-react'
import { useMemo } from 'react'
import { useCopy } from '@/components/copy-field'
import { EmptyNote } from '@/components/empty-state'
import { TraceLogs } from '@/components/logs/trace-logs'
import { ErrorList, SpanDetails, Waterfall } from '@/components/traces/waterfall'
import { Button } from '@/components/ui/button'
import { isApiError } from '@/lib/api'
import { formatDateTime } from '@/lib/time'
import { formatDuration, projectColor, traceQuery, waterfall } from '@/lib/traces'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/traces/$traceId')({
  validateSearch: (search): { span?: string } => ({
    span: typeof search.span === 'string' && search.span ? search.span : undefined,
  }),
  loader: async ({ context, params }) => {
    try {
      await context.queryClient.ensureQueryData(traceQuery(params.orgSlug, params.traceId))
    } catch (err) {
      if (isApiError(err, 'not_found')) {
        throw redirect({ to: '/o/$orgSlug/traces', params: { orgSlug: params.orgSlug } })
      }
      throw err
    }
  },
  component: TracePage,
})

function TracePage() {
  const { orgSlug, traceId } = Route.useParams()
  const { span: spanParam } = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const trace = useSuspenseQuery(traceQuery(orgSlug, traceId)).data
  const layout = useMemo(() => waterfall(trace.spans), [trace.spans])
  const root = layout.rows[0]?.span
  const selected = trace.spans.find((s) => s.span_id === spanParam) ?? root
  // The root shows the whole trace, along with logs from spans that were never sent.
  const logSpan = selected?.span_id === root?.span_id ? undefined : selected?.span_id
  const select = (span: string) =>
    void navigate({ search: (prev) => ({ ...prev, span }), replace: true })

  return (
    <div className="page-wide grid gap-6">
      <Link
        to="/o/$orgSlug/traces"
        params={{ orgSlug }}
        className="flex w-fit items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft className="size-4" /> Traces
      </Link>

      <header className="grid gap-3">
        <h1 className="text-xl font-semibold tracking-tight wrap-anywhere">
          {root?.name ?? 'Trace'}
        </h1>
        <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm text-muted-foreground">
          <TraceId id={trace.trace_id} />
          {root && <span className="tabular-nums">{formatDateTime(layout.start)}</span>}
          <span>
            <span className="font-medium text-foreground tabular-nums">
              {formatDuration(layout.durationMs)}
            </span>{' '}
            total
          </span>
          <span>
            <span className="font-medium text-foreground tabular-nums">{trace.spans.length}</span>{' '}
            {trace.spans.length === 1 ? 'span' : 'spans'}
          </span>
          {trace.projects.length > 1 && (
            <span className="flex flex-wrap items-center gap-3">
              {trace.projects.map((p) => (
                <span key={p.id} className="flex items-center gap-1.5">
                  <span className={cn('size-2 rounded-full', projectColor(trace.projects, p.id))} />
                  {p.name}
                </span>
              ))}
            </span>
          )}
        </div>
      </header>

      {trace.truncated && (
        <p className="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-800 dark:text-amber-300">
          <TriangleAlert className="size-4 shrink-0" />
          This trace is too large to show in full; only its first {trace.spans.length} spans are
          here.
        </p>
      )}

      {trace.errors.length > 0 && (
        <section className="grid gap-2 rounded-xl border border-red-500/30 bg-red-500/5 p-4">
          <h2 className="flex items-center gap-2 text-sm font-medium">
            <CircleAlert className="size-4 text-red-600 dark:text-red-400" />
            {trace.errors.length === 1
              ? 'An error happened in this trace'
              : `${trace.errors.length} errors happened in this trace`}
          </h2>
          <ErrorList orgSlug={orgSlug} errors={trace.errors} />
        </section>
      )}

      {trace.spans.length ? (
        <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
          <div className="grid min-w-0 gap-6">
            <Waterfall trace={trace} selected={selected?.span_id} onSelect={select} />
            <TraceLogs orgSlug={orgSlug} traceId={trace.trace_id} spanId={logSpan} />
          </div>
          {selected && (
            <aside className="xl:sticky xl:top-4">
              <SpanDetails
                orgSlug={orgSlug}
                trace={trace}
                span={selected}
                traceStart={layout.start}
              />
            </aside>
          )}
        </div>
      ) : (
        <EmptyNote className="rounded-xl border">
          No spans were received for this trace, only the errors above. Turn on tracing in the SDK
          to see where the time went.
        </EmptyNote>
      )}
      {!trace.spans.length && <TraceLogs orgSlug={orgSlug} traceId={trace.trace_id} />}
    </div>
  )
}

function TraceId({ id }: { id: string }) {
  const { copied, copy } = useCopy('Trace ID copied.')
  return (
    <span className="flex items-center gap-1">
      <span className="font-mono text-xs">{id}</span>
      <Button
        variant="ghost"
        size="icon-sm"
        className="size-6"
        aria-label="Copy trace ID"
        title="Copy trace ID"
        onClick={() => copy(id)}
      >
        {copied ? <Check /> : <Copy />}
      </Button>
    </span>
  )
}
