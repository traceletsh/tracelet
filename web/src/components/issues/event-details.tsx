import type * as React from 'react'
import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { type Breadcrumb, beforeEvent, type EventData, formatValue } from '@/lib/issues'
import { cn } from '@/lib/utils'
import { KeyValues, LevelMark, Section } from './issue-bits'

const breadcrumbsShown = 10

// Breadcrumbs lists what happened before the event, oldest first, so the last row is what came
// right before it, each timed from the event. Only the latest few show until asked for more.
export function Breadcrumbs({
  breadcrumbs,
  eventTimestamp,
}: {
  breadcrumbs: Breadcrumb[]
  eventTimestamp: string
}) {
  const [all, setAll] = useState(false)
  const hidden = all ? 0 : Math.max(0, breadcrumbs.length - breadcrumbsShown)
  const shown = breadcrumbs.map((b, position) => ({ b, position })).slice(hidden)
  return (
    <Section
      title="Breadcrumbs"
      action={
        hidden > 0 && (
          <Button variant="ghost" size="xs" onClick={() => setAll(true)}>
            Show {hidden} earlier
          </Button>
        )
      }
    >
      <ol className="divide-y overflow-hidden rounded-lg border text-sm">
        {shown.map(({ b, position }) => (
          <li
            key={position}
            className="grid grid-cols-[6.5rem_8rem_1fr] items-start gap-3 px-3 py-2"
          >
            <time
              dateTime={b.timestamp}
              title={clock(b.timestamp)}
              className="text-xs text-muted-foreground tabular-nums"
            >
              {beforeEvent(b.timestamp, eventTimestamp)}
            </time>
            <span className="flex min-w-0 items-center gap-1.5">
              <LevelMark level={b.level ?? 'info'} className="size-1.5" />
              <span className="truncate text-xs font-medium">
                {b.category || b.type || 'default'}
              </span>
            </span>
            <div className="grid min-w-0 gap-1">
              {b.message && <p className="break-words">{b.message}</p>}
              {b.data && Object.keys(b.data).length > 0 && (
                <p className="font-mono text-xs break-words text-muted-foreground">
                  {Object.entries(b.data)
                    .map(([k, v]) => `${k}=${formatValue(v)}`)
                    .join('  ')}
                </p>
              )}
            </div>
          </li>
        ))}
      </ol>
    </Section>
  )
}

function clock(iso: string): string {
  const d = new Date(iso)
  return `${d.toLocaleString(undefined, { hour12: false })}.${String(d.getMilliseconds()).padStart(3, '0')}`
}

// eventTags are the event's own tags plus the fields worth filtering by, as Sentry shows them.
function eventTags(event: EventData): [string, string][] {
  const builtin: [string, string | undefined][] = [
    ['level', event.level],
    ['environment', event.environment],
    ['release', event.release],
    ['server_name', event.server_name],
    ['transaction', event.transaction],
    ['logger', event.logger],
    ['url', event.request?.url],
  ]
  const tags = new Map<string, string>()
  for (const [k, v] of builtin) if (v) tags.set(k, v)
  for (const [k, v] of Object.entries(event.tags ?? {})) tags.set(k, v)
  return [...tags.entries()].sort(([a], [b]) => a.localeCompare(b))
}

export function Tags({ event }: { event: EventData }) {
  const tags = eventTags(event)
  if (!tags.length) return null
  return (
    <Section title="Tags">
      <div className="flex flex-wrap gap-1.5">
        {tags.map(([k, v]) => (
          <Badge
            key={k}
            variant="outline"
            className="max-w-full gap-0 overflow-hidden p-0 font-normal"
            title={`${k}: ${v}`}
          >
            <span className="bg-muted px-2 py-0.5 text-muted-foreground">{k}</span>
            <span className="truncate px-2 py-0.5 font-mono">{v}</span>
          </Badge>
        ))}
      </div>
    </Section>
  )
}

export function RequestPanel({ request }: { request: NonNullable<EventData['request']> }) {
  return (
    <Section title="Request">
      <div className="grid gap-4 rounded-lg border p-4">
        {(request.method || request.url) && (
          <p className="font-mono text-sm break-all">
            {request.method && <span className="mr-2 font-semibold">{request.method}</span>}
            {request.url}
          </p>
        )}
        {request.query_string && <Labelled label="Query">{request.query_string}</Labelled>}
        {request.headers && Object.keys(request.headers).length > 0 && (
          <Labelled label="Headers">
            <KeyValues entries={Object.entries(request.headers)} />
          </Labelled>
        )}
        {request.cookies && <Labelled label="Cookies">{request.cookies}</Labelled>}
        {request.data !== undefined && request.data !== null && (
          <Labelled label="Body">
            <pre className="overflow-x-auto rounded-md bg-muted/40 p-3 font-mono text-[13px]">
              {typeof request.data === 'string'
                ? request.data
                : JSON.stringify(request.data, null, 2)}
            </pre>
          </Labelled>
        )}
        {request.env && Object.keys(request.env).length > 0 && (
          <Labelled label="Environment">
            <KeyValues entries={Object.entries(request.env)} />
          </Labelled>
        )}
      </div>
    </Section>
  )
}

function Labelled({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-1.5">
      <p className="text-xs font-medium text-muted-foreground">{label}</p>
      {typeof children === 'string' ? (
        <p className="font-mono text-[13px] break-all">{children}</p>
      ) : (
        children
      )}
    </div>
  )
}

export function UserPanel({ user }: { user: NonNullable<EventData['user']> }) {
  const entries: [string, unknown][] = [
    ['ID', user.id],
    ['Email', user.email],
    ['Username', user.username],
    ['Name', user.name],
    ['IP address', user.ip_address],
    ['Segment', user.segment],
    ...Object.entries(user.data ?? {}),
  ]
  return (
    <Section title="User">
      <div className="rounded-lg border p-4">
        <KeyValues entries={entries} />
      </div>
    </Section>
  )
}

const contextTitles: Record<string, string> = {
  os: 'Operating system',
  runtime: 'Runtime',
  browser: 'Browser',
  device: 'Device',
  app: 'App',
  culture: 'Locale',
  trace: 'Trace',
  cloud_resource: 'Cloud',
}

// Contexts shows each context the SDK described, such as the runtime and operating system.
export function Contexts({ contexts }: { contexts: Record<string, unknown> }) {
  const entries = Object.entries(contexts).filter(
    ([, v]) => v && typeof v === 'object' && Object.keys(v).length > 0,
  )
  if (!entries.length) return null
  return (
    <Section title="Contexts">
      <div className="grid gap-3 sm:grid-cols-2">
        {entries.map(([name, value]) => (
          <div key={name} className="grid content-start gap-2 rounded-lg border p-4">
            <p className="text-sm font-medium">{contextTitles[name] ?? name}</p>
            <KeyValues
              entries={Object.entries(value as Record<string, unknown>).filter(
                ([k]) => k !== 'type',
              )}
            />
          </div>
        ))}
      </div>
    </Section>
  )
}

export function Extra({ extra }: { extra: Record<string, unknown> }) {
  if (!Object.keys(extra).length) return null
  return (
    <Section title="Additional data">
      <div className="rounded-lg border p-4">
        <KeyValues entries={Object.entries(extra)} />
      </div>
    </Section>
  )
}

export function MessageBlock({ message, className }: { message: string; className?: string }) {
  return (
    <Section title="Message">
      <pre
        className={cn(
          'overflow-x-auto rounded-lg border bg-muted/30 p-4 font-mono text-sm whitespace-pre-wrap',
          className,
        )}
      >
        {message}
      </pre>
    </Section>
  )
}
