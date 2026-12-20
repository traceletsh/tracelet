import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { CheckCircle2, ExternalLink, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { CodeBlock } from '@/components/code-block'
import { CopyField } from '@/components/copy-field'
import { FormError } from '@/components/form'
import { PlatformIcon } from '@/components/platform-icon'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { type Platform, platforms, projectKeysQuery, projectQuery } from '@/lib/projects'
import { guide } from '@/lib/snippets'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'
import { useProject } from '../$projectSlug'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug/')({
  component: Setup,
})

function Setup() {
  const { orgSlug, projectSlug } = Route.useParams()
  const project = useProject()
  const keys = useQuery(projectKeysQuery(orgSlug, projectSlug))
  const [platform, setPlatform] = useState<Platform>(project.platform)
  const key = keys.data?.find((k) => k.is_active)

  if (keys.isPending) return <Skeleton className="h-64" />
  if (keys.error) return <FormError error={keys.error} />
  if (!key) {
    return (
      <Alert>
        <KeyRound />
        <AlertTitle>No active client key</AlertTitle>
        <AlertDescription>
          <p>
            SDKs need a DSN, and every DSN comes from a client key.{' '}
            <Link
              to="/o/$orgSlug/projects/$projectSlug/settings"
              params={{ orgSlug, projectSlug }}
              className="text-foreground underline underline-offset-4"
            >
              Create or turn on a key
            </Link>{' '}
            in the project settings.
          </p>
        </AlertDescription>
      </Alert>
    )
  }

  const g = guide(platform, key.dsn)
  return (
    <div className="grid gap-6">
      <Card>
        <CardHeader>
          <CardTitle>DSN</CardTitle>
          <CardDescription>
            Your SDK sends events to this address. It comes from the{' '}
            <strong className="font-medium text-foreground">{key.label}</strong> key; manage keys in{' '}
            <Link
              to="/o/$orgSlug/projects/$projectSlug/settings"
              params={{ orgSlug, projectSlug }}
              className="text-foreground underline underline-offset-4"
            >
              settings
            </Link>
            .
          </CardDescription>
        </CardHeader>
        <CardContent>
          <CopyField value={key.dsn} label="DSN" copiedMessage="DSN copied." />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Set up the SDK</CardTitle>
          <CardDescription>
            Tracelet works with the official Sentry SDKs. Nothing Tracelet-specific to install.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-6">
          <div className="flex flex-wrap gap-2" role="tablist" aria-label="Platform">
            {platforms.map((p) => (
              <button
                key={p.value}
                type="button"
                role="tab"
                aria-selected={p.value === platform}
                onClick={() => setPlatform(p.value)}
                className={cn(
                  'flex items-center gap-2 rounded-md border px-2.5 py-1.5 text-sm transition-colors outline-none hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50',
                  p.value === platform && 'border-primary bg-accent font-medium',
                )}
              >
                <PlatformIcon
                  platform={p.value}
                  className="size-5 rounded-sm border-0 bg-transparent p-0 dark:bg-transparent"
                />
                {p.label}
              </button>
            ))}
          </div>
          <ol className="grid gap-6">
            {g.steps.map((step, i) => (
              <li key={step.title} className="grid gap-3">
                <div className="flex items-start gap-3">
                  <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium">
                    {i + 1}
                  </span>
                  <div className="grid gap-0.5">
                    <h3 className="text-sm font-medium">{step.title}</h3>
                    {step.description && (
                      <p className="text-sm text-muted-foreground">{step.description}</p>
                    )}
                  </div>
                </div>
                <CodeBlock code={step.code} language={step.language} />
              </li>
            ))}
          </ol>
          <div>
            <Button asChild variant="outline" size="sm">
              <a href={g.docsUrl} target="_blank" rel="noreferrer">
                SDK documentation <ExternalLink />
              </a>
            </Button>
          </div>
        </CardContent>
      </Card>

      <EventStatus orgSlug={orgSlug} projectSlug={projectSlug} />
    </div>
  )
}

const waitingPollMs = 3000

// EventStatus checks for the first event while none has arrived, so the page updates by itself
// once the SDK is set up.
function EventStatus({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  const { data: project } = useQuery({
    ...projectQuery(orgSlug, projectSlug),
    refetchInterval: (q) => (q.state.data?.received_events ? false : waitingPollMs),
  })
  if (!project) return null

  if (!project.received_events || !project.last_event_at) {
    return (
      <Card>
        <CardContent className="flex items-center gap-4">
          <span className="relative flex size-3 shrink-0" aria-hidden>
            <span className="absolute inline-flex size-full animate-ping rounded-full bg-primary/60" />
            <span className="relative inline-flex size-3 rounded-full bg-primary" />
          </span>
          <div className="grid gap-0.5" role="status">
            <p className="text-sm font-medium">Waiting for your first event…</p>
            <p className="text-sm text-muted-foreground">
              Send an error from your app with the setup above. This page updates when it arrives.
            </p>
          </div>
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardContent className="flex items-center gap-4">
        <CheckCircle2 className="size-5 shrink-0 text-emerald-600 dark:text-emerald-500" />
        <div className="grid gap-0.5" role="status">
          <p className="text-sm font-medium">
            Event received ({project.received_events.toLocaleString()})
          </p>
          <p className="text-sm text-muted-foreground">
            The last one arrived {timeAgo(project.last_event_at)}.
          </p>
        </div>
        <Button asChild variant="outline" size="sm" className="ml-auto">
          <Link to="/o/$orgSlug/issues" params={{ orgSlug }} search={{ project: projectSlug }}>
            View issues
          </Link>
        </Button>
      </CardContent>
    </Card>
  )
}
