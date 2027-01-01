import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Pagination, pageItems, pageSearch } from './pagination'

describe('pageItems', () => {
  it('shows every page when there are few', () => {
    expect(pageItems(1, 1)).toEqual([1])
    expect(pageItems(3, 7)).toEqual([1, 2, 3, 4, 5, 6, 7])
  })

  it('skips pages far from the current one', () => {
    expect(pageItems(1, 20)).toEqual([1, 2, 3, 4, 5, 'gap', 20])
    expect(pageItems(10, 20)).toEqual([1, 'gap', 9, 10, 11, 'gap', 20])
    expect(pageItems(20, 20)).toEqual([1, 'gap', 16, 17, 18, 19, 20])
    expect(pageItems(5, 20)).toEqual([1, 'gap', 4, 5, 6, 'gap', 20])
  })
})

describe('Pagination', () => {
  it('says which results show and moves between pages', () => {
    const onPage = vi.fn()
    render(<Pagination page={2} pages={3} total={45} size={20} onPage={onPage} />)
    expect(screen.getByText('21–40 of 45')).toBeTruthy()
    expect(screen.getByRole('button', { name: '2' }).getAttribute('aria-current')).toBe('page')
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    fireEvent.click(screen.getByRole('button', { name: '1' }))
    expect(onPage.mock.calls).toEqual([[3], [1]])
  })

  it('hides itself with one page', () => {
    const { container } = render(
      <Pagination page={1} pages={1} total={5} size={20} onPage={() => {}} />,
    )
    expect(container.innerHTML).toBe('')
  })
})

describe('pageSearch', () => {
  it('keeps pages after the first', () => {
    expect(pageSearch('3')).toBe(3)
    expect(pageSearch(2.7)).toBe(2)
    expect(pageSearch('1')).toBeUndefined()
    expect(pageSearch('x')).toBeUndefined()
    expect(pageSearch(undefined)).toBeUndefined()
  })
})
