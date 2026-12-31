import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { LogsIcon, Radio, X } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { EmptyState, GoToProjects } from '@/components/empty-state'
import { FormError } from '@/components/form'
import { LoadMore } from '@/components/load-more'
import { LogList } from '@/components/logs/log-list'
import { PatternList, PatternText } from '@/components/logs/pattern-list'
import { VolumeChart } from '@/components/logs/volume-chart'
import { useOrganization } from '@/components/organization-context'
import { OtelGuides } from '@/components/otel-guides'
import { BrowserOtelNote, PlatformHint } from '@/components/platform-hint'
import { PeriodFilter, ScopeFilters } from '@/components/scope-filters'
import { SearchBox } from '@/components/search-box'
import { Segmented } from '@/components/segmented'
import { SetupGuides } from '@/components/setup-guides'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { listParam } from '@/lib/issues'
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
  staticData: {
    crumbs: () => [{ label: 'Logs' }],
  },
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
  const queryClient = useQueryClient()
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
  // Following polls the newest page alone, so it starts from that page, and paging back to
  // older records stops it.
  const startFollowing = () => {
    queryClient.setQueryData(
      logsQuery(org.slug, filters).queryKey,
      (data) => data && { pages: data.pages.slice(0, 1), pageParams: data.pageParams.slice(0, 1) },
    )
    setFollow(true)
  }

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
        {!filters.since && !filters.trace && (
          <PeriodFilter
            value={filters.period}
            periods={logPeriods}
            defaultValue={defaultLogPeriod}
            onChange={(period) => setFilters({ period })}
          />
        )}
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
          <Segmented
            label="View"
            value={filters.view}
            onValueChange={(view) => setFilters({ view: view === 'logs' ? undefined : view })}
            options={[
              { value: 'logs', label: 'Logs' },
              { value: 'patterns', label: 'Patterns' },
            ]}
          />
          {filters.view === 'logs' && !filters.since && (
            <Button
              size="sm"
              variant={following ? 'secondary' : 'outline'}
              aria-pressed={following}
              onClick={() => (follow ? setFollow(false) : startFollowing())}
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
              !logs.error && <NoMatches filtered={filtered} hasProjects={!!projects.data?.length} />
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
              !patterns.error && (
                <NoMatches filtered={filtered} hasProjects={!!projects.data?.length} />
              )
            )}
          </div>
        )}
      </div>

      {filters.view === 'logs' && !noneAtAll && (
        <LoadMore
          hasMore={!!logs.hasNextPage}
          loading={logs.isFetchingNextPage}
          onLoad={() => {
            setFollow(false)
            void logs.fetchNextPage()
          }}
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

function NoMatches({ filtered, hasProjects }: { filtered: boolean; hasProjects: boolean }) {
  return (
    <EmptyState
      icon={LogsIcon}
      title={filtered ? 'No logs' : 'No logs yet'}
      action={!hasProjects && <GoToProjects />}
    >
      {!hasProjects
        ? 'Logs appear here once a project sends its first record.'
        : filtered
          ? 'Nothing matches these filters.'
          : 'Nothing was logged in this period.'}
    </EmptyState>
  )
}

// NoLogs shows how to send logs when no project has sent any in the period.
function NoLogs() {
  const org = useOrganization()
  const projects = useQuery(projectsQuery(org.slug))
  const [project, setProject] = useState<string>()
  const [method, setMethod] = useState<'sentry' | 'otel'>('sentry')
  const picked = project ?? projects.data?.[0]?.slug
  const platform = projects.data?.find((p) => p.slug === picked)?.platform
  const browserOtel = method === 'otel' && platform === 'javascript'
  const guides = useQuery({ ...logSetupQuery(org.slug, picked), enabled: !!picked })
  if (!projects.data?.length) return <NoMatches filtered={false} hasProjects={false} />
  return (
    <div className="grid gap-5 rounded-xl border p-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid gap-1">
          <h2 className="font-semibold">No logs yet</h2>
          <p className="max-w-xl text-sm text-muted-foreground">
            Records link to the trace and errors they happened in.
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
      <Segmented
        label="Send with"
        value={method}
        onValueChange={setMethod}
        options={[
          { value: 'sentry', label: 'Sentry SDK' },
          { value: 'otel', label: 'OpenTelemetry' },
        ]}
      />
      {!guides.data || !picked || !platform ? (
        <Skeleton className="h-48" />
      ) : (
        <>
          {browserOtel ? (
            <BrowserOtelNote onUseSentry={() => setMethod('sentry')} />
          ) : method === 'sentry' ? (
            <SetupGuides key={picked} guides={guides.data.sentry} label="SDK" />
          ) : (
            <OtelGuides key={picked} transports={guides.data.otel} />
          )}
          {(browserOtel ||
            (method === 'sentry' ? guides.data.sentry : (guides.data.otel[0]?.guides ?? []))
              .length === 1) && (
            <PlatformHint orgSlug={org.slug} projectSlug={picked} platform={platform} />
          )}
        </>
      )}
    </div>
  )
}
