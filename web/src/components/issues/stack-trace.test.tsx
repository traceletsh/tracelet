import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import { Exceptions, StackTrace } from './stack-trace'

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

  it('switches between original and minified frames', () => {
    const raw = [
      {
        filename: 'https://shop.example.com/assets/app.js',
        function: 't',
        lineno: 2,
        colno: 69,
        in_app: true,
      },
    ]
    const mapped = [
      {
        filename: 'src/util.js',
        function: 'parsePrice',
        lineno: 4,
        colno: 11,
        in_app: true,
        context_line: "    throw new TypeError('Cannot parse price')",
        source_map: { status: 'resolved' as const },
      },
    ]
    render(<StackTrace frames={mapped} rawFrames={raw} platform="javascript" />)
    expect(screen.getByText('src/util.js')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Original' })).toHaveAttribute('aria-pressed', 'true')

    fireEvent.click(screen.getByRole('button', { name: 'Minified' }))
    expect(screen.getByText('https://shop.example.com/assets/app.js')).toBeInTheDocument()
    expect(screen.queryByText('src/util.js')).not.toBeInTheDocument()
  })

  it('says why a frame was not mapped', () => {
    const unmapped = [
      {
        filename: 'https://shop.example.com/assets/app.js',
        lineno: 2,
        colno: 69,
        in_app: true,
        source_map: { status: 'map_missing' as const },
      },
    ]
    render(
      <TooltipProvider>
        <StackTrace frames={unmapped} platform="javascript" />
      </TooltipProvider>,
    )
    expect(screen.getByText('Map missing')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Minified' })).not.toBeInTheDocument()
  })
})

describe('Exceptions', () => {
  const chain = [
    { type: 'ValueError', value: 'card declined' },
    { type: 'RuntimeError', value: 'checkout failed' },
  ]
  const order = () => screen.getAllByText(/^(ValueError|RuntimeError)$/).map((e) => e.textContent)

  it('leads with the raised exception and lists its causes', () => {
    render(<Exceptions exceptions={chain} platform="python" />)
    expect(order()).toEqual(['RuntimeError', 'ValueError'])
    expect(screen.getByText('Caused by')).toBeInTheDocument()
  })

  it('leads with the root cause and lists what wrapped it', () => {
    render(<Exceptions exceptions={chain} rootCause platform="python" />)
    expect(order()).toEqual(['ValueError', 'RuntimeError'])
    expect(screen.getByText('Wrapped by')).toBeInTheDocument()
  })
})
