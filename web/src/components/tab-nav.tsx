import { useRouterState } from '@tanstack/react-router'
import type * as React from 'react'
import { useEffect, useRef } from 'react'

export const tabLinkClass =
  'inline-flex h-8 shrink-0 items-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground [&.active]:bg-background [&.active]:text-foreground [&.active]:shadow-sm'

// TabNav scrolls sideways on its own when its tabs are wider than the screen, so the page never
// does, and brings the current tab into view.
export function TabNav({ children }: { children: React.ReactNode }) {
  const ref = useRef<HTMLElement>(null)
  const path = useRouterState({ select: (s) => s.location.pathname })
  // biome-ignore lint/correctness/useExhaustiveDependencies: the active tab changes with the path
  useEffect(() => {
    ref.current?.querySelector('.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [path])
  return (
    <nav
      ref={ref}
      className="inline-flex w-fit max-w-full items-center gap-1 overflow-x-auto rounded-lg bg-muted p-1 [scrollbar-width:none]"
    >
      {children}
    </nav>
  )
}
