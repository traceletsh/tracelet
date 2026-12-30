import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import type * as React from 'react'
import { FormError } from '@/components/form'
import { LevelMark, PriorityIcon } from '@/components/issues/issue-bits'
import { MultiSelect } from '@/components/multi-select'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { CrashFree, Delta } from '@/components/releases/health'
import { HealthChart } from '@/components/releases/health-chart'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { environmentsQuery, formatCount, listParam, splitTitle } from '@/lib/issues'
import {
  defaultHealthPeriod,
  delta,
  type HealthPeriod,
  health,
  healthBars,
  healthPeriods,
  newIssuesQuery,
  newIssuesShown,
  parseReleaseFilters,
  type ReleaseDetail,
  releaseDetailQuery,
} from '@/lib/releases'
import { formatDateTime, timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

type DetailSearch = { environment?: string; period?: HealthPeriod }

export const Route = createFileRoute('/_app/o/$orgSlug/releases/$projectSlug/$version')({
  validateSearch: (search): DetailSearch => {
    const f = parseReleaseFilters(search)
    return {
      environment: listParam(f.environments),
      period: f.period === defaultHealthPeriod ? undefined : f.period,
    }
  },
  loaderDeps: ({ search }) => parseReleaseFilters(search),
  loader: ({ context, params, deps }) =>
    context.queryClient.ensureQueryData(
      releaseDetailQuery(params.orgSlug, params.projectSlug, params.version, deps),
    ),
  component: ReleasePage,
})

function ReleasePage() {
  const org = useOrganization()
  const { projectSlug, version } = Route.useParams()
  const filters = parseReleaseFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  const detail = useQuery({
    ...releaseDetailQuery(org.slug, projectSlug, version, filters),
    placeholderData: keepPreviousData,
  })
  const environments = useQuery(environmentsQuery(org.slug, [projectSlug]))
  const setFilters = (next: DetailSearch) =>
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })

  const r = detail.data
  if (!r) return <FormError error={detail.error} />

  return (
    <div className="page-wide grid gap-6">
      <div className="grid gap-1.5">
        <h1 className="truncate font-mono text-2xl font-semibold tracking-tight">{r.version}</h1>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <PlatformIcon platform={r.project.platform} className="size-4 rounded-sm p-0.5" />
            {r.project.slug}
          </span>
          <span title={formatDateTime(r.first_seen_at)}>first seen {timeAgo(r.first_seen_at)}</span>
          <span title={formatDateTime(r.last_seen_at)}>last seen {timeAgo(r.last_seen_at)}</span>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <MultiSelect
          name="Environments"
          allLabel="All environments"
          className="w-40"
          options={(environments.data ?? []).map((e) => ({ value: e, label: e }))}
          picked={filters.environments}
          onChange={(picked) => setFilters({ environment: listParam(picked) })}
          emptyText="No environments yet."
        />
        <Select
          value={filters.period}
          onValueChange={(v) =>
            setFilters({ period: v === defaultHealthPeriod ? undefined : (v as HealthPeriod) })
          }
        >
          <SelectTrigger size="sm" className="w-36" aria-label="Period">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {healthPeriods.map((p) => (
              <SelectItem key={p.value} value={p.value}>
                {p.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div
        className={cn('grid gap-6 transition-opacity', detail.isPlaceholderData && 'opacity-60')}
      >
        <Summary release={r} />
        <Trend release={r} period={filters.period} />
        <div className="grid gap-6 lg:grid-cols-[2fr_1fr]">
          <NewIssues projectSlug={projectSlug} version={version} count={r.new_issues} />
          <Deploys release={r} />
        </div>
      </div>
    </div>
  )
}

function Stat({
  label,
  children,
  note,
}: {
  label: string
  children: React.ReactNode
  note?: React.ReactNode
}) {
  return (
    <div className="grid content-start gap-1 border-b border-r p-4 lg:border-b-0">
      <span className="text-xs text-muted-foreground">{label}</span>
      <div className="flex items-baseline gap-2">{children}</div>
      {note && <span className="text-xs text-muted-foreground">{note}</span>}
    </div>
  )
}

function Summary({ release: r }: { release: ReleaseDetail }) {
  const prev = r.previous
  const vs = prev ? `vs ${prev.version}` : undefined
  const sessions = r.sessions.total > 0
  const requests = r.requests.total > 0
  // A release shows what its project reports: sessions from apps, requests from servers.
  const stats: React.ReactNode[] = []
  if (sessions || !requests) {
    stats.push(
      <Stat
        key="sessions-rate"
        label="Crash-free sessions"
        note={sessions ? vs : 'No sessions reported'}
      >
        <CrashFree rate={r.sessions.crash_free} className="text-xl" />
        <Delta points={delta(r.sessions.crash_free, prev?.sessions.crash_free)} />
      </Stat>,
      <Stat
        key="users-rate"
        label="Crash-free users"
        note={r.users.total ? vs : 'No users reported'}
      >
        <CrashFree rate={r.users.crash_free} className="text-xl" />
        <Delta points={delta(r.users.crash_free, prev?.users.crash_free)} />
      </Stat>,
      <Stat
        key="sessions"
        label="Sessions"
        note={r.users.total ? `${r.users.total.toLocaleString()} users` : undefined}
      >
        <span className="text-xl font-medium tabular-nums">
          {r.sessions.total.toLocaleString()}
        </span>
      </Stat>,
      <Stat
        key="errored"
        label="With handled errors"
        note={sessions ? 'Sessions that kept running' : undefined}
      >
        <span className="text-xl font-medium tabular-nums">
          {r.sessions.errored.toLocaleString()}
        </span>
      </Stat>,
    )
  }
  if (requests) {
    stats.push(
      <Stat key="requests-rate" label="Crash-free requests" note={vs}>
        <CrashFree rate={r.requests.crash_free} className="text-xl" />
        <Delta points={delta(r.requests.crash_free, prev?.requests.crash_free)} />
      </Stat>,
      <Stat key="requests" label="Requests">
        <span className="text-xl font-medium tabular-nums">
          {r.requests.total.toLocaleString()}
        </span>
      </Stat>,
      <Stat key="requests-errored" label="With handled errors">
        <span className="text-xl font-medium tabular-nums">
          {r.requests.errored.toLocaleString()}
        </span>
      </Stat>,
      <Stat key="requests-failed" label="Crashed or unhandled">
        <span className="text-xl font-medium tabular-nums">
          {r.requests.failed.toLocaleString()}
        </span>
      </Stat>,
    )
  }
  return (
    <div className="grid grid-cols-2 overflow-hidden rounded-xl border lg:grid-cols-4">{stats}</div>
  )
}

function Trend({ release: r, period }: { release: ReleaseDetail; period: HealthPeriod }) {
  const { counts, unit } = health(r)
  const pick = unit[1] as 'sessions' | 'requests'
  const bars = healthBars(r.series, pick, period)
  return (
    <Card>
      <CardHeader>
        <CardTitle>Crashes and unhandled errors</CardTitle>
      </CardHeader>
      <CardContent>
        {counts.total === 0 ? (
          <p className="py-8 text-center text-sm text-muted-foreground">
            Nothing reported in this period. Sentry SDKs report on their own: browsers and mobile
            apps send a session per visit or run, servers count the requests they handle.
          </p>
        ) : counts.failed === 0 ? (
          <p className="py-8 text-center text-sm text-muted-foreground">
            None of its {counts.total.toLocaleString()} {unit[1]} crashed in this period.
          </p>
        ) : (
          <HealthChart bars={bars} unit={unit} byDay={period !== '24h'} className="h-48" />
        )}
      </CardContent>
    </Card>
  )
}

function NewIssues({
  projectSlug,
  version,
  count,
}: {
  projectSlug: string
  version: string
  count: number
}) {
  const org = useOrganization()
  const issues = useQuery(newIssuesQuery(org.slug, projectSlug, version))
  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="pb-4">
        <CardTitle>New in this release{count ? ` (${count})` : ''}</CardTitle>
        {count > newIssuesShown && (
          <CardAction className="text-xs text-muted-foreground">
            The {newIssuesShown} with most events
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="px-0">
        <FormError error={issues.error} />
        {issues.isPending ? (
          <Skeleton className="h-28 rounded-none" />
        ) : issues.data?.issues.length ? (
          <ul className="divide-y border-t">
            {issues.data.issues.map((issue) => {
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
                      params={{ orgSlug: org.slug, issueId: String(issue.id) }}
                      className="truncate text-sm after:absolute after:inset-0"
                    >
                      {type && <span className="font-semibold">{type}</span>}
                      {type && message && <span className="text-muted-foreground">: </span>}
                      <span className={cn(!type && 'font-medium')}>{message}</span>
                    </Link>
                    <span className="flex items-center gap-2 text-xs text-muted-foreground">
                      <PriorityIcon priority={issue.priority} />
                      <span className="font-mono">{issue.short_id}</span>
                      <span>{issue.status}</span>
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
            No issues started in this release.
          </p>
        )}
      </CardContent>
    </Card>
  )
}

function Deploys({ release: r }: { release: ReleaseDetail }) {
  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="pb-4">
        <CardTitle>Deploys</CardTitle>
      </CardHeader>
      <CardContent className="px-0">
        {r.deploys.length ? (
          <ul className="divide-y border-t">
            {r.deploys.map((d) => (
              <li key={`${d.environment}-${d.finished_at}`} className="grid gap-0.5 px-6 py-3">
                <span className="text-sm font-medium">{d.name ?? d.environment}</span>
                <span
                  className="text-xs text-muted-foreground"
                  title={formatDateTime(d.finished_at)}
                >
                  {d.name ? `${d.environment} · ` : ''}
                  {timeAgo(d.finished_at)}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="border-t px-6 py-8 text-center text-sm text-muted-foreground">
            No deploys recorded.{' '}
            <code className="font-mono text-xs">sentry-cli releases deploys</code> reports them.
          </p>
        )}
      </CardContent>
    </Card>
  )
}
