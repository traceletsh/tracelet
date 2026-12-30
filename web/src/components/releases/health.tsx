import { ArrowDownRight, ArrowUpRight } from 'lucide-react'
import { formatRate } from '@/lib/releases'
import { cn } from '@/lib/utils'

// Below these, a release needs a look: most failures then reach users who notice.
export const healthyRate = 0.99
export const poorRate = 0.95

function grade(rate: number) {
  if (rate < poorRate) return { label: 'Poor', dot: 'bg-red-500' }
  if (rate < healthyRate) return { label: 'Fair', dot: 'bg-amber-500' }
  return { label: 'Good', dot: 'bg-emerald-500' }
}

// CrashFree shows a crash-free rate with a dot that grades it; the grade is named on hover and
// to screen readers, so it does not rest on colour.
export function CrashFree({ rate, className }: { rate: number | null; className?: string }) {
  if (rate === null) {
    return <span className={cn('text-sm text-muted-foreground', className)}>—</span>
  }
  const g = grade(rate)
  return (
    <span
      className={cn('inline-flex items-center gap-1.5 text-sm font-medium tabular-nums', className)}
      title={g.label}
    >
      <span className={cn('size-2 shrink-0 rounded-full', g.dot)} />
      <span className="sr-only">{g.label}:</span>
      {formatRate(rate)}
    </span>
  )
}

// Delta shows the change from the previous release in percentage points.
export function Delta({ points }: { points: number | null }) {
  if (points === null || Math.abs(points) < 0.005) return null
  const better = points > 0
  const Arrow = better ? ArrowUpRight : ArrowDownRight
  const size = Math.abs(points)
  return (
    <span
      className={cn(
        'inline-flex items-center gap-0.5 rounded-full px-1.5 py-0.5 text-xs font-medium tabular-nums',
        better
          ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
          : 'bg-red-500/10 text-red-700 dark:text-red-400',
      )}
      title={`${better ? 'Up' : 'Down'} ${size.toFixed(2)} percentage points from the previous release`}
    >
      <Arrow className="size-3" />
      {size < 0.1 ? size.toFixed(2) : size.toFixed(1)}
    </span>
  )
}
