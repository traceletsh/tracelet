import { createFileRoute } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'

export const Route = createFileRoute('/')({
  component: Home,
})

function Home() {
  return (
    <main className="flex min-h-svh flex-col items-center justify-center gap-6 p-6 text-center">
      <h1 className="text-3xl font-semibold tracking-tight">Tracelet</h1>
      <p className="max-w-md text-muted-foreground">
        Error tracking and observability for small teams. Nothing to see here yet.
      </p>
      <Button asChild variant="outline">
        <a href="https://github.com/tracelet-sh/tracelet">GitHub</a>
      </Button>
    </main>
  )
}
