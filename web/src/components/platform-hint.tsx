import { Link } from '@tanstack/react-router'
import { Globe } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { type Platform, platformLabel } from '@/lib/projects'

export function PlatformHint({
  orgSlug,
  projectSlug,
  platform,
}: {
  orgSlug: string
  projectSlug: string
  platform: Platform
}) {
  if (platform === 'other') return null
  return (
    <p className="text-sm text-muted-foreground">
      Not {platformLabel(platform)}? Change the project's platform in{' '}
      <Link
        to="/o/$orgSlug/projects/$projectSlug/settings"
        params={{ orgSlug, projectSlug }}
        className="text-foreground underline underline-offset-4"
      >
        settings
      </Link>
      .
    </p>
  )
}

// OpenTelemetry has no browser SDK that sends errors and logs as the Sentry one does.
export function BrowserOtelNote({ onUseSentry }: { onUseSentry: () => void }) {
  return (
    <Alert>
      <Globe />
      <AlertTitle>Browser apps send with the Sentry SDK</AlertTitle>
      <AlertDescription className="grid gap-3">
        <p>It reports errors, traces and logs from the browser to this project.</p>
        <div>
          <Button size="sm" variant="outline" onClick={onUseSentry}>
            Set up the Sentry SDK
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  )
}
