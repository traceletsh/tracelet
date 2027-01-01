import { useQuery } from '@tanstack/react-query'
import { Link, useMatches } from '@tanstack/react-router'
import { Fragment, type ReactNode } from 'react'
import { useOrganization } from '@/components/organization-context'
import { issueQuery } from '@/lib/issues'
import { monitorQuery } from '@/lib/monitors'
import { projectQuery } from '@/lib/projects'
import { uptimeCheckQuery } from '@/lib/uptime'

export interface Crumb {
  label: ReactNode
  // to is the path of a route above the page, filled in with the page's own params. It is a plain
  // string because the router's link types are built from the routes that declare crumbs.
  to?: string
}

declare module '@tanstack/react-router' {
  interface StaticDataRouteOption {
    // crumbs names a route's page in the breadcrumb, after the crumbs of the routes around it.
    crumbs?: (params: Record<string, string>) => Crumb[]
  }
}

// Breadcrumbs names the page below the organization, e.g. Projects / web / Settings. The last
// crumb is the page itself, so it is never a link.
export function Breadcrumbs() {
  const org = useOrganization()
  const { crumbs, params } = useMatches({
    select: (matches) => ({
      crumbs: matches.flatMap(
        (m) => m.staticData.crumbs?.(m.params as Record<string, string>) ?? [],
      ),
      params: matches.at(-1)?.params,
    }),
  })
  return (
    <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-2 text-sm">
      <span className="truncate text-muted-foreground">{org.name}</span>
      {crumbs.map((c, i) => {
        const last = i === crumbs.length - 1
        return (
          // biome-ignore lint/suspicious/noArrayIndexKey: crumbs are positional
          <Fragment key={i}>
            <span className="text-muted-foreground/50">/</span>
            <span className={last ? 'truncate font-medium' : 'truncate text-muted-foreground'}>
              {c.to && !last ? (
                <Link to={c.to as never} params={params as never} className="hover:text-foreground">
                  {c.label}
                </Link>
              ) : (
                c.label
              )}
            </span>
          </Fragment>
        )
      })}
    </nav>
  )
}

export function ProjectName({ orgSlug, slug }: { orgSlug: string; slug: string }) {
  const project = useQuery({ ...projectQuery(orgSlug, slug), enabled: false })
  return project.data?.name ?? slug
}

export function MonitorName({ orgSlug, id }: { orgSlug: string; id: string }) {
  const monitor = useQuery({ ...monitorQuery(orgSlug, id), enabled: false })
  return monitor.data?.name ?? id
}

export function UptimeName({ orgSlug, id }: { orgSlug: string; id: string }) {
  const check = useQuery({ ...uptimeCheckQuery(orgSlug, id), enabled: false })
  return check.data?.name ?? id
}

export function IssueName({ orgSlug, id }: { orgSlug: string; id: string }) {
  const issue = useQuery({ ...issueQuery(orgSlug, id), enabled: false })
  return issue.data?.short_id ?? id
}
