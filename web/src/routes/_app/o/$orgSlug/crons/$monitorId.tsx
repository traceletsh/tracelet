import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { Bell, BellOff, Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { MonitorName } from '@/components/breadcrumbs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { MonitorStateBadge, RunStatusLabel, RunTimeline } from '@/components/crons/run-status'
import { EmptyNote } from '@/components/empty-state'
import { FormError } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { Pagination, pageSearch } from '@/components/pagination'
import { PlatformIcon } from '@/components/platform-icon'
import { Segmented } from '@/components/segmented'
import { SetupGuides } from '@/components/setup-guides'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { canManage } from '@/lib/auth'
import {
  deleteMonitor,
  describeSchedule,
  type MonitorDetail,
  monitorQuery,
  monitorRunsPageSize,
  monitorRunsQuery,
  monitorSetupQuery,
  monitorsQueryKey,
  type Run,
  updateMonitor,
} from '@/lib/monitors'
import { ensureFound, preload } from '@/lib/preload'
import { formatDateTime, timeAgo, timeUntil } from '@/lib/time'
import { formatDuration } from '@/lib/traces'

type MonitorSearch = { environment?: string; page?: number }

export const Route = createFileRoute('/_app/o/$orgSlug/crons/$monitorId')({
  staticData: {
    crumbs: (p) => [
      { label: 'Crons', to: '/o/$orgSlug/crons' },
      { label: <MonitorName orgSlug={p.orgSlug} id={p.monitorId} /> },
    ],
  },
  validateSearch: (search): MonitorSearch => ({
    environment:
      typeof search.environment === 'string' && search.environment ? search.environment : undefined,
    page: pageSearch(search.page),
  }),
  loader: ({ context, params }) =>
    Promise.all([
      ensureFound(context.queryClient, monitorQuery(params.orgSlug, params.monitorId)),
      preload(context.queryClient, monitorSetupQuery(params.orgSlug, params.monitorId)),
    ]),
  component: MonitorPage,
})

function MonitorPage() {
  const org = useOrganization()
  const { monitorId } = Route.useParams()
  const search = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const queryClient = useQueryClient()
  const monitor = useQuery(monitorQuery(org.slug, monitorId))
  const [deleting, setDeleting] = useState(false)
  const refresh = () => queryClient.invalidateQueries({ queryKey: monitorsQueryKey(org.slug) })

  const mute = useMutation({
    mutationFn: (muted: boolean) => updateMonitor(org.slug, Number(monitorId), { muted }),
    onSuccess: (m) => {
      toast.success(m.muted ? `${m.name} is muted.` : `${m.name} alerts again.`)
      return refresh()
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteMonitor(org.slug, Number(monitorId)),
    onSuccess: async () => {
      toast.success(`${monitor.data?.name} was deleted.`)
      await navigate({ to: '/o/$orgSlug/crons', params: { orgSlug: org.slug } })
      void refresh()
    },
  })

  const m = monitor.data
  if (!m) return <FormError error={monitor.error} />
  const envNames = m.environments.map((e) => e.environment)
  const environment =
    search.environment && envNames.includes(search.environment)
      ? search.environment
      : (envNames[0] ?? 'production')
  const env = m.environments.find((e) => e.environment === environment)
  const manager = canManage(org.role)

  return (
    <div className="page-wide grid gap-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="grid min-w-0 gap-1.5">
          <div className="flex min-w-0 items-center gap-3">
            <h1 className="truncate text-2xl font-semibold tracking-tight">{m.name}</h1>
            <MonitorStateBadge state={env?.state ?? 'pending'} muted={m.muted} />
          </div>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <PlatformIcon platform={m.project.platform} className="size-4 rounded-sm p-0.5" />
              {m.project.slug}
            </span>
            <span className="font-mono text-xs">{m.slug}</span>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            loading={mute.isPending}
            onClick={() => mute.mutate(!m.muted)}
          >
            {m.muted ? <Bell /> : <BellOff />}
            {m.muted ? 'Unmute' : 'Mute'}
          </Button>
          {manager && (
            <>
              <Button size="sm" variant="outline" asChild>
                <Link
                  to="/o/$orgSlug/crons/$monitorId/edit"
                  params={{ orgSlug: org.slug, monitorId }}
                >
                  <Pencil />
                  Edit
                </Link>
              </Button>
              <Button
                size="icon"
                variant="outline"
                className="size-8"
                aria-label="Delete monitor"
                onClick={() => setDeleting(true)}
              >
                <Trash2 />
              </Button>
            </>
          )}
        </div>
      </div>
      <FormError error={mute.error} />

      {envNames.length > 1 && (
        <Segmented
          label="Environment"
          value={environment}
          onValueChange={(name) => void navigate({ search: { environment: name }, replace: true })}
          options={envNames.map((name) => ({ value: name, label: name }))}
        />
      )}

      <Summary monitor={m} environment={environment} />

      <Runs
        monitorId={monitorId}
        environment={environment}
        page={search.page ?? 1}
        onPage={(page) =>
          void navigate({
            search: (prev) => ({ ...prev, page: page > 1 ? page : undefined }),
            resetScroll: false,
          })
        }
      />

      <SetupCard monitorId={monitorId} empty={!env} />

      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={`Delete ${m.name}?`}
        description="Its run history goes with it. A job that still checks in with this slug creates the monitor again."
        confirmLabel="Delete monitor"
        onConfirm={() => remove.mutate()}
        pending={remove.isPending}
        error={remove.error}
      />
    </div>
  )
}

function Summary({ monitor: m, environment }: { monitor: MonitorDetail; environment: string }) {
  const env = m.environments.find((e) => e.environment === environment)
  const items: [string, React.ReactNode, string?][] = [
    ['Schedule', describeSchedule(m.schedule)],
    [
      'Last run',
      env?.last_check_in_at ? timeAgo(env.last_check_in_at) : 'Never',
      env?.last_check_in_at ? formatDateTime(env.last_check_in_at) : undefined,
    ],
    [
      'Next run',
      env?.next_expected_at ? timeUntil(env.next_expected_at) : '—',
      env?.next_expected_at ? formatDateTime(env.next_expected_at) : undefined,
    ],
    ['Late after', `${m.margin} min`],
    ['Times out after', `${m.max_runtime} min`],
    [
      'Alerts',
      m.failure_threshold === 1 ? 'On the first failure' : `After ${m.failure_threshold} failures`,
    ],
  ]
  return (
    <div className="grid grid-cols-2 overflow-hidden rounded-xl border sm:grid-cols-3 lg:grid-cols-6">
      {items.map(([label, value, title]) => (
        <div key={label} className="grid gap-1 border-b border-r p-4 lg:border-b-0">
          <span className="text-xs text-muted-foreground">{label}</span>
          <span className="text-sm font-medium break-words" title={title}>
            {value}
          </span>
        </div>
      ))}
    </div>
  )
}

function Runs({
  monitorId,
  environment,
  page,
  onPage,
}: {
  monitorId: string
  environment: string
  page: number
  onPage: (page: number) => void
}) {
  const org = useOrganization()
  const runs = useQuery(monitorRunsQuery(org.slug, monitorId, environment, page))
  // The timeline always shows the latest runs, whichever page the list is on.
  const latest = useQuery(monitorRunsQuery(org.slug, monitorId, environment, 1)).data?.runs ?? []
  const list = runs.data?.runs ?? []
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">Runs</h2>
        {latest.length > 0 && (
          <RunTimeline runs={latest} slots={Math.min(60, Math.max(30, latest.length))} />
        )}
      </div>
      <FormError error={runs.error} />
      <div className="overflow-hidden rounded-xl border">
        <div className="flex h-11 items-center gap-4 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
          <span className="w-28 shrink-0">Status</span>
          <span className="min-w-0 flex-1">Started</span>
          <span className="w-20 shrink-0 text-right">Duration</span>
          <span className="hidden w-40 shrink-0 sm:block">Release</span>
          <span className="w-16 shrink-0 text-right">Trace</span>
        </div>
        {runs.isPending ? (
          <div className="grid gap-px">
            {[0, 1, 2].map((n) => (
              <Skeleton key={n} className="h-11 rounded-none" />
            ))}
          </div>
        ) : list.length ? (
          <ul className="divide-y">
            {list.map((run) => (
              <RunItem key={run.id} run={run} />
            ))}
          </ul>
        ) : (
          <EmptyNote>No runs in {environment} yet.</EmptyNote>
        )}
      </div>
      {runs.data && (
        <Pagination
          page={runs.data.page}
          pages={runs.data.pages}
          total={runs.data.total}
          size={monitorRunsPageSize}
          onPage={onPage}
        />
      )}
    </div>
  )
}

function RunItem({ run }: { run: Run }) {
  const org = useOrganization()
  return (
    <li className="flex h-11 items-center gap-4 px-4">
      <span className="w-28 shrink-0">
        <RunStatusLabel status={run.status} />
      </span>
      <span className="min-w-0 flex-1 truncate text-sm tabular-nums">
        {formatDateTime(run.started_at)}
        {run.status === 'missed' && (
          <span className="ml-2 text-xs text-muted-foreground">expected</span>
        )}
      </span>
      <span className="w-20 shrink-0 text-right text-sm text-muted-foreground tabular-nums">
        {run.duration_ms !== null ? formatDuration(run.duration_ms) : '—'}
      </span>
      <span className="hidden w-40 shrink-0 truncate font-mono text-xs text-muted-foreground sm:block">
        {run.release ?? '—'}
      </span>
      <span className="w-16 shrink-0 text-right text-sm">
        {run.trace_id ? (
          <Link
            to="/o/$orgSlug/traces/$traceId"
            params={{ orgSlug: org.slug, traceId: run.trace_id }}
            className="font-mono text-xs underline-offset-4 hover:underline"
          >
            {run.trace_id.slice(0, 8)}
          </Link>
        ) : (
          <span className="text-muted-foreground">—</span>
        )}
      </span>
    </li>
  )
}

function SetupCard({ monitorId, empty }: { monitorId: string; empty: boolean }) {
  const org = useOrganization()
  const setup = useQuery(monitorSetupQuery(org.slug, monitorId))
  return (
    <Card>
      <CardHeader>
        <CardTitle>{empty ? 'Report the first run' : 'Report runs'}</CardTitle>
        <CardDescription>
          A run that fails, takes longer than its timeout or doesn't start in time opens an issue
          and alerts like any error.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <FormError error={setup.error} />
        {setup.isPending && <Skeleton className="h-48" />}
        {setup.data && <SetupGuides guides={setup.data} label="Language" />}
      </CardContent>
    </Card>
  )
}
