import { BellOff, CircleAlert, CircleCheck, Pause } from 'lucide-react'
import { formatDateTime } from '@/lib/time'
import { formatDuration } from '@/lib/traces'
import { reasonLabels, type UptimeResult, type UptimeState } from '@/lib/uptime'
import { cn } from '@/lib/utils'

export function resultTitle(r: UptimeResult): string {
  const parts = r.ok ? ['OK'] : ['Failed', reasonLabels[r.reason ?? 'connection']]
  parts.push(formatDateTime(r.checked_at))
  if (r.status_code) parts.push(String(r.status_code))
  parts.push(formatDuration(r.duration_ms))
  return parts.join(' · ')
}

// ResultTimeline draws a check's last results as ticks, oldest on the left, padded on the left
// so the newest always sits at the same place.
export function ResultTimeline({
  results,
  slots = 30,
}: {
  results: UptimeResult[]
  slots?: number
}) {
  const shown = results.slice(0, slots).reverse()
  const failed = results.filter((r) => !r.ok).length
  return (
    <div
      className="flex h-6 items-stretch gap-[2px]"
      role="img"
      aria-label={
        results.length ? `Last ${results.length} checks, ${failed} failed` : 'Not checked yet'
      }
    >
      {Array.from({ length: slots - shown.length }, (_, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: empty slots have no identity
        <span key={`empty-${i}`} className="w-1.5 shrink-0 rounded-[2px] bg-muted" />
      ))}
      {shown.map((r) => (
        <span
          key={r.id}
          title={resultTitle(r)}
          className={cn('w-1.5 shrink-0 rounded-[2px]', r.ok ? 'bg-emerald-500' : 'bg-red-500')}
        />
      ))}
    </div>
  )
}

export function ResultLabel({ result }: { result: UptimeResult }) {
  const Icon = result.ok ? CircleCheck : CircleAlert
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 text-sm whitespace-nowrap',
        result.ok ? 'text-emerald-700 dark:text-emerald-400' : 'text-red-600 dark:text-red-400',
      )}
    >
      <Icon className="size-3.5" />
      {result.ok ? 'OK' : 'Failed'}
    </span>
  )
}

const stateLabels: Record<UptimeState, string> = {
  ok: 'Up',
  failing: 'Down',
  pending: 'Waiting',
}

export function UptimeStateBadge({
  state,
  muted,
  paused,
}: {
  state: UptimeState
  muted?: boolean
  paused?: boolean
}) {
  if (paused) {
    return (
      <span className="inline-flex h-6 items-center gap-1.5 rounded-md border px-2 text-xs font-medium text-muted-foreground">
        <Pause className="size-3" />
        Paused
      </span>
    )
  }
  return (
    <span className="inline-flex items-center gap-2">
      <span
        className={cn(
          'inline-flex h-6 items-center gap-1.5 rounded-md border px-2 text-xs font-medium',
          state === 'ok' &&
            'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
          state === 'failing' && 'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-400',
          state === 'pending' && 'text-muted-foreground',
        )}
      >
        <span
          className={cn(
            'size-1.5 rounded-full',
            state === 'ok' && 'bg-emerald-500',
            state === 'failing' && 'bg-red-500',
            state === 'pending' && 'bg-muted-foreground/50',
          )}
        />
        {stateLabels[state]}
      </span>
      {muted && (
        <span title="Muted: downtime is recorded without alerts">
          <BellOff className="size-3.5 text-muted-foreground" aria-label="Muted" />
        </span>
      )}
    </span>
  )
}
