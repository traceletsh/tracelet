import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { Rocket } from 'lucide-react'
import { FormError } from '@/components/form'
import { MultiSelect } from '@/components/multi-select'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { CrashFree } from '@/components/releases/health'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { environmentsQuery, listParam } from '@/lib/issues'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'
import {
  defaultHealthPeriod,
  type HealthPeriod,
  health,
  healthPeriods,
  parseReleaseFilters,
  type ReleaseFilters,
  type ReleaseHealth,
  releaseHealthQuery,
} from '@/lib/releases'
import { formatDateTime, timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

type ReleaseSearch = { project?: string; environment?: string; period?: HealthPeriod }

function toSearch(f: ReleaseFilters): ReleaseSearch {
  return {
    project: listParam(f.projects),
    environment: listParam(f.environments),
    period: f.period === defaultHealthPeriod ? undefined : f.period,
  }
}

export const Route = createFileRoute('/_app/o/$orgSlug/releases/')({
  validateSearch: (search): ReleaseSearch => toSearch(parseReleaseFilters(search)),
  loaderDeps: ({ search }) => parseReleaseFilters(search),
  loader: ({ context, params, deps }) =>
    Promise.all([
      context.queryClient.prefetchQuery(releaseHealthQuery(params.orgSlug, deps)),
      preload(context.queryClient, projectsQuery(params.orgSlug)),
    ]),
  component: Releases,
})

// Header and rows share these widths so their columns line up.
const columns = {
  adoption: 'hidden w-40 shrink-0 md:block',
  crashFree: 'w-32 shrink-0 text-right',
  users: 'hidden w-32 shrink-0 text-right sm:grid',
  issues: 'hidden w-24 shrink-0 text-right lg:block',
}

function Releases() {
  const org = useOrganization()
  const filters = parseReleaseFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  const releases = useQuery({
    ...releaseHealthQuery(org.slug, filters),
    placeholderData: keepPreviousData,
  })
  const projects = useQuery(projectsQuery(org.slug))
  const environments = useQuery(environmentsQuery(org.slug, filters.projects))
  const setFilters = (next: ReleaseSearch) =>
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
  const rows = releases.data ?? []
  const filtered = filters.projects.length + filters.environments.length > 0

  return (
    <div className="page-wide grid gap-6">
      <h1 className="text-2xl font-semibold tracking-tight">Releases</h1>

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

      <FormError error={releases.error} />

      <div
        className={cn(
          'overflow-hidden rounded-xl border transition-opacity',
          releases.isPlaceholderData && 'opacity-60',
        )}
        aria-busy={releases.isFetching}
      >
        <div className="flex h-11 items-center gap-4 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
          <span className="min-w-0 flex-1">Release</span>
          <span className={columns.adoption}>Adoption</span>
          <span className={columns.crashFree}>Crash-free</span>
          <span className={columns.users}>Crash-free users</span>
          <span className={columns.issues}>New issues</span>
        </div>
        {releases.isPending ? (
          <div className="grid gap-px">
            {[0, 1, 2].map((n) => (
              <Skeleton key={n} className="h-[62px] rounded-none" />
            ))}
          </div>
        ) : rows.length ? (
          <ul className="divide-y">
            {rows.map((r) => (
              <ReleaseItem
                key={`${r.project.id}-${r.version}`}
                release={r}
                period={filters.period}
              />
            ))}
          </ul>
        ) : (
          !releases.error && (
            <EmptyState filtered={filtered} hasProjects={!!projects.data?.length} />
          )
        )}
      </div>
    </div>
  )
}

function ReleaseItem({ release: r, period }: { release: ReleaseHealth; period: HealthPeriod }) {
  const org = useOrganization()
  const { counts, unit } = health(r)
  return (
    <li className="relative flex items-center gap-4 px-4 py-3 hover:bg-muted/40">
      <div className="grid min-w-0 flex-1 gap-1">
        <Link
          to="/o/$orgSlug/releases/$projectSlug/$version"
          params={{ orgSlug: org.slug, projectSlug: r.project.slug, version: r.version }}
          search={period === defaultHealthPeriod ? {} : { period }}
          className="truncate font-mono text-sm font-medium after:absolute after:inset-0"
        >
          {r.version}
        </Link>
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <PlatformIcon platform={r.project.platform} className="size-4 rounded-sm p-0.5" />
            {r.project.slug}
          </span>
          <span title={formatDateTime(r.first_seen_at)}>first seen {timeAgo(r.first_seen_at)}</span>
        </div>
      </div>
      <span className={cn(columns.adoption, 'flex items-center gap-2')}>
        <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
          <span
            className="block h-full rounded-full bg-series-1"
            style={{ width: `${(r.adoption ?? 0) * 100}%` }}
          />
        </span>
        <span className="w-10 shrink-0 text-right text-sm text-muted-foreground tabular-nums">
          {r.adoption === null ? '—' : `${Math.round(r.adoption * 100)}%`}
        </span>
      </span>
      <span className={cn(columns.crashFree, 'grid justify-items-end')}>
        <CrashFree rate={counts.crash_free} />
        <span className="text-xs text-muted-foreground tabular-nums">
          {counts.total
            ? `${counts.total.toLocaleString()} ${unit[counts.total === 1 ? 0 : 1]}`
            : ''}
        </span>
      </span>
      <span className={cn(columns.users, 'justify-items-end')}>
        {r.users.total ? (
          <>
            <CrashFree rate={r.users.crash_free} />
            <span className="text-xs text-muted-foreground tabular-nums">
              {r.users.total.toLocaleString()} {r.users.total === 1 ? 'user' : 'users'}
            </span>
          </>
        ) : (
          <span className="text-sm text-muted-foreground">—</span>
        )}
      </span>
      <span
        className={cn(
          columns.issues,
          'text-sm tabular-nums',
          r.new_issues ? 'text-foreground' : 'text-muted-foreground',
        )}
      >
        {r.new_issues}
      </span>
    </li>
  )
}

function EmptyState({ filtered, hasProjects }: { filtered: boolean; hasProjects: boolean }) {
  const org = useOrganization()
  return (
    <div className="flex flex-col items-center gap-3 px-6 py-16 text-center">
      <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <Rocket className="size-5" />
      </span>
      <div className="grid gap-1">
        <h2 className="font-semibold">{filtered ? 'No releases' : 'No releases yet'}</h2>
        <p className="max-w-md text-sm text-muted-foreground">
          {!hasProjects ? (
            'Create a project first; releases appear once it sends events.'
          ) : filtered ? (
            'Nothing matches these filters.'
          ) : (
            <>
              Set <code className="font-mono text-xs">release</code> in the SDK, such as your app's
              version or commit. Each release then shows how many sessions and requests ended
              without a crash, and the issues it brought.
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
