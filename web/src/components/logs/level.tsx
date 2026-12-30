import { type LogLevel, levelLabels } from '@/lib/logs'
import { cn } from '@/lib/utils'

// Errors and warnings get the status colors; the rest stay quiet, so problems stand out.
export const levelColors: Record<LogLevel, string> = {
  trace: 'bg-muted-foreground/30',
  debug: 'bg-muted-foreground/30',
  info: 'bg-sky-500',
  warn: 'bg-amber-500',
  error: 'bg-red-500',
  fatal: 'bg-red-700 dark:bg-red-400',
}

const textColors: Record<LogLevel, string> = {
  trace: 'text-muted-foreground',
  debug: 'text-muted-foreground',
  info: 'text-muted-foreground',
  warn: 'text-amber-700 dark:text-amber-400',
  error: 'text-red-600 dark:text-red-400',
  fatal: 'text-red-700 dark:text-red-400',
}

// LevelTag names a record's level next to a colored mark. Narrow screens keep only the mark,
// with the name left for screen readers and the time and message given the room.
export function LevelTag({ level, className }: { level: LogLevel; className?: string }) {
  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center gap-1.5 text-xs font-medium sm:w-16',
        textColors[level],
        className,
      )}
    >
      <span className={cn('size-2 shrink-0 rounded-full', levelColors[level])} />
      <span className="sr-only sm:not-sr-only">{levelLabels[level]}</span>
    </span>
  )
}
