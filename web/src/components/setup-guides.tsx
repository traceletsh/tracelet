import { ExternalLink } from 'lucide-react'
import type * as React from 'react'
import { useState } from 'react'
import { CodeBlock } from '@/components/code-block'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { SetupGuide } from '@/lib/sourcemaps'

// SetupGuides shows one guide at a time, with tabs to switch to the others when there are any.
export function SetupGuides({
  guides,
  label,
  icon,
}: {
  guides: SetupGuide[]
  label: string
  icon?: (id: string) => React.ReactNode
}) {
  const [picked, setPicked] = useState<string | null>(null)
  const guide = guides.find((g) => g.id === picked) ?? guides[0]
  if (!guide) return null
  return (
    <Tabs value={guide.id} onValueChange={setPicked} className="gap-6">
      {guides.length > 1 && (
        <TabsList
          aria-label={label}
          className="h-auto max-w-full flex-wrap justify-start group-data-[orientation=horizontal]/tabs:h-auto"
        >
          {guides.map((g) => (
            <TabsTrigger key={g.id} value={g.id} className="h-8 flex-none px-3">
              {icon?.(g.id)}
              {g.label}
            </TabsTrigger>
          ))}
        </TabsList>
      )}
      {guides.map((g) => (
        <TabsContent key={g.id} value={g.id} className="grid gap-6">
          <ol className="grid gap-6">
            {g.steps.map((step, i) => (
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
          {g.docs_url && (
            <div>
              <Button asChild variant="outline" size="sm">
                <a href={g.docs_url} target="_blank" rel="noreferrer">
                  SDK documentation <ExternalLink />
                </a>
              </Button>
            </div>
          )}
        </TabsContent>
      ))}
    </Tabs>
  )
}
