import { createFileRoute, Link } from '@tanstack/react-router'
import { CheckCircle2, FolderPlus, type LucideIcon, Send, UserPlus } from 'lucide-react'
import type * as React from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { canManage } from '@/lib/auth'
import { useOrganization } from '../$orgSlug'

export const Route = createFileRoute('/_app/o/$orgSlug/')({
  component: Overview,
})

function Overview() {
  const org = useOrganization()
  return (
    <div className="mx-auto grid max-w-4xl gap-8">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">{org.name}</h1>
        <p className="text-muted-foreground">Get your first errors into Tracelet.</p>
      </div>
      <Card>
        <CardHeader>
          <CardTitle>Getting started</CardTitle>
          <CardDescription>
            Three steps from an empty organization to your first issue.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-2">
          <Step icon={CheckCircle2} done title="Create your organization">
            You're in <strong>{org.name}</strong>.
          </Step>
          <Step icon={FolderPlus} title="Create a project" badge="Coming soon">
            Each project gets a DSN for your app's Sentry SDK or OpenTelemetry exporter.
          </Step>
          <Step
            icon={UserPlus}
            title="Invite your team"
            action={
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
          <Step icon={Send} title="Send your first event" badge="Coming soon">
            Errors show up here as issues, grouped and counted.
          </Step>
        </CardContent>
      </Card>
    </div>
  )
}

function Step({
  icon: Icon,
  title,
  done = false,
  badge,
  action,
  children,
}: {
  icon: LucideIcon
  title: string
  done?: boolean
  badge?: string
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
          {badge && <Badge variant="secondary">{badge}</Badge>}
        </div>
        <p className="text-sm text-muted-foreground">{children}</p>
      </div>
      {action}
    </div>
  )
}
