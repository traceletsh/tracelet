import { keepPreviousData, useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { createFileRoute, Link, redirect } from '@tanstack/react-router'
import {
  ArrowLeft,
  Braces,
  Check,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  Link2,
} from 'lucide-react'
import type * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { CodeBlock } from '@/components/code-block'
import { useCopy } from '@/components/copy-field'
import { FormError } from '@/components/form'
import {
  Breadcrumbs,
  Contexts,
  Extra,
  MessageBlock,
  RequestPanel,
  Tags,
  UserPanel,
} from '@/components/issues/event-details'
import { IssueActions, IssuePriorityMenu } from '@/components/issues/issue-actions'
import {
  LevelBadge,
  LevelMark,
  Section,
  Sparkline,
  StatusBadge,
} from '@/components/issues/issue-bits'
import { Exceptions, StackTrace } from '@/components/issues/stack-trace'
import { StandsOut, TagFacets } from '@/components/issues/tag-facets'
import { PlatformIcon } from '@/components/platform-icon'
import { Badge } from '@/components/ui/badge'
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
import { isApiError } from '@/lib/api'
import {
  dayLabel,
  type EventData,
  type Issue,
  type IssueEvent,
  impactSummary,
  issueEventQuery,
  issueQuery,
  localDays,
  splitTitle,
} from '@/lib/issues'
import { preload } from '@/lib/preload'
import { issueTagsQuery, standsOut } from '@/lib/tags'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/issues/$issueId')({
  validateSearch: (search): { event?: string } => ({
    event: typeof search.event === 'string' && search.event ? search.event : undefined,
  }),
  loaderDeps: ({ search }) => ({ event: search.event ?? 'latest' }),
  loader: async ({ context, params, deps }) => {
    const event = preload(
      context.queryClient,
      issueEventQuery(params.orgSlug, params.issueId, deps.event),
      issueTagsQuery(params.orgSlug, params.issueId),
    )
    try {
      await context.queryClient.ensureQueryData(issueQuery(params.orgSlug, params.issueId))
    } catch (err) {
      if (isApiError(err, 'not_found')) {
        throw redirect({ to: '/o/$orgSlug/issues', params: { orgSlug: params.orgSlug } })
      }
      throw err
    }
    await event
  },
  component: IssuePage,
})

function IssuePage() {
  const { orgSlug, issueId } = Route.useParams()
  const { event: eventParam } = Route.useSearch()
  const issue = useSuspenseQuery(issueQuery(orgSlug, issueId)).data
  const event = useQuery({
    ...issueEventQuery(orgSlug, issueId, eventParam ?? 'latest'),
    placeholderData: keepPreviousData,
  })
  const tags = useQuery(issueTagsQuery(orgSlug, issueId))
  const { type, message } = splitTitle(issue)
  const header = useRef<HTMLElement>(null)
  const pinned = useScrolledPast(header)

  return (
    <div className="mx-auto grid max-w-6xl gap-6">
      <PinnedBar visible={pinned}>
        <LevelMark level={issue.level} className="size-2" />
        <span className="font-mono text-xs text-muted-foreground">{issue.short_id}</span>
        <span className="min-w-0 flex-1 truncate text-sm">
          {type && <span className="font-semibold">{type}</span>}
          {type && message && <span className="text-muted-foreground">: </span>}
          {message}
        </span>
        <IssueActions orgSlug={orgSlug} issue={issue} />
      </PinnedBar>
      <Link
        to="/o/$orgSlug/issues"
        params={{ orgSlug }}
        className="flex w-fit items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft className="size-4" /> Issues
      </Link>

      <header ref={header} className="grid gap-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="grid min-w-0 gap-1.5">
            <h1 className="flex min-w-0 items-center gap-2.5 text-xl font-semibold tracking-tight">
              <LevelMark level={issue.level} className="size-2.5" />
              <span className="min-w-0 wrap-anywhere">
                {type}
                {type && message && <span className="font-normal text-muted-foreground">: </span>}
                <span className={type ? 'font-normal' : undefined}>{message}</span>
              </span>
            </h1>
            {issue.culprit && (
              <p className="pl-5 font-mono text-sm break-all text-muted-foreground">
                {issue.culprit}
              </p>
            )}
          </div>
          <div className="flex items-center gap-2">
            <CopyLink orgSlug={orgSlug} issueId={issueId} />
            <IssueActions orgSlug={orgSlug} issue={issue} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2 pl-5 text-sm">
          <Badge variant="outline" className="gap-1.5 font-mono">
            <PlatformIcon platform={issue.project.platform} className="size-4 rounded-sm p-0.5" />
            {issue.short_id}
          </Badge>
          <StatusBadge status={issue.status} />
          <IssuePriorityMenu orgSlug={orgSlug} issue={issue} />
          <LevelBadge level={issue.level} />
          {issue.status === 'resolved' && issue.resolved_in_release && (
            <span className="text-muted-foreground">
              in release{' '}
              <span className="font-mono text-foreground">{issue.resolved_in_release}</span>
            </span>
          )}
          {issue.status === 'unresolved' && issue.regressed_at && (
            <Badge className="bg-amber-500/15 text-amber-700 dark:text-amber-400">
              Came back {timeAgo(issue.regressed_at)}
            </Badge>
          )}
        </div>
        <p className="pl-5 text-muted-foreground">{impactSummary(issue)}</p>
        <StandsOut phrases={standsOut(tags.data ?? [])} />
      </header>

      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
        <div className="grid min-w-0 gap-6">
          {event.isPending ? (
            <Skeleton className="h-96" />
          ) : event.error ? (
            <FormError error={event.error} />
          ) : (
            event.data && (
              <>
                <EventNav
                  orgSlug={orgSlug}
                  issueId={issueId}
                  event={event.data}
                  loading={event.isPlaceholderData}
                />
                <EventBody event={event.data.event} />
              </>
            )
          )}
        </div>
        <div className="grid gap-6">
          <IssueStats issue={issue} />
          <TagFacets orgSlug={orgSlug} issueId={issueId} />
        </div>
      </div>
    </div>
  )
}

function EventNav({
  orgSlug,
  issueId,
  event,
  loading,
}: {
  orgSlug: string
  issueId: string
  event: IssueEvent
  loading: boolean
}) {
  const go = (target: string | null, label: string, icon: React.ReactNode) =>
    target ? (
      <Button asChild variant="outline" size="icon-sm" aria-label={label} title={label}>
        <Link
          to="/o/$orgSlug/issues/$issueId"
          params={{ orgSlug, issueId }}
          search={{ event: target }}
        >
          {icon}
        </Link>
      </Button>
    ) : (
      <Button variant="outline" size="icon-sm" disabled aria-label={label} title={label}>
        {icon}
      </Button>
    )
  const e = event.event
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/30 px-4 py-3">
      <div className="grid min-w-0 gap-0.5">
        <p className="flex items-center gap-2 text-sm font-medium">
          Event <span className="font-mono">{event.id.slice(0, 8)}</span>
          {event.total > 1 && (
            <span className="font-normal text-muted-foreground tabular-nums">
              {event.position.toLocaleString()} of {event.total.toLocaleString()}
            </span>
          )}
          {loading && <span className="text-xs font-normal text-muted-foreground">Loading…</span>}
        </p>
        <p className="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
          <time dateTime={e.timestamp} title={new Date(e.timestamp).toLocaleString()}>
            {timeAgo(e.timestamp)}
          </time>
          {e.release && <span className="min-w-0 wrap-anywhere">release {e.release}</span>}
          {e.environment && <span>{e.environment}</span>}
          {e.sdk?.name && (
            <span>
              {e.sdk.name} {e.sdk.version}
            </span>
          )}
        </p>
      </div>
      <div className="flex gap-1">
        <RawEvent event={event} />
        {go(event.older_id && 'oldest', 'Oldest event', <ChevronsLeft />)}
        {go(event.older_id, 'Older event', <ChevronLeft />)}
        {go(event.newer_id, 'Newer event', <ChevronRight />)}
        {go(event.newer_id && 'latest', 'Latest event', <ChevronsRight />)}
      </div>
    </div>
  )
}

function EventBody({ event }: { event: EventData }) {
  const platform = event.platform
  const exceptions = event.exceptions ?? []
  const mainValue = exceptions[exceptions.length - 1]?.value
  return (
    <div className="grid gap-8">
      {exceptions.length > 0 && (
        <Section title={exceptions.length > 1 ? 'Exceptions' : 'Exception'}>
          <Exceptions exceptions={exceptions} platform={platform} />
        </Section>
      )}
      {event.message && event.message !== mainValue && <MessageBlock message={event.message} />}
      {!exceptions.length && event.stacktrace?.frames.length ? (
        <Section title="Stack trace">
          <StackTrace frames={event.stacktrace.frames} platform={platform} />
        </Section>
      ) : null}
      <Tags event={event} />
      {event.breadcrumbs?.length ? (
        <Breadcrumbs breadcrumbs={event.breadcrumbs} eventTimestamp={event.timestamp} />
      ) : null}
      {event.request && <RequestPanel request={event.request} />}
      {event.user && <UserPanel user={event.user} />}
      {event.contexts && <Contexts contexts={event.contexts} />}
      {event.extra && <Extra extra={event.extra} />}
    </div>
  )
}

function IssueStats({ issue }: { issue: Issue }) {
  const last24h = issue.stats_24h.reduce((a, b) => a + b, 0)
  const days = issue.hourly_30d ? localDays(issue.hourly_30d, 30) : null
  const last30d = (issue.hourly_30d ?? []).reduce((a, b) => a + b, 0)
  return (
    <Card className="gap-0 py-0">
      <CardContent className="grid gap-5 p-5">
        <div className="grid grid-cols-2 gap-4">
          <Stat label="Events" value={issue.events.toLocaleString()} />
          <Stat label="Users" value={issue.users.toLocaleString()} />
        </div>
        <div className="grid gap-2">
          <p className="flex justify-between text-xs text-muted-foreground">
            <span>Last 24 hours</span>
            <span className="tabular-nums">{last24h.toLocaleString()}</span>
          </p>
          <Sparkline
            values={issue.stats_24h}
            label={`${last24h} events in the last 24 hours`}
            describe={(i, v) => `${v} ${23 - i === 0 ? 'this hour' : `${23 - i}h ago`}`}
            className="h-10 w-full"
          />
        </div>
        {days && (
          <div className="grid gap-2">
            <p className="flex justify-between text-xs text-muted-foreground">
              <span>Last 30 days</span>
              <span className="tabular-nums">{last30d.toLocaleString()}</span>
            </p>
            <Sparkline
              values={days.map((d) => d.count)}
              label={`${last30d} events in the last 30 days`}
              describe={(i, v) => `${v} ${dayLabel(days[i].day, days.length - 1 - i)}`}
              className="h-10 w-full"
            />
          </div>
        )}
        <div className="grid gap-3 border-t pt-4 text-sm">
          <Seen label="First seen" at={issue.first_seen_at} release={issue.first_release} />
          <Seen label="Last seen" at={issue.last_seen_at} release={issue.last_release} />
        </div>
      </CardContent>
    </Card>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="grid gap-0.5">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="text-2xl font-semibold tabular-nums">{value}</p>
    </div>
  )
}

function Seen({ label, at, release }: { label: string; at: string; release: string | null }) {
  return (
    <div className="grid gap-0.5">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p title={new Date(at).toLocaleString()}>{timeAgo(at)}</p>
      {release && <p className="truncate font-mono text-xs text-muted-foreground">in {release}</p>}
    </div>
  )
}

// useScrolledPast reports whether the element has scrolled up out of view.
function useScrolledPast(ref: React.RefObject<HTMLElement | null>): boolean {
  const [past, setPast] = useState(false)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const observer = new IntersectionObserver(
      ([entry]) => setPast(!entry.isIntersecting && entry.boundingClientRect.top < 0),
      // The app's own header covers the top 56 pixels.
      { rootMargin: '-56px 0px 0px 0px' },
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [ref])
  return past
}

// PinnedBar keeps the issue's name and actions at hand once its header has scrolled away. It
// takes no room in the page, so the content does not jump when it appears.
function PinnedBar({ visible, children }: { visible: boolean; children: React.ReactNode }) {
  return (
    <div className="sticky top-16 z-20 h-0" aria-hidden={!visible}>
      <div
        className={cn(
          'absolute inset-x-0 top-0 flex items-center gap-3 rounded-lg border bg-background/95 px-4 py-2 shadow-sm backdrop-blur transition-all duration-200 supports-[backdrop-filter]:bg-background/80',
          visible ? 'translate-y-0 opacity-100' : 'pointer-events-none -translate-y-2 opacity-0',
        )}
        inert={!visible}
      >
        {children}
      </div>
    </div>
  )
}

function CopyLink({ orgSlug, issueId }: { orgSlug: string; issueId: string }) {
  const { copied, copy } = useCopy('Link copied.')
  return (
    <Button
      variant="outline"
      size="icon-sm"
      aria-label="Copy link to this issue"
      title="Copy link"
      onClick={() => copy(`${window.location.origin}/o/${orgSlug}/issues/${issueId}`)}
    >
      {copied ? <Check /> : <Link2 />}
    </Button>
  )
}

// RawEvent shows the stored event as JSON, for what the panels leave out.
function RawEvent({ event }: { event: IssueEvent }) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="mr-2">
          <Braces /> JSON
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] grid-rows-[auto_minmax(0,1fr)] sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>Event {event.id}</DialogTitle>
          <DialogDescription>
            The event as Tracelet stored it, after reading what the SDK sent.
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 overflow-auto">
          <CodeBlock code={JSON.stringify(event.event, null, 2)} language="json" />
        </div>
      </DialogContent>
    </Dialog>
  )
}
