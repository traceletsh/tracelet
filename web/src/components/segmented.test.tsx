import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Segmented } from './segmented'

describe('Segmented', () => {
  const options = [
    { value: 'logs', label: 'Logs' },
    { value: 'patterns', label: 'Patterns' },
  ] as const

  it('picks another option, and keeps the chosen one when it is clicked again', () => {
    const onValueChange = vi.fn()
    render(<Segmented label="View" value="logs" onValueChange={onValueChange} options={options} />)
    expect(screen.getByRole('radiogroup', { name: 'View' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Logs' })).toHaveAttribute('aria-checked', 'true')

    fireEvent.click(screen.getByRole('radio', { name: 'Logs' }))
    expect(onValueChange).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('radio', { name: 'Patterns' }))
    expect(onValueChange).toHaveBeenCalledWith('patterns')
  })
})
