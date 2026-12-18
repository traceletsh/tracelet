import { Link } from '@tanstack/react-router'
import { PlatformIcon } from '@/components/platform-icon'
import { Card, CardContent } from '@/components/ui/card'
import { describeEventCount, type Project, platformLabel } from '@/lib/projects'

export function ProjectCard({ orgSlug, project }: { orgSlug: string; project: Project }) {
  return (
    <Link
      to="/o/$orgSlug/projects/$projectSlug"
      params={{ orgSlug, projectSlug: project.slug }}
      className="group rounded-xl outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
    >
      <Card className="py-4 transition-colors group-hover:bg-accent/50">
        <CardContent className="flex items-center gap-3 px-4">
          <PlatformIcon platform={project.platform} />
          <div className="grid min-w-0 flex-1">
            <span className="truncate font-medium">{project.name}</span>
            <span className="truncate text-sm text-muted-foreground">
              {platformLabel(project.platform)} · {describeEventCount(project.received_events)}
            </span>
          </div>
        </CardContent>
      </Card>
    </Link>
  )
}
