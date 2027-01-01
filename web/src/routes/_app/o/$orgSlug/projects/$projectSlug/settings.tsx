import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { MoreHorizontal, Plus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyField } from '@/components/copy-field'
import { Field, FormError, formValues } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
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
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { canManage } from '@/lib/auth'
import {
  createProjectKey,
  deleteProject,
  deleteProjectKey,
  describeRateLimit,
  type Platform,
  type Project,
  type ProjectKey,
  platforms,
  projectKeysQuery,
  projectQuery,
  projectsQuery,
  type RateLimit,
  type RateLimitField,
  rateLimitKinds,
  rateLimitWindows,
  updateProject,
  updateProjectKey,
} from '@/lib/projects'
import { useProject } from '../$projectSlug'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug/settings')({
  staticData: {
    crumbs: () => [{ label: 'Settings' }],
  },
  component: ProjectSettings,
})

function ProjectSettings() {
  const org = useOrganization()
  const project = useProject()
  const manager = canManage(org.role)
  return (
    <div className="grid w-full max-w-4xl gap-6">
      <GeneralCard orgSlug={org.slug} project={project} editable={manager} />
      <ScrubbingCard orgSlug={org.slug} project={project} editable={manager} />
      <KeysCard orgSlug={org.slug} project={project} editable={manager} />
      {manager && <DeleteCard orgSlug={org.slug} project={project} />}
    </div>
  )
}

function GeneralCard({
  orgSlug,
  project,
  editable,
}: {
  orgSlug: string
  project: Project
  editable: boolean
}) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [platform, setPlatform] = useState<Platform>(project.platform)
  const [dirty, setDirty] = useState(false)
  const update = useMutation({
    mutationFn: (body: Record<string, string>) => updateProject(orgSlug, project.slug, body),
    onSuccess: async (p) => {
      setDirty(false)
      queryClient.setQueryData(projectQuery(orgSlug, p.slug).queryKey, p)
      toast.success('Project saved.')
      if (p.slug !== project.slug) {
        await navigate({
          to: '/o/$orgSlug/projects/$projectSlug/settings',
          params: { orgSlug, projectSlug: p.slug },
          replace: true,
        })
        queryClient.removeQueries({ queryKey: projectQuery(orgSlug, project.slug).queryKey })
      }
      await queryClient.invalidateQueries({
        queryKey: projectsQuery(orgSlug).queryKey,
        exact: true,
      })
    },
  })
  const onChange = () => {
    setDirty(true)
    update.reset()
  }

  return (
    <Card className="overflow-hidden pb-0">
      <form
        className="contents"
        onSubmit={(e) => {
          e.preventDefault()
          update.mutate({ ...formValues(e.currentTarget), platform })
        }}
      >
        <CardHeader>
          <CardTitle>General</CardTitle>
          <CardDescription>
            None of these change the project's DSNs, so apps keep sending events.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid max-w-md gap-4">
          <FormError error={update.error} />
          <Field
            key={`name-${project.name}`}
            name="name"
            label="Name"
            defaultValue={project.name}
            required
            maxLength={32}
            disabled={!editable}
            error={update.error}
            onChange={onChange}
          />
          <Field
            key={`slug-${project.slug}`}
            name="slug"
            label="URL name"
            defaultValue={project.slug}
            hint="Used in this project's links. Changing it breaks links people saved."
            required
            maxLength={32}
            disabled={!editable}
            error={update.error}
            onChange={onChange}
            className="font-mono"
          />
          <div className="grid gap-2">
            <Label htmlFor="project-platform">Platform</Label>
            <Select
              value={platform}
              disabled={!editable}
              onValueChange={(v) => {
                setPlatform(v as Platform)
                setDirty(true)
              }}
            >
              <SelectTrigger id="project-platform" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {platforms.map((p) => (
                  <SelectItem key={p.value} value={p.value}>
                    <PlatformIcon
                      platform={p.value}
                      className="size-5 rounded-sm border-0 bg-transparent p-0 dark:bg-transparent"
                    />
                    {p.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </CardContent>
        <CardFooter className="justify-end border-t bg-muted/40 py-4 [.border-t]:pt-4">
          {editable ? (
            <Button type="submit" size="sm" disabled={!dirty} loading={update.isPending}>
              Save
            </Button>
          ) : (
            <p className="mr-auto text-sm text-muted-foreground">
              Only owners and admins can change projects.
            </p>
          )}
        </CardFooter>
      </form>
    </Card>
  )
}

function ScrubbingCard({
  orgSlug,
  project,
  editable,
}: {
  orgSlug: string
  project: Project
  editable: boolean
}) {
  const queryClient = useQueryClient()
  const update = useMutation({
    mutationFn: (on: boolean) => updateProject(orgSlug, project.slug, { scrub_data: on }),
    onSuccess: (p) => {
      queryClient.setQueryData(projectQuery(orgSlug, p.slug).queryKey, p)
      toast.success(p.scrub_data ? 'Secrets are scrubbed now.' : 'Secrets are kept now.')
    },
    onError: (err) => toast.error(err.message),
  })
  return (
    <Card>
      <CardHeader>
        <CardTitle>Data scrubbing</CardTitle>
      </CardHeader>
      <CardContent>
        <div className="flex items-start gap-3 rounded-md border px-3 py-3 has-disabled:bg-muted/40">
          <Checkbox
            id="scrub-data"
            className="mt-0.5"
            checked={project.scrub_data}
            disabled={!editable || update.isPending}
            onCheckedChange={(v) => update.mutate(v === true)}
          />
          <Label htmlFor="scrub-data" className="grid min-w-0 gap-1 leading-normal font-normal">
            <span className="font-medium">Scrub secrets before storing</span>
            <span className="text-muted-foreground">
              Replaces passwords, tokens, cookies, authorization headers and card numbers with
              [Filtered] in errors, spans and logs. Data already stored is not changed.
            </span>
          </Label>
        </div>
      </CardContent>
    </Card>
  )
}

function KeysCard({
  orgSlug,
  project,
  editable,
}: {
  orgSlug: string
  project: Project
  editable: boolean
}) {
  const queryClient = useQueryClient()
  const keysQuery = projectKeysQuery(orgSlug, project.slug)
  const keys = useQuery(keysQuery)
  const [labelling, setLabelling] = useState<ProjectKey | 'new' | null>(null)
  const [limiting, setLimiting] = useState<ProjectKey | null>(null)
  const [deleting, setDeleting] = useState<ProjectKey | null>(null)
  // Setup snippets have the active key filled in.
  const refresh = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: keysQuery.queryKey }),
      queryClient.invalidateQueries({
        predicate: ({ queryKey }) =>
          queryKey[0] === 'organizations' && queryKey[1] === orgSlug && queryKey.includes('setup'),
      }),
    ])

  const toggle = useMutation({
    mutationFn: (k: ProjectKey) =>
      updateProjectKey(orgSlug, project.slug, k.id, { is_active: !k.is_active }),
    onSuccess: (k) =>
      toast.success(
        k.is_active ? `${k.label} is on again.` : `${k.label} is off. Its DSN stops working.`,
      ),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (k: ProjectKey) => deleteProjectKey(orgSlug, project.slug, k.id),
    onSuccess: async () => {
      toast.success(`${deleting?.label} was deleted.`)
      setDeleting(null)
      await refresh()
    },
  })

  return (
    <Card className="pb-0">
      <CardHeader>
        <CardTitle>Client keys</CardTitle>
        <CardDescription>
          Each key has its own DSN, which never changes. Use separate keys to turn off one app or
          environment without touching the others.
        </CardDescription>
        {editable && (
          <CardAction>
            <Button size="sm" variant="outline" onClick={() => setLabelling('new')}>
              <Plus /> New key
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={keys.error ?? toggle.error} />
        {keys.data?.length === 0 && (
          <p className="text-sm text-muted-foreground">
            No keys. SDKs can't send events to this project until you create one.
          </p>
        )}
        <ul className="-mx-6 divide-y border-t">
          {keys.data?.map((k) => (
            <li key={k.id} className="grid gap-3 px-6 py-4">
              <div className="flex items-center gap-3">
                <div className="flex min-w-0 flex-1 items-center gap-2">
                  <span className="truncate text-sm font-medium">{k.label}</span>
                  {!k.is_active && <Badge variant="outline">Off</Badge>}
                  {rateLimitKinds.map(
                    ({ field, unit }) =>
                      k[field] && (
                        <Badge key={field} variant="secondary" className="hidden sm:inline-flex">
                          {describeRateLimit(k[field], unit)}
                        </Badge>
                      ),
                  )}
                </div>
                <span className="hidden text-sm text-muted-foreground sm:block">
                  Created {new Date(k.created_at).toLocaleDateString()}
                </span>
                {editable && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon" aria-label={`Actions for ${k.label}`}>
                        <MoreHorizontal />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onSelect={() => setLabelling(k)}>Rename</DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => setLimiting(k)}>
                        Rate limits…
                      </DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => toggle.mutate(k)}>
                        {k.is_active ? 'Turn off' : 'Turn on'}
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem
                        className="text-destructive focus:text-destructive"
                        onSelect={() => {
                          remove.reset()
                          setDeleting(k)
                        }}
                      >
                        Delete
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </div>
              <CopyField
                value={k.dsn}
                label={`DSN of ${k.label}`}
                copiedMessage="DSN copied."
                className={k.is_active ? undefined : 'opacity-60'}
              />
            </li>
          ))}
        </ul>
      </CardContent>
      <KeyLabelDialog
        target={labelling}
        orgSlug={orgSlug}
        projectSlug={project.slug}
        onClose={() => setLabelling(null)}
        onSaved={refresh}
      />
      <RateLimitDialog
        target={limiting}
        orgSlug={orgSlug}
        projectSlug={project.slug}
        onClose={() => setLimiting(null)}
        onSaved={refresh}
      />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={`Delete ${deleting?.label}?`}
        description="Apps using its DSN can no longer send events. A deleted key can't be restored; turn it off instead if you may need it again."
        confirmLabel="Delete key"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => deleting && remove.mutate(deleting)}
      />
    </Card>
  )
}

// KeyLabelDialog creates a key ('new') or renames an existing one.
function KeyLabelDialog({
  target,
  orgSlug,
  projectSlug,
  onClose,
  onSaved,
}: {
  target: ProjectKey | 'new' | null
  orgSlug: string
  projectSlug: string
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const creating = target === 'new'
  const save = useMutation({
    mutationFn: (label: string) =>
      creating
        ? createProjectKey(orgSlug, projectSlug, label)
        : updateProjectKey(orgSlug, projectSlug, (target as ProjectKey).id, { label }),
    onSuccess: async (k) => {
      toast.success(creating ? `Key ${k.label} created.` : `Key renamed to ${k.label}.`)
      onClose()
      await onSaved()
    },
  })

  return (
    <Dialog
      open={target !== null}
      onOpenChange={(open) => {
        if (!open) {
          onClose()
          save.reset()
        }
      }}
    >
      <DialogContent>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate(formValues(e.currentTarget).label)
          }}
        >
          <DialogHeader>
            <DialogTitle>{creating ? 'New client key' : 'Rename key'}</DialogTitle>
            <DialogDescription>
              {creating
                ? 'The new key gets its own DSN. Name it after where you use it, like "Staging".'
                : 'Renaming does not change its DSN.'}
            </DialogDescription>
          </DialogHeader>
          <FormError error={save.error} />
          <Field
            name="label"
            label="Name"
            defaultValue={creating || !target ? '' : target.label}
            placeholder="Staging"
            required
            autoFocus
            maxLength={32}
            error={save.error}
          />
          <DialogFooter>
            <Button type="submit" loading={save.isPending}>
              {creating ? 'Create key' : 'Save'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function RateLimitDialog({
  target,
  orgSlug,
  projectSlug,
  onClose,
  onSaved,
}: {
  target: ProjectKey | null
  orgSlug: string
  projectSlug: string
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  return (
    <Dialog open={target !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        {target && (
          <RateLimitForm
            key={target.id}
            target={target}
            orgSlug={orgSlug}
            projectSlug={projectSlug}
            onClose={onClose}
            onSaved={onSaved}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function RateLimitForm({
  target,
  orgSlug,
  projectSlug,
  onClose,
  onSaved,
}: {
  target: ProjectKey
  orgSlug: string
  projectSlug: string
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const [windows, setWindows] = useState<Record<RateLimitField, string>>({
    rate_limit: String(target.rate_limit?.window_seconds ?? 3600),
    span_rate_limit: String(target.span_rate_limit?.window_seconds ?? 60),
    log_rate_limit: String(target.log_rate_limit?.window_seconds ?? 60),
  })
  const save = useMutation({
    mutationFn: (limits: Record<RateLimitField, RateLimit | null>) =>
      updateProjectKey(orgSlug, projectSlug, target.id, limits),
    onSuccess: async (k) => {
      toast.success(`Rate limits of ${k.label} saved.`)
      onClose()
      await onSaved()
    },
  })

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        const values = formValues(e.currentTarget)
        const limits = {} as Record<RateLimitField, RateLimit | null>
        for (const { field } of rateLimitKinds) {
          const count = values[`${field}.count`]
          limits[field] = count
            ? { count: Number(count), window_seconds: Number(windows[field]) }
            : null
        }
        save.mutate(limits)
      }}
    >
      <DialogHeader>
        <DialogTitle>Rate limits for {target.label}</DialogTitle>
        <DialogDescription>
          Past a limit, Tracelet tells the SDK to wait until the window resets, and the SDK drops
          that kind of data until then. Empty spans and logs limits follow the server's default.
        </DialogDescription>
      </DialogHeader>
      <FormError error={save.error} />
      {rateLimitKinds.map(({ field, label }) => {
        const current = target[field]
        const options =
          current && !rateLimitWindows.some((w) => w.seconds === current.window_seconds)
            ? [
                ...rateLimitWindows,
                { seconds: current.window_seconds, label: `${current.window_seconds} seconds` },
              ]
            : rateLimitWindows
        return (
          <div key={field} className="grid grid-cols-[1fr_auto] items-start gap-3">
            <Field
              name={`${field}.count`}
              label={label}
              type="number"
              inputMode="numeric"
              min={1}
              step={1}
              defaultValue={current?.count ?? ''}
              placeholder={field === 'rate_limit' ? 'No limit' : 'Server default'}
              error={save.error}
            />
            <div className="grid gap-2">
              <Label htmlFor={`${field}-window`}>Per</Label>
              <Select
                value={windows[field]}
                onValueChange={(v) => setWindows((w) => ({ ...w, [field]: v }))}
              >
                <SelectTrigger id={`${field}-window`} className="w-36">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {options.map((w) => (
                    <SelectItem key={w.seconds} value={String(w.seconds)}>
                      {w.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        )
      })}
      <DialogFooter>
        <Button type="submit" loading={save.isPending}>
          Save
        </Button>
      </DialogFooter>
    </form>
  )
}

function DeleteCard({ orgSlug, project }: { orgSlug: string; project: Project }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [confirming, setConfirming] = useState(false)
  const [typed, setTyped] = useState('')
  const remove = useMutation({
    mutationFn: () => deleteProject(orgSlug, project.slug),
    onSuccess: async () => {
      toast.success(`${project.name} was deleted.`)
      await navigate({ to: '/o/$orgSlug/projects', params: { orgSlug } })
      queryClient.removeQueries({ queryKey: projectQuery(orgSlug, project.slug).queryKey })
      await queryClient.invalidateQueries({
        queryKey: projectsQuery(orgSlug).queryKey,
        exact: true,
      })
    },
  })

  return (
    <Card className="overflow-hidden border-destructive/40 pb-0">
      <CardHeader>
        <CardTitle>Delete project</CardTitle>
        <CardDescription>
          Deletes {project.name} and all of its client keys. Apps using its DSNs can no longer send
          events. This can't be undone.
        </CardDescription>
      </CardHeader>
      <CardFooter className="justify-end border-t border-destructive/20 bg-destructive/5 py-4 [.border-t]:pt-4">
        <Button
          variant="destructive"
          size="sm"
          onClick={() => {
            remove.reset()
            setTyped('')
            setConfirming(true)
          }}
        >
          Delete {project.name}
        </Button>
      </CardFooter>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={`Delete ${project.name}?`}
        description="The project and its client keys are deleted right away."
        confirmLabel="Delete project"
        confirmDisabled={typed !== project.slug}
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => remove.mutate()}
      >
        <div className="grid gap-2">
          <Label htmlFor="confirm-project-slug">
            Type <code className="rounded bg-muted px-1 py-0.5 text-xs">{project.slug}</code> to
            confirm
          </Label>
          <Input
            id="confirm-project-slug"
            value={typed}
            autoComplete="off"
            autoFocus
            onChange={(e) => setTyped(e.target.value)}
          />
        </div>
      </ConfirmDialog>
    </Card>
  )
}
