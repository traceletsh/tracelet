import { useState } from 'react'
import { cn } from '@/lib/utils'

export interface Bar {
  value: number
  // tick labels the bar under the chart; title names it in full in the tooltip.
  tick: string
  title: string
}

// axisMax rounds the largest value up to 1, 2 or 5 times a power of ten, so the axis reads in
// round numbers.
export function axisMax(max: number): number {
  if (max <= 1) return 1
  const power = 10 ** Math.floor(Math.log10(max))
  for (const step of [1, 2, 5, 10]) {
    if (step * power >= max) return step * power
  }
  return 10 * power
}

export function axisTicks(top: number): number[] {
  return top % 2 === 0 ? [0, top / 2, top] : [0, top]
}

// BarChart draws counts as bars with a labelled axis. Each bar shows its count on hover, and
// screen readers read every bar's label.
export function BarChart({
  bars,
  label,
  unit,
  format = (n) => n.toLocaleString(),
  className,
}: {
  bars: Bar[]
  label: string
  // unit names what is counted, singular and plural, for the tooltip.
  unit: [string, string]
  format?: (n: number) => string
  className?: string
}) {
  const [active, setActive] = useState<number | null>(null)
  const top = axisMax(Math.max(0, ...bars.map((b) => b.value)))
  const ticks = axisTicks(top)
  const at = (v: number) => `${(v / top) * 100}%`
  return (
    <figure
      aria-label={label}
      className={cn('grid grid-cols-[auto_1fr] grid-rows-[1fr_auto] gap-x-2', className)}
    >
      <div className="relative w-8 text-right text-[11px] text-muted-foreground tabular-nums">
        {ticks.map((t) => (
          <span key={t} className="absolute right-0 translate-y-1/2" style={{ bottom: at(t) }}>
            {format(t)}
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
        <div className="absolute inset-0 flex items-end">
          {bars.map((b, i) => (
            <div
              // biome-ignore lint/suspicious/noArrayIndexKey: bars are positional
              key={i}
              role="img"
              aria-label={`${b.title}: ${b.value} ${b.value === 1 ? unit[0] : unit[1]}`}
              onMouseEnter={() => setActive(i)}
              onMouseLeave={() => setActive(null)}
              className="group relative flex h-full min-w-0 flex-1 items-end justify-center"
            >
              <div
                className={cn(
                  'w-[70%] max-w-12 rounded-t-sm transition-colors',
                  b.value ? 'bg-primary group-hover:bg-primary/80' : 'bg-muted-foreground/20',
                  active === i && 'ring-2 ring-ring/50',
                )}
                style={{ height: b.value ? `max(2px, ${at(b.value)})` : '1px' }}
              />
              {active === i && (
                <div
                  role="tooltip"
                  style={{ bottom: `calc(${at(b.value)} + 6px)` }}
                  className={cn(
                    'pointer-events-none absolute z-10 rounded-md border bg-popover px-2 py-1 text-xs whitespace-nowrap text-popover-foreground shadow-md',
                    i < bars.length / 3 ? 'left-0' : i > (bars.length * 2) / 3 ? 'right-0' : '',
                  )}
                >
                  <span className="font-medium tabular-nums">{b.value.toLocaleString()}</span>{' '}
                  {b.value === 1 ? unit[0] : unit[1]}
                  <span className="text-muted-foreground"> · {b.title}</span>
                </div>
              )}
            </div>
          ))}
        </div>
      </div>
      <div />
      <div className="mt-1.5 flex text-[11px] text-muted-foreground">
        {bars.map((b, i) => (
          <span
            // biome-ignore lint/suspicious/noArrayIndexKey: labels follow the bars
            key={i}
            className={cn(
              'flex-1 truncate text-center',
              // Narrow screens keep only the ends; the tooltip still names every bar.
              i !== 0 && i !== bars.length - 1 && 'invisible sm:visible',
            )}
          >
            {b.tick}
          </span>
        ))}
      </div>
    </figure>
  )
}
