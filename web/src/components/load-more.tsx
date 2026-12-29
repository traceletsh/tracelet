import { LoaderCircle } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { Button } from '@/components/ui/button'

// LoadMore asks for the next page as the end of a list scrolls near, well before it is
// reached, so scrolling rarely has to wait. The button stays for keyboards and for retrying
// after a failed load.
export function LoadMore({
  hasMore,
  loading,
  onLoad,
}: {
  hasMore: boolean
  loading: boolean
  onLoad: () => void
}) {
  const sentinel = useRef<HTMLDivElement>(null)
  const load = useRef(onLoad)
  load.current = onLoad

  useEffect(() => {
    const el = sentinel.current
    if (!el || !hasMore || loading || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) load.current()
      },
      { rootMargin: '600px 0px' },
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [hasMore, loading])

  if (!hasMore) return null
  return (
    <div ref={sentinel} className="flex h-10 items-center justify-center">
      {loading ? (
        <span className="flex items-center gap-2 text-sm text-muted-foreground" aria-live="polite">
          <LoaderCircle className="size-4 animate-spin" /> Loading more…
        </span>
      ) : (
        <Button variant="ghost" size="sm" onClick={onLoad}>
          Load more
        </Button>
      )}
    </div>
  )
}
