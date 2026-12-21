import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { axisMax, axisTicks, BarChart } from './bar-chart'

describe('axis', () => {
  it('rounds the top up to 1, 2 or 5 times a power of ten', () => {
    expect([0, 1, 3, 7, 10, 11, 180, 4200].map(axisMax)).toEqual([1, 1, 5, 10, 10, 20, 200, 5000])
  })

  it('adds a middle tick when it is a whole number', () => {
    expect(axisTicks(10)).toEqual([0, 5, 10])
    expect(axisTicks(5)).toEqual([0, 5])
  })
})

describe('BarChart', () => {
  const bars = [
    { value: 3, tick: 'Dec 8', title: 'Mon, Dec 8' },
    { value: 1, tick: 'Today', title: 'today' },
  ]

  it('labels the axis and names each bar', () => {
    render(<BarChart bars={bars} label="Events" unit={['event', 'events']} />)
    expect(screen.getByText('5')).toBeTruthy()
    expect(screen.getByRole('img', { name: 'Mon, Dec 8: 3 events' })).toBeTruthy()
    expect(screen.getByRole('img', { name: 'today: 1 event' })).toBeTruthy()
  })

  it('shows the count of the bar under the pointer', () => {
    render(<BarChart bars={bars} label="Events" unit={['event', 'events']} />)
    expect(screen.queryByRole('tooltip')).toBeNull()
    fireEvent.mouseEnter(screen.getByRole('img', { name: 'Mon, Dec 8: 3 events' }))
    expect(screen.getByRole('tooltip').textContent).toBe('3 events · Mon, Dec 8')
    fireEvent.mouseLeave(screen.getByRole('img', { name: 'Mon, Dec 8: 3 events' }))
    expect(screen.queryByRole('tooltip')).toBeNull()
  })
})
