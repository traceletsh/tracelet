import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ChevronDown, EyeOff, RotateCcw, UserRound } from 'lucide-react'
import { type ReactNode, useId, useState } from 'react'
import { toast } from 'sonner'
import { Field, FormError, formValues } from '@/components/form'
import { PriorityIcon } from '@/components/issues/issue-bits'
import { NameAvatar } from '@/components/name-avatar'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useMe } from '@/lib/auth'
import {
  type Issue,
  type IssueChange,
  type IssuePriority,
  priorities,
  releasesQuery,
  snoozeFrom,
  snoozes,
  updateIssue,
  updateIssues,
} from '@/lib/issues'
import { membersQuery } from '@/lib/organizations'

// useIssueChange changes the status or priority of one or more issues and refreshes every
// issue list and page, since a change moves issues between tabs and filters.
export function useIssueChange(
  orgSlug: string,
  ids: number[],
  { onDone, inForm = false }: { onDone?: () => void; inForm?: boolean } = {},
) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (change: IssueChange) => {
      if (ids.length === 1) await updateIssue(orgSlug, ids[0], change)
      else await updateIssues(orgSlug, ids, change)
    },
    onSuccess: async (_, change) => {
      await queryClient.invalidateQueries({ queryKey: ['organizations', orgSlug, 'issues'] })
      const n = ids.length === 1 ? 'Issue' : `${ids.length} issues`
      if (change.status) {
        const done = { unresolved: 'reopened', resolved: 'resolved', ignored: 'ignored' }[
          change.status
        ]
        const release = change.resolved_in_release
          ? ` in ${change.resolved_in_release}`
          : change.resolved_in_next_release
            ? ' in the next release'
            : ''
        const snooze = change.snooze ? ' for now' : ''
        toast.success(`${n} ${done}${release}${snooze}.`)
      } else if (change.priority) {
        toast.success(`${n} set to ${change.priority} priority.`)
      } else if (change.assignee !== undefined) {
        toast.success(change.assignee === null ? `${n} unassigned.` : `${n} assigned.`)
      }
      onDone?.()
    },
    // A form shows its own errors next to its fields.
    onError: (err) => {
      if (!inForm) toast.error(err.message)
    },
  })
}

// IssueActions are the buttons on an issue's page: resolve or ignore it, or reopen it.
export function IssueActions({ orgSlug, issue }: { orgSlug: string; issue: Issue }) {
  const change = useIssueChange(orgSlug, [issue.id])
  const [releaseOpen, setReleaseOpen] = useState(false)

  if (issue.status !== 'unresolved') {
    return (
      <Button
        variant="outline"
        size="sm"
        loading={change.isPending}
        onClick={() => change.mutate({ status: 'unresolved' })}
      >
        <RotateCcw /> Reopen
      </Button>
    )
  }
  return (
    <div className="flex items-center gap-2">
      <ResolveButton
        pending={change.isPending}
        onResolve={() => change.mutate({ status: 'resolved' })}
        onResolveInNextRelease={() =>
          change.mutate({ status: 'resolved', resolved_in_next_release: true })
        }
        onResolveInRelease={() => setReleaseOpen(true)}
      />
      <IgnoreButton pending={change.isPending} onIgnore={(c) => change.mutate(c)} />
      <ResolveInReleaseDialog
        open={releaseOpen}
        onOpenChange={setReleaseOpen}
        orgSlug={orgSlug}
        projectSlug={issue.project.slug}
        suggested={issue.last_release}
        ids={[issue.id]}
      />
    </div>
  )
}

// PriorityMenu picks one priority, for an issue's page or for issues selected in a list.
export function PriorityMenu({
  value,
  pending,
  onChange,
  children,
}: {
  value?: IssuePriority
  pending: boolean
  onChange: (priority: IssuePriority) => void
  children: ReactNode
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild disabled={pending}>
        {children}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-36">
        <DropdownMenuRadioGroup
          value={value ?? ''}
          onValueChange={(v) => v !== value && onChange(v as IssuePriority)}
        >
          {priorities.map((p) => (
            <DropdownMenuRadioItem key={p.value} value={p.value}>
              <PriorityIcon priority={p.value} />
              {p.label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// IssuePriorityMenu shows an issue's priority on its page and changes it.
export function IssuePriorityMenu({ orgSlug, issue }: { orgSlug: string; issue: Issue }) {
  const change = useIssueChange(orgSlug, [issue.id])
  return (
    <PriorityMenu
      value={issue.priority}
      pending={change.isPending}
      onChange={(priority) => change.mutate({ priority })}
    >
      <Button
        variant="outline"
        size="sm"
        aria-label="Change priority"
        className="h-[22px] gap-1.5 rounded-md px-2 text-xs font-medium capitalize"
      >
        <PriorityIcon priority={issue.priority} />
        {issue.priority} priority
        <ChevronDown className="size-3 opacity-50" />
      </Button>
    </PriorityMenu>
  )
}

// IgnoreButton ignores issues for good, or, from its menu, until a time or more events or
// users bring them back.
export function IgnoreButton({
  pending,
  onIgnore,
}: {
  pending: boolean
  onIgnore: (change: IssueChange) => void
}) {
  return (
    <div className="flex">
      <Button
        variant="outline"
        size="sm"
        disabled={pending}
        onClick={() => onIgnore({ status: 'ignored' })}
        className="rounded-r-none"
      >
        <EyeOff /> Ignore
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="outline"
            size="sm"
            disabled={pending}
            aria-label="Ignore for a while"
            className="rounded-l-none border-l-0 px-2"
          >
            <ChevronDown />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56">
          <DropdownMenuItem
            onSelect={() => onIgnore({ status: 'ignored' })}
            className="flex-col items-start gap-0.5"
          >
            <span>Ignore</span>
            <span className="text-xs text-muted-foreground">Until someone reopens it.</span>
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          {snoozes.map((s) => (
            <DropdownMenuItem
              key={s.label}
              onSelect={() => onIgnore({ status: 'ignored', snooze: snoozeFrom(s) })}
            >
              {s.label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

// AssigneeMenu picks the member who owns issues, or nobody; the current user comes first. Its
// value is the current assignee, null for nobody, or undefined for issues that differ.
export function AssigneeMenu({
  orgSlug,
  value,
  pending,
  onChange,
  children,
}: {
  orgSlug: string
  value?: number | null
  pending: boolean
  onChange: (assignee: number | null) => void
  children: ReactNode
}) {
  const me = useMe()
  const [open, setOpen] = useState(false)
  const members = useQuery({ ...membersQuery(orgSlug), enabled: open })
  const ordered = [...(members.data ?? [])].sort(
    (a, b) => Number(b.user_id === me.user.id) - Number(a.user_id === me.user.id),
  )
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild disabled={pending}>
        {children}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-56">
        <DropdownMenuRadioGroup
          value={value === undefined ? undefined : String(value ?? '')}
          onValueChange={(v) => {
            const next = v ? Number(v) : null
            if (next !== value) onChange(next)
          }}
        >
          <DropdownMenuRadioItem value="">
            <UserRound className="text-muted-foreground" />
            Unassigned
          </DropdownMenuRadioItem>
          {members.isPending && (
            <p className="px-2 py-1.5 text-sm text-muted-foreground">Loading members…</p>
          )}
          {ordered.map((m) => (
            <DropdownMenuRadioItem key={m.user_id} value={String(m.user_id)}>
              <NameAvatar name={m.name} className="size-5" fallbackClassName="text-[10px]" />
              <span className="min-w-0 truncate">
                {m.name}
                {m.user_id === me.user.id && <span className="text-muted-foreground"> (you)</span>}
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// IssueAssigneeMenu shows who owns an issue on its page and changes it.
export function IssueAssigneeMenu({ orgSlug, issue }: { orgSlug: string; issue: Issue }) {
  const change = useIssueChange(orgSlug, [issue.id])
  const assignee = issue.assignee
  return (
    <AssigneeMenu
      orgSlug={orgSlug}
      value={assignee?.id ?? null}
      pending={change.isPending}
      onChange={(id) => change.mutate({ assignee: id })}
    >
      <Button
        variant="outline"
        size="sm"
        aria-label="Change assignee"
        title={assignee?.email}
        className="h-[22px] gap-1.5 rounded-md px-2 text-xs font-medium"
      >
        {assignee ? (
          <NameAvatar name={assignee.name} className="size-4" fallbackClassName="text-[8px]" />
        ) : (
          <UserRound className="size-3 text-muted-foreground" />
        )}
        {assignee ? assignee.name : 'Unassigned'}
        <ChevronDown className="size-3 opacity-50" />
      </Button>
    </AssigneeMenu>
  )
}

export function ResolveButton({
  pending,
  onResolve,
  onResolveInNextRelease,
  onResolveInRelease,
}: {
  pending: boolean
  onResolve: () => void
  onResolveInNextRelease?: () => void
  onResolveInRelease?: () => void
}) {
  const more = onResolveInNextRelease || onResolveInRelease
  return (
    <div className="flex">
      <Button
        size="sm"
        loading={pending}
        onClick={onResolve}
        className={more ? 'rounded-r-none' : undefined}
      >
        <Check /> Resolve
      </Button>
      {more && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              size="sm"
              disabled={pending}
              aria-label="More ways to resolve"
              className="rounded-l-none border-l border-primary-foreground/20 px-2"
            >
              <ChevronDown />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-64">
            <DropdownMenuItem onSelect={onResolve} className="flex-col items-start gap-0.5">
              <span>Resolve</span>
              <span className="text-xs text-muted-foreground">
                Any new event reopens the issue.
              </span>
            </DropdownMenuItem>
            {onResolveInNextRelease && (
              <DropdownMenuItem
                onSelect={onResolveInNextRelease}
                className="flex-col items-start gap-0.5"
              >
                <span>Resolve in the next release</span>
                <span className="text-xs text-muted-foreground">
                  Only releases that come out after now reopen it.
                </span>
              </DropdownMenuItem>
            )}
            {onResolveInRelease && (
              <DropdownMenuItem
                onSelect={onResolveInRelease}
                className="flex-col items-start gap-0.5"
              >
                <span>Resolve in a release…</span>
                <span className="text-xs text-muted-foreground">
                  Events from older releases don't reopen it.
                </span>
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  )
}

// ResolveInReleaseDialog asks for the release that fixes the issues. Releases the project has
// sent are suggested, but the fix may ship in one not seen yet.
export function ResolveInReleaseDialog({
  open,
  onOpenChange,
  orgSlug,
  projectSlug,
  suggested,
  ids,
  onDone,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  orgSlug: string
  projectSlug: string
  suggested: string | null
  ids: number[]
  onDone?: () => void
}) {
  const listId = useId()
  const releases = useQuery({ ...releasesQuery(orgSlug, projectSlug), enabled: open })
  const change = useIssueChange(orgSlug, ids, {
    inForm: true,
    onDone: () => {
      onOpenChange(false)
      onDone?.()
    },
  })

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next)
        if (!next) change.reset()
      }}
    >
      <DialogContent>
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            const { resolved_in_release } = formValues(e.currentTarget)
            change.mutate({ status: 'resolved', resolved_in_release })
          }}
        >
          <DialogHeader>
            <DialogTitle>Resolve in a release</DialogTitle>
            <DialogDescription>
              Name the release with the fix. Events from releases before it are expected and don't
              reopen the issue; events from it or a newer one do.
            </DialogDescription>
          </DialogHeader>
          <FormError error={change.error} />
          <Field
            name="resolved_in_release"
            label="Release"
            placeholder="1.4.2"
            defaultValue={suggested ?? ''}
            list={listId}
            autoComplete="off"
            required
            maxLength={200}
            error={change.error}
            hint={suggested ? `The latest event came from ${suggested}.` : undefined}
          />
          <datalist id={listId}>
            {releases.data?.map((r) => (
              <option key={r.version} value={r.version} />
            ))}
          </datalist>
          <DialogFooter>
            <Button type="submit" loading={change.isPending}>
              Resolve
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
