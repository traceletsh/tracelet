import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { CalendarClock, Plus } from 'lucide-react'
import { useState } from 'react'
import { MonitorForm } from '@/components/crons/monitor-form'
import { MonitorStateBadge, RunTimeline } from '@/components/crons/run-status'
import { FormError } from '@/components/form'
import { MultiSelect } from '@/components/multi-select'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { canManage } from '@/lib/auth'
import { environmentsQuery, listParam } from '@/lib/issues'
import {
  describeSchedule,
  type MonitorFilters,
  type MonitorRow,
  monitorsQuery,
  monitorsQueryKey,
  parseMonitorFilters,
} from '@/lib/monitors'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'
import { formatDateTime, timeAgo, timeUntil } from '@/lib/time'
import { cn } from '@/lib/utils'

type CronSearch = { project?: string; environment?: string }

function toSearch(f: MonitorFilters): CronSearch {
  return { project: listParam(f.projects), environment: listParam(f.environments) }
}

export const Route = createFileRoute('/_app/o/$orgSlug/crons/')({
  validateSearch: (search): CronSearch => toSearch(parseMonitorFilters(search)),
  loaderDeps: ({ search }) => parseMonitorFilters(search),
  loader: ({ context, params, deps }) =>
    Promise.all([
      context.queryClient.prefetchQuery(monitorsQuery(params.orgSlug, deps)),
      preload(context.queryClient, projectsQuery(params.orgSlug)),
    ]),
  component: Crons,
})

// Header and rows share these widths so their columns line up.
const columns = {
  schedule: 'hidden w-56 shrink-0 md:block',
  runs: 'hidden w-[238px] shrink-0 lg:block',
  last: 'hidden w-28 shrink-0 text-right sm:block',
  next: 'w-28 shrink-0 text-right',
}

function Crons() {
  const org = useOrganization()
  const filters = parseMonitorFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  const queryClient = useQueryClient()
  const monitors = useQuery({
    ...monitorsQuery(org.slug, filters),
    placeholderData: keepPreviousData,
  })
  const projects = useQuery(projectsQuery(org.slug))
  const environments = useQuery(environmentsQuery(org.slug, filters.projects))
  const [adding, setAdding] = useState(false)
  const setFilters = (next: CronSearch) =>
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
  const rows = monitors.data ?? []
  const filtered = filters.projects.length + filters.environments.length > 0
  const manager = canManage(org.role)

  return (
    <div className="page-wide grid gap-6">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-2xl font-semibold tracking-tight">Crons</h1>
        {manager && !!projects.data?.length && (
          <Button size="sm" onClick={() => setAdding(true)}>
            <Plus />
            Add monitor
          </Button>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <MultiSelect
          name="Projects"
          allLabel="All projects"
          className="w-44"
          options={(projects.data ?? []).map((p) => ({
            value: p.slug,
            label: p.name,
            icon: (
              <PlatformIcon
                platform={p.platform}
                className="size-4 rounded-sm border-0 bg-transparent p-0 dark:bg-transparent"
              />
            ),
          }))}
          picked={filters.projects}
          onChange={(picked) => setFilters({ project: listParam(picked) })}
        />
        <MultiSelect
          name="Environments"
          allLabel="All environments"
          className="w-40"
          options={(environments.data ?? []).map((e) => ({ value: e, label: e }))}
          picked={filters.environments}
          onChange={(picked) => setFilters({ environment: listParam(picked) })}
          emptyText="No environments yet. SDKs set one with the environment option."
        />
      </div>

      <FormError error={monitors.error} />

      <div
        className={cn(
          'overflow-hidden rounded-xl border transition-opacity',
          monitors.isPlaceholderData && 'opacity-60',
        )}
        aria-busy={monitors.isFetching}
      >
        <div className="flex h-11 items-center gap-4 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
          <span className="min-w-0 flex-1">Monitor</span>
          <span className={columns.schedule}>Schedule</span>
          <span className={columns.runs}>Recent runs</span>
          <span className={columns.last}>Last run</span>
          <span className={columns.next}>Next run</span>
        </div>
        {monitors.isPending ? (
          <div className="grid gap-px">
            {[0, 1, 2].map((n) => (
              <Skeleton key={n} className="h-[62px] rounded-none" />
            ))}
          </div>
        ) : rows.length ? (
          <ul className="divide-y">
            {rows.map((row) => (
              <MonitorItem key={`${row.id}-${row.environment?.environment ?? ''}`} row={row} />
            ))}
          </ul>
        ) : (
          !monitors.error && (
            <EmptyState filtered={filtered} hasProjects={!!projects.data?.length} />
          )
        )}
      </div>

      {adding && (
        <MonitorForm
          onClose={() => setAdding(false)}
          onSaved={(m) => {
            setAdding(false)
            void queryClient.invalidateQueries({ queryKey: monitorsQueryKey(org.slug) })
            void navigate({
              to: '/o/$orgSlug/crons/$monitorId',
              params: { orgSlug: org.slug, monitorId: String(m.id) },
            })
          }}
        />
      )}
    </div>
  )
}

function MonitorItem({ row }: { row: MonitorRow }) {
  const org = useOrganization()
  const env = row.environment
  const failing = env?.state === 'failing'
  const last = row.recent[0]
  return (
    <li className="group relative flex items-center gap-4 px-4 py-3 hover:bg-muted/40">
      {failing && <span className="absolute inset-y-0 left-0 w-[3px] bg-red-500" />}
      <div className="grid min-w-0 flex-1 gap-1">
        <div className="flex min-w-0 items-center gap-2">
          <Link
            to="/o/$orgSlug/crons/$monitorId"
            params={{ orgSlug: org.slug, monitorId: String(row.id) }}
            search={env ? { environment: env.environment } : {}}
            className="truncate text-sm font-medium after:absolute after:inset-0"
          >
            {row.name}
          </Link>
          <MonitorStateBadge state={env?.state ?? 'pending'} muted={row.muted} />
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <PlatformIcon platform={row.project.platform} className="size-4 rounded-sm p-0.5" />
            {row.project.slug}
          </span>
          <span className="font-mono">{row.slug}</span>
          {env && <span>{env.environment}</span>}
          <span className="md:hidden">{describeSchedule(row.schedule)}</span>
        </div>
      </div>
      <span
        className={cn(columns.schedule, 'truncate text-sm text-muted-foreground')}
        title={describeSchedule(row.schedule)}
      >
        {describeSchedule(row.schedule)}
      </span>
      <span className={columns.runs}>
        <RunTimeline runs={row.recent} />
      </span>
      <span
        className={cn(columns.last, 'text-sm text-muted-foreground')}
        title={last ? formatDateTime(last.started_at) : undefined}
      >
        {last ? timeAgo(last.started_at) : '—'}
      </span>
      <span
        className={cn(columns.next, 'text-sm text-muted-foreground')}
        title={env?.next_expected_at ? formatDateTime(env.next_expected_at) : undefined}
      >
        {env?.next_expected_at ? timeUntil(env.next_expected_at) : '—'}
      </span>
    </li>
  )
}

function EmptyState({ filtered, hasProjects }: { filtered: boolean; hasProjects: boolean }) {
  const org = useOrganization()
  return (
    <div className="flex flex-col items-center gap-3 px-6 py-16 text-center">
      <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <CalendarClock className="size-5" />
      </span>
      <div className="grid gap-1">
        <h2 className="font-semibold">{filtered ? 'No monitors' : 'No cron monitors yet'}</h2>
        <p className="max-w-md text-sm text-muted-foreground">
          {!hasProjects ? (
            'Create a project first; its jobs report their runs with its DSN.'
          ) : filtered ? (
            'Nothing matches these filters.'
          ) : (
            <>
              Wrap a job with the Sentry SDK's monitor helper, such as{' '}
              <code className="font-mono text-xs">@monitor</code> in Python or{' '}
              <code className="font-mono text-xs">Sentry.withMonitor</code> in Node, and it shows up
              here after its first run. Tracelet then reports runs that fail, hang or never start.
            </>
          )}
        </p>
      </div>
      {!hasProjects && (
        <Button asChild size="sm" variant="outline">
          <Link to="/o/$orgSlug/projects" params={{ orgSlug: org.slug }}>
            Go to projects
          </Link>
        </Button>
      )}
    </div>
  )
}
