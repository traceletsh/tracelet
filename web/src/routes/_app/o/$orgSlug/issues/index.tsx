import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { ChevronDown, CircleCheck, EyeOff, RotateCcw, Search, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { FormError } from '@/components/form'
import {
  PriorityMenu,
  ResolveButton,
  ResolveInReleaseDialog,
  useIssueChange,
} from '@/components/issues/issue-actions'
import {
  LevelMark,
  PriorityIcon,
  PriorityLabel,
  Sparkline,
  StatusBadge,
} from '@/components/issues/issue-bits'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { TabNav } from '@/components/tab-nav'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import {
  formatCount,
  type Issue,
  type IssueFilters,
  type IssuePriority,
  issuesQuery,
  parseIssueFilters,
  priorities,
  prioritiesLabel,
  prioritiesParam,
  sorts,
  splitTitle,
  statusFilters,
  togglePriority,
} from '@/lib/issues'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

type IssueSearch = Partial<Omit<IssueFilters, 'priorities'>> & { priority?: string }

export const Route = createFileRoute('/_app/o/$orgSlug/issues/')({
  validateSearch: (search): IssueSearch => {
    const f = parseIssueFilters(search)
    // Defaults stay out of the URL.
    return {
      status: f.status === 'unresolved' ? undefined : f.status,
      priority: prioritiesParam(f.priorities),
      sort: f.sort === 'last_seen' ? undefined : f.sort,
      project: f.project,
      query: f.query,
    }
  },
  loaderDeps: ({ search }) => parseIssueFilters(search),
  loader: ({ context, params, deps }) =>
    Promise.all([
      context.queryClient.prefetchInfiniteQuery(issuesQuery(params.orgSlug, deps)),
      preload(context.queryClient, projectsQuery(params.orgSlug)),
    ]),
  component: Issues,
})

// New events change counts and order; the list refreshes on its own while open.
const refreshMs = 30_000

function Issues() {
  const org = useOrganization()
  const filters = parseIssueFilters(Route.useSearch())
  const navigate = useNavigate({ from: Route.fullPath })
  // While other filters load, the current rows stay, dimmed, rather than flashing placeholders.
  const issues = useInfiniteQuery({
    ...issuesQuery(org.slug, filters),
    refetchInterval: refreshMs,
    placeholderData: keepPreviousData,
  })
  const projects = useQuery(projectsQuery(org.slug))
  const [selected, setSelected] = useState<Set<number>>(new Set())

  const setFilters = (next: IssueSearch) => {
    setSelected(new Set())
    void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
  }

  const rows = issues.data?.pages.flatMap((p) => p.issues) ?? []
  const visibleIds = rows.map((i) => i.id)
  const chosen = visibleIds.filter((id) => selected.has(id))
  const counts = issues.data?.pages[0]?.counts
  const tabCount = (status: IssueFilters['status']) =>
    counts &&
    (status === 'all' ? counts.unresolved + counts.resolved + counts.ignored : counts[status])

  return (
    <div className="mx-auto grid max-w-6xl gap-6">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">Issues</h1>
        <p className="text-muted-foreground">Errors and messages, grouped by their cause.</p>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <TabNav>
          {statusFilters.map((s) => (
            <button
              key={s.value}
              type="button"
              aria-pressed={filters.status === s.value}
              onClick={() => setFilters({ status: s.value === 'unresolved' ? undefined : s.value })}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
                filters.status === s.value && 'bg-background text-foreground shadow-sm',
              )}
            >
              {s.label}
              {tabCount(s.value) !== undefined && (
                <span className="text-xs font-normal text-muted-foreground tabular-nums">
                  {formatCount(tabCount(s.value) ?? 0)}
                </span>
              )}
            </button>
          ))}
        </TabNav>
        <SearchBox
          value={filters.query ?? ''}
          onChange={(query) => setFilters({ query: query || undefined })}
        />
        <Select
          value={filters.project ?? 'all'}
          onValueChange={(v) => setFilters({ project: v === 'all' ? undefined : v })}
        >
          <SelectTrigger size="sm" className="w-44" aria-label="Project">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All projects</SelectItem>
            {projects.data?.map((p) => (
              <SelectItem key={p.id} value={p.slug}>
                {p.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <PriorityPicker
          picked={filters.priorities}
          onChange={(picked) => setFilters({ priority: prioritiesParam(picked) })}
        />
        <Select
          value={filters.sort}
          onValueChange={(v) =>
            setFilters({ sort: v === 'last_seen' ? undefined : (v as IssueFilters['sort']) })
          }
        >
          <SelectTrigger size="sm" className="w-36" aria-label="Sort by">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {sorts.map((s) => (
              <SelectItem key={s.value} value={s.value}>
                {s.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <FormError error={issues.error} />

      <div
        className={cn(
          'overflow-hidden rounded-xl border transition-opacity',
          issues.isPlaceholderData && 'opacity-60',
        )}
        aria-busy={issues.isFetching}
      >
        <div className="flex h-11 items-center gap-3 border-b bg-muted/40 px-4 text-xs font-medium text-muted-foreground">
          <Checkbox
            aria-label="Select all issues on the page"
            disabled={!rows.length}
            checked={
              chosen.length > 0 && chosen.length === rows.length
                ? true
                : chosen.length > 0
                  ? 'indeterminate'
                  : false
            }
            onCheckedChange={(v) => setSelected(new Set(v === true ? visibleIds : []))}
          />
          {chosen.length > 0 ? (
            <BulkActions
              orgSlug={org.slug}
              issues={rows.filter((i) => selected.has(i.id))}
              status={filters.status}
              onDone={() => setSelected(new Set())}
            />
          ) : (
            <>
              <span className="flex-1">Issue</span>
              <span className="hidden w-20 sm:block">Priority</span>
              <span className="hidden w-24 text-center md:block">Last 24 hours</span>
              <span className="w-16 text-right">Events</span>
              <span className="w-16 text-right">Users</span>
              <span className="hidden w-24 text-right sm:block">Last seen</span>
            </>
          )}
        </div>
        {issues.isPending ? (
          <div className="grid gap-px">
            {[0, 1, 2].map((n) => (
              <Skeleton key={n} className="h-[72px] rounded-none" />
            ))}
          </div>
        ) : rows.length ? (
          <ul className="divide-y">
            {rows.map((issue) => (
              <IssueRow
                key={issue.id}
                orgSlug={org.slug}
                issue={issue}
                showStatus={filters.status === 'all'}
                selecting={chosen.length > 0}
                selected={selected.has(issue.id)}
                onSelect={(on) =>
                  setSelected((prev) => {
                    const next = new Set(prev)
                    if (on) next.add(issue.id)
                    else next.delete(issue.id)
                    return next
                  })
                }
              />
            ))}
          </ul>
        ) : (
          !issues.error && (
            <EmptyState
              filters={filters}
              hasProjects={!!projects.data?.length}
              onShowAll={() => setFilters({ priority: prioritiesParam([]) })}
            />
          )
        )}
      </div>

      {issues.hasNextPage && (
        <div className="flex justify-center">
          <Button
            variant="outline"
            loading={issues.isFetchingNextPage}
            onClick={() => issues.fetchNextPage()}
          >
            Load more
          </Button>
        </div>
      )}
    </div>
  )
}

// SearchBox applies its text a moment after typing stops, so each key press does not reload
// the list. Pressing / anywhere on the page jumps into it.
function SearchBox({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const [text, setText] = useState(value)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => setText(value), [value])
  useEffect(() => {
    if (text.trim() === value) return
    const timer = setTimeout(() => onChange(text.trim()), 300)
    return () => clearTimeout(timer)
  }, [text, value, onChange])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement
      const typing =
        target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
      if (e.key === '/' && !typing && !e.metaKey && !e.ctrlKey && !e.altKey) {
        e.preventDefault()
        input.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  const clear = () => {
    setText('')
    onChange('')
    input.current?.focus()
  }
  return (
    <div className="relative min-w-48 flex-1">
      <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input
        ref={input}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && text) {
            e.preventDefault()
            clear()
          }
        }}
        placeholder="Search titles and culprits"
        aria-label="Search issues"
        className="h-8 pr-8 pl-8"
      />
      {text ? (
        <button
          type="button"
          onClick={clear}
          aria-label="Clear search"
          className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <X className="size-3.5" />
        </button>
      ) : (
        <kbd className="pointer-events-none absolute top-1/2 right-2 hidden -translate-y-1/2 rounded border bg-muted px-1.5 font-mono text-[11px] text-muted-foreground sm:block">
          /
        </kbd>
      )}
    </div>
  )
}

function IssueRow({
  orgSlug,
  issue,
  showStatus,
  selecting,
  selected,
  onSelect,
}: {
  orgSlug: string
  issue: Issue
  showStatus: boolean
  selecting: boolean
  selected: boolean
  onSelect: (selected: boolean) => void
}) {
  const { type, message } = splitTitle(issue)
  return (
    <li
      className={cn(
        'group relative flex items-center gap-3 py-3 pr-4 pl-4 hover:bg-muted/40',
        selected && 'bg-muted/50',
      )}
    >
      <LevelMark level={issue.level} className="absolute inset-y-0 left-0 w-[3px] rounded-none" />
      {/* Checkboxes stay out of the way until a row is hovered or something is selected;
          screens without hover always show them. */}
      <Checkbox
        checked={selected}
        onCheckedChange={(v) => onSelect(v === true)}
        aria-label={`Select ${issue.short_id}`}
        className={cn(
          'relative z-10 transition-opacity',
          !selecting &&
            'opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100',
        )}
      />
      <div className="grid min-w-0 flex-1 gap-1">
        <Link
          to="/o/$orgSlug/issues/$issueId"
          params={{ orgSlug, issueId: String(issue.id) }}
          className="min-w-0 truncate after:absolute after:inset-0"
        >
          {type && <span className="font-semibold">{type}</span>}
          {type && message && <span className="text-muted-foreground">: </span>}
          <span className={cn(!type && 'font-medium')}>{message}</span>
        </Link>
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5 font-mono">
            <PlatformIcon platform={issue.project.platform} className="size-4 rounded-sm p-0.5" />
            {issue.short_id}
          </span>
          {issue.culprit && <span className="max-w-96 truncate font-mono">{issue.culprit}</span>}
          <span title={new Date(issue.first_seen_at).toLocaleString()}>
            first seen {timeAgo(issue.first_seen_at)}
          </span>
          {issue.regressed_at && issue.status === 'unresolved' && (
            <span className="font-medium text-amber-600 dark:text-amber-400">Regressed</span>
          )}
          {showStatus && issue.status !== 'unresolved' && <StatusBadge status={issue.status} />}
        </div>
      </div>
      <span className="hidden w-20 text-xs text-muted-foreground sm:block">
        <PriorityLabel priority={issue.priority} />
      </span>
      <Sparkline
        values={issue.stats_24h}
        label={`${issue.stats_24h.reduce((a, b) => a + b, 0)} events in the last 24 hours`}
        describe={(i, v) => `${v} ${23 - i === 0 ? 'this hour' : `${23 - i}h ago`}`}
        className="hidden w-24 md:block"
      />
      <span className="w-16 text-right text-sm tabular-nums">{formatCount(issue.events)}</span>
      <span className="w-16 text-right text-sm text-muted-foreground tabular-nums">
        {formatCount(issue.users)}
      </span>
      <span
        className="hidden w-24 text-right text-xs text-muted-foreground sm:block"
        title={new Date(issue.last_seen_at).toLocaleString()}
      >
        {timeAgo(issue.last_seen_at)}
      </span>
    </li>
  )
}

function BulkActions({
  orgSlug,
  issues,
  status,
  onDone,
}: {
  orgSlug: string
  issues: Issue[]
  status: IssueFilters['status']
  onDone: () => void
}) {
  const ids = issues.map((i) => i.id)
  const change = useIssueChange(orgSlug, ids, { onDone })
  const [releaseOpen, setReleaseOpen] = useState(false)
  // Resolving in a release names one project's release, so it needs one project.
  const projects = new Set(issues.map((i) => i.project.slug))
  const project = projects.size === 1 ? issues[0].project.slug : null
  return (
    <div className="flex flex-1 items-center gap-2">
      <span className="mr-1 text-foreground">{ids.length} selected</span>
      {status !== 'resolved' && (
        <ResolveButton
          pending={change.isPending}
          onResolve={() => change.mutate({ status: 'resolved' })}
          onResolveInRelease={project ? () => setReleaseOpen(true) : undefined}
        />
      )}
      {status !== 'ignored' && (
        <Button
          variant="outline"
          size="sm"
          disabled={change.isPending}
          onClick={() => change.mutate({ status: 'ignored' })}
        >
          <EyeOff /> Ignore
        </Button>
      )}
      {status !== 'unresolved' && (
        <Button
          variant="outline"
          size="sm"
          disabled={change.isPending}
          onClick={() => change.mutate({ status: 'unresolved' })}
        >
          <RotateCcw /> Reopen
        </Button>
      )}
      <PriorityMenu pending={change.isPending} onChange={(priority) => change.mutate({ priority })}>
        <Button variant="outline" size="sm">
          Priority <ChevronDown className="opacity-50" />
        </Button>
      </PriorityMenu>
      {project && (
        <ResolveInReleaseDialog
          open={releaseOpen}
          onOpenChange={setReleaseOpen}
          orgSlug={orgSlug}
          projectSlug={project}
          suggested={issues[0].last_release}
          ids={ids}
          onDone={onDone}
        />
      )}
    </div>
  )
}

function PriorityPicker({
  picked,
  onChange,
}: {
  picked: IssuePriority[]
  onChange: (picked: IssuePriority[]) => void
}) {
  return (
    <div className="relative">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="outline"
            size="sm"
            aria-label="Priority"
            className={cn(
              'w-44 justify-start pr-8 font-normal',
              !picked.length && 'text-muted-foreground',
            )}
          >
            {picked.length > 0 && (
              <span className="flex shrink-0 gap-0.5">
                {picked.map((p) => (
                  <PriorityIcon key={p} priority={p} />
                ))}
              </span>
            )}
            <span className="truncate">{prioritiesLabel(picked)}</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-44">
          {priorities.map((p) => (
            <DropdownMenuCheckboxItem
              key={p.value}
              checked={picked.includes(p.value)}
              onSelect={(e) => e.preventDefault()}
              onCheckedChange={() => onChange(togglePriority(picked, p.value))}
            >
              <PriorityIcon priority={p.value} />
              {p.label}
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {picked.length > 0 ? (
        <button
          type="button"
          onClick={() => onChange([])}
          aria-label="Clear priority filter"
          className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <X className="size-3.5" />
        </button>
      ) : (
        <ChevronDown className="pointer-events-none absolute top-1/2 right-2.5 size-4 -translate-y-1/2 text-muted-foreground opacity-50" />
      )}
    </div>
  )
}

function EmptyState({
  filters,
  hasProjects,
  onShowAll,
}: {
  filters: IssueFilters
  hasProjects: boolean
  onShowAll: () => void
}) {
  const org = useOrganization()
  const filtered = !!filters.query || !!filters.project
  const somePriorities = filters.priorities.length > 0
  let title = 'No issues'
  let text = 'Nothing matches these filters.'
  if (!hasProjects) {
    title = 'No projects yet'
    text = 'Issues appear here once a project receives its first error.'
  } else if (!filtered && filters.status === 'unresolved') {
    title = 'Nothing to fix right now'
    text = somePriorities
      ? 'No unresolved issues at the chosen priorities. New ones will show up here.'
      : 'Every issue is resolved or ignored. New errors will show up here.'
  } else if (!filtered) {
    text = `There are no ${filters.status === 'all' ? '' : `${filters.status} `}issues.`
  }
  return (
    <div className="flex flex-col items-center gap-3 px-6 py-16 text-center">
      <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <CircleCheck className="size-5" />
      </span>
      <div className="grid gap-1">
        <h2 className="font-semibold">{title}</h2>
        <p className="max-w-sm text-sm text-muted-foreground">{text}</p>
      </div>
      {!hasProjects && (
        <Button asChild size="sm" variant="outline">
          <Link to="/o/$orgSlug/projects" params={{ orgSlug: org.slug }}>
            Go to projects
          </Link>
        </Button>
      )}
      {hasProjects && somePriorities && (
        <Button size="sm" variant="ghost" onClick={onShowAll}>
          Show all priorities
        </Button>
      )}
    </div>
  )
}
