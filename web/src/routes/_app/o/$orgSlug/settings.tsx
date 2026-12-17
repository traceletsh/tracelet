import { createFileRoute, Link, Outlet } from '@tanstack/react-router'

export const Route = createFileRoute('/_app/o/$orgSlug/settings')({
  component: SettingsLayout,
})

const tab =
  'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground [&.active]:bg-background [&.active]:text-foreground [&.active]:shadow-sm'

function SettingsLayout() {
  const { orgSlug } = Route.useParams()
  return (
    <div className="mx-auto grid max-w-4xl gap-6">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
        <p className="text-muted-foreground">Manage your organization and who has access to it.</p>
      </div>
      <nav className="inline-flex w-fit items-center gap-1 rounded-lg bg-muted p-1">
        <Link
          to="/o/$orgSlug/settings"
          params={{ orgSlug }}
          activeOptions={{ exact: true }}
          className={tab}
        >
          General
        </Link>
        <Link to="/o/$orgSlug/settings/members" params={{ orgSlug }} className={tab}>
          Members
        </Link>
      </nav>
      <Outlet />
    </div>
  )
}
