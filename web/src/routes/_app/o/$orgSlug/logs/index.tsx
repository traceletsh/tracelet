import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { LogsIcon, Radio, X } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { FormError } from '@/components/form'
import { LoadMore } from '@/components/load-more'
import { LogList } from '@/components/logs/log-list'
import { PatternList, PatternText } from '@/components/logs/pattern-list'
import { VolumeChart } from '@/components/logs/volume-chart'
import { MultiSelect } from '@/components/multi-select'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { SearchBox } from '@/components/search-box'
import { SetupGuides } from '@/components/setup-guides'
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
import {
  aroundRange,
  defaultLogPeriod,
  type LogFilters,
  type LogLevel,
  type LogPeriod,
  type LogRecord,
  type LogView,
  levelLabels,
  logPatternsQuery,
  logPeriods,
  logSetupQuery,
  logsQuery,
  logVolumeQuery,
  parseLogFilters,
  termFor,
} from '@/lib/logs'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'
import { cn } from '@/lib/utils'

// LogSearch is the page's URL; defaults stay out of it.
type LogSearch = {
  project?: string
  environment?: string
  release?: string
  period?: LogPeriod
  since?: string
  until?: string
  trace?: string
  level?: LogLevel
  query?: string
  pattern?: string
  view?: LogView
}

function toSearch(f: LogFilters): LogSearch {
  return {
    project: listParam(f.projects),
    environment: listParam(f.environments),
    release: listParam(f.releases),
    period: f.period === defaultLogPeriod ? undefined : f.period,
    since: f.since,
    until: f.until,
    trace: f.trace,
    level: f.level,
    query: f.query,
    pattern: f.pattern,
    view: f.view === 'logs' ? undefined : f.view,
  }
}

export const Route = createFileRoute('/_app/o/$orgSlug/logs/')({
  validateSearch: (search): LogSearch => toSearch(parseLogFilters(search)),
  loaderDeps: ({ search }) => parseLogFilters(search),
  loader: ({ context, params, deps }) =>
    Promise.all([
      deps.view === 'patterns'
        ? preload(context.queryClient, logPatternsQuery(params.orgSlug, deps))
        : context.queryClient.prefetchInfiniteQuery(logsQuery(params.orgSlug, deps)),
      preload(context.queryClient, projectsQuery(params.orgSlug)),
    ]),
  component: Logs,
})

const followInterval = 5000

const minLevels: LogLevel[] = ['debug', 'info', 'warn', 'error', 'fatal']

function Logs() {
  const org = useOrganization()
  const filters = parseLogFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  const [follow, setFollow] = useState(false)
  // A fixed range does not move, so there is nothing new to follow.
  const following = follow && !filters.since && filters.view === 'logs'
  const setFilters = (next: LogSearch) =>
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })

  const logs = useInfiniteQuery({
    ...logsQuery(org.slug, filters),
    placeholderData: keepPreviousData,
    enabled: filters.view === 'logs',
    refetchInterval: following ? followInterval : false,
  })
  const volume = useQuery({
    ...logVolumeQuery(org.slug, filters),
    placeholderData: keepPreviousData,
    refetchInterval: following ? followInterval : false,
  })
  const patterns = useQuery({
    ...logPatternsQuery(org.slug, filters),
    placeholderData: keepPreviousData,
    enabled: filters.view === 'patterns',
  })
  const projects = useQuery(projectsQuery(org.slug))

  const rows = logs.data?.pages.flatMap((p) => p.logs) ?? []
  const filtered =
    !!filters.query ||
    !!filters.level ||
    !!filters.pattern ||
    !!filters.since ||
    !!filters.trace ||
    filters.projects.length + filters.environments.length + filters.releases.length > 0
  const noneAtAll = !filtered && !!volume.data && !volume.isPlaceholderData && !volume.data.has_logs

  const addTerm = (key: string, value: unknown) => {
    const term = termFor(key, value)
    const words = filters.query ? filters.query.split(/\s+/) : []
    if (!words.includes(term)) setFilters({ query: [...words, term].join(' '), view: undefined })
  }
  const around = (l: LogRecord) =>
    setFilters({
      ...aroundRange(l.time),
      project: l.project.slug,
      query: undefined,
      level: undefined,
      pattern: undefined,
      view: undefined,
    })
  const byPattern = (pattern: string, project?: string) =>
    setFilters({ pattern, view: undefined, ...(project ? { project } : {}) })

  return (
    <div className="page-wide grid gap-6">
      <h1 className="text-2xl font-semibold tracking-tight">Logs</h1>

      <div className="flex flex-wrap items-center gap-2">
        <ScopeFilters filters={filters} onChange={setFilters} />
        <Select
          value={filters.level ?? 'all'}
          onValueChange={(v) => setFilters({ level: v === 'all' ? undefined : (v as LogLevel) })}
        >
          <SelectTrigger size="sm" className="w-40" aria-label="Lowest level">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All levels</SelectItem>
            {minLevels.map((l) => (
              <SelectItem key={l} value={l}>
                {l === 'fatal' ? 'Fatal only' : `${levelLabels[l]} and up`}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <SearchBox
          value={filters.query ?? ''}
          onChange={(query) => setFilters({ query: query || undefined })}
          placeholder="Search messages, or key:value"
          label="Search logs"
        />
      </div>

      {(filters.since || filters.trace || filters.pattern) && (
        <div className="-mt-3 flex flex-wrap gap-2">
          {filters.trace && (
            <Chip label="Trace" onClear={() => setFilters({ trace: undefined })}>
              <span className="font-mono">{filters.trace.slice(0, 8)}</span>
            </Chip>
          )}
          {filters.since && filters.until && (
            <Chip label="Time" onClear={() => setFilters({ since: undefined, until: undefined })}>
              {rangeLabel(filters.since, filters.until)}
            </Chip>
          )}
          {filters.pattern && (
            <Chip label="Message" onClear={() => setFilters({ pattern: undefined })}>
              <span className="font-mono">
                <PatternText pattern={filters.pattern} />
              </span>
            </Chip>
          )}
        </div>
      )}

      {!!volume.data?.buckets.length && !noneAtAll && (
        <div className="rounded-xl border p-4">
          <VolumeChart
            volume={volume.data}
            onSelect={(since, until) => setFilters({ since, until })}
          />
        </div>
      )}

      <div className="grid gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <TabNav>
            {(
              [
                ['logs', 'Logs'],
                ['patterns', 'Patterns'],
              ] as const
            ).map(([value, label]) => (
              <button
                key={value}
                type="button"
                aria-pressed={filters.view === value}
                onClick={() => setFilters({ view: value === 'logs' ? undefined : value })}
                className={cn(
                  'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
                  filters.view === value && 'bg-background text-foreground shadow-sm',
                )}
              >
                {label}
              </button>
            ))}
          </TabNav>
          {filters.view === 'logs' && !filters.since && (
            <Button
              size="sm"
              variant={following ? 'secondary' : 'outline'}
              aria-pressed={following}
              onClick={() => setFollow(!follow)}
              title="Load new records every few seconds"
            >
              <Radio className={cn(following && 'animate-pulse text-emerald-600')} />
              {following ? 'Following' : 'Follow'}
            </Button>
          )}
        </div>

        <FormError error={filters.view === 'logs' ? logs.error : patterns.error} />

        {noneAtAll ? (
          <NoLogs />
        ) : filters.view === 'logs' ? (
          <div
            className={cn(
              'overflow-hidden rounded-xl border transition-opacity',
              logs.isPlaceholderData && 'opacity-60',
            )}
            aria-busy={logs.isFetching}
          >
            {logs.isPending ? (
              <Rows />
            ) : rows.length ? (
              <LogList
                logs={rows}
                orgSlug={org.slug}
                showProject={(projects.data?.length ?? 0) > 1}
                actions={{
                  onTerm: addTerm,
                  onAround: around,
                  onPattern: (p) => byPattern(p),
                  onTraceLogs: (id) =>
                    setFilters({
                      trace: id,
                      query: undefined,
                      since: undefined,
                      until: undefined,
                      level: undefined,
                      pattern: undefined,
                      view: undefined,
                    }),
                }}
              />
            ) : (
              !logs.error && <Empty filtered={filtered} hasProjects={!!projects.data?.length} />
            )}
          </div>
        ) : (
          <div
            className={cn(
              'overflow-hidden rounded-xl border transition-opacity',
              patterns.isPlaceholderData && 'opacity-60',
            )}
          >
            {patterns.isPending ? (
              <Rows />
            ) : patterns.data?.patterns.length ? (
              <PatternList
                patterns={patterns.data.patterns}
                bucketSeconds={patterns.data.bucket_seconds}
                start={patterns.data.start}
                onPick={(p) => byPattern(p.pattern, p.project.slug)}
              />
            ) : (
              !patterns.error && <Empty filtered={filtered} hasProjects={!!projects.data?.length} />
            )}
          </div>
        )}
      </div>

      {filters.view === 'logs' && !noneAtAll && (
        <LoadMore
          hasMore={!!logs.hasNextPage}
          loading={logs.isFetchingNextPage}
          onLoad={() => void logs.fetchNextPage()}
        />
      )}
    </div>
  )
}

function rangeLabel(since: string, until: string): string {
  const a = new Date(since)
  const b = new Date(until)
  const time = { hour: 'numeric', minute: '2-digit', second: '2-digit' } as const
  const day = { month: 'short', day: 'numeric' } as const
  const sameDay = a.toDateString() === b.toDateString()
  return `${a.toLocaleString(undefined, { ...day, ...time })} – ${
    sameDay
      ? b.toLocaleTimeString(undefined, time)
      : b.toLocaleString(undefined, { ...day, ...time })
  }`
}

function Chip({
  label,
  children,
  onClear,
}: {
  label: string
  children: ReactNode
  onClear: () => void
}) {
  return (
    <span className="inline-flex max-w-full items-center gap-1.5 rounded-md border bg-muted/40 py-1 pr-1 pl-2.5 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="min-w-0 truncate">{children}</span>
      <button
        type="button"
        onClick={onClear}
        aria-label={`Clear ${label.toLowerCase()}`}
        className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <X className="size-3.5" />
      </button>
    </span>
  )
}

function Rows() {
  return (
    <div className="grid gap-px">
      {[0, 1, 2, 3, 4].map((n) => (
        <Skeleton key={n} className="h-9 rounded-none" />
      ))}
    </div>
  )
}

function ScopeFilters({
  filters,
  onChange,
}: {
  filters: LogFilters
  onChange: (next: LogSearch) => void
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
      {!filters.since && !filters.trace && (
        <Select
          value={filters.period}
          onValueChange={(v) =>
            onChange({ period: v === defaultLogPeriod ? undefined : (v as LogPeriod) })
          }
        >
          <SelectTrigger size="sm" className="w-36" aria-label="Period">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {logPeriods.map((p) => (
              <SelectItem key={p.value} value={p.value}>
                {p.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </>
  )
}

function Empty({ filtered, hasProjects }: { filtered: boolean; hasProjects: boolean }) {
  const org = useOrganization()
  return (
    <div className="flex flex-col items-center gap-3 px-6 py-16 text-center">
      <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <LogsIcon className="size-5" />
      </span>
      <div className="grid gap-1">
        <h2 className="font-semibold">{filtered ? 'No logs' : 'No logs yet'}</h2>
        <p className="max-w-md text-sm text-muted-foreground">
          {!hasProjects
            ? 'Logs appear here once a project sends its first record.'
            : filtered
              ? 'Nothing matches these filters.'
              : 'Nothing was logged in this period.'}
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

// NoLogs shows how to send logs when no project has sent any in the period.
function NoLogs() {
  const org = useOrganization()
  const projects = useQuery(projectsQuery(org.slug))
  const [project, setProject] = useState<string>()
  const picked = project ?? projects.data?.[0]?.slug
  const guides = useQuery({ ...logSetupQuery(org.slug, picked), enabled: !!picked })
  if (!projects.data?.length) return <Empty filtered={false} hasProjects={false} />
  return (
    <div className="grid gap-5 rounded-xl border p-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid gap-1">
          <h2 className="font-semibold">No logs yet</h2>
          <p className="max-w-xl text-sm text-muted-foreground">
            Sentry SDKs send logs once they are turned on. Records link to the trace and errors they
            happened in.
          </p>
        </div>
        {projects.data.length > 1 && (
          <Select value={picked} onValueChange={setProject}>
            <SelectTrigger size="sm" className="w-44" aria-label="Project">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {projects.data.map((p) => (
                <SelectItem key={p.slug} value={p.slug}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      {guides.data ? (
        <SetupGuides key={picked} guides={guides.data} label="SDK" />
      ) : (
        <Skeleton className="h-48" />
      )}
    </div>
  )
}
