import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { CheckCircle2, ExternalLink, KeyRound } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { CodeBlock } from '@/components/code-block'
import { CopyField } from '@/components/copy-field'
import { FormError } from '@/components/form'
import { PlatformIcon } from '@/components/platform-icon'
import { SetupGuides } from '@/components/setup-guides'
import { TabNav } from '@/components/tab-nav'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { type Platform, platforms, projectKeysQuery, projectQuery } from '@/lib/projects'
import { guide } from '@/lib/snippets'
import { timeAgo } from '@/lib/time'
import { otelSetupQuery, parseTraceFilters, tracesQuery } from '@/lib/traces'
import { cn } from '@/lib/utils'
import { useProject } from '../$projectSlug'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug/setup')({
  validateSearch: (search: Record<string, unknown>): { via?: 'otel' } =>
    search.via === 'otel' ? { via: 'otel' } : {},
  component: Setup,
})

type Method = 'sentry' | 'otel'

const methods: [Method, string][] = [
  ['sentry', 'Sentry SDK'],
  ['otel', 'OpenTelemetry'],
]

function Setup() {
  const { orgSlug, projectSlug } = Route.useParams()
  const method: Method = Route.useSearch().via ?? 'sentry'
  const navigate = Route.useNavigate()
  const setMethod = (m: Method) =>
    navigate({ search: m === 'otel' ? { via: 'otel' } : {}, replace: true })
  return (
    <div className="grid w-full max-w-4xl gap-6">
      <TabNav>
        {methods.map(([value, label]) => (
          <button
            key={value}
            type="button"
            aria-pressed={method === value}
            onClick={() => setMethod(value)}
            className={cn(
              'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
              method === value && 'bg-background text-foreground shadow-sm',
            )}
          >
            {label}
          </button>
        ))}
      </TabNav>
      {method === 'sentry' ? (
        <SentrySetup orgSlug={orgSlug} projectSlug={projectSlug} />
      ) : (
        <OtelSetup orgSlug={orgSlug} projectSlug={projectSlug} />
      )}
      {method === 'sentry' ? (
        <EventStatus orgSlug={orgSlug} projectSlug={projectSlug} />
      ) : (
        <TraceStatus orgSlug={orgSlug} projectSlug={projectSlug} />
      )}
    </div>
  )
}

function SentrySetup({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  const project = useProject()
  const keys = useQuery(projectKeysQuery(orgSlug, projectSlug))
  const [platform, setPlatform] = useState<Platform>(project.platform)
  const key = keys.data?.find((k) => k.is_active)

  if (keys.isPending) return <Skeleton className="h-64" />
  if (keys.error) return <FormError error={keys.error} />
  if (!key) {
    return (
      <NoActiveKey orgSlug={orgSlug} projectSlug={projectSlug}>
        SDKs need a DSN, and every DSN comes from a client key.
      </NoActiveKey>
    )
  }

  const g = guide(platform, key.dsn)
  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle>DSN</CardTitle>
          <CardDescription>
            Point the SDK to the address below.{' '}
            <ManageKeys orgSlug={orgSlug} projectSlug={projectSlug} />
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
    </>
  )
}

function ManageKeys({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  return (
    <>
      Manage keys in{' '}
      <Link
        to="/o/$orgSlug/projects/$projectSlug/settings"
        params={{ orgSlug, projectSlug }}
        className="text-foreground underline underline-offset-4"
      >
        settings
      </Link>
      .
    </>
  )
}

function NoActiveKey({
  orgSlug,
  projectSlug,
  children,
}: {
  orgSlug: string
  projectSlug: string
  children: ReactNode
}) {
  return (
    <Alert>
      <KeyRound />
      <AlertTitle>No active client key</AlertTitle>
      <AlertDescription>
        <p>
          {children}{' '}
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

// OtelSetup shows where OpenTelemetry exporters send traces, over either OTLP transport.
function OtelSetup({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  const setup = useQuery(otelSetupQuery(orgSlug, projectSlug))
  const keys = useQuery(projectKeysQuery(orgSlug, projectSlug))
  const [picked, setPicked] = useState<string | null>(null)
  if (setup.isPending || keys.isPending) return <Skeleton className="h-64" />
  if (setup.error || keys.error) return <FormError error={setup.error ?? keys.error} />
  if (!keys.data.some((k) => k.is_active)) {
    return (
      <NoActiveKey orgSlug={orgSlug} projectSlug={projectSlug}>
        Exporters send a client key with every request.
      </NoActiveKey>
    )
  }
  const { transports, guides } = setup.data
  const transport = transports.find((t) => t.id === picked) ?? transports[0]
  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle>OTLP endpoint</CardTitle>
          <CardDescription>
            Point the exporter to the address below.{' '}
            <ManageKeys orgSlug={orgSlug} projectSlug={projectSlug} />
          </CardDescription>
        </CardHeader>
        {transport && (
          <CardContent className="grid gap-3">
            <TabNav>
              {transports.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  aria-pressed={t.id === transport.id}
                  onClick={() => setPicked(t.id)}
                  className={cn(
                    'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
                    t.id === transport.id && 'bg-background text-foreground shadow-sm',
                  )}
                >
                  {t.label}
                </button>
              ))}
            </TabNav>
            <CodeBlock code={transport.code} language="shell" />
          </CardContent>
        )}
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Set up OpenTelemetry</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-6">
          <SetupGuides guides={guides} label="Language" />
        </CardContent>
      </Card>
    </>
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
            <span className="absolute inline-flex size-full animate-ping rounded-full bg-brand/60" />
            <span className="relative inline-flex size-3 rounded-full bg-brand" />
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
        <Button asChild size="sm" className="ml-auto">
          <Link to="/o/$orgSlug/projects/$projectSlug" params={{ orgSlug, projectSlug }}>
            Open overview
          </Link>
        </Button>
      </CardContent>
    </Card>
  )
}

// TraceStatus checks for the project's first trace, which OpenTelemetry sends whether or not
// anything fails.
function TraceStatus({ orgSlug, projectSlug }: { orgSlug: string; projectSlug: string }) {
  const filters = { ...parseTraceFilters({}), projects: [projectSlug], period: '30d' as const }
  const { data } = useInfiniteQuery({
    ...tracesQuery(orgSlug, filters),
    refetchInterval: (q) => (q.state.data?.pages[0]?.traces.length ? false : waitingPollMs),
  })
  if (!data) return null
  const latest = data.pages[0]?.traces[0]

  if (!latest) {
    return (
      <Card>
        <CardContent className="flex items-center gap-4">
          <span className="relative flex size-3 shrink-0" aria-hidden>
            <span className="absolute inline-flex size-full animate-ping rounded-full bg-brand/60" />
            <span className="relative inline-flex size-3 rounded-full bg-brand" />
          </span>
          <div className="grid gap-0.5" role="status">
            <p className="text-sm font-medium">Waiting for your first trace…</p>
            <p className="text-sm text-muted-foreground">
              Send a request to your app with the setup above. This page updates when it arrives.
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
          <p className="text-sm font-medium">Trace received</p>
          <p className="text-sm text-muted-foreground">
            The last one started {timeAgo(latest.start)}.
          </p>
        </div>
        <Button asChild size="sm" className="ml-auto">
          <Link to="/o/$orgSlug/traces" params={{ orgSlug }} search={{ project: projectSlug }}>
            Open traces
          </Link>
        </Button>
      </CardContent>
    </Card>
  )
}
