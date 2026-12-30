import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { ChartGantt, CircleAlert } from 'lucide-react'
import { useState } from 'react'
import { FormError } from '@/components/form'
import { LoadMore } from '@/components/load-more'
import { MultiSelect } from '@/components/multi-select'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { SearchBox } from '@/components/search-box'
import { TabNav } from '@/components/tab-nav'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { environmentsQuery, listParam, organizationReleasesQuery } from '@/lib/issues'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'
import { formatDateTime, timeAgo } from '@/lib/time'
import {
  defaultTracePeriod,
  durationScale,
  durationScaleMax,
  formatDuration,
  minDurations,
  parseTraceFilters,
  type TraceFilters,
  type TracePeriod,
  type TraceRow,
  tracePeriods,
  tracesQuery,
} from '@/lib/traces'
import { cn } from '@/lib/utils'

// TraceSearch is the list's URL; defaults stay out of it.
type TraceSearch = {
  project?: string
  environment?: string
  release?: string
  period?: TracePeriod
  status?: TraceFilters['status']
  min_duration?: number
  sort?: TraceFilters['sort']
  query?: string
}

function toSearch(f: TraceFilters): TraceSearch {
  return {
    project: listParam(f.projects),
    environment: listParam(f.environments),
    release: listParam(f.releases),
    period: f.period === defaultTracePeriod ? undefined : f.period,
    status: f.status,
    min_duration: f.minDuration || undefined,
    sort: f.sort === 'start' ? undefined : f.sort,
    query: f.query,
  }
}

export const Route = createFileRoute('/_app/o/$orgSlug/traces/')({
  validateSearch: (search): TraceSearch => toSearch(parseTraceFilters(search)),
  loaderDeps: ({ search }) => parseTraceFilters(search),
  loader: ({ context, params, deps }) =>
    Promise.all([
      context.queryClient.prefetchInfiniteQuery(tracesQuery(params.orgSlug, deps)),
      preload(context.queryClient, projectsQuery(params.orgSlug)),
    ]),
  component: Traces,
})

const statuses = [
  { value: 'all', label: 'All' },
  { value: 'error', label: 'Failed' },
  { value: 'ok', label: 'Succeeded' },
] as const

function Traces() {
  const org = useOrganization()
  const filters = parseTraceFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  const traces = useInfiniteQuery({
    ...tracesQuery(org.slug, filters),
    placeholderData: keepPreviousData,
  })
  const projects = useQuery(projectsQuery(org.slug))
  const setFilters = (next: TraceSearch) =>
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })

  const rows = traces.data?.pages.flatMap((p) => p.traces) ?? []
  const filtered =
    !!filters.query ||
    !!filters.status ||
    filters.minDuration > 0 ||
    filters.projects.length + filters.environments.length + filters.releases.length > 0

  return (
    <div className="page-wide grid gap-6">
      <h1 className="text-2xl font-semibold tracking-tight">Traces</h1>

      <div className="flex flex-wrap items-center gap-2">
        <ScopeFilters filters={filters} onChange={setFilters} />
        <SearchBox
          value={filters.query ?? ''}
          onChange={(query) => setFilters({ query: query || undefined })}
          placeholder="Search names"
          label="Search traces"
        />
        <Select
          value={String(filters.minDuration)}
          onValueChange={(v) => setFilters({ min_duration: Number(v) || undefined })}
        >
          <SelectTrigger size="sm" className="w-36" aria-label="Minimum duration">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {minDurations.map((d) => (
              <SelectItem key={d} value={String(d)}>
                {d ? `Over ${formatDuration(d)}` : 'Any duration'}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="grid gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <TabNav>
            {statuses.map((s) => {
              const active = (filters.status ?? 'all') === s.value
              return (
                <button
                  key={s.value}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setFilters({ status: s.value === 'all' ? undefined : s.value })}
                  className={cn(
                    'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
                    active && 'bg-background text-foreground shadow-sm',
                  )}
                >
                  {s.label}
                </button>
              )
            })}
          </TabNav>
          <TabNav>
            {(
              [
                ['start', 'Newest'],
                ['duration', 'Slowest'],
              ] as const
            ).map(([value, label]) => (
              <button
                key={value}
                type="button"
                aria-pressed={filters.sort === value}
                onClick={() => setFilters({ sort: value === 'start' ? undefined : value })}
                className={cn(
                  'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
                  filters.sort === value && 'bg-background text-foreground shadow-sm',
                )}
              >
                {label}
              </button>
            ))}
          </TabNav>
        </div>

        <FormError error={traces.error} />

        <div
          className={cn(
            'overflow-hidden rounded-xl border transition-opacity',
            traces.isPlaceholderData && 'opacity-60',
          )}
          aria-busy={traces.isFetching}
        >
          <div className="flex h-11 items-center gap-4 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
            <span className="min-w-0 flex-1">Transaction</span>
            <span className={cn(columns.duration, 'text-right')}>Duration</span>
            <span className={cn(columns.spans, 'text-right')}>Spans</span>
            <span className={cn(columns.errors, 'text-right')}>Errors</span>
            <span className={cn(columns.started, 'text-right')}>Started</span>
          </div>
          {traces.isPending ? (
            <div className="grid gap-px">
              {[0, 1, 2].map((n) => (
                <Skeleton key={n} className="h-[54px] rounded-none" />
              ))}
            </div>
          ) : rows.length ? (
            <ul className="divide-y">
              {rows.map((row) => (
                <TraceItem key={`${row.trace_id}-${row.span_id}`} orgSlug={org.slug} row={row} />
              ))}
            </ul>
          ) : (
            !traces.error && (
              <EmptyState
                filtered={filtered}
                hasProjects={!!projects.data?.length}
                period={tracePeriods.find((p) => p.value === filters.period)?.label}
              />
            )
          )}
        </div>
      </div>

      <LoadMore
        hasMore={!!traces.hasNextPage}
        loading={traces.isFetchingNextPage}
        onLoad={() => void traces.fetchNextPage()}
      />
    </div>
  )
}

// Header and rows share these widths so their columns line up.
const columns = {
  duration: 'w-20 shrink-0 lg:w-64',
  spans: 'hidden w-14 shrink-0 sm:block',
  errors: 'w-14 shrink-0',
  started: 'hidden w-28 shrink-0 sm:block',
}

function TraceItem({ orgSlug, row }: { orgSlug: string; row: TraceRow }) {
  const failed = row.status === 'error'
  return (
    <li className="group relative flex items-center gap-4 px-4 py-2.5 hover:bg-muted/40">
      {failed && <span className="absolute inset-y-0 left-0 w-[3px] bg-red-500" />}
      <div className="grid min-w-0 flex-1 gap-0.5">
        <Link
          to="/o/$orgSlug/traces/$traceId"
          params={{ orgSlug, traceId: row.trace_id }}
          search={{ span: row.span_id }}
          className="flex min-w-0 items-baseline gap-2 text-sm after:absolute after:inset-0"
        >
          <span className="truncate font-medium">{row.name}</span>
          {failed && (
            <span
              className="shrink-0 text-xs text-red-600 dark:text-red-400"
              title={row.status_message ?? undefined}
            >
              {row.status_message ?? 'failed'}
            </span>
          )}
        </Link>
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <PlatformIcon platform={row.project.platform} className="size-4 rounded-sm p-0.5" />
            {row.project.slug}
          </span>
          {row.op && <span className="font-mono">{row.op}</span>}
          {row.release && <span className="max-w-48 truncate font-mono">{row.release}</span>}
          {row.environment && <span>{row.environment}</span>}
        </div>
      </div>
      <span className={cn(columns.duration, 'flex items-center gap-3')}>
        <span className="hidden flex-1 items-center gap-1.5 lg:flex">
          <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
            <span
              className={cn('block h-full rounded-full', failed ? 'bg-red-500' : 'bg-series-1')}
              style={{ width: `${Math.max(durationScale(row.duration_ms) * 100, 2)}%` }}
            />
          </span>
          {/* Every row keeps this slot, so the bars end in the same place. */}
          <span className="w-7 shrink-0 text-[10px] text-muted-foreground">
            {row.duration_ms > durationScaleMax && '10s+'}
          </span>
        </span>
        <span className="ml-auto w-14 shrink-0 text-right text-sm tabular-nums">
          {formatDuration(row.duration_ms)}
        </span>
      </span>
      <span className={cn(columns.spans, 'text-right text-sm text-muted-foreground tabular-nums')}>
        {row.spans}
      </span>
      <span
        className={cn(
          columns.errors,
          'flex items-center justify-end gap-1 text-sm tabular-nums',
          row.errors ? 'text-red-600 dark:text-red-400' : 'text-muted-foreground',
        )}
      >
        {row.errors > 0 && <CircleAlert className="size-3.5" />}
        {row.errors}
      </span>
      <span
        className={cn(columns.started, 'text-right text-sm text-muted-foreground')}
        title={formatDateTime(row.start)}
      >
        {timeAgo(row.start)}
      </span>
    </li>
  )
}

function ScopeFilters({
  filters,
  onChange,
}: {
  filters: TraceFilters
  onChange: (next: TraceSearch) => void
}) {
  const org = useOrganization()
  const projects = useQuery(projectsQuery(org.slug))
  const environments = useQuery(environmentsQuery(org.slug, filters.projects))
  const [releaseSearch, setReleaseSearch] = useState('')
  const releases = useQuery({
    ...organizationReleasesQuery(org.slug, filters.projects, releaseSearch),
    placeholderData: keepPreviousData,
  })
  return (
    <>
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
        onChange={(picked) => onChange({ project: listParam(picked) })}
      />
      <MultiSelect
        name="Environments"
        allLabel="All environments"
        className="w-40"
        options={(environments.data ?? []).map((e) => ({ value: e, label: e }))}
        picked={filters.environments}
        onChange={(picked) => onChange({ environment: listParam(picked) })}
        emptyText="No environments yet. SDKs set one with the environment option."
      />
      <MultiSelect
        name="Releases"
        allLabel="All releases"
        className="w-40"
        options={(releases.data ?? []).map((r) => ({ value: r.version, label: r.version }))}
        picked={filters.releases}
        onChange={(picked) => onChange({ release: listParam(picked) })}
        search={{
          value: releaseSearch,
          onChange: setReleaseSearch,
          placeholder: 'Find a release…',
        }}
        emptyText={releaseSearch ? 'No release matches.' : 'No releases yet.'}
      />
      <Select
        value={filters.period}
        onValueChange={(v) =>
          onChange({ period: v === defaultTracePeriod ? undefined : (v as TracePeriod) })
        }
      >
        <SelectTrigger size="sm" className="w-36" aria-label="Period">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {tracePeriods.map((p) => (
            <SelectItem key={p.value} value={p.value}>
              {p.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </>
  )
}

function EmptyState({
  filtered,
  hasProjects,
  period,
}: {
  filtered: boolean
  hasProjects: boolean
  period?: string
}) {
  const org = useOrganization()
  return (
    <div className="flex flex-col items-center gap-3 px-6 py-16 text-center">
      <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <ChartGantt className="size-5" />
      </span>
      <div className="grid gap-1">
        <h2 className="font-semibold">{filtered ? 'No traces' : 'No traces yet'}</h2>
        <p className="max-w-md text-sm text-muted-foreground">
          {!hasProjects ? (
            'Traces appear here once a project sends its first transaction.'
          ) : filtered ? (
            'Nothing matches these filters.'
          ) : (
            <>
              Nothing was traced in the {period?.toLowerCase()}. SDKs send traces once tracing is
              on: set <code className="font-mono text-xs">tracesSampleRate</code> in JavaScript or{' '}
              <code className="font-mono text-xs">traces_sample_rate</code> in Python, between 0 and
              1.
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
