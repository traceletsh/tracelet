import type * as React from 'react'
import { Badge } from '@/components/ui/badge'
import type { IssuePriority, IssueStatus, Level } from '@/lib/issues'
import { formatValue } from '@/lib/issues'
import { cn } from '@/lib/utils'

const levelColors: Record<Level, string> = {
  fatal: 'bg-red-700',
  error: 'bg-red-500',
  warning: 'bg-amber-500',
  info: 'bg-sky-500',
  debug: 'bg-muted-foreground/60',
}

export function LevelMark({ level, className }: { level: Level; className?: string }) {
  return (
    <span
      title={level}
      className={cn(
        'inline-block shrink-0 rounded-full',
        levelColors[level] ?? levelColors.error,
        className,
      )}
    />
  )
}

export function LevelBadge({ level }: { level: Level }) {
  return (
    <Badge variant="outline" className="gap-1.5 capitalize">
      <LevelMark level={level} className="size-2" />
      {level}
    </Badge>
  )
}

const priorityStyles: Record<IssuePriority, { bars: number; color: string }> = {
  high: { bars: 3, color: 'text-red-600 dark:text-red-400' },
  medium: { bars: 2, color: 'text-amber-600 dark:text-amber-400' },
  low: { bars: 1, color: 'text-muted-foreground' },
}

// PriorityIcon draws priority as rising bars, filled up to its height, like a signal meter.
export function PriorityIcon({
  priority,
  className,
}: {
  priority: IssuePriority
  className?: string
}) {
  const { bars, color } = priorityStyles[priority] ?? priorityStyles.medium
  return (
    <svg viewBox="0 0 12 12" aria-hidden="true" className={cn('size-3 shrink-0', color, className)}>
      {[0, 1, 2].map((i) => (
        <rect
          key={i}
          x={i * 4 + 0.5}
          y={8 - i * 3.5}
          width={3}
          height={4 + i * 3.5}
          rx={0.75}
          fill="currentColor"
          opacity={i < bars ? 1 : 0.25}
        />
      ))}
    </svg>
  )
}

export function PriorityLabel({ priority }: { priority: IssuePriority }) {
  return (
    <span className="inline-flex items-center gap-1.5 capitalize">
      <PriorityIcon priority={priority} />
      {priority}
    </span>
  )
}

const statusLabels: Record<IssueStatus, string> = {
  unresolved: 'Unresolved',
  resolved: 'Resolved',
  ignored: 'Ignored',
}

export function StatusBadge({ status }: { status: IssueStatus }) {
  return (
    <Badge
      variant={status === 'unresolved' ? 'outline' : 'secondary'}
      className={cn(
        status === 'resolved' && 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400',
      )}
    >
      {statusLabels[status]}
    </Badge>
  )
}

// Sparkline draws counts as bars, oldest first. describe labels each bar for its tooltip.
export function Sparkline({
  values,
  label,
  describe,
  className,
}: {
  values: number[]
  label: string
  describe?: (index: number, value: number) => string
  className?: string
}) {
  const max = Math.max(1, ...values)
  const width = 100 / Math.max(1, values.length)
  return (
    <svg
      viewBox="0 0 100 24"
      preserveAspectRatio="none"
      role="img"
      aria-label={label}
      className={cn('h-6 w-24 text-primary', className)}
    >
      {values.map((v, i) => {
        const h = v === 0 ? 1 : Math.max(2, (v / max) * 24)
        return (
          <rect
            // biome-ignore lint/suspicious/noArrayIndexKey: bars are positional
            key={i}
            x={i * width + width * 0.15}
            width={width * 0.7}
            y={24 - h}
            height={h}
            className={v ? 'fill-current' : 'fill-muted-foreground/25'}
          >
            {describe && <title>{describe(i, v)}</title>}
          </rect>
        )
      })}
    </svg>
  )
}

// KeyValues lists pairs as a two-column table; values that are not strings show as JSON.
export function KeyValues({
  entries,
  className,
}: {
  entries: [string, unknown][]
  className?: string
}) {
  const shown = entries.filter(([, v]) => v !== undefined && v !== null && v !== '')
  if (!shown.length) return null
  return (
    <dl
      className={cn(
        'grid grid-cols-[minmax(6rem,max-content)_1fr] gap-x-4 gap-y-1.5 text-sm',
        className,
      )}
    >
      {shown.map(([k, v]) => (
        <KeyValue key={k} name={k}>
          {formatValue(v)}
        </KeyValue>
      ))}
    </dl>
  )
}

function KeyValue({ name, children }: { name: string; children: React.ReactNode }) {
  return (
    <>
      <dt className="truncate text-muted-foreground" title={name}>
        {name}
      </dt>
      <dd className="min-w-0 font-mono text-[13px] break-words whitespace-pre-wrap">{children}</dd>
    </>
  )
}

export function Section({
  title,
  action,
  children,
}: {
  title: string
  action?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <section className="grid gap-3">
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-sm font-semibold tracking-tight">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}
