import { BellOff, CircleAlert, CircleCheck, CircleDashed, Clock, LoaderCircle } from 'lucide-react'
import { type MonitorState, type Run, type RunStatus, runStatusLabels } from '@/lib/monitors'
import { formatDateTime } from '@/lib/time'
import { formatDuration } from '@/lib/traces'
import { cn } from '@/lib/utils'

const runColors: Record<RunStatus, string> = {
  ok: 'bg-emerald-500',
  error: 'bg-red-500',
  timeout: 'bg-red-500',
  missed: 'bg-amber-500',
  in_progress: 'bg-sky-500',
}

export function runTitle(run: Run): string {
  const parts = [runStatusLabels[run.status], formatDateTime(run.started_at)]
  if (run.duration_ms !== null) parts.push(formatDuration(run.duration_ms))
  if (run.release) parts.push(run.release)
  return parts.join(' · ')
}

// RunTimeline draws a job's last runs as ticks, oldest on the left, padded on the left so
// the newest run always sits at the same place.
export function RunTimeline({ runs, slots = 30 }: { runs: Run[]; slots?: number }) {
  const shown = runs.slice(0, slots).reverse()
  return (
    <div className="flex h-6 items-stretch gap-[2px]" role="img" aria-label={timelineLabel(runs)}>
      {Array.from({ length: slots - shown.length }, (_, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: empty slots have no identity
        <span key={`empty-${i}`} className="w-1.5 shrink-0 rounded-[2px] bg-muted" />
      ))}
      {shown.map((run) => (
        <span
          key={run.id}
          title={runTitle(run)}
          className={cn('w-1.5 shrink-0 rounded-[2px]', runColors[run.status])}
        />
      ))}
    </div>
  )
}

function timelineLabel(runs: Run[]) {
  if (!runs.length) return 'No runs yet'
  const failed = runs.filter((r) => r.status !== 'ok' && r.status !== 'in_progress').length
  return `Last ${runs.length} runs, ${failed} failed`
}

export function RunStatusLabel({ status }: { status: RunStatus }) {
  const Icon = {
    ok: CircleCheck,
    error: CircleAlert,
    timeout: Clock,
    missed: CircleDashed,
    in_progress: LoaderCircle,
  }[status]
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 text-sm',
        status === 'ok' && 'text-emerald-700 dark:text-emerald-400',
        (status === 'error' || status === 'timeout') && 'text-red-600 dark:text-red-400',
        status === 'missed' && 'text-amber-700 dark:text-amber-400',
        status === 'in_progress' && 'text-sky-700 dark:text-sky-400',
      )}
    >
      <Icon className={cn('size-3.5', status === 'in_progress' && 'animate-spin')} />
      {runStatusLabels[status]}
    </span>
  )
}

const stateLabels: Record<MonitorState, string> = {
  ok: 'Healthy',
  failing: 'Failing',
  pending: 'Waiting',
}

export function MonitorStateBadge({ state, muted }: { state: MonitorState; muted?: boolean }) {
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
        <span title="Muted: failures are recorded without alerts">
          <BellOff className="size-3.5 text-muted-foreground" aria-label="Muted" />
        </span>
      )}
    </span>
  )
}
