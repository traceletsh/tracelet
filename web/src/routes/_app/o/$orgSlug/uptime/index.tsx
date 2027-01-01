import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { Activity, Plus } from 'lucide-react'
import { EmptyState, GoToProjects } from '@/components/empty-state'
import { FormError } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { EnvironmentFilter, ProjectFilter } from '@/components/scope-filters'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { ResultTimeline, UptimeStateBadge } from '@/components/uptime/status'
import { canManage } from '@/lib/auth'
import { listParam } from '@/lib/issues'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'
import { formatDateTime, timeAgo } from '@/lib/time'
import { formatDuration } from '@/lib/traces'
import {
  describeInterval,
  formatUptime,
  parseUptimeFilters,
  type UptimeFilters,
  type UptimeRow,
  uptimeChecksQuery,
} from '@/lib/uptime'
import { cn } from '@/lib/utils'

type UptimeSearch = { project?: string; environment?: string }

function toSearch(f: UptimeFilters): UptimeSearch {
  return { project: listParam(f.projects), environment: listParam(f.environments) }
}

export const Route = createFileRoute('/_app/o/$orgSlug/uptime/')({
  staticData: {
    crumbs: () => [{ label: 'Uptime' }],
  },
  validateSearch: (search): UptimeSearch => toSearch(parseUptimeFilters(search)),
  loaderDeps: ({ search }) => parseUptimeFilters(search),
  loader: ({ context, params, deps }) =>
    Promise.all([
      context.queryClient.prefetchQuery(uptimeChecksQuery(params.orgSlug, deps)),
      preload(context.queryClient, projectsQuery(params.orgSlug)),
    ]),
  component: Uptime,
})

// Header and rows share these widths so their columns line up.
const columns = {
  results: 'hidden w-[238px] shrink-0 xl:block',
  day: 'hidden w-20 shrink-0 text-right sm:block',
  month: 'hidden w-20 shrink-0 text-right lg:block',
  response: 'w-20 shrink-0 text-right',
  last: 'hidden w-28 shrink-0 text-right sm:block md:hidden lg:block',
}

function Uptime() {
  const org = useOrganization()
  const filters = parseUptimeFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  const checks = useQuery({
    ...uptimeChecksQuery(org.slug, filters),
    placeholderData: keepPreviousData,
  })
  const projects = useQuery(projectsQuery(org.slug))
  const setFilters = (next: UptimeSearch) =>
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
  const rows = checks.data ?? []
  const filtered = filters.projects.length + filters.environments.length > 0
  const manager = canManage(org.role)
  const canAdd = manager && !!projects.data?.length

  return (
    <div className="page-wide grid gap-6">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-2xl font-semibold tracking-tight">Uptime</h1>
        {canAdd && <AddCheck orgSlug={org.slug} />}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <ProjectFilter picked={filters.projects} onChange={setFilters} />
        <EnvironmentFilter
          projects={filters.projects}
          picked={filters.environments}
          onChange={setFilters}
        />
      </div>

      <FormError error={checks.error} />

      <div
        className={cn(
          'overflow-hidden rounded-xl border transition-opacity',
          checks.isPlaceholderData && 'opacity-60',
        )}
        aria-busy={checks.isFetching}
      >
        <div className="flex h-11 items-center gap-4 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
          <span className="min-w-0 flex-1">Check</span>
          <span className={columns.results}>Recent checks</span>
          <span className={columns.day}>24 hours</span>
          <span className={columns.month}>30 days</span>
          <span className={columns.response}>Response</span>
          <span className={columns.last}>Last checked</span>
        </div>
        {checks.isPending ? (
          <div className="grid gap-px">
            {[0, 1, 2].map((n) => (
              <Skeleton key={n} className="h-[62px] rounded-none" />
            ))}
          </div>
        ) : rows.length ? (
          <ul className="divide-y">
            {rows.map((row) => (
              <CheckItem key={row.id} row={row} />
            ))}
          </ul>
        ) : (
          !checks.error && (
            <NoChecks filtered={filtered} hasProjects={!!projects.data?.length} canAdd={canAdd} />
          )
        )}
      </div>
    </div>
  )
}

function CheckItem({ row }: { row: UptimeRow }) {
  const org = useOrganization()
  const down = row.state === 'failing' && !row.paused
  const last = row.recent[0]
  return (
    <li className="group relative flex items-center gap-4 px-4 py-3 hover:bg-muted/40">
      {down && <span className="absolute inset-y-0 left-0 w-[3px] bg-red-500" />}
      <div className="grid min-w-0 flex-1 gap-1">
        <div className="flex min-w-0 items-center gap-2">
          <Link
            to="/o/$orgSlug/uptime/$checkId"
            params={{ orgSlug: org.slug, checkId: String(row.id) }}
            className="truncate text-sm font-medium after:absolute after:inset-0"
          >
            {row.name}
          </Link>
          <UptimeStateBadge state={row.state} muted={row.muted} paused={row.paused} />
        </div>
        <div className="flex min-w-0 items-center gap-x-3 text-xs text-muted-foreground">
          <span className="flex shrink-0 items-center gap-1.5">
            <PlatformIcon platform={row.project.platform} className="size-4 rounded-sm p-0.5" />
            {row.project.slug}
          </span>
          <span className="truncate font-mono" title={row.url}>
            {row.url.replace(/^https?:\/\//, '')}
          </span>
          <span className="hidden shrink-0 md:inline">{describeInterval(row.interval)}</span>
        </div>
      </div>
      <span className={columns.results}>
        <ResultTimeline results={row.recent} />
      </span>
      <Percent className={columns.day} value={row.periods['24h'].uptime} />
      <Percent className={columns.month} value={row.periods['30d'].uptime} />
      <span className={cn(columns.response, 'text-sm text-muted-foreground tabular-nums')}>
        {last ? formatDuration(last.duration_ms) : '—'}
      </span>
      <span
        className={cn(columns.last, 'text-sm text-muted-foreground')}
        title={row.last_checked_at ? formatDateTime(row.last_checked_at) : undefined}
      >
        {row.last_checked_at ? timeAgo(row.last_checked_at) : '—'}
      </span>
    </li>
  )
}

function Percent({ value, className }: { value: number | null; className: string }) {
  return (
    <span
      className={cn(
        className,
        'text-sm tabular-nums',
        value === null && 'text-muted-foreground',
        value !== null && value < 99 && 'text-red-600 dark:text-red-400',
      )}
    >
      {formatUptime(value)}
    </span>
  )
}

function NoChecks({
  filtered,
  hasProjects,
  canAdd,
}: {
  filtered: boolean
  hasProjects: boolean
  canAdd: boolean
}) {
  const org = useOrganization()
  return (
    <EmptyState
      icon={Activity}
      title={filtered ? 'No checks' : 'No uptime checks yet'}
      action={
        !hasProjects ? <GoToProjects /> : !filtered && canAdd && <AddCheck orgSlug={org.slug} />
      }
    >
      {!hasProjects
        ? 'Create a project first; the issues a check opens belong to it.'
        : filtered
          ? 'Nothing matches these filters.'
          : 'Add a URL and Tracelet requests it on a schedule. When it stops answering, it opens an issue and alerts like any error, and resolves it when the URL is back.'}
    </EmptyState>
  )
}

function AddCheck({ orgSlug }: { orgSlug: string }) {
  return (
    <Button size="sm" asChild>
      <Link to="/o/$orgSlug/uptime/new" params={{ orgSlug }}>
        <Plus />
        Add check
      </Link>
    </Button>
  )
}
