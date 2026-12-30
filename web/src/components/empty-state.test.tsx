import { render, screen } from '@testing-library/react'
import { Tag } from 'lucide-react'
import { describe, expect, it } from 'vitest'
import { EmptyNote, EmptyState } from './empty-state'

describe('EmptyState', () => {
  it('names what is missing as a heading, with its explanation and action', () => {
    render(
      <EmptyState icon={Tag} title="No releases yet" action={<button type="button">Go</button>}>
        Set release in the SDK.
      </EmptyState>,
    )
    expect(screen.getByRole('heading', { level: 2, name: 'No releases yet' })).toBeInTheDocument()
    expect(screen.getByText('Set release in the SDK.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Go' })).toBeInTheDocument()
  })

  it('leaves out the action when there is none', () => {
    render(<EmptyState icon={Tag} title="No releases" />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})

describe('EmptyNote', () => {
  it('keeps the classes it is given', () => {
    render(<EmptyNote className="border-t">No runs yet.</EmptyNote>)
    expect(screen.getByText('No runs yet.')).toHaveClass('border-t')
  })
})
