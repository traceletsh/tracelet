import { Boxes } from 'lucide-react'
import go from '@/assets/platforms/go.svg'
import java from '@/assets/platforms/java.svg'
import javascript from '@/assets/platforms/javascript.svg'
import node from '@/assets/platforms/node.svg'
import python from '@/assets/platforms/python.svg'
import { cn } from '@/lib/utils'

// Logos come from Devicon (MIT, see assets/platforms/LICENSE). They load as images rather
// than inline SVG so their gradient ids cannot clash when several are on one page.
const logos: Record<string, string> = { javascript, node, python, go, java }

export function PlatformIcon({ platform, className }: { platform: string; className?: string }) {
  const logo = logos[platform]
  return (
    <span
      aria-hidden
      className={cn(
        'flex size-9 shrink-0 items-center justify-center rounded-md border bg-white p-1.5 dark:bg-zinc-100',
        !logo && 'bg-muted text-muted-foreground dark:bg-muted',
        className,
      )}
    >
      {logo ? (
        <img src={logo} alt="" className="size-full object-contain" />
      ) : (
        <Boxes className="size-full" />
      )}
    </span>
  )
}
