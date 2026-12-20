import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ChevronDown, EyeOff, RotateCcw } from 'lucide-react'
import { type ReactNode, useId, useState } from 'react'
import { toast } from 'sonner'
import { Field, FormError, formValues } from '@/components/form'
import { PriorityIcon } from '@/components/issues/issue-bits'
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
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  type Issue,
  type IssueChange,
  type IssuePriority,
  priorities,
  releasesQuery,
  updateIssue,
  updateIssues,
} from '@/lib/issues'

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
        const release = change.resolved_in_release ? ` in ${change.resolved_in_release}` : ''
        toast.success(`${n} ${done}${release}.`)
      } else if (change.priority) {
        toast.success(`${n} set to ${change.priority} priority.`)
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
        onResolveInRelease={() => setReleaseOpen(true)}
      />
      <Button
        variant="outline"
        size="sm"
        disabled={change.isPending}
        onClick={() => change.mutate({ status: 'ignored' })}
      >
        <EyeOff /> Ignore
      </Button>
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

export function ResolveButton({
  pending,
  onResolve,
  onResolveInRelease,
}: {
  pending: boolean
  onResolve: () => void
  onResolveInRelease?: () => void
}) {
  return (
    <div className="flex">
      <Button
        size="sm"
        loading={pending}
        onClick={onResolve}
        className={onResolveInRelease ? 'rounded-r-none' : undefined}
      >
        <Check /> Resolve
      </Button>
      {onResolveInRelease && (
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
            <DropdownMenuItem
              onSelect={onResolveInRelease}
              className="flex-col items-start gap-0.5"
            >
              <span>Resolve in a release…</span>
              <span className="text-xs text-muted-foreground">
                Events from older releases don't reopen it.
              </span>
            </DropdownMenuItem>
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
