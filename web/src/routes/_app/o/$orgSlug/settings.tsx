import { createFileRoute, Link } from '@tanstack/react-router'
import { PageTransition } from '@/components/page-transition'
import { TabNav, tabLinkClass } from '@/components/tab-nav'

export const Route = createFileRoute('/_app/o/$orgSlug/settings')({
  component: SettingsLayout,
})

function SettingsLayout() {
  const { orgSlug } = Route.useParams()
  return (
    <div className="mx-auto grid max-w-4xl gap-6">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
        <p className="text-muted-foreground">
          Manage your organization, who has access to it, and how Tracelet looks for you.
        </p>
      </div>
      <TabNav>
        <Link
          to="/o/$orgSlug/settings"
          params={{ orgSlug }}
          activeOptions={{ exact: true }}
          className={tabLinkClass}
        >
          General
        </Link>
        <Link to="/o/$orgSlug/settings/members" params={{ orgSlug }} className={tabLinkClass}>
          Members
        </Link>
        <Link to="/o/$orgSlug/settings/appearance" params={{ orgSlug }} className={tabLinkClass}>
          Appearance
        </Link>
      </TabNav>
      <PageTransition />
    </div>
  )
}
