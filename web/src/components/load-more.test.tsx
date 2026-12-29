import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LoadMore } from './load-more'

describe('LoadMore', () => {
  afterEach(() => vi.unstubAllGlobals())

  function observeWith(intersecting: boolean) {
    const disconnect = vi.fn()
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        cb: IntersectionObserverCallback
        constructor(cb: IntersectionObserverCallback) {
          this.cb = cb
        }
        observe() {
          this.cb([{ isIntersecting: intersecting } as IntersectionObserverEntry], this as never)
        }
        disconnect = disconnect
      },
    )
    return disconnect
  }

  it('loads when the end of the list comes near', () => {
    observeWith(true)
    const onLoad = vi.fn()
    render(<LoadMore hasMore loading={false} onLoad={onLoad} />)
    expect(onLoad).toHaveBeenCalledOnce()
  })

  it('waits while a page is loading, and when there is nothing more', () => {
    observeWith(true)
    const onLoad = vi.fn()
    const { rerender } = render(<LoadMore hasMore loading onLoad={onLoad} />)
    expect(screen.getByText('Loading more…')).toBeInTheDocument()
    rerender(<LoadMore hasMore={false} loading={false} onLoad={onLoad} />)
    expect(onLoad).not.toHaveBeenCalled()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('keeps a button for keyboards', () => {
    observeWith(false)
    const onLoad = vi.fn()
    render(<LoadMore hasMore loading={false} onLoad={onLoad} />)
    expect(onLoad).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Load more' }))
    expect(onLoad).toHaveBeenCalledOnce()
  })
})
