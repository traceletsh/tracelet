import { useState } from 'react'
import { axisMax, axisTicks } from '@/components/bar-chart'
import { formatDuration } from '@/lib/traces'
import type { ChartPeriod, UptimeBucket, UptimeStats } from '@/lib/uptime'
import { cn } from '@/lib/utils'

const periodMs: Record<ChartPeriod, number> = {
  '6h': 6 * 3600_000,
  '24h': 24 * 3600_000,
  '7d': 7 * 24 * 3600_000,
  '30d': 30 * 24 * 3600_000,
}

interface Slot {
  start: number
  bucket?: UptimeBucket
}

// slots lays the period out as back-to-back buckets ending now, so time reads evenly along the
// axis and a bucket without results shows as a gap.
export function slots(stats: UptimeStats, now: number): Slot[] {
  const step = stats.bucket * 1000
  const byStart = new Map(stats.buckets.map((b) => [Date.parse(b.start), b]))
  const last = Math.floor(now / step) * step
  const count = Math.round(periodMs[stats.period] / step)
  return Array.from({ length: count }, (_, i) => {
    const start = last - (count - 1 - i) * step
    return { start, bucket: byStart.get(start) }
  })
}

// ResponseChart draws the average response time of each bucket's passing checks as a bar, with
// a strip under the bars that marks the buckets where checks failed.
export function ResponseChart({ stats, className }: { stats: UptimeStats; className?: string }) {
  const [active, setActive] = useState<number | null>(null)
  const list = slots(stats, Date.now())
  const top = axisMax(Math.max(0, ...list.map((s) => s.bucket?.avg_ms ?? 0)))
  const ticks = axisTicks(top)
  const at = (v: number) => `${(v / top) * 100}%`
  const step = stats.bucket * 1000
  const when = (ms: number) =>
    new Date(ms).toLocaleString(
      undefined,
      periodMs[stats.period] <= periodMs['24h']
        ? { hour: 'numeric', minute: '2-digit' }
        : stats.period === '7d'
          ? { weekday: 'short', hour: 'numeric' }
          : { month: 'short', day: 'numeric' },
    )
  const range = (ms: number) => {
    const opts = { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' } as const
    const end = new Date(ms + step)
    return `${new Date(ms).toLocaleString(undefined, opts)} – ${
      step >= 24 * 3600_000
        ? end.toLocaleString(undefined, opts)
        : end.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
    }`
  }
  const describe = (s: Slot) =>
    s.bucket
      ? `${range(s.start)}: ${s.bucket.avg_ms !== null ? `${formatDuration(s.bucket.avg_ms)} on average, ` : ''}${s.bucket.checks} checks, ${s.bucket.failures} failed`
      : `${range(s.start)}: no checks`

  return (
    <div className={cn('grid gap-2', className)}>
      <div className="flex items-center gap-4 text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <span className="size-2 rounded-[2px] bg-foreground/40" />
          Average response time
        </span>
        <span className="flex items-center gap-1.5">
          <span className="size-2 rounded-[2px] bg-red-500" />
          Checks failed
        </span>
      </div>
      <figure
        aria-label="Response time over time"
        className="grid h-40 grid-cols-[auto_1fr] grid-rows-[1fr_auto_auto] gap-x-2"
      >
        <div className="relative w-12 text-right text-[11px] text-muted-foreground tabular-nums">
          {ticks.map((t) => (
            <span key={t} className="absolute right-0 translate-y-1/2" style={{ bottom: at(t) }}>
              {t ? formatDuration(t) : '0'}
            </span>
          ))}
        </div>
        <div className="relative min-h-0">
          {ticks.map((t) => (
            <div
              key={t}
              className={cn(
                'absolute inset-x-0 border-t',
                t === 0 ? 'border-border' : 'border-dashed',
              )}
              style={{ bottom: at(t) }}
            />
          ))}
          <div className="absolute inset-0 flex items-end sm:gap-[2px]">
            {list.map((s, i) => (
              <div
                key={s.start}
                role="img"
                aria-label={describe(s)}
                onMouseEnter={() => setActive(i)}
                onMouseLeave={() => setActive(null)}
                className="relative flex h-full min-w-0 flex-1 items-end"
              >
                {s.bucket?.avg_ms != null && (
                  <span
                    className={cn(
                      'block w-full rounded-t-[3px] bg-foreground/40',
                      active === i && 'bg-foreground/60',
                    )}
                    style={{ height: `max(2px, ${at(s.bucket.avg_ms)})` }}
                  />
                )}
                {active === i && (
                  <span
                    role="tooltip"
                    className={cn(
                      'pointer-events-none absolute bottom-full z-10 mb-1.5 grid gap-1 rounded-md border bg-popover px-2.5 py-1.5 text-left text-xs whitespace-nowrap text-popover-foreground shadow-md',
                      i < list.length / 3
                        ? 'left-0'
                        : i > (list.length * 2) / 3
                          ? 'right-0'
                          : 'left-1/2 -translate-x-1/2',
                    )}
                  >
                    <span className="text-muted-foreground">{range(s.start)}</span>
                    {s.bucket ? (
                      <>
                        <span className="flex gap-4">
                          Average
                          <span className="ml-auto font-medium tabular-nums">
                            {s.bucket.avg_ms !== null ? formatDuration(s.bucket.avg_ms) : '—'}
                          </span>
                        </span>
                        <span className="flex gap-4">
                          Checks
                          <span className="ml-auto font-medium tabular-nums">
                            {s.bucket.checks.toLocaleString()}
                          </span>
                        </span>
                        <span className="flex gap-4">
                          Failed
                          <span className="ml-auto font-medium tabular-nums">
                            {s.bucket.failures.toLocaleString()}
                          </span>
                        </span>
                      </>
                    ) : (
                      <span>No checks</span>
                    )}
                  </span>
                )}
              </div>
            ))}
          </div>
        </div>
        <div />
        <div className="mt-1 flex h-1.5 sm:gap-[2px]" aria-hidden>
          {list.map((s) => (
            <span
              key={s.start}
              className={cn(
                'min-w-0 flex-1 rounded-[1px]',
                !s.bucket ? 'bg-muted' : s.bucket.failures ? 'bg-red-500' : 'bg-emerald-500/40',
              )}
            />
          ))}
        </div>
        <div />
        <div className="mt-1.5 flex justify-between text-[11px] text-muted-foreground">
          <span>{when(list[0].start)}</span>
          <span>{when(list[Math.floor(list.length / 2)].start)}</span>
          <span>{when(list[list.length - 1].start)}</span>
        </div>
      </figure>
    </div>
  )
}
