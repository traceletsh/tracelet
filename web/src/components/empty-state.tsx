import { Link } from '@tanstack/react-router'
import type { LucideIcon } from 'lucide-react'
import type * as React from 'react'
import { useOrganization } from '@/components/organization-context'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { cn } from '@/lib/utils'

export function EmptyState({
  icon: Icon,
  title,
  children,
  action,
  className,
}: {
  icon: LucideIcon
  title: string
  children?: React.ReactNode
  action?: React.ReactNode
  className?: string
}) {
  return (
    <Empty className={cn('gap-4 px-6 py-16 md:px-6 md:py-16', className)}>
      <EmptyHeader className="max-w-md">
        <EmptyMedia
          variant="icon"
          className="size-12 rounded-full text-muted-foreground [&_svg:not([class*='size-'])]:size-5"
        >
          <Icon />
        </EmptyMedia>
        <EmptyTitle role="heading" aria-level={2} className="text-base font-semibold">
          {title}
        </EmptyTitle>
        {children && <EmptyDescription>{children}</EmptyDescription>}
      </EmptyHeader>
      {action && <EmptyContent>{action}</EmptyContent>}
    </Empty>
  )
}

export function GoToProjects() {
  const org = useOrganization()
  return (
    <Button asChild size="sm" variant="outline">
      <Link to="/o/$orgSlug/projects" params={{ orgSlug: org.slug }}>
        Go to projects
      </Link>
    </Button>
  )
}

// EmptyNote stands in for a list or section within a page that has nothing to show.
export function EmptyNote({
  children,
  className,
}: {
  children: React.ReactNode
  className?: string
}) {
  return (
    <p className={cn('px-6 py-8 text-center text-sm text-muted-foreground', className)}>
      {children}
    </p>
  )
}
