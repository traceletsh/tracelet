import { Sparkline } from '@/components/issues/issue-bits'
import { PlatformIcon } from '@/components/platform-icon'
import type { LogPattern } from '@/lib/logs'
import { formatDateTime, timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'
import { LevelTag } from './level'

// PatternText shows the parts of a message that vary, such as {} or %s, apart from the rest.
export function PatternText({ pattern }: { pattern: string }) {
  const parts = pattern.split(/(\{[^{}\s]*\}|%[sdifr])/)
  return (
    <>
      {parts.map((p, i) =>
        i % 2 ? (
          // biome-ignore lint/suspicious/noArrayIndexKey: parts are positional
          <span key={i} className="rounded bg-muted px-1 text-muted-foreground">
            {p}
          </span>
        ) : (
          p
        ),
      )}
    </>
  )
}

// PatternList shows records grouped by message, most frequent first, each with its trend.
export function PatternList({
  patterns,
  bucketSeconds,
  start,
  onPick,
}: {
  patterns: LogPattern[]
  bucketSeconds: number
  start: string | null
  onPick: (p: LogPattern) => void
}) {
  const describe = (i: number, n: number) => {
    if (!start) return `${n}`
    const t = new Date(Date.parse(start) + i * bucketSeconds * 1000)
    const when = t.toLocaleString(
      undefined,
      bucketSeconds >= 86400
        ? { month: 'short', day: 'numeric' }
        : { weekday: 'short', hour: 'numeric', minute: '2-digit' },
    )
    return `${when}: ${n.toLocaleString()}`
  }
  return (
    <ul className="divide-y">
      {patterns.map((p) => {
        const failed = p.level === 'error' || p.level === 'fatal'
        return (
          <li key={`${p.project.id}-${p.pattern}`} className="relative">
            {failed && <span className="absolute inset-y-0 left-0 w-[3px] bg-red-500" />}
            <button
              type="button"
              onClick={() => onPick(p)}
              className="flex w-full items-center gap-4 px-4 py-2.5 text-left hover:bg-muted/40 focus-visible:bg-muted/40 focus-visible:outline-none"
            >
              <LevelTag level={p.level} />
              <div className="grid min-w-0 flex-1 gap-0.5">
                <span className="truncate font-mono text-[13px]" title={p.sample}>
                  <PatternText pattern={p.pattern} />
                </span>
                <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                  <PlatformIcon platform={p.project.platform} className="size-4 rounded-sm p-0.5" />
                  {p.project.slug}
                  <span title={formatDateTime(p.last_seen)}>· last {timeAgo(p.last_seen)}</span>
                </span>
              </div>
              <Sparkline
                values={p.series}
                label={`${p.pattern} over time`}
                describe={describe}
                className={cn('hidden sm:block', failed ? 'text-red-500' : 'text-brand')}
              />
              <span className="w-16 shrink-0 text-right text-sm tabular-nums">
                {p.count.toLocaleString()}
              </span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}
