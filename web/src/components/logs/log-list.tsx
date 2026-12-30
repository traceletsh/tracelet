import { Link } from '@tanstack/react-router'
import { ChartGantt, ChevronRight, Clock, Filter, ListFilter } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { PlatformIcon } from '@/components/platform-icon'
import { Button } from '@/components/ui/button'
import { attributeValue, type LogRecord } from '@/lib/logs'
import { formatDateTime } from '@/lib/time'
import { cn } from '@/lib/utils'
import { LevelTag } from './level'

// logTime shows a record's date and time, to the millisecond, in a fixed width so rows line up.
export function logTime(iso: string): string {
  const d = new Date(iso)
  const date = d.toLocaleDateString(undefined, { month: 'short', day: '2-digit' })
  const time = d.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    fractionalSecondDigits: 3,
    hourCycle: 'h23',
  })
  return `${date} ${time}`
}

export interface LogActions {
  // onTerm adds key:value to the search.
  onTerm?: (key: string, value: unknown) => void
  onAround?: (log: LogRecord) => void
  onPattern?: (pattern: string) => void
  // onTraceLogs searches for the records of a trace that has no spans to show.
  onTraceLogs?: (traceId: string) => void
}

// LogList shows records one per line; a record opens to show its fields and attributes.
export function LogList({
  logs,
  orgSlug,
  showProject = true,
  showTrace = true,
  actions = {},
  marker,
  className,
}: {
  logs: LogRecord[]
  orgSlug: string
  showProject?: boolean
  // showTrace links each record to its trace; a trace's own page leaves the link out.
  showTrace?: boolean
  actions?: LogActions
  // marker puts a line among records ordered oldest first, such as where an error happened.
  marker?: { time: string; label: string }
  className?: string
}) {
  const [open, setOpen] = useState<Set<number>>(new Set())
  const toggle = (id: number) =>
    setOpen((prev) => {
      const next = new Set(prev)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const markAt = marker ? logs.findIndex((l) => Date.parse(l.time) > Date.parse(marker.time)) : -1
  const markLine = marker && (
    <li
      key="marker"
      className="flex items-center gap-3 bg-red-500/5 px-4 py-1.5 text-xs font-medium text-red-700 dark:text-red-400"
    >
      <span className="size-2 rounded-full bg-red-500" />
      {logTime(marker.time)}
      <span>{marker.label}</span>
    </li>
  )
  return (
    <ul className={cn('divide-y', className)}>
      {logs.map((l, i) => [
        i === markAt && markLine,
        <LogRow
          key={l.id}
          log={l}
          orgSlug={orgSlug}
          open={open.has(l.id)}
          onToggle={() => toggle(l.id)}
          showProject={showProject}
          showTrace={showTrace}
          actions={actions}
        />,
      ])}
      {marker && markAt === -1 && markLine}
    </ul>
  )
}

function LogRow({
  log,
  orgSlug,
  open,
  onToggle,
  showProject,
  showTrace,
  actions,
}: {
  log: LogRecord
  orgSlug: string
  open: boolean
  onToggle: () => void
  showProject: boolean
  showTrace: boolean
  actions: LogActions
}) {
  const failed = log.level === 'error' || log.level === 'fatal'
  return (
    <li className={cn('relative', open && 'bg-muted/30')}>
      {failed && <span className="absolute inset-y-0 left-0 w-[3px] bg-red-500" />}
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className="flex w-full items-start gap-3 px-4 py-3 text-left hover:bg-muted/40 focus-visible:bg-muted/40 focus-visible:outline-none"
      >
        <ChevronRight
          className={cn(
            'mt-0.5 size-3.5 shrink-0 text-muted-foreground transition-transform',
            open && 'rotate-90',
          )}
        />
        <time
          dateTime={log.time}
          title={formatDateTime(log.time)}
          className="mt-px shrink-0 font-mono text-xs text-muted-foreground tabular-nums"
        >
          {logTime(log.time)}
        </time>
        <LevelTag level={log.level} className="mt-px" />
        {showProject && (
          <span
            className="mt-px hidden w-24 shrink-0 items-center gap-1.5 truncate text-xs text-muted-foreground md:flex"
            title={log.project.name}
          >
            <PlatformIcon platform={log.project.platform} className="size-4 rounded-sm p-0.5" />
            <span className="truncate">{log.project.slug}</span>
          </span>
        )}
        <span
          className={cn(
            'min-w-0 flex-1 font-mono text-[13px] leading-5',
            open ? 'break-words whitespace-pre-wrap' : 'truncate',
          )}
        >
          {log.body || <span className="text-muted-foreground italic">No message</span>}
        </span>
      </button>
      {open && <LogDetails log={log} orgSlug={orgSlug} showTrace={showTrace} actions={actions} />}
    </li>
  )
}

function LogDetails({
  log,
  orgSlug,
  showTrace,
  actions,
}: {
  log: LogRecord
  orgSlug: string
  showTrace: boolean
  actions: LogActions
}) {
  const facts: Fact[] = [
    {
      label: 'Time',
      value: (
        <span title={log.time} className="font-mono text-xs">
          {new Date(log.time).toLocaleString(undefined, {
            year: 'numeric',
            month: 'short',
            day: 'numeric',
            hour: '2-digit',
            minute: '2-digit',
            second: '2-digit',
            fractionalSecondDigits: 3,
            hourCycle: 'h23',
          })}
        </span>
      ),
    },
    { label: 'Project', value: log.project.name },
  ]
  const add = (label: string, term: string, value: string | null, mono = false) => {
    if (value)
      facts.push({
        label,
        value: mono ? <span className="font-mono text-xs">{value}</span> : value,
        term: [term, value],
      })
  }
  add('Release', 'release', log.release, true)
  add('Environment', 'environment', log.environment)
  add('Logger', 'logger', log.logger, true)
  add('Service', 'service', log.service)
  if (log.template && log.template !== log.body) add('Template', 'template', log.template, true)
  add('Trace ID', 'trace', log.trace_id, true)
  add('Span ID', 'span', log.span_id, true)
  const traceLink = showTrace && log.trace_id && log.has_spans
  return (
    <div className="grid gap-4 px-4 pt-1 pb-5 sm:pl-11">
      <div className="flex flex-wrap gap-2.5">
        {traceLink && log.trace_id && (
          <Button asChild size="sm" variant="outline">
            <Link
              to="/o/$orgSlug/traces/$traceId"
              params={{ orgSlug, traceId: log.trace_id }}
              search={log.span_id ? { span: log.span_id } : {}}
            >
              <ChartGantt />
              View trace
            </Link>
          </Button>
        )}
        {!traceLink && log.trace_id && actions.onTraceLogs && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => log.trace_id && actions.onTraceLogs?.(log.trace_id)}
            title="This trace has no spans; tracing is off or it was not sampled"
          >
            <ChartGantt />
            Logs with this trace ID
          </Button>
        )}
        {actions.onAround && (
          <Button size="sm" variant="outline" onClick={() => actions.onAround?.(log)}>
            <Clock />
            Logs around this
          </Button>
        )}
        {actions.onPattern && (
          <Button size="sm" variant="outline" onClick={() => actions.onPattern?.(log.pattern)}>
            <ListFilter />
            Same message
          </Button>
        )}
      </div>
      <div className="overflow-hidden rounded-lg border bg-background">
        <dl className="divide-y text-sm">
          {facts.map((f) => (
            <Row
              key={f.label}
              term={f.term}
              onTerm={actions.onTerm}
              className="grid-cols-[minmax(0,1fr)_minmax(0,3fr)]"
            >
              <dt className="px-4 py-2 text-muted-foreground">{f.label}</dt>
              <dd className="min-w-0 py-2 pr-10 wrap-anywhere">{f.value}</dd>
            </Row>
          ))}
        </dl>
        <Values title="Attributes" values={log.attributes} onTerm={actions.onTerm} />
        {log.resource && <Values title="Sent by" values={log.resource} />}
      </div>
    </div>
  )
}

function Values({
  title,
  values,
  onTerm,
}: {
  title: string
  values: Record<string, unknown>
  onTerm?: (key: string, value: unknown) => void
}) {
  const keys = Object.keys(values).sort()
  if (!keys.length) return null
  return (
    <section>
      <h3 className="border-y bg-muted/40 px-4 py-1.5 text-xs font-medium text-muted-foreground">
        {title}
      </h3>
      <dl className="divide-y font-mono text-xs">
        {keys.map((k) => (
          <Row
            key={k}
            term={[k, values[k]]}
            onTerm={onTerm}
            className="grid-cols-[minmax(0,1fr)_minmax(0,3fr)] divide-x"
          >
            <dt className="px-4 py-2 text-muted-foreground wrap-anywhere">{k}</dt>
            <dd className="min-w-0 py-2 pr-10 pl-3 whitespace-pre-wrap wrap-anywhere">
              {attributeValue(values[k])}
            </dd>
          </Row>
        ))}
      </dl>
    </section>
  )
}

interface Fact {
  label: string
  value: ReactNode
  // term is the key and value a search for this fact uses, if it can be searched for.
  term?: [string, unknown]
}

// Row is one line of a details table, with a button that searches for its value on hover.
function Row({
  term,
  onTerm,
  className,
  children,
}: {
  term?: [string, unknown]
  onTerm?: (key: string, value: unknown) => void
  className?: string
  children: ReactNode
}) {
  return (
    <div className={cn('group relative grid items-baseline', className)}>
      {children}
      {term && onTerm && (
        <button
          type="button"
          onClick={() => onTerm(term[0], term[1])}
          aria-label={`Search for ${term[0]} ${attributeValue(term[1])}`}
          title="Search for this value"
          className="absolute top-2 right-3 text-muted-foreground opacity-0 group-hover:opacity-100 hover:text-foreground focus-visible:opacity-100"
        >
          <Filter className="size-3.5" />
        </button>
      )}
    </div>
  )
}
