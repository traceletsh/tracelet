import { useQueryErrorResetBoundary } from '@tanstack/react-query'
import { type ErrorComponentProps, Link, useRouter } from '@tanstack/react-router'
import { SearchX, TriangleAlert } from 'lucide-react'
import { useEffect } from 'react'
import { EmptyState } from '@/components/empty-state'
import { Button } from '@/components/ui/button'
import { isApiError } from '@/lib/api'

export function NotFound() {
  return (
    <EmptyState
      icon={SearchX}
      title="Not found"
      action={
        <Button asChild size="sm" variant="outline">
          <Link to="/">Go home</Link>
        </Button>
      }
      className="min-h-[60svh]"
    >
      The link may be wrong, or what it pointed to was deleted.
    </EmptyState>
  )
}

// RouteError replaces a page that failed to load, and loads it again on request.
export function RouteError({ error, reset }: ErrorComponentProps) {
  const router = useRouter()
  const queryReset = useQueryErrorResetBoundary()
  useEffect(() => queryReset.reset(), [queryReset])
  if (isApiError(error, 'not_found')) return <NotFound />
  return (
    <EmptyState
      icon={TriangleAlert}
      title="This page could not be loaded"
      action={
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            reset()
            void router.invalidate()
          }}
        >
          Try again
        </Button>
      }
      className="min-h-[60svh]"
    >
      {error instanceof Error ? error.message : String(error)}
    </EmptyState>
  )
}
