import { createFileRoute, Link } from '@tanstack/react-router'
import { useOrganization } from '@/components/organization-context'
import { PageTransition } from '@/components/page-transition'
import { TabNav, tabLinkClass } from '@/components/tab-nav'
import { canManage } from '@/lib/auth'

export const Route = createFileRoute('/_app/o/$orgSlug/settings')({
  component: SettingsLayout,
})

function SettingsLayout() {
  const { orgSlug } = Route.useParams()
  const org = useOrganization()
  return (
    <div className="page-narrow grid gap-6">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
        <p className="text-muted-foreground">
          Manage your organization, its members, alerts and API tokens, and your own notifications
          and appearance.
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
        <Link to="/o/$orgSlug/settings/notifications" params={{ orgSlug }} className={tabLinkClass}>
          Notifications
        </Link>
        {canManage(org.role) && (
          <>
            <Link to="/o/$orgSlug/settings/alerts" params={{ orgSlug }} className={tabLinkClass}>
              Alerts
            </Link>
            <Link to="/o/$orgSlug/settings/tokens" params={{ orgSlug }} className={tabLinkClass}>
              API tokens
            </Link>
          </>
        )}
        <Link to="/o/$orgSlug/settings/appearance" params={{ orgSlug }} className={tabLinkClass}>
          Appearance
        </Link>
      </TabNav>
      <PageTransition />
    </div>
  )
}
