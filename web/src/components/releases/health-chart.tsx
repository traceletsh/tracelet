import { axisMax, axisTicks } from '@/components/bar-chart'
import type { HealthBar } from '@/lib/releases'
import { cn } from '@/lib/utils'

// HealthChart draws how many sessions or requests failed per hour or day. Each bar names its
// counts on hover, with the total it is out of.
export function HealthChart({
  bars,
  unit,
  byDay,
  className,
}: {
  bars: HealthBar[]
  unit: readonly [string, string]
  byDay: boolean
  className?: string
}) {
  const top = axisMax(Math.max(0, ...bars.map((b) => b.failed)))
  const ticks = axisTicks(top)
  const at = (v: number) => `${(v / top) * 100}%`
  const when = (t: number) =>
    new Date(t).toLocaleString(
      undefined,
      byDay ? { month: 'short', day: 'numeric' } : { hour: 'numeric' },
    )
  const title = (b: HealthBar) => {
    const label = new Date(b.start).toLocaleString(
      undefined,
      byDay
        ? { weekday: 'short', month: 'short', day: 'numeric' }
        : { weekday: 'short', hour: 'numeric' },
    )
    return `${label}: ${b.failed.toLocaleString()} of ${b.total.toLocaleString()} ${unit[b.total === 1 ? 0 : 1]} failed`
  }
  return (
    <figure
      aria-label={`Failed ${unit[1]} per ${byDay ? 'day' : 'hour'}`}
      className={cn('grid grid-cols-[auto_1fr] grid-rows-[1fr_auto] gap-x-2', className)}
    >
      <div className="relative w-8 text-right text-[11px] text-muted-foreground tabular-nums">
        {ticks.map((t) => (
          <span key={t} className="absolute right-0 translate-y-1/2" style={{ bottom: at(t) }}>
            {t.toLocaleString()}
          </span>
        ))}
      </div>
      <div className="relative min-h-0">
        {ticks.map((t) => (
          <div
            key={t}
            className="absolute inset-x-0 border-t border-dashed"
            style={{ bottom: at(t) }}
          />
        ))}
        <div className="absolute inset-0 flex items-end gap-[2px]">
          {bars.map((b) => (
            <div key={b.start} className="flex h-full flex-1 flex-col justify-end" title={title(b)}>
              {b.failed > 0 && (
                <div className="rounded-t-[3px] bg-red-500" style={{ height: at(b.failed) }} />
              )}
            </div>
          ))}
        </div>
      </div>
      <div />
      <div className="mt-2 flex justify-between text-[11px] text-muted-foreground">
        <span>{bars.length ? when(bars[0].start) : ''}</span>
        <span>{bars.length ? when(bars[Math.floor(bars.length / 2)].start) : ''}</span>
        <span>{bars.length ? when(bars[bars.length - 1].start) : ''}</span>
      </div>
    </figure>
  )
}
