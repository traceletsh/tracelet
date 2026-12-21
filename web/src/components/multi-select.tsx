import { ChevronDown, X } from 'lucide-react'
import type { ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'

export interface Option {
  value: string
  label: string
  icon?: ReactNode
}

// MultiSelect picks any number of options; picking none means no filter, shown as allLabel.
// The × clears the choice. With search, the parent narrows the options to the text typed.
export function MultiSelect({
  name,
  allLabel,
  options,
  picked,
  onChange,
  search,
  emptyText = 'Nothing to choose from yet.',
  className,
}: {
  name: string
  allLabel: string
  options: Option[]
  picked: string[]
  onChange: (picked: string[]) => void
  search?: { value: string; onChange: (value: string) => void; placeholder: string }
  emptyText?: string
  className?: string
}) {
  // Picked values stay listed, so they can be unticked, even when the options leave them out.
  const shown = [
    ...picked
      .filter((v) => !options.some((o) => o.value === v))
      .map((v): Option => ({ value: v, label: v })),
    ...options,
  ]
  const labelOf = (v: string) => shown.find((o) => o.value === v)
  const toggle = (v: string) =>
    onChange(picked.includes(v) ? picked.filter((p) => p !== v) : [...picked, v])
  return (
    <div className={cn('relative', className)}>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="outline"
            size="sm"
            aria-label={name}
            className={cn(
              'w-full justify-start pr-8 font-normal',
              !picked.length && 'text-muted-foreground',
            )}
          >
            {picked.slice(0, 3).map((v) => {
              const icon = labelOf(v)?.icon
              return icon ? <span key={v}>{icon}</span> : null
            })}
            <span className="truncate">
              {!picked.length
                ? allLabel
                : picked.length <= 2
                  ? picked.map((v) => labelOf(v)?.label ?? v).join(', ')
                  : `${labelOf(picked[0])?.label ?? picked[0]} +${picked.length - 1}`}
            </span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-h-80 w-60 overflow-y-auto">
          {search && (
            <input
              // biome-ignore lint/a11y/noAutofocus: the menu opened to search it
              autoFocus
              value={search.value}
              onChange={(e) => search.onChange(e.target.value)}
              // The menu would take letters as jumps to items.
              onKeyDown={(e) => e.stopPropagation()}
              placeholder={search.placeholder}
              aria-label={search.placeholder}
              className="mb-1 h-8 w-full rounded-sm border-b bg-transparent px-2 text-sm outline-none placeholder:text-muted-foreground"
            />
          )}
          {shown.length ? (
            shown.map((o) => (
              <DropdownMenuCheckboxItem
                key={o.value}
                checked={picked.includes(o.value)}
                onSelect={(e) => e.preventDefault()}
                onCheckedChange={() => toggle(o.value)}
              >
                {o.icon}
                <span className="truncate">{o.label}</span>
              </DropdownMenuCheckboxItem>
            ))
          ) : (
            <DropdownMenuItem disabled>{emptyText}</DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {picked.length > 0 ? (
        <button
          type="button"
          onClick={() => onChange([])}
          aria-label={`Clear ${name.toLowerCase()} filter`}
          className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <X className="size-3.5" />
        </button>
      ) : (
        <ChevronDown className="pointer-events-none absolute top-1/2 right-2.5 size-4 -translate-y-1/2 text-muted-foreground opacity-50" />
      )}
    </div>
  )
}
