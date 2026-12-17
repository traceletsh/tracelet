import { useMutation, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, redirect, useNavigate } from '@tanstack/react-router'
import { AuthLayout } from '@/components/auth-layout'
import { Field, FormError, formValues } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { instanceQuery, type Me, meQuery, safeRedirect } from '@/lib/auth'

export const Route = createFileRoute('/login')({
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => ({
    redirect: typeof search.redirect === 'string' ? search.redirect : undefined,
  }),
  beforeLoad: async ({ context, search }) => {
    const instance = await context.queryClient.ensureQueryData(instanceQuery)
    if (instance.needs_setup) throw redirect({ to: '/setup' })
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (me) throw redirect({ href: safeRedirect(search.redirect) })
    return { instance }
  },
  component: LoginPage,
})

function LoginPage() {
  const { instance } = Route.useRouteContext()
  const search = Route.useSearch()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const login = useMutation({
    mutationFn: (body: Record<string, string>) => api<Me>('POST', '/auth/login', body),
    onSuccess: async (me) => {
      queryClient.setQueryData(meQuery.queryKey, me)
      await navigate({ href: safeRedirect(search.redirect) })
    },
  })

  return (
    <AuthLayout
      title="Welcome back"
      description="Log in to your Tracelet account."
      footer={
        instance.signup_enabled ? (
          <>
            New to Tracelet?{' '}
            <Link to="/signup" className="text-foreground underline underline-offset-4">
              Create an account
            </Link>
          </>
        ) : (
          'Need an account? Ask a teammate for an invite.'
        )
      }
    >
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          login.mutate(formValues(e.currentTarget))
        }}
      >
        <FormError error={login.error} />
        <Field
          name="email"
          label="Email"
          type="email"
          autoComplete="email"
          required
          error={login.error}
        />
        <Field
          name="password"
          label="Password"
          type="password"
          autoComplete="current-password"
          required
          error={login.error}
          labelAction={<ForgotPassword />}
        />
        <Button type="submit" className="w-full" loading={login.isPending}>
          Log in
        </Button>
      </form>
    </AuthLayout>
  )
}

// There is no email-based reset yet, so this explains the recovery paths instead.
function ForgotPassword() {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          className="text-sm text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
        >
          Forgot password?
        </button>
      </TooltipTrigger>
      <TooltipContent side="top" className="max-w-64 text-balance">
        Ask an admin of your organization, or run{' '}
        <code className="font-mono">tracelet resetpassword EMAIL</code> on the server.
      </TooltipContent>
    </Tooltip>
  )
}
