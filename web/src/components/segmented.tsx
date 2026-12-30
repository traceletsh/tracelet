import type * as React from 'react'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { cn } from '@/lib/utils'

export type SegmentedOption<T extends string> = {
  value: T
  label: React.ReactNode
  disabled?: boolean
}

// Segmented picks one of a few options. It scrolls sideways when the options are wider than the
// screen, and clicking the chosen option again keeps it chosen.
export function Segmented<T extends string>({
  label,
  value,
  onValueChange,
  options,
  size = 'default',
  className,
}: {
  label: string
  value: T
  onValueChange: (value: T) => void
  options: readonly SegmentedOption<T>[]
  size?: 'default' | 'sm'
  className?: string
}) {
  return (
    <ToggleGroup
      type="single"
      spacing={1}
      aria-label={label}
      value={value}
      onValueChange={(v) => {
        if (v) onValueChange(v as T)
      }}
      className={cn(
        'max-w-full overflow-x-auto rounded-lg bg-muted [scrollbar-width:none]',
        size === 'sm' ? 'p-0.5' : 'p-1',
        className,
      )}
    >
      {options.map((o) => (
        <ToggleGroupItem
          key={o.value}
          value={o.value}
          disabled={o.disabled}
          className={cn(
            'text-muted-foreground hover:bg-transparent hover:text-foreground data-[state=on]:bg-background data-[state=on]:text-foreground data-[state=on]:shadow-sm',
            size === 'sm' ? 'h-6 px-2 text-xs' : 'h-8',
          )}
        >
          {o.label}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  )
}
