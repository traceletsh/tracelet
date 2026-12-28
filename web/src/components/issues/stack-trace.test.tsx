import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { StackTrace } from './stack-trace'

const frames = [
  { filename: 'runpy.py', function: '_run_code', lineno: 88, in_app: false },
  {
    filename: 'shop.py',
    function: 'checkout',
    lineno: 12,
    in_app: true,
    pre_context: ['def checkout(cart):'],
    context_line: '    return sum(cart.values()) / len(cart)',
    post_context: [''],
    vars: { cart: {} },
  },
]

describe('StackTrace', () => {
  it("opens the app's frame nearest the error and folds library frames", () => {
    render(<StackTrace frames={frames} platform="python" />)
    expect(screen.getByText(/return sum\(cart\.values\(\)\)/)).toBeInTheDocument()
    expect(screen.getByText('Local variables')).toBeInTheDocument()
    expect(screen.getByText('1 library frame')).toBeInTheDocument()
    expect(screen.queryByText('_run_code')).not.toBeInTheDocument()

    fireEvent.click(screen.getByText('1 library frame'))
    expect(screen.getByText('_run_code')).toBeInTheDocument()
  })

  it('can start with every frame closed', () => {
    render(<StackTrace frames={frames} platform="python" openNearest={false} />)
    expect(screen.queryByText(/return sum\(cart\.values\(\)\)/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByText('shop.py'))
    expect(screen.getByText(/return sum\(cart\.values\(\)\)/)).toBeInTheDocument()
  })

  it('shows library frames in line when asked', () => {
    render(<StackTrace frames={frames} platform="python" />)
    fireEvent.click(screen.getByRole('button', { name: 'Show library frames' }))
    expect(screen.getByText('_run_code')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Only my code' })).toBeInTheDocument()
  })
})
