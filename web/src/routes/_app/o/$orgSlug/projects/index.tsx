import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { FolderPlus, Plus } from 'lucide-react'
import { useState } from 'react'
import { Field, FormError, formValues } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { PlatformPicker } from '@/components/platform-picker'
import { ProjectCard } from '@/components/project-card'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { api } from '@/lib/api'
import { canManage, type Organization } from '@/lib/auth'
import { preload } from '@/lib/preload'
import { type Platform, type Project, projectsQuery } from '@/lib/projects'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/')({
  loader: ({ context, params }) => preload(context.queryClient, projectsQuery(params.orgSlug)),
  component: Projects,
})

function Projects() {
  const org = useOrganization()
  const projects = useQuery(projectsQuery(org.slug))
  const manager = canManage(org.role)

  return (
    <div className="page-wide grid gap-6">
      <div className="flex items-end justify-between gap-4">
        <div className="grid gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Projects</h1>
          <p className="text-muted-foreground">
            Each project gets its own DSN for one app or service.
          </p>
        </div>
        {manager && !!projects.data?.length && <CreateProjectDialog org={org} />}
      </div>
      <FormError error={projects.error} />
      {projects.isPending ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
          <Skeleton className="h-20" />
          <Skeleton className="h-20" />
        </div>
      ) : projects.data?.length ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
          {projects.data.map((p) => (
            <ProjectCard key={p.id} orgSlug={org.slug} project={p} />
          ))}
        </div>
      ) : (
        projects.data && <EmptyState org={org} />
      )}
    </div>
  )
}

function EmptyState({ org }: { org: Organization }) {
  return (
    <div className="flex flex-col items-center gap-4 rounded-xl border border-dashed px-6 py-16 text-center">
      <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <FolderPlus className="size-5" />
      </span>
      <div className="grid gap-1">
        <h2 className="font-semibold">No projects yet</h2>
        <p className="max-w-sm text-sm text-muted-foreground">
          {canManage(org.role)
            ? 'Create a project for each app or service you want to track errors for.'
            : 'Ask an owner or admin of this organization to create one.'}
        </p>
      </div>
      {canManage(org.role) && <CreateProjectDialog org={org} />}
    </div>
  )
}

function CreateProjectDialog({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [platform, setPlatform] = useState<Platform | null>(null)
  const create = useMutation({
    mutationFn: (body: Record<string, string>) =>
      api<Project>('POST', `/organizations/${org.slug}/projects`, body),
    onSuccess: async (p) => {
      await queryClient.invalidateQueries({ queryKey: projectsQuery(org.slug).queryKey })
      await navigate({
        to: '/o/$orgSlug/projects/$projectSlug',
        params: { orgSlug: org.slug, projectSlug: p.slug },
      })
    },
  })

  function onOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      create.reset()
      setPlatform(null)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>
        <Button size="sm">
          <Plus /> Create project
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-xl">
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            if (platform) create.mutate({ ...formValues(e.currentTarget), platform })
          }}
        >
          <DialogHeader>
            <DialogTitle>Create a project</DialogTitle>
            <DialogDescription>
              Pick what your app is written in to get setup instructions for it. Any Sentry SDK can
              send to any project.
            </DialogDescription>
          </DialogHeader>
          <FormError error={create.error} />
          <div className="grid gap-2">
            <Label id="project-platform">Platform</Label>
            <PlatformPicker
              aria-labelledby="project-platform"
              value={platform}
              onChange={setPlatform}
            />
          </div>
          <Field
            name="name"
            label="Name"
            placeholder="my-web-app"
            hint="This can't be changed later."
            required
            maxLength={32}
            error={create.error}
            onChange={() => create.reset()}
          />
          <DialogFooter>
            <Button type="submit" disabled={!platform} loading={create.isPending}>
              Create project
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
