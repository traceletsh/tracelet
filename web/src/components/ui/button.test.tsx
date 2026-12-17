import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Button } from './button'

describe('Button', () => {
  it('renders a button with variant classes', () => {
    render(<Button variant="outline">Save</Button>)
    const button = screen.getByRole('button', { name: 'Save' })
    expect(button).toHaveClass('border')
  })

  it('renders its child element when asChild is set', () => {
    render(
      <Button asChild>
        <a href="/issues">Issues</a>
      </Button>,
    )
    expect(screen.getByRole('link', { name: 'Issues' })).toHaveClass('bg-primary')
  })

  it('disables itself and shows a spinner while loading', () => {
    render(<Button loading>Save</Button>)
    const button = screen.getByRole('button', { name: 'Save' })
    expect(button).toBeDisabled()
    expect(button).toHaveAttribute('aria-busy', 'true')
    expect(button.querySelector('svg')).not.toBeNull()
  })
})
