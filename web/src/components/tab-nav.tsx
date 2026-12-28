import type * as React from 'react'

export const tabLinkClass =
  'inline-flex h-8 shrink-0 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground [&.active]:bg-background [&.active]:text-foreground [&.active]:shadow-sm'

// TabNav scrolls sideways on its own when its tabs are wider than the screen, so the page never
// does.
export function TabNav({ children }: { children: React.ReactNode }) {
  return (
    <nav className="inline-flex w-fit max-w-full items-center gap-1 overflow-x-auto rounded-lg bg-muted p-1 [scrollbar-width:none]">
      {children}
    </nav>
  )
}
