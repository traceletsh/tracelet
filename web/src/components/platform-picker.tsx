import { PlatformIcon } from '@/components/platform-icon'
import { type Platform, platforms } from '@/lib/projects'
import { cn } from '@/lib/utils'

export function PlatformPicker({
  value,
  onChange,
  disabled,
  'aria-labelledby': labelledBy,
}: {
  value: Platform | null
  onChange: (platform: Platform) => void
  disabled?: boolean
  'aria-labelledby'?: string
}) {
  return (
    <div
      role="radiogroup"
      aria-labelledby={labelledBy}
      className="grid grid-cols-2 gap-2 sm:grid-cols-3"
    >
      {platforms.map((p) => {
        const checked = p.value === value
        return (
          // biome-ignore lint/a11y/useSemanticElements: a styled tile grid, not native radios
          <button
            key={p.value}
            type="button"
            role="radio"
            aria-checked={checked}
            disabled={disabled}
            onClick={() => onChange(p.value)}
            className={cn(
              'flex items-center gap-3 rounded-lg border p-3 text-left transition-colors outline-none hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50',
              checked && 'border-primary ring-1 ring-primary',
            )}
          >
            <PlatformIcon platform={p.value} className="size-8 p-1" />
            <span className="grid min-w-0">
              <span className="truncate text-sm font-medium">{p.label}</span>
              <span className="truncate text-xs text-muted-foreground">{p.description}</span>
            </span>
          </button>
        )
      })}
    </div>
  )
}
