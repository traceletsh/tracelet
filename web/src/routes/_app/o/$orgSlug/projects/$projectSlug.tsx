import { useSuspenseQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { ProjectName } from '@/components/breadcrumbs'
import { PageTransition } from '@/components/page-transition'
import { PlatformIcon } from '@/components/platform-icon'
import { TabNav, tabLinkClass } from '@/components/tab-nav'
import { ensureFound, preload } from '@/lib/preload'
import { platformLabel, projectKeysQuery, projectQuery } from '@/lib/projects'
import { usesSourceMaps } from '@/lib/sourcemaps'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug')({
  staticData: {
    crumbs: (p) => [
      { label: 'Projects', to: '/o/$orgSlug/projects' },
      {
        label: <ProjectName orgSlug={p.orgSlug} slug={p.projectSlug} />,
        to: '/o/$orgSlug/projects/$projectSlug',
      },
    ],
  },
  loader: async ({ context, params }) => {
    const keys = preload(context.queryClient, projectKeysQuery(params.orgSlug, params.projectSlug))
    await ensureFound(context.queryClient, projectQuery(params.orgSlug, params.projectSlug))
    await keys
  },
  component: ProjectLayout,
})

// useProject returns the project in the URL; the route loader has already fetched it.
export function useProject() {
  const { orgSlug, projectSlug } = Route.useParams()
  return useSuspenseQuery(projectQuery(orgSlug, projectSlug)).data
}

function ProjectLayout() {
  const { orgSlug, projectSlug } = Route.useParams()
  const project = useProject()
  return (
    <div className="page-wide grid gap-6">
      <div className="flex items-center gap-4">
        <PlatformIcon platform={project.platform} className="size-12 p-2" />
        <div className="grid min-w-0 gap-0.5">
          <h1 className="truncate text-2xl font-semibold tracking-tight">{project.name}</h1>
          <p className="truncate text-muted-foreground">
            {platformLabel(project.platform)} · {project.slug}
          </p>
        </div>
      </div>
      <TabNav>
        {/* Until events arrive there is nothing to overview, and the project opens on setup. */}
        {project.received_events > 0 && (
          <Link
            to="/o/$orgSlug/projects/$projectSlug"
            params={{ orgSlug, projectSlug }}
            activeOptions={{ exact: true }}
            className={tabLinkClass}
          >
            Overview
          </Link>
        )}
        <Link
          to="/o/$orgSlug/projects/$projectSlug/setup"
          params={{ orgSlug, projectSlug }}
          className={tabLinkClass}
        >
          Setup
        </Link>
        {usesSourceMaps(project.platform) && (
          <Link
            to="/o/$orgSlug/projects/$projectSlug/sourcemaps"
            params={{ orgSlug, projectSlug }}
            className={tabLinkClass}
          >
            Source maps
          </Link>
        )}
        <Link
          to="/o/$orgSlug/projects/$projectSlug/settings"
          params={{ orgSlug, projectSlug }}
          className={tabLinkClass}
        >
          Settings
        </Link>
      </TabNav>
      <PageTransition />
    </div>
  )
}
