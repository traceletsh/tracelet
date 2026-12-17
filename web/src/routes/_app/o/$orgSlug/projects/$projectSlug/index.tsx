import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { ExternalLink, Info, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { CodeBlock } from '@/components/code-block'
import { CopyField } from '@/components/copy-field'
import { FormError } from '@/components/form'
import { PlatformIcon } from '@/components/platform-icon'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { type Platform, platforms, projectKeysQuery } from '@/lib/projects'
import { guide } from '@/lib/snippets'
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

      <Alert>
        <Info />
        <AlertTitle>Receiving events is coming soon</AlertTitle>
        <AlertDescription>
          This Tracelet version doesn't store events yet. You can set up your SDK now; errors will
          show up once ingestion ships.
        </AlertDescription>
      </Alert>
    </div>
  )
}
