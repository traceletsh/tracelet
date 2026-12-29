import { Link } from '@tanstack/react-router'
import { ChevronDown, ChevronRight, CircleAlert } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { PlatformIcon } from '@/components/platform-icon'
import { formatValue } from '@/lib/issues'
import {
  type FailureMark,
  failureMarks,
  formatDuration,
  projectColor,
  type Span,
  type Trace,
  type TraceError,
  visibleRows,
  type WaterfallRow,
  waterfall,
} from '@/lib/traces'
import { cn } from '@/lib/utils'

const ticks = [0, 0.25, 0.5, 0.75, 1]

// Waterfall draws a trace's spans as a tree on its left and as bars against the trace's time on
// its right. Clicking a span selects it; its chevron folds its children away.
export function Waterfall({
  trace,
  selected,
  onSelect,
}: {
  trace: Trace
  selected?: string
  onSelect: (spanId: string) => void
}) {
  const layout = useMemo(() => waterfall(trace.spans), [trace.spans])
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const errorsBySpan = useMemo(() => {
    const out = new Map<string, number>()
    for (const e of trace.errors) if (e.span_id) out.set(e.span_id, (out.get(e.span_id) ?? 0) + 1)
    return out
  }, [trace.errors])
  const marks = useMemo(
    () => failureMarks(layout.rows, new Set(errorsBySpan.keys())),
    [layout.rows, errorsBySpan],
  )
  const rows = visibleRows(layout.rows, collapsed)
  const toggle = (id: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  return (
    <div className="overflow-hidden rounded-xl border">
      <div className="flex h-9 items-center border-b bg-muted/40 text-xs text-muted-foreground">
        <span className="w-2/5 shrink-0 px-4 font-medium">Span</span>
        <div className="relative mr-20 h-full flex-1">
          {ticks.map((t) => (
            <span
              key={t}
              className={cn(
                'absolute top-1/2 -translate-y-1/2 tabular-nums',
                t === 0 ? 'translate-x-0' : t === 1 ? '-translate-x-full' : '-translate-x-1/2',
              )}
              style={{ left: `${t * 100}%` }}
            >
              {formatDuration(layout.durationMs * t)}
            </span>
          ))}
        </div>
      </div>
      <ul>
        {rows.map((row) => (
          <SpanRow
            key={row.span.span_id}
            row={row}
            trace={trace}
            errors={errorsBySpan.get(row.span.span_id) ?? 0}
            mark={marks.get(row.span.span_id)}
            selected={row.span.span_id === selected}
            collapsed={collapsed.has(row.span.span_id)}
            onSelect={() => onSelect(row.span.span_id)}
            onToggle={() => toggle(row.span.span_id)}
          />
        ))}
      </ul>
    </div>
  )
}

function SpanRow({
  row,
  trace,
  errors,
  mark,
  selected,
  collapsed,
  onSelect,
  onToggle,
}: {
  row: WaterfallRow
  trace: Trace
  errors: number
  mark?: FailureMark
  selected: boolean
  collapsed: boolean
  onSelect: () => void
  onToggle: () => void
}) {
  const { span } = row
  // Bars stay visible however short the span; the label follows the bar, or sits before it
  // near the right edge.
  const left = Math.min(row.offset, 1) * 100
  const width = Math.max(row.width * 100, 0.25)
  const labelBefore = left + width > 85
  return (
    <li
      className={cn(
        'relative flex h-8 items-center border-b text-sm last:border-b-0 hover:bg-muted/40',
        selected && 'bg-muted/60 hover:bg-muted/60',
      )}
    >
      {selected && <span className="absolute inset-y-0 left-0 w-[3px] bg-foreground" />}
      <div
        className="flex w-2/5 min-w-0 shrink-0 items-center gap-1 pr-2"
        style={{ paddingLeft: `${0.75 + Math.min(row.depth, 16) * 0.9}rem` }}
      >
        {row.children ? (
          <button
            type="button"
            onClick={onToggle}
            aria-expanded={!collapsed}
            aria-label={`${collapsed ? 'Show' : 'Hide'} ${row.children} spans under ${span.name}`}
            className="relative z-10 flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            {collapsed ? (
              <ChevronRight className="size-3.5" />
            ) : (
              <ChevronDown className="size-3.5" />
            )}
          </button>
        ) : (
          <span className="size-5 shrink-0" />
        )}
        <span
          className={cn(
            'size-2 shrink-0 rounded-full',
            projectColor(trace.projects, span.project_id),
          )}
        />
        <button
          type="button"
          onClick={onSelect}
          aria-pressed={selected}
          className="flex min-w-0 items-baseline gap-2 text-left after:absolute after:inset-0"
        >
          {span.op && (
            <span className="shrink-0 font-mono text-xs text-muted-foreground">{span.op}</span>
          )}
          <span className={cn('truncate', span.is_segment && 'font-medium')} title={span.name}>
            {span.name}
          </span>
        </button>
        {mark?.origin ? (
          <CircleAlert
            className="size-3.5 shrink-0 text-red-600 dark:text-red-400"
            aria-label={errors ? `${errors} errors` : 'Failed'}
          />
        ) : (
          collapsed &&
          mark?.inside && (
            <CircleAlert
              className="size-3.5 shrink-0 text-red-600/50 dark:text-red-400/50"
              aria-label="Failures in hidden spans"
            />
          )
        )}
      </div>
      <div className="relative mr-20 h-full flex-1">
        {ticks.slice(1, -1).map((t) => (
          <span
            key={t}
            className="absolute inset-y-0 w-px bg-border/60"
            style={{ left: `${t * 100}%` }}
          />
        ))}
        <span
          className={cn(
            'absolute top-1/2 h-3 -translate-y-1/2 rounded-[3px]',
            projectColor(trace.projects, span.project_id),
          )}
          style={{ left: `${left}%`, width: `max(${width}%, 2px)` }}
        />
        <span
          className={cn(
            'absolute top-1/2 -translate-y-1/2 px-1.5 text-xs whitespace-nowrap text-muted-foreground tabular-nums',
            labelBefore && '-translate-x-full',
          )}
          style={{ left: labelBefore ? `${left}%` : `calc(${left + width}% + 2px)` }}
        >
          {formatDuration(span.duration_ms)}
        </span>
      </div>
    </li>
  )
}

// SpanDetails describes one span as a table: what it did, how it went, and what it was sent with.
export function SpanDetails({
  orgSlug,
  trace,
  span,
  traceStart,
}: {
  orgSlug: string
  trace: Trace
  span: Span
  traceStart: number
}) {
  const project = trace.projects.find((p) => p.id === span.project_id)
  const errors = trace.errors.filter((e) => e.span_id === span.span_id)
  const offset = new Date(span.start).getTime() - traceStart
  const facts: [string, React.ReactNode][] = [
    ['Duration', formatDuration(span.duration_ms)],
    ['Started', offset > 0 ? `${formatDuration(offset)} into the trace` : 'When the trace began'],
    ['Kind', span.kind],
    [
      'Status',
      span.status === 'error' ? (
        <span key="status" className="text-red-600 dark:text-red-400">
          failed{span.status_message ? ` (${span.status_message})` : ''}
        </span>
      ) : span.status === 'ok' ? (
        'ok'
      ) : (
        'not set'
      ),
    ],
  ]
  if (span.service) facts.push(['Service', span.service])
  if (span.release) facts.push(['Release', span.release])
  if (span.environment) facts.push(['Environment', span.environment])
  facts.push([
    'Span ID',
    <span key="id" className="font-mono text-xs">
      {span.span_id}
    </span>,
  ])

  return (
    <div className="overflow-hidden rounded-xl border">
      <div className="grid gap-1 border-b bg-muted/40 px-4 py-3">
        <p className="flex items-center gap-2 text-xs text-muted-foreground">
          {project && (
            <>
              <PlatformIcon platform={project.platform} className="size-4 rounded-sm p-0.5" />
              {project.name}
            </>
          )}
          {span.op && <span className="font-mono">{span.op}</span>}
        </p>
        {/* Transactions have short names; other spans are often queries or URLs, which read
            better as code than as a heading. */}
        {span.is_segment ? (
          <h2 className="font-semibold wrap-anywhere">{span.name}</h2>
        ) : (
          <h2 className="mt-1 rounded-md border bg-background px-2.5 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap wrap-anywhere">
            {span.name}
          </h2>
        )}
      </div>
      <Table rows={facts} />
      {errors.length > 0 && (
        <Section title="Errors in this span">
          <div className="px-4 py-2.5">
            <ErrorList orgSlug={orgSlug} errors={errors} />
          </div>
        </Section>
      )}
      <Attributes title="Attributes" values={span.attributes} />
      {span.events?.length ? (
        <Section title="Events">
          <Table
            rows={span.events.map((e) => [
              e.name,
              formatDuration(new Date(e.time).getTime() - traceStart),
            ])}
            mono
          />
        </Section>
      ) : null}
      {span.links?.length ? (
        <Section title="Linked spans">
          <ul className="divide-y">
            {span.links.map((l) => (
              <li key={`${l.trace_id}-${l.span_id}`} className="px-4 py-2">
                <Link
                  to="/o/$orgSlug/traces/$traceId"
                  params={{ orgSlug, traceId: l.trace_id }}
                  search={{ span: l.span_id }}
                  className="font-mono text-xs underline-offset-4 hover:underline"
                >
                  {l.trace_id.slice(0, 8)} · {l.span_id}
                </Link>
              </li>
            ))}
          </ul>
        </Section>
      ) : null}
      {span.resource && <Attributes title="Sent by" values={span.resource} />}
    </div>
  )
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section>
      <h3 className="border-y bg-muted/40 px-4 py-1.5 text-xs font-medium text-muted-foreground">
        {title}
      </h3>
      {children}
    </section>
  )
}

function Table({ rows, mono }: { rows: [string, React.ReactNode][]; mono?: boolean }) {
  return (
    <dl className={cn('divide-y text-sm', mono && 'font-mono text-xs')}>
      {rows.map(([label, value]) => (
        <div
          key={label}
          className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] items-baseline gap-3 px-4 py-2"
        >
          <dt className="text-muted-foreground wrap-anywhere">{label}</dt>
          <dd className="min-w-0 wrap-anywhere">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

// KeyValues is a sub-table of keys beside their values. Neither column is cut short: attribute
// keys are long, and wrap rather than truncate.
function KeyValues({ values }: { values: Record<string, unknown> }) {
  return (
    <dl className="divide-y font-mono text-xs">
      {Object.keys(values)
        .sort()
        .map((k) => (
          <div key={k} className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] divide-x">
            <dt className="px-4 py-2 text-muted-foreground wrap-anywhere">
              <Breakable text={k} />
            </dt>
            <dd className="px-3 py-2 whitespace-pre-wrap wrap-anywhere">
              <Breakable text={formatValue(values[k])} />
            </dd>
          </div>
        ))}
    </dl>
  )
}

// Breakable lets dotted names and paths wrap after their separators rather than mid-word.
function Breakable({ text }: { text: string }) {
  const parts = text.split(/(?<=[./])/)
  return parts.map((part, i) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: parts of one string, in a fixed order
    <Fragment key={i}>
      {part}
      {i < parts.length - 1 && <wbr />}
    </Fragment>
  ))
}

function Attributes({ title, values }: { title: string; values: Record<string, unknown> }) {
  if (!Object.keys(values).length) return null
  return (
    <Section title={title}>
      <KeyValues values={values} />
    </Section>
  )
}

export function ErrorList({ orgSlug, errors }: { orgSlug: string; errors: TraceError[] }) {
  return (
    <ul className="grid gap-1.5">
      {errors.map((e) => (
        <li key={e.event_id} className="flex min-w-0 items-baseline gap-2 text-sm">
          <Link
            to="/o/$orgSlug/issues/$issueId"
            params={{ orgSlug, issueId: String(e.issue_id) }}
            search={{ event: e.event_id }}
            className="shrink-0 font-mono text-xs font-medium underline-offset-4 hover:underline"
          >
            {e.short_id}
          </Link>
          <span className="truncate">{e.title}</span>
        </li>
      ))}
    </ul>
  )
}
