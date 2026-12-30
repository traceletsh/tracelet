import { useState } from 'react'
import { CodeBlock } from '@/components/code-block'
import type { SetupGuide } from '@/lib/sourcemaps'
import { cn } from '@/lib/utils'

// SetupGuides shows one guide at a time, with tabs to switch to the others.
export function SetupGuides({ guides, label }: { guides: SetupGuide[]; label: string }) {
  const [picked, setPicked] = useState<string | null>(null)
  const guide = guides.find((g) => g.id === picked) ?? guides[0]
  if (!guide) return null
  return (
    <>
      <div className="flex flex-wrap gap-2" role="tablist" aria-label={label}>
        {guides.map((g) => (
          <button
            key={g.id}
            type="button"
            role="tab"
            aria-selected={g.id === guide.id}
            onClick={() => setPicked(g.id)}
            className={cn(
              'rounded-md border px-2.5 py-1.5 text-sm transition-colors outline-none hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50',
              g.id === guide.id && 'border-primary bg-accent font-medium',
            )}
          >
            {g.label}
          </button>
        ))}
      </div>
      <ol className="grid gap-6">
        {guide.steps.map((step, i) => (
          <li key={step.title} className="grid min-w-0 gap-3">
            <div className="flex items-start gap-3">
              <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium">
                {i + 1}
              </span>
              <div className="grid gap-0.5">
                <h3 className="text-sm font-medium">{step.title}</h3>
                {step.description && (
                  <p className="text-sm text-muted-foreground">{step.description}</p>
                )}
              </div>
            </div>
            <CodeBlock code={step.code} language={step.language} />
          </li>
        ))}
      </ol>
    </>
  )
}
