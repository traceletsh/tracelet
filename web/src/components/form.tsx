import { Eye, EyeOff } from 'lucide-react'
import type * as React from 'react'
import { useState } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError } from '@/lib/api'
import { cn } from '@/lib/utils'

type FieldProps = React.ComponentProps<typeof Input> & {
  name: string
  label: string
  hint?: string
  labelAction?: React.ReactNode
  error?: unknown
}

// Field renders a labelled input with an optional hint, replaced by the server's validation
// message for it when there is one, or a note once the input reaches its maxLength. Password
// inputs get a show/hide toggle.
export function Field({
  name,
  label,
  hint,
  labelAction,
  error,
  type,
  className,
  onChange,
  ...props
}: FieldProps) {
  const [reveal, setReveal] = useState(false)
  const max = props.maxLength
  const [atLimit, setAtLimit] = useState(
    () => max !== undefined && String(props.value ?? props.defaultValue ?? '').length >= max,
  )
  const message = error instanceof ApiError ? error.fields[name] : undefined
  const id = `field-${name}`
  const note = message ?? (atLimit ? `Maximum ${max} characters.` : hint)
  const password = type === 'password'

  return (
    <div className="grid content-start gap-2">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id}>{label}</Label>
        {labelAction}
      </div>
      <div className="relative">
        <Input
          id={id}
          name={name}
          type={password && reveal ? 'text' : type}
          aria-invalid={message ? true : undefined}
          aria-describedby={note ? `${id}-note` : undefined}
          className={cn(password && 'pr-10', className)}
          onChange={(e) => {
            if (max !== undefined) setAtLimit(e.target.value.length >= max)
            onChange?.(e)
          }}
          {...props}
        />
        {password && (
          <button
            type="button"
            onClick={() => setReveal((r) => !r)}
            aria-label={reveal ? 'Hide password' : 'Show password'}
            aria-pressed={reveal}
            className="absolute inset-y-0 right-0 flex w-10 items-center justify-center rounded-r-md text-muted-foreground outline-none hover:text-foreground focus-visible:text-foreground"
          >
            {reveal ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
          </button>
        )}
      </div>
      {note && (
        <p
          id={`${id}-note`}
          className={message ? 'text-sm text-destructive' : 'text-sm text-muted-foreground'}
        >
          {note}
        </p>
      )}
    </div>
  )
}

// FormError shows an error that is not about one field. Field errors are shown by Field.
export function FormError({ error }: { error: unknown }) {
  if (!error) return null
  if (error instanceof ApiError && Object.keys(error.fields).length > 0) return null
  const message = error instanceof Error ? error.message : 'Something went wrong.'
  return (
    <Alert variant="destructive">
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}

export function formValues(form: HTMLFormElement) {
  return Object.fromEntries(
    [...new FormData(form).entries()].map(([k, v]) => [k, typeof v === 'string' ? v : '']),
  )
}
