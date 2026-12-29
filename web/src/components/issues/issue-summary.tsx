import type * as React from 'react'
import { Card } from '@/components/ui/card'
import {
  dayLabel,
  type EventData,
  type Frame,
  frameLocation,
  hasContext,
  type Issue,
  type IssueEvent,
  localDays,
  unmappedFrame,
} from '@/lib/issues'
import { standsOut, type TagFacet } from '@/lib/tags'
import { timeAgo } from '@/lib/time'
import { Sparkline } from './issue-bits'
import { CodeLines } from './stack-trace'

// IssueSummary leads with the failing code, since that is where fixing starts, and keeps the
// numbers that say how much it matters beside it.
export function IssueSummary({
  issue,
  event,
  facets,
}: {
  issue: Issue
  event: IssueEvent | undefined
  facets: TagFacet[]
}) {
  return (
    <Card className="gap-0 overflow-hidden py-0 lg:grid lg:grid-cols-[minmax(0,1fr)_19.5rem]">
      <Failure event={event?.event} />
      <Stats issue={issue} facets={facets} />
    </Card>
  )
}

// failingFrame is the frame of the app's own code nearest the error, else the frame nearest
// the error.
function failingFrame(event: EventData): Frame | undefined {
  const exceptions = event.exceptions ?? []
  const frames =
    exceptions[exceptions.length - 1]?.stacktrace?.frames ?? event.stacktrace?.frames ?? []
  return frames.findLast((f) => f.in_app) ?? frames[frames.length - 1]
}

function Failure({ event }: { event: EventData | undefined }) {
  if (!event) return <div className="min-h-32" />
  const frame = failingFrame(event)
  const main = event.exceptions?.[event.exceptions.length - 1]
  const what = main ? [main.type, main.value].filter(Boolean).join(': ') : event.message
  if (!frame) {
    return (
      <Pane title={<span className="font-sans text-muted-foreground">Message</span>}>
        <Said text={what} note="The SDK sent no stack trace with this event." />
      </Pane>
    )
  }
  return (
    <Pane
      title={
        <>
          <span className="font-medium wrap-anywhere">
            {frameLocation(frame)}
            {frame.lineno ? `:${frame.lineno}` : ''}
          </span>
          {frame.function && (
            <span className="text-muted-foreground wrap-anywhere">{frame.function}</span>
          )}
        </>
      }
    >
      {hasContext(frame) ? (
        <CodeLines frame={frame} platform={event.platform} className="flex-1" />
      ) : (
        <Said text={what} note={missingCodeNote(frame)} />
      )}
    </Pane>
  )
}

function Pane({ title, children }: { title: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col">
      <p className="flex min-w-0 flex-wrap items-baseline gap-x-2 border-b px-4 py-2.5 font-mono text-[13px]">
        {title}
      </p>
      {children}
    </div>
  )
}

function Said({ text, note }: { text: string | undefined; note: string }) {
  return (
    <div className="grid content-start gap-2 p-4">
      {text && <p className="font-mono text-sm whitespace-pre-wrap wrap-anywhere">{text}</p>}
      <p className="text-xs text-muted-foreground">{note}</p>
    </div>
  )
}

function Stats({ issue, facets }: { issue: Issue; facets: TagFacet[] }) {
  const last24h = issue.stats_24h.reduce((a, b) => a + b, 0)
  const days = issue.hourly_30d ? localDays(issue.hourly_30d, 30) : null
  const last30d = days?.reduce((n, d) => n + d.count, 0) ?? 0
  const phrases = standsOut(facets)
  return (
    <div className="grid content-start gap-4 border-t p-4 text-sm lg:border-t-0 lg:border-l">
      {days && (
        <div className="grid gap-1.5">
          <Sparkline
            values={days.map((d) => d.count)}
            label={`${last30d} events in the last 30 days`}
            describe={(i, v) => `${v} ${dayLabel(days[i].day, days.length - 1 - i)}`}
            className="h-9 w-full"
          />
          <p className="flex justify-between text-xs text-muted-foreground">
            <span>30 days</span>
            <span className="tabular-nums">
              {last24h.toLocaleString()} today · {last30d.toLocaleString()} in all
            </span>
          </p>
        </div>
      )}
      <p>
        <Count n={issue.users} one="user" many="users" />
        <span className="text-muted-foreground"> · </span>
        <Count n={issue.events} one="event" many="events" />
      </p>
      <dl className="grid gap-1">
        <Seen label="First" at={issue.first_seen_at} release={issue.first_release} />
        <Seen label="Last" at={issue.last_seen_at} release={issue.last_release} />
        {issue.regressed_at && (
          <dd className="text-amber-700 dark:text-amber-400">
            Came back {timeAgo(issue.regressed_at)}
          </dd>
        )}
      </dl>
      {phrases.length > 0 && (
        <ul className="grid gap-1 border-t pt-3">
          {phrases.map((p) => (
            <li key={p} className="flex items-baseline gap-2">
              <span className="size-1.5 shrink-0 translate-y-[-1px] rounded-full bg-brand" />
              <span className="min-w-0 wrap-anywhere">{p}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function Count({ n, one, many }: { n: number; one: string; many: string }) {
  return (
    <>
      <span className="font-medium tabular-nums">{n.toLocaleString()}</span>{' '}
      <span className="text-muted-foreground">{n === 1 ? one : many}</span>
    </>
  )
}

function Seen({ label, at, release }: { label: string; at: string; release: string | null }) {
  return (
    <div className="flex min-w-0 items-baseline gap-2">
      <dt className="w-9 shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 truncate">
        <span title={new Date(at).toLocaleString()}>{timeAgo(at)}</span>
        {release && (
          <span className="font-mono text-xs text-muted-foreground" title={release}>
            {' '}
            in {release}
          </span>
        )}
      </dd>
    </div>
  )
}

// missingCodeNote explains why there is no code to show: why the source map did not apply,
// when one was looked up.
function missingCodeNote(frame: Frame): string {
  const unmapped = unmappedFrame(frame)
  if (unmapped) return `Source maps could not map this frame. ${unmapped.reason}`
  if (frame.source_map?.status === 'resolved')
    return 'The source map does not include the original source.'
  return 'The SDK sent no source lines for this frame. Most send them for server code; browser code needs source maps.'
}
