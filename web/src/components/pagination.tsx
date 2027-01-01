import { ChevronLeft, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'

// pageSearch reads a page number from the URL, leaving the first page out of it.
export function pageSearch(value: unknown): number | undefined {
  const n = Math.floor(Number(value))
  return n > 1 ? n : undefined
}

// pageItems lists the pages to offer: the first and last, the current one with its neighbours,
// and a gap wherever pages are skipped. A gap that would hide a single page shows that page.
export function pageItems(page: number, pages: number): (number | 'gap')[] {
  const shown = new Set([1, pages, page - 1, page, page + 1])
  if (page <= 4) for (let p = 2; p <= 5; p++) shown.add(p)
  if (page >= pages - 3) for (let p = pages - 4; p < pages; p++) shown.add(p)
  const sorted = [...shown].filter((p) => p >= 1 && p <= pages).sort((a, b) => a - b)
  const out: (number | 'gap')[] = []
  for (const p of sorted) {
    const prev = out.at(-1)
    if (typeof prev === 'number' && p - prev === 2) out.push(prev + 1)
    else if (typeof prev === 'number' && p - prev > 2) out.push('gap')
    out.push(p)
  }
  return out
}

export function Pagination({
  page,
  pages,
  total,
  size,
  onPage,
}: {
  page: number
  pages: number
  total: number
  size: number
  onPage: (page: number) => void
}) {
  if (pages <= 1) return null
  const from = (page - 1) * size + 1
  const to = Math.min(page * size, total)
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
      <p className="text-sm text-muted-foreground tabular-nums">
        {from.toLocaleString()}–{to.toLocaleString()} of {total.toLocaleString()}
      </p>
      <nav aria-label="Pages" className="flex items-center gap-1">
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Previous page"
          disabled={page <= 1}
          onClick={() => onPage(page - 1)}
        >
          <ChevronLeft />
        </Button>
        {pageItems(page, pages).map((p, i) =>
          p === 'gap' ? (
            // biome-ignore lint/suspicious/noArrayIndexKey: at most two gaps, fixed by position
            <span key={`gap-${i}`} className="w-6 text-center text-sm text-muted-foreground">
              …
            </span>
          ) : (
            <Button
              key={p}
              variant={p === page ? 'outline' : 'ghost'}
              size="sm"
              className="min-w-8 px-2 tabular-nums"
              aria-current={p === page ? 'page' : undefined}
              onClick={() => onPage(p)}
            >
              {p}
            </Button>
          ),
        )}
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Next page"
          disabled={page >= pages}
          onClick={() => onPage(page + 1)}
        >
          <ChevronRight />
        </Button>
      </nav>
    </div>
  )
}
