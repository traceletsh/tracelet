import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { CheckCircle2, KeyRound } from 'lucide-react'
import type { ReactNode } from 'react'
import { CopyField } from '@/components/copy-field'
import { FormError } from '@/components/form'
import { OtelGuides } from '@/components/otel-guides'
import { BrowserOtelNote, PlatformHint } from '@/components/platform-hint'
import { PlatformIcon } from '@/components/platform-icon'
import { Segmented } from '@/components/segmented'
import { SetupGuides } from '@/components/setup-guides'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { projectKeysQuery, projectQuery, sdkSetupQuery } from '@/lib/projects'
import { timeAgo } from '@/lib/time'
import { otelSetupQuery, parseTraceFilters, tracesQuery } from '@/lib/traces'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug/setup')({
  staticData: {
    crumbs: () => [{ label: 'Setup' }],
  },
  validateSearch: (search: Record<string, unknown>): { via?: 'otel' } =>
    search.via === 'otel' ? { via: 'otel' } : {},
  component: Setup,
})

type Method = 'sentry' | 'otel'

const methods: { value: Method; label: string }[] = [
  { value: 'sentry', label: 'Sentry SDK' },
  { value: 'otel', label: 'OpenTelemetry' },
]

function Setup() {
  const { orgSlug, projectSlug } = Route.useParams()
  const method: Method = Route.useSearch().via ?? 'sentry'
  const navigate = Route.useNavigate()
  const setMethod = (m: Method) =>
    navigate({ search: m === 'otel' ? { via: 'otel' } : {}, replace: true })
  return (
    <div className="grid w-full max-w-4xl gap-6">
      <Segmented label="Send with" value={method} onValueChange={setMethod} options={methods} />
      {method === 'sentry' ? (
        <SentrySetup orgSlug={orgSlug} projectSlug={projectSlug} />
      ) : (
        <OtelSetup
          orgSlug={orgSlug}
          projectSlug={projectSlug}
          onUseSentry={() => setMethod('sentry')}
        />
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
  const keys = useQuery(projectKeysQuery(orgSlug, projectSlug))
  const guides = useQuery(sdkSetupQuery(orgSlug, projectSlug))
  const project = useQuery(projectQuery(orgSlug, projectSlug))
  const key = keys.data?.find((k) => k.is_active)

  if (keys.isPending || guides.isPending || project.isPending) return <Skeleton className="h-64" />
  if (keys.error || guides.error || project.error) {
    return <FormError error={keys.error ?? guides.error ?? project.error} />
  }
  if (!key) {
    return (
      <NoActiveKey orgSlug={orgSlug} projectSlug={projectSlug}>
        SDKs need a DSN, and every DSN comes from a client key.
      </NoActiveKey>
    )
  }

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
        </CardHeader>
        <CardContent className="grid gap-6">
          <SetupGuides
            guides={guides.data}
            label="Platform"
            icon={(id) => (
              <PlatformIcon
                platform={id}
                className="size-5 rounded-sm border-0 bg-transparent p-0 dark:bg-transparent"
              />
            )}
          />
          {guides.data.length === 1 && (
            <PlatformHint
              orgSlug={orgSlug}
              projectSlug={projectSlug}
              platform={project.data.platform}
            />
          )}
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

// OtelSetup shows how to set up OpenTelemetry, over either OTLP transport.
function OtelSetup({
  orgSlug,
  projectSlug,
  onUseSentry,
}: {
  orgSlug: string
  projectSlug: string
  onUseSentry: () => void
}) {
  const setup = useQuery(otelSetupQuery(orgSlug, projectSlug))
  const keys = useQuery(projectKeysQuery(orgSlug, projectSlug))
  const project = useQuery(projectQuery(orgSlug, projectSlug))
  if (setup.isPending || keys.isPending || project.isPending) return <Skeleton className="h-64" />
  if (setup.error || keys.error || project.error) {
    return <FormError error={setup.error ?? keys.error ?? project.error} />
  }
  const platform = project.data.platform
  if (platform === 'javascript') {
    return (
      <div className="grid gap-3">
        <BrowserOtelNote onUseSentry={onUseSentry} />
        <PlatformHint orgSlug={orgSlug} projectSlug={projectSlug} platform={platform} />
      </div>
    )
  }
  if (!keys.data.some((k) => k.is_active)) {
    return (
      <NoActiveKey orgSlug={orgSlug} projectSlug={projectSlug}>
        Exporters send a client key with every request.
      </NoActiveKey>
    )
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>Set up OpenTelemetry</CardTitle>
        <CardDescription>
          The guides carry this project's client key.{' '}
          <ManageKeys orgSlug={orgSlug} projectSlug={projectSlug} />
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <OtelGuides transports={setup.data.transports} />
        {setup.data.transports[0]?.guides.length === 1 && (
          <PlatformHint orgSlug={orgSlug} projectSlug={projectSlug} platform={platform} />
        )}
      </CardContent>
    </Card>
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
