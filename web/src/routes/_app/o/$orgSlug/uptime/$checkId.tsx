import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { Bell, BellOff, ExternalLink, Pause, Pencil, Play, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { UptimeName } from '@/components/breadcrumbs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyNote } from '@/components/empty-state'
import { FormError } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { Pagination, pageSearch } from '@/components/pagination'
import { PlatformIcon } from '@/components/platform-icon'
import { Segmented } from '@/components/segmented'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { ResponseChart } from '@/components/uptime/response-chart'
import { ResultLabel, UptimeStateBadge } from '@/components/uptime/status'
import { canManage } from '@/lib/auth'
import { ensureFound } from '@/lib/preload'
import { formatDateTime, timeAgo } from '@/lib/time'
import { formatDuration } from '@/lib/traces'
import {
  type ChartPeriod,
  certificateSoonDays,
  chartPeriods,
  daysUntil,
  deleteUptimeCheck,
  describeInterval,
  formatUptime,
  reasonLabels,
  type UptimeResult,
  type UptimeRow,
  updateUptimeCheck,
  uptimeCheckQuery,
  uptimeQueryKey,
  uptimeResultsPageSize,
  uptimeResultsQuery,
  uptimeStatsQuery,
} from '@/lib/uptime'
import { cn } from '@/lib/utils'

type CheckSearch = { period?: ChartPeriod; failed?: boolean; page?: number }

export const Route = createFileRoute('/_app/o/$orgSlug/uptime/$checkId')({
  staticData: {
    crumbs: (p) => [
      { label: 'Uptime', to: '/o/$orgSlug/uptime' },
      { label: <UptimeName orgSlug={p.orgSlug} id={p.checkId} /> },
    ],
  },
  validateSearch: (search): CheckSearch => ({
    period: chartPeriods.find((p) => p === search.period),
    failed: search.failed === true || search.failed === 'true' ? true : undefined,
    page: pageSearch(search.page),
  }),
  loader: ({ context, params }) =>
    ensureFound(context.queryClient, uptimeCheckQuery(params.orgSlug, params.checkId)),
  component: CheckPage,
})

function CheckPage() {
  const org = useOrganization()
  const { checkId } = Route.useParams()
  const search = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const queryClient = useQueryClient()
  const check = useQuery(uptimeCheckQuery(org.slug, checkId))
  const [deleting, setDeleting] = useState(false)
  const refresh = () => queryClient.invalidateQueries({ queryKey: uptimeQueryKey(org.slug) })
  const period = search.period ?? '24h'

  const update = useMutation({
    mutationFn: (input: { muted?: boolean; paused?: boolean }) =>
      updateUptimeCheck(org.slug, Number(checkId), input),
    onSuccess: (c, input) => {
      if (input.paused !== undefined) {
        toast.success(c.paused ? `${c.name} is paused.` : `${c.name} is checked again.`)
      } else {
        toast.success(c.muted ? `${c.name} is muted.` : `${c.name} alerts again.`)
      }
      return refresh()
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteUptimeCheck(org.slug, Number(checkId)),
    onSuccess: async () => {
      toast.success(`${check.data?.name} was deleted.`)
      await navigate({ to: '/o/$orgSlug/uptime', params: { orgSlug: org.slug } })
      void refresh()
    },
  })

  const c = check.data
  if (!c) return <FormError error={check.error} />
  const manager = canManage(org.role)

  return (
    <div className="page-wide grid gap-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="grid min-w-0 gap-1.5">
          <div className="flex min-w-0 items-center gap-3">
            <h1 className="truncate text-2xl font-semibold tracking-tight">{c.name}</h1>
            <UptimeStateBadge state={c.state} muted={c.muted} paused={c.paused} />
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <PlatformIcon platform={c.project.platform} className="size-4 rounded-sm p-0.5" />
              {c.project.slug}
            </span>
            <a
              href={c.url}
              target="_blank"
              rel="noreferrer"
              className="flex min-w-0 items-center gap-1 font-mono text-xs underline-offset-4 hover:underline"
            >
              <span className="truncate">
                {c.method} {c.url}
              </span>
              <ExternalLink className="size-3 shrink-0" />
            </a>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            loading={update.isPending && update.variables?.paused !== undefined}
            onClick={() => update.mutate({ paused: !c.paused })}
          >
            {c.paused ? <Play /> : <Pause />}
            {c.paused ? 'Resume' : 'Pause'}
          </Button>
          <Button
            size="sm"
            variant="outline"
            loading={update.isPending && update.variables?.muted !== undefined}
            onClick={() => update.mutate({ muted: !c.muted })}
          >
            {c.muted ? <Bell /> : <BellOff />}
            {c.muted ? 'Unmute' : 'Mute'}
          </Button>
          {manager && (
            <>
              <Button size="sm" variant="outline" asChild>
                <Link to="/o/$orgSlug/uptime/$checkId/edit" params={{ orgSlug: org.slug, checkId }}>
                  <Pencil />
                  Edit
                </Link>
              </Button>
              <Button
                size="icon"
                variant="outline"
                className="size-8"
                aria-label="Delete check"
                onClick={() => setDeleting(true)}
              >
                <Trash2 />
              </Button>
            </>
          )}
        </div>
      </div>
      <FormError error={update.error} />

      <Summary check={c} />

      <div className="grid gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-lg font-semibold">Response time</h2>
          <Segmented
            label="Period"
            value={period}
            onValueChange={(p) =>
              void navigate({ search: (prev) => ({ ...prev, period: p }), replace: true })
            }
            options={chartPeriods.map((p) => ({ value: p, label: p }))}
          />
        </div>
        <Stats checkId={checkId} period={period} />
      </div>

      <Results
        checkId={checkId}
        traced={c.trace_requests}
        failed={!!search.failed}
        page={search.page ?? 1}
        onFailedChange={(failed) =>
          void navigate({
            search: (prev) => ({ ...prev, failed: failed || undefined, page: undefined }),
            replace: true,
          })
        }
        onPage={(page) =>
          void navigate({
            search: (prev) => ({ ...prev, page: page > 1 ? page : undefined }),
            resetScroll: false,
          })
        }
      />

      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={`Delete ${c.name}?`}
        description="Its results go with it. Issues it opened stay."
        confirmLabel="Delete check"
        onConfirm={() => remove.mutate()}
        pending={remove.isPending}
        error={remove.error}
      />
    </div>
  )
}

function Summary({ check: c }: { check: UptimeRow }) {
  const certDays = c.cert_expires_at ? daysUntil(c.cert_expires_at) : null
  const items: [string, React.ReactNode, string?, boolean?][] = [
    ['Uptime, 24 hours', formatUptime(c.periods['24h'].uptime)],
    ['Uptime, 7 days', formatUptime(c.periods['7d'].uptime)],
    ['Uptime, 30 days', formatUptime(c.periods['30d'].uptime)],
    [
      'Response, 24 hours',
      c.periods['24h'].avg_ms !== null ? formatDuration(c.periods['24h'].avg_ms) : '—',
    ],
    c.state === 'failing' && c.since
      ? ['Down since', timeAgo(c.since), formatDateTime(c.since), true]
      : [
          'Last checked',
          c.last_checked_at ? timeAgo(c.last_checked_at) : 'Not yet',
          c.last_checked_at ? formatDateTime(c.last_checked_at) : undefined,
        ],
    ['Checked', describeInterval(c.interval)],
    [
      'Down after',
      c.failure_threshold === 1 ? 'The first failure' : `${c.failure_threshold} failures in a row`,
    ],
  ]
  if (certDays !== null && c.cert_expires_at) {
    items.push([
      'Certificate expires',
      certDays < 0 ? 'Expired' : certDays === 0 ? 'Today' : `In ${certDays} days`,
      formatDateTime(c.cert_expires_at),
      certDays <= certificateSoonDays,
    ])
  }
  return (
    <div className="grid grid-cols-2 overflow-hidden rounded-xl border sm:grid-cols-4">
      {items.map(([label, value, title, alarm]) => (
        <div key={label} className="grid gap-1 border-r border-b p-4">
          <span className="text-xs text-muted-foreground">{label}</span>
          <span
            className={cn(
              'text-sm font-medium break-words tabular-nums',
              alarm && 'text-red-600 dark:text-red-400',
            )}
            title={title}
          >
            {value}
          </span>
        </div>
      ))}
    </div>
  )
}

function Stats({ checkId, period }: { checkId: string; period: ChartPeriod }) {
  const org = useOrganization()
  const stats = useQuery({
    ...uptimeStatsQuery(org.slug, checkId, period),
    placeholderData: (prev) => prev,
  })
  return (
    <>
      <FormError error={stats.error} />
      <div className="rounded-xl border p-4">
        {stats.data ? (
          <ResponseChart stats={stats.data} />
        ) : (
          stats.isPending && <Skeleton className="h-48" />
        )}
      </div>
      {stats.data && (
        <div className="grid gap-3">
          <h3 className="text-sm font-semibold">Downtime</h3>
          <div className="overflow-hidden rounded-xl border">
            {stats.data.downtimes.length ? (
              <ul className="divide-y">
                {stats.data.downtimes.map((d) => (
                  <li
                    key={d.started_at}
                    className="flex min-h-11 items-center gap-x-4 gap-y-1 px-4 py-2 text-sm max-sm:flex-wrap"
                  >
                    <span className="w-36 shrink-0 text-red-600 dark:text-red-400">
                      {reasonLabels[d.reason] ?? d.reason}
                    </span>
                    <span className="min-w-0 flex-1 tabular-nums max-sm:order-last max-sm:basis-full">
                      {formatDateTime(d.started_at)}
                      {' – '}
                      {d.ended_at ? formatDateTime(d.ended_at) : 'now'}
                    </span>
                    <span className="shrink-0 text-muted-foreground tabular-nums">
                      {formatDuration(
                        (d.ended_at ? Date.parse(d.ended_at) : Date.now()) -
                          Date.parse(d.started_at),
                      )}
                    </span>
                  </li>
                ))}
              </ul>
            ) : (
              <EmptyNote>No downtime in the last {period}.</EmptyNote>
            )}
          </div>
        </div>
      )}
    </>
  )
}

function Results({
  checkId,
  traced,
  failed,
  page,
  onFailedChange,
  onPage,
}: {
  checkId: string
  traced: boolean
  failed: boolean
  page: number
  onFailedChange: (failed: boolean) => void
  onPage: (page: number) => void
}) {
  const org = useOrganization()
  const results = useQuery(uptimeResultsQuery(org.slug, checkId, failed, page))
  const list = results.data?.results ?? []
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">Results</h2>
        <Segmented
          label="Results"
          value={failed ? 'failed' : 'all'}
          onValueChange={(v) => onFailedChange(v === 'failed')}
          options={[
            { value: 'all', label: 'All' },
            { value: 'failed', label: 'Failures' },
          ]}
        />
      </div>
      <FormError error={results.error} />
      <div className="overflow-hidden rounded-xl border">
        <div className="flex h-11 items-center gap-4 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
          <span className="w-32 shrink-0 sm:w-36">Result</span>
          <span className="min-w-0 flex-1 sm:w-44 sm:flex-none">Checked</span>
          <span className="hidden w-14 shrink-0 text-right sm:block">Status</span>
          <span className="w-16 shrink-0 text-right sm:w-20">Response</span>
          <span className="hidden min-w-0 flex-1 md:block">Detail</span>
          {traced && (
            <span className="ml-auto hidden w-16 shrink-0 text-right sm:block">Trace</span>
          )}
        </div>
        {results.isPending ? (
          <div className="grid gap-px">
            {[0, 1, 2].map((n) => (
              <Skeleton key={n} className="h-11 rounded-none" />
            ))}
          </div>
        ) : list.length ? (
          <ul className="divide-y">
            {list.map((r) => (
              <ResultItem key={r.id} result={r} traced={traced} />
            ))}
          </ul>
        ) : (
          <EmptyNote>{failed ? 'No failed checks.' : 'Not checked yet.'}</EmptyNote>
        )}
      </div>
      {results.data && (
        <Pagination
          page={results.data.page}
          pages={results.data.pages}
          total={results.data.total}
          size={uptimeResultsPageSize}
          onPage={onPage}
        />
      )}
    </div>
  )
}

function ResultItem({ result: r, traced }: { result: UptimeResult; traced: boolean }) {
  const org = useOrganization()
  return (
    <li className="flex min-h-11 items-center gap-4 px-4 py-2">
      <span className="w-32 shrink-0 sm:w-36">
        <ResultLabel result={r} />
      </span>
      <span className="min-w-0 flex-1 truncate text-sm tabular-nums sm:w-44 sm:flex-none">
        <CheckedAt at={r.checked_at} />
      </span>
      <span className="hidden w-14 shrink-0 text-right text-sm tabular-nums sm:block">
        {r.status_code ?? <span className="text-muted-foreground">—</span>}
      </span>
      <span className="w-16 shrink-0 text-right text-sm text-muted-foreground tabular-nums sm:w-20">
        {formatDuration(r.duration_ms)}
      </span>
      <span className="hidden min-w-0 flex-1 truncate text-sm text-muted-foreground md:block">
        {r.detail}
      </span>
      {traced && (
        <span className="ml-auto hidden w-16 shrink-0 text-right text-sm sm:block">
          {r.trace_id ? (
            <Link
              to="/o/$orgSlug/traces/$traceId"
              params={{ orgSlug: org.slug, traceId: r.trace_id }}
              className="font-mono text-xs underline-offset-4 hover:underline"
            >
              {r.trace_id.slice(0, 8)}
            </Link>
          ) : (
            <span className="text-muted-foreground">—</span>
          )}
        </span>
      )}
    </li>
  )
}

// CheckedAt drops the year and seconds on phones so the time still fits.
function CheckedAt({ at }: { at: string }) {
  const text = formatDateTime(at)
  return (
    <>
      <span className="max-sm:hidden">{text.slice(0, 5)}</span>
      {text.slice(5, 16)}
      <span className="max-sm:hidden">{text.slice(16)}</span>
    </>
  )
}
