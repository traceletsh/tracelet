import type * as React from 'react'

export const tabLinkClass =
  'inline-flex h-8 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground [&.active]:bg-background [&.active]:text-foreground [&.active]:shadow-sm'

export function TabNav({ children }: { children: React.ReactNode }) {
  return (
    <nav className="inline-flex w-fit items-center gap-1 rounded-lg bg-muted p-1">{children}</nav>
  )
}
