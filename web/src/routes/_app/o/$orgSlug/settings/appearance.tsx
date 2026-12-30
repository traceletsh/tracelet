import { createFileRoute } from '@tanstack/react-router'
import { Check } from 'lucide-react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { setTheme, type Theme, themes, useTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/settings/appearance')({
  staticData: {
    crumbs: () => [{ label: 'Appearance' }],
  },
  component: AppearanceSettings,
})

const descriptions: Record<Theme, string> = {
  system: "Follows your browser's light or dark setting",
  light: 'Always light',
  dark: 'Always dark',
}

function AppearanceSettings() {
  const { theme } = useTheme()
  return (
    <Card>
      <CardHeader>
        <CardTitle>Theme</CardTitle>
        <CardDescription>
          Only for you, in this browser. Other people in the organization keep their own.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <fieldset className="grid gap-3 sm:grid-cols-3">
          <legend className="sr-only">Theme</legend>
          {themes.map((t) => (
            <label
              key={t.value}
              className={cn(
                'group grid cursor-pointer gap-3 rounded-lg border p-3 transition-colors hover:bg-muted/40 has-[:focus-visible]:ring-[3px] has-[:focus-visible]:ring-ring/50',
                theme === t.value && 'border-primary ring-1 ring-primary',
              )}
            >
              <input
                type="radio"
                name="theme"
                value={t.value}
                checked={theme === t.value}
                onChange={() => setTheme(t.value)}
                className="sr-only"
              />
              <ThemePreview theme={t.value} />
              <span className="flex items-start justify-between gap-2">
                <span className="grid gap-0.5">
                  <span className="text-sm font-medium">{t.label}</span>
                  <span className="text-xs text-muted-foreground">{descriptions[t.value]}</span>
                </span>
                <Check
                  className={cn('size-4 shrink-0 text-primary', theme !== t.value && 'invisible')}
                />
              </span>
            </label>
          ))}
        </fieldset>
      </CardContent>
    </Card>
  )
}

// ThemePreview sketches a page in the theme; the system one shows both halves.
function ThemePreview({ theme }: { theme: Theme }) {
  if (theme === 'system') {
    return (
      <div className="relative h-20 overflow-hidden rounded-md border" aria-hidden>
        <MiniPage dark={false} />
        <div className="absolute inset-0 [clip-path:polygon(100%_0,100%_100%,0_100%)]">
          <MiniPage dark />
        </div>
      </div>
    )
  }
  return (
    <div className="h-20 overflow-hidden rounded-md border" aria-hidden>
      <MiniPage dark={theme === 'dark'} />
    </div>
  )
}

function MiniPage({ dark }: { dark: boolean }) {
  return (
    <div className={cn('flex size-full', dark ? 'bg-zinc-950' : 'bg-white')}>
      <div className={cn('w-1/4 space-y-1.5 p-2', dark ? 'bg-zinc-900' : 'bg-zinc-100')}>
        <div className={cn('h-1.5 w-3/4 rounded-full', dark ? 'bg-zinc-700' : 'bg-zinc-300')} />
        <div className={cn('h-1.5 w-1/2 rounded-full', dark ? 'bg-zinc-700' : 'bg-zinc-300')} />
      </div>
      <div className="flex-1 space-y-1.5 p-2">
        <div className={cn('h-2 w-1/2 rounded-full', dark ? 'bg-zinc-600' : 'bg-zinc-400')} />
        <div className={cn('h-1.5 w-5/6 rounded-full', dark ? 'bg-zinc-800' : 'bg-zinc-200')} />
        <div className={cn('h-1.5 w-2/3 rounded-full', dark ? 'bg-zinc-800' : 'bg-zinc-200')} />
        <div className="flex gap-1 pt-1">
          <div className="h-3 w-6 rounded-sm bg-red-500/80" />
          <div className={cn('h-3 w-6 rounded-sm', dark ? 'bg-zinc-800' : 'bg-zinc-200')} />
        </div>
      </div>
    </div>
  )
}
