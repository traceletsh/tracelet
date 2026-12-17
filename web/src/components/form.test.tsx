import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '@/lib/api'
import { Field, FormError } from './form'

describe('Field', () => {
  it('shows the server message for its field', () => {
    const error = new ApiError(400, 'invalid', 'Fix it.', { email: 'Enter a valid email address.' })
    render(<Field name="email" label="Email" error={error} />)
    const input = screen.getByLabelText('Email')
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByText('Enter a valid email address.')).toBeInTheDocument()
  })

  it('ignores errors about other fields', () => {
    const error = new ApiError(400, 'invalid', 'Fix it.', { name: 'Required.' })
    render(<Field name="email" label="Email" error={error} />)
    expect(screen.getByLabelText('Email')).not.toHaveAttribute('aria-invalid')
  })
})

describe('FormError', () => {
  it('shows general errors', () => {
    render(
      <FormError error={new ApiError(401, 'invalid_credentials', 'Invalid email or password.')} />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('Invalid email or password.')
  })

  it('leaves field errors to the fields', () => {
    const { container } = render(
      <FormError error={new ApiError(400, 'invalid', 'Fix it.', { email: 'Required.' })} />,
    )
    expect(container).toBeEmptyDOMElement()
  })
})
