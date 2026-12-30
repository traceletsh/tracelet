import { Bug, ChartGantt, Server } from 'lucide-react'
import type * as React from 'react'
import { cn } from '@/lib/utils'

// LogoMark is the same drawing as public/favicon.svg: a T on a dark tile, with an orange
// point at the end of its stem.
export function LogoMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden className={cn('size-7', className)}>
      <rect width="32" height="32" rx="7" fill="#18181b" />
      <path
        d="M8 10h16M16 10v13"
        stroke="#fafafa"
        strokeWidth="3"
        strokeLinecap="round"
        fill="none"
      />
      <circle cx="24" cy="22" r="2.5" fill="#f97316" />
    </svg>
  )
}

export function Logo({ className }: { className?: string }) {
  return (
    <div className={cn('flex items-center gap-2 font-semibold tracking-tight', className)}>
      <LogoMark />
      Tracelet
    </div>
  )
}

const highlights = [
  {
    icon: Bug,
    title: 'Works with Sentry SDKs',
    text: 'Point the SDK you already use at Tracelet. No new client to learn.',
  },
  {
    icon: ChartGantt,
    title: 'OpenTelemetry native',
    text: 'Send traces, logs and metrics over OTLP, next to your errors.',
  },
  {
    icon: Server,
    title: 'Easy to deploy',
    text: 'One binary. SQLite to start, Postgres when you grow.',
  },
]

// AuthLayout frames the pages people see before they are in an organization: setup, login,
// sign-up and invites.
export function AuthLayout({
  title,
  description,
  footer,
  children,
}: {
  title: string
  description?: React.ReactNode
  footer?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <div className="grid min-h-svh lg:grid-cols-[1fr_minmax(0,32rem)]">
      <div className="flex flex-col gap-4 p-6 md:p-10">
        <Logo />
        <main className="flex flex-1 items-center justify-center py-8">
          <div className="grid w-full max-w-sm gap-6">
            <div className="grid gap-2 text-center">
              <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
              {description && (
                <p className="text-sm text-balance text-muted-foreground">{description}</p>
              )}
            </div>
            {children}
            {footer && <div className="text-center text-sm text-muted-foreground">{footer}</div>}
          </div>
        </main>
      </div>
      <aside className="relative hidden overflow-hidden bg-zinc-950 p-10 text-zinc-50 lg:flex lg:flex-col lg:justify-between">
        <div
          aria-hidden
          className="pointer-events-none absolute inset-0 bg-[radial-gradient(circle_at_1px_1px,rgb(255_255_255/0.08)_1px,transparent_0)] bg-size-[24px_24px]"
        />
        <div
          aria-hidden
          className="pointer-events-none absolute -top-32 -right-32 size-96 rounded-full bg-zinc-700/30 blur-3xl"
        />
        <div className="relative grid justify-items-center gap-6 text-center">
          <div className="relative w-fit">
            <div
              aria-hidden
              className="absolute right-0 bottom-0 size-16 translate-x-1/4 translate-y-1/4 rounded-full bg-orange-500/25 blur-2xl"
            />
            <LogoMark className="relative size-20 rounded-[1.1rem] shadow-2xl ring-1 ring-zinc-800" />
          </div>
          <p className="text-sm font-medium text-zinc-400">Error tracking and observability</p>
          <p className="text-3xl leading-tight font-semibold tracking-tight text-balance">
            See what broke, where, and why. Built for small teams.
          </p>
        </div>
        <ul className="relative grid gap-6">
          {highlights.map(({ icon: Icon, title, text }) => (
            <li key={title} className="flex gap-4">
              <span className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-zinc-800 bg-zinc-900">
                <Icon className="size-4 text-zinc-300" />
              </span>
              <div className="grid gap-1">
                <p className="text-sm font-medium">{title}</p>
                <p className="text-sm text-zinc-400">{text}</p>
              </div>
            </li>
          ))}
        </ul>
        <p className="relative text-xs text-zinc-500">Open source · AGPL-3.0</p>
      </aside>
    </div>
  )
}
