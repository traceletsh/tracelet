import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { CheckCircle2, FolderPlus, type LucideIcon, Send, UserPlus, X } from 'lucide-react'
import type * as React from 'react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { useOrganization } from '@/components/organization-context'
import { ProjectCard } from '@/components/project-card'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { api } from '@/lib/api'
import { canManage, meQuery, type Organization } from '@/lib/auth'
import { membersQuery } from '@/lib/organizations'
import { preload } from '@/lib/preload'
import { projectsQuery } from '@/lib/projects'

export const Route = createFileRoute('/_app/o/$orgSlug/')({
  loader: ({ context, params }) =>
    preload(context.queryClient, projectsQuery(params.orgSlug), membersQuery(params.orgSlug)),
  component: Overview,
})

function Overview() {
  const org = useOrganization()
  return (
    <div className="page-wide grid gap-8">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">{org.name}</h1>
        <p className="text-muted-foreground">
          {org.onboarding_done
            ? 'Your projects at a glance.'
            : 'Get your first errors into Tracelet.'}
        </p>
      </div>
      {org.onboarding_done ? <ProjectsSummary org={org} /> : <GettingStarted org={org} />}
    </div>
  )
}

function ProjectsSummary({ org }: { org: Organization }) {
  const projects = useQuery(projectsQuery(org.slug))
  if (!projects.data) return null
  if (projects.data.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No projects yet.{' '}
        <Link
          to="/o/$orgSlug/projects"
          params={{ orgSlug: org.slug }}
          className="text-foreground underline underline-offset-4"
        >
          Go to projects
        </Link>
      </p>
    )
  }
  return (
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
      {projects.data.map((p) => (
        <ProjectCard key={p.id} orgSlug={org.slug} project={p} />
      ))}
    </div>
  )
}

function GettingStarted({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const projects = useQuery(projectsQuery(org.slug))
  const members = useQuery(membersQuery(org.slug))
  const [hiding, setHiding] = useState(false)
  const hide = useMutation({
    mutationFn: () => api<void>('POST', `/organizations/${org.slug}/onboarding/complete`),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
      setHiding(false)
      toast.success('Getting started is hidden for everyone in this organization.')
    },
  })
  // Steps are derived from what exists rather than stored. Only hiding the whole checklist is
  // stored, once per organization.
  const hasProject = !!projects.data?.length
  const hasTeammate = (members.data?.length ?? 0) > 1
  const hasEvent = !!projects.data?.some((p) => p.received_events > 0)
  const done = 1 + Number(hasProject) + Number(hasTeammate) + Number(hasEvent)
  const firstProject = projects.data?.[0]

  return (
    <Card className="w-full max-w-4xl">
      <CardHeader>
        <CardTitle>Getting started</CardTitle>
        <CardDescription>
          From an empty organization to your first issue. {done} of 4 done.
        </CardDescription>
        {canManage(org.role) && (
          <CardAction>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                hide.reset()
                setHiding(true)
              }}
            >
              <X /> Hide
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="grid gap-2">
        <Step icon={CheckCircle2} done title="Create your organization">
          You're in <strong>{org.name}</strong>.
        </Step>
        <Step
          icon={hasProject ? CheckCircle2 : FolderPlus}
          done={hasProject}
          title="Create a project"
          action={
            projects.data &&
            (hasProject || canManage(org.role)) && (
              <Button asChild size="sm" variant="outline">
                <Link to="/o/$orgSlug/projects" params={{ orgSlug: org.slug }}>
                  {hasProject ? 'View projects' : 'Create'}
                </Link>
              </Button>
            )
          }
        >
          Each project gets a DSN to configure your app's Sentry SDK with.
        </Step>
        <Step
          icon={hasTeammate ? CheckCircle2 : UserPlus}
          done={hasTeammate}
          title="Invite your team"
          action={
            !hasTeammate &&
            canManage(org.role) && (
              <Button asChild size="sm" variant="outline">
                <Link to="/o/$orgSlug/settings/members" params={{ orgSlug: org.slug }}>
                  Invite
                </Link>
              </Button>
            )
          }
        >
          Share issues and fix them together.
        </Step>
        <Step
          icon={hasEvent ? CheckCircle2 : Send}
          done={hasEvent}
          title="Send your first event"
          action={
            !hasEvent &&
            firstProject && (
              <Button asChild size="sm" variant="outline">
                <Link
                  to="/o/$orgSlug/projects/$projectSlug/setup"
                  params={{ orgSlug: org.slug, projectSlug: firstProject.slug }}
                >
                  Set up SDK
                </Link>
              </Button>
            )
          }
        >
          Add the Sentry SDK to your app with your project's DSN and send an error.
        </Step>
      </CardContent>
      <ConfirmDialog
        open={hiding}
        onOpenChange={setHiding}
        title="Hide getting started?"
        description={`The checklist goes away for everyone in ${org.name} and won't come back.`}
        confirmLabel="Hide"
        pending={hide.isPending}
        error={hide.error}
        onConfirm={() => hide.mutate()}
      />
    </Card>
  )
}

function Step({
  icon: Icon,
  title,
  done = false,
  action,
  children,
}: {
  icon: LucideIcon
  title: string
  done?: boolean
  action?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <div className="flex items-center gap-4 rounded-lg border p-4">
      <span
        className={
          done
            ? 'flex size-9 shrink-0 items-center justify-center rounded-full bg-primary text-primary-foreground'
            : 'flex size-9 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground'
        }
      >
        <Icon className="size-4" />
      </span>
      <div className="grid flex-1 gap-0.5">
        <div className="flex items-center gap-2 text-sm font-medium">
          <span className={done ? 'text-muted-foreground line-through' : undefined}>{title}</span>
        </div>
        <p className="text-sm text-muted-foreground">{children}</p>
      </div>
      {action}
    </div>
  )
}
