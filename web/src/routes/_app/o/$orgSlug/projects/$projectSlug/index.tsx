import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, redirect } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { BarChart } from '@/components/bar-chart'
import { FormError } from '@/components/form'
import { LevelMark, PriorityIcon } from '@/components/issues/issue-bits'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  dayLabel,
  formatCount,
  localDays,
  projectOverviewQuery,
  releasesQuery,
  splitTitle,
  topIssuesQuery,
  topIssuesShown,
} from '@/lib/issues'
import { preload } from '@/lib/preload'
import { projectQuery } from '@/lib/projects'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug/')({
  loader: async ({ context, params }) => {
    const project = await context.queryClient.ensureQueryData(
      projectQuery(params.orgSlug, params.projectSlug),
    )
    if (!project.received_events) {
      throw redirect({ to: '/o/$orgSlug/projects/$projectSlug/setup', params, replace: true })
    }
    await Promise.all([
      preload(context.queryClient, projectOverviewQuery(params.orgSlug, params.projectSlug)),
      preload(context.queryClient, topIssuesQuery(params.orgSlug, params.projectSlug)),
      preload(context.queryClient, releasesQuery(params.orgSlug, params.projectSlug)),
    ])
  },
  component: Overview,
})

const refreshMs = 30_000

function Overview() {
  const { orgSlug, projectSlug } = Route.useParams()
  const overview = useQuery({
    ...projectOverviewQuery(orgSlug, projectSlug),
    refetchInterval: refreshMs,
  })

  if (overview.error) return <FormError error={overview.error} />
  const o = overview.data
  return (
    <div className="grid gap-6">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <StatLink
          label="Unresolved"
          value={o?.unresolved}
          to={{ project: projectSlug, period: 'all', priority: 'all' }}
        />
        <StatLink
          label="High priority"
          value={o?.high_priority}
          to={{ project: projectSlug, period: 'all', priority: 'high' }}
          icon={<PriorityIcon priority="high" />}
        />
        <StatLink label="Regressed" value={o?.regressed} hint="Resolved, then seen again" />
        <StatLink
          label="New in 7 days"
          value={o?.new_7d}
          to={{
            project: projectSlug,
            period: '7d',
            priority: 'all',
            status: 'all',
            sort: 'first_seen',
          }}
        />
      </div>

      <EventsCard hourly={o?.hourly_14d} />

      <div className="grid gap-6 lg:grid-cols-[1fr_18rem]">
        <TopIssues orgSlug={orgSlug} projectSlug={projectSlug} />
        <LatestReleases orgSlug={orgSlug} projectSlug={projectSlug} />
      </div>
    </div>
  )
}

// The counts cover all time, except new issues, so their links say which period to show.
type IssueSearch = {
  project: string
  period: 'all' | '7d'
  priority?: string
  status?: 'all'
  sort?: 'first_seen'
}

function StatLink({
  label,
  value,
  to,
  icon,
  hint,
}: {
  label: string
  value?: number
  to?: IssueSearch
  icon?: ReactNode
  hint?: string
}) {
  const { orgSlug } = Route.useParams()
  const body = (
    <>
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
        {icon}
        {label}
      </span>
      {value === undefined ? (
        <Skeleton className="h-8 w-12" />
      ) : (
        <span className="text-2xl font-semibold tabular-nums">{value.toLocaleString()}</span>
      )}
    </>
  )
  const box = 'grid gap-1 rounded-xl border bg-card p-4 shadow-xs'
  if (!to) {
    return (
      <div title={hint} className={box}>
        {body}
      </div>
    )
  }
  return (
    <Link
      to="/o/$orgSlug/issues"
      params={{ orgSlug }}
      search={to}
      title={hint}
      className={cn(
        box,
        'transition-colors hover:bg-muted/40 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none',
      )}
    >
      {body}
    </Link>
  )
}

function EventsCard({ hourly }: { hourly?: number[] }) {
  const days = hourly ? localDays(hourly, 14) : null
  const total = (hourly ?? []).reduce((a, b) => a + b, 0)
  const today = days?.[days.length - 1]?.count ?? 0
  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle>Events</CardTitle>
        <CardAction className="flex gap-6 text-right text-xs text-muted-foreground">
          <span>
            Today <span className="ml-1 font-medium text-foreground tabular-nums">{today}</span>
          </span>
          <span>
            Last 14 days{' '}
            <span className="ml-1 font-medium text-foreground tabular-nums">
              {total.toLocaleString()}
            </span>
          </span>
        </CardAction>
      </CardHeader>
      <CardContent>
        {days ? (
          <BarChart
            bars={days.map((d, i) => ({
              value: d.count,
              tick: dayTick(d.day, i, days.length),
              title: dayLabel(d.day, days.length - 1 - i),
            }))}
            label={`${total} events in the last 14 days`}
            unit={['event', 'events']}
            format={formatCount}
            className="h-44"
          />
        ) : (
          <Skeleton className="h-44" />
        )}
      </CardContent>
    </Card>
  )
}

// dayTick labels a day under the chart: the month where it starts and changes, today by name.
function dayTick(day: Date, index: number, count: number): string {
  if (index === count - 1) return 'Today'
  if (index === 0 || day.getDate() === 1) {
    return day.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
  }
  return String(day.getDate())
}

function TopIssues({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  const issues = useQuery({ ...topIssuesQuery(orgSlug, projectSlug), refetchInterval: refreshMs })
  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="pb-4">
        <CardTitle>Unresolved issues</CardTitle>
        <CardAction>
          <Button asChild variant="ghost" size="sm">
            <Link to="/o/$orgSlug/issues" params={{ orgSlug }} search={{ project: projectSlug }}>
              View all <ArrowRight />
            </Link>
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="px-0">
        <FormError error={issues.error} />
        {issues.isPending ? (
          <div className="grid gap-px border-t">
            {Array.from({ length: 3 }, (_, n) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: placeholders have no identity
              <Skeleton key={n} className="h-14 rounded-none" />
            ))}
          </div>
        ) : issues.data?.issues.length ? (
          <ul className="divide-y border-t">
            {issues.data.issues.slice(0, topIssuesShown).map((issue) => {
              const { type, message } = splitTitle(issue)
              return (
                <li key={issue.id} className="relative flex items-center gap-3 px-6 py-3">
                  <LevelMark
                    level={issue.level}
                    className="absolute inset-y-0 left-0 w-[3px] rounded-none"
                  />
                  <div className="grid min-w-0 flex-1 gap-0.5">
                    <Link
                      to="/o/$orgSlug/issues/$issueId"
                      params={{ orgSlug, issueId: String(issue.id) }}
                      className="truncate text-sm after:absolute after:inset-0"
                    >
                      {type && <span className="font-semibold">{type}</span>}
                      {type && message && <span className="text-muted-foreground">: </span>}
                      <span className={cn(!type && 'font-medium')}>{message}</span>
                    </Link>
                    <span className="flex items-center gap-2 text-xs text-muted-foreground">
                      <PriorityIcon priority={issue.priority} />
                      <span className="font-mono">{issue.short_id}</span>
                      <span>seen {timeAgo(issue.last_seen_at)}</span>
                    </span>
                  </div>
                  <span className="text-sm tabular-nums" title="Events">
                    {formatCount(issue.events)}
                  </span>
                </li>
              )
            })}
          </ul>
        ) : (
          <p className="border-t px-6 py-8 text-center text-sm text-muted-foreground">
            No unresolved issues of high or medium priority.
          </p>
        )}
      </CardContent>
    </Card>
  )
}

const releasesShown = 5

function LatestReleases({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  const releases = useQuery(releasesQuery(orgSlug, projectSlug))
  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="pb-4">
        <CardTitle>Latest releases</CardTitle>
        <CardAction>
          <Button asChild variant="ghost" size="sm">
            <Link to="/o/$orgSlug/releases" params={{ orgSlug }} search={{ project: projectSlug }}>
              View all <ArrowRight />
            </Link>
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="px-0">
        <FormError error={releases.error} />
        {releases.isPending ? (
          <Skeleton className="mx-6 mb-6 h-24" />
        ) : releases.data?.length ? (
          <ul className="divide-y border-t">
            {releases.data.slice(0, releasesShown).map((r) => (
              <li key={r.version} className="relative grid gap-0.5 px-6 py-3 hover:bg-muted/40">
                <Link
                  to="/o/$orgSlug/releases/$projectSlug/$version"
                  params={{ orgSlug, projectSlug, version: r.version }}
                  className="truncate font-mono text-sm after:absolute after:inset-0"
                  title={r.version}
                >
                  {r.version}
                </Link>
                <span
                  className="text-xs text-muted-foreground"
                  title={new Date(r.first_seen_at).toLocaleString()}
                >
                  first seen {timeAgo(r.first_seen_at)}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="border-t px-6 py-8 text-center text-sm text-muted-foreground">
            No releases yet. Set <code className="font-mono text-xs">release</code> in the SDK to
            see them here.
          </p>
        )}
      </CardContent>
    </Card>
  )
}
