import { useState } from 'react'
import { axisMax, axisTicks } from '@/components/bar-chart'
import { type LogVolume, levelTotals } from '@/lib/logs'
import { cn } from '@/lib/utils'

const groups = [
  { key: 'errors', label: 'Errors', color: 'bg-red-500' },
  { key: 'warnings', label: 'Warnings', color: 'bg-amber-500' },
  { key: 'other', label: 'Other', color: 'bg-muted-foreground/35' },
] as const

// VolumeChart stacks each bucket's records: errors on top of warnings on top of the rest.
// Clicking a bar narrows the search to its time.
export function VolumeChart({
  volume,
  onSelect,
  className,
}: {
  volume: LogVolume
  onSelect?: (since: string, until: string) => void
  className?: string
}) {
  const [active, setActive] = useState<number | null>(null)
  const bars = volume.buckets.map((b) => ({ start: b.start, ...levelTotals(b.counts) }))
  const total = (b: (typeof bars)[number]) => b.errors + b.warnings + b.other
  const top = axisMax(Math.max(0, ...bars.map(total)))
  const ticks = axisTicks(top)
  const at = (v: number) => `${(v / top) * 100}%`
  const step = volume.bucket_seconds * 1000
  const short = step >= 24 * 3600_000
  const when = (iso: string) =>
    new Date(iso).toLocaleString(
      undefined,
      short
        ? { month: 'short', day: 'numeric' }
        : step >= 3600_000
          ? { weekday: 'short', hour: 'numeric' }
          : { hour: 'numeric', minute: '2-digit' },
    )
  const range = (iso: string) => {
    const start = new Date(iso)
    const end = new Date(start.getTime() + step)
    const time = { hour: 'numeric', minute: '2-digit' } as const
    return `${start.toLocaleString(undefined, { month: 'short', day: 'numeric', ...time })} – ${end.toLocaleTimeString(undefined, time)}`
  }
  return (
    <div className={cn('grid gap-2', className)}>
      <div className="flex items-center gap-4 text-xs text-muted-foreground">
        {groups.map((g) => (
          <span key={g.key} className="flex items-center gap-1.5">
            <span className={cn('size-2 rounded-[2px]', g.color)} />
            {g.label}
          </span>
        ))}
      </div>
      <figure
        aria-label="Log records over time"
        className="grid h-28 grid-cols-[auto_1fr] grid-rows-[1fr_auto] gap-x-2"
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
              className={cn(
                'absolute inset-x-0 border-t',
                t === 0 ? 'border-border' : 'border-dashed',
              )}
              style={{ bottom: at(t) }}
            />
          ))}
          <div className="absolute inset-0 flex items-end gap-[2px]">
            {bars.map((b, i) => {
              const n = total(b)
              const topKey = groups.find((g) => b[g.key] > 0)?.key
              const label = `${range(b.start)}: ${n.toLocaleString()} records, ${b.errors.toLocaleString()} errors, ${b.warnings.toLocaleString()} warnings`
              return (
                <button
                  key={b.start}
                  type="button"
                  aria-label={label}
                  disabled={!onSelect || !n}
                  onMouseEnter={() => setActive(i)}
                  onMouseLeave={() => setActive(null)}
                  onFocus={() => setActive(i)}
                  onBlur={() => setActive(null)}
                  onClick={() =>
                    onSelect?.(b.start, new Date(Date.parse(b.start) + step).toISOString())
                  }
                  className="relative flex h-full min-w-0 flex-1 flex-col justify-end gap-[2px] rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/50 enabled:cursor-pointer enabled:hover:bg-muted/60"
                >
                  {groups.map(
                    (g) =>
                      b[g.key] > 0 && (
                        <span
                          key={g.key}
                          className={cn(
                            'block w-full shrink-0',
                            g.color,
                            g.key === topKey && 'rounded-t-[3px]',
                          )}
                          style={{ height: `max(2px, ${at(b[g.key])})` }}
                        />
                      ),
                  )}
                  {active === i && (
                    <span
                      role="tooltip"
                      className={cn(
                        'pointer-events-none absolute bottom-full z-10 mb-1.5 grid gap-1 rounded-md border bg-popover px-2.5 py-1.5 text-left text-xs whitespace-nowrap text-popover-foreground shadow-md',
                        i < bars.length / 3
                          ? 'left-0'
                          : i > (bars.length * 2) / 3
                            ? 'right-0'
                            : 'left-1/2 -translate-x-1/2',
                      )}
                    >
                      <span className="text-muted-foreground">{range(b.start)}</span>
                      {groups.map((g) => (
                        <span key={g.key} className="flex items-center gap-1.5">
                          <span className={cn('size-2 rounded-[2px]', g.color)} />
                          {g.label}
                          <span className="ml-auto pl-4 font-medium tabular-nums">
                            {b[g.key].toLocaleString()}
                          </span>
                        </span>
                      ))}
                    </span>
                  )}
                </button>
              )
            })}
          </div>
        </div>
        <div />
        <div className="mt-1.5 flex justify-between text-[11px] text-muted-foreground">
          <span>{bars.length ? when(bars[0].start) : ''}</span>
          <span>{bars.length ? when(bars[Math.floor(bars.length / 2)].start) : ''}</span>
          <span>{bars.length ? when(bars[bars.length - 1].start) : ''}</span>
        </div>
      </figure>
    </div>
  )
}
