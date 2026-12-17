import { useMutation, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, redirect, useNavigate } from '@tanstack/react-router'
import { AuthLayout } from '@/components/auth-layout'
import { Field, FormError, formValues } from '@/components/form'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { instanceQuery, type Me, meQuery, usePasswordHint } from '@/lib/auth'

export const Route = createFileRoute('/signup')({
  beforeLoad: async ({ context }) => {
    const instance = await context.queryClient.ensureQueryData(instanceQuery)
    if (instance.needs_setup) throw redirect({ to: '/setup' })
    if (!instance.signup_enabled) throw redirect({ to: '/login' })
    if (await context.queryClient.ensureQueryData(meQuery)) throw redirect({ to: '/' })
  },
  component: SignupPage,
})

function SignupPage() {
  const passwordHint = usePasswordHint()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const signup = useMutation({
    mutationFn: (body: Record<string, string>) => api<Me>('POST', '/auth/signup', body),
    onSuccess: async (me) => {
      queryClient.setQueryData(meQuery.queryKey, me)
      await navigate({ to: '/' })
    },
  })

  return (
    <AuthLayout
      title="Create your account"
      description="You'll get your own organization to start in."
      footer={
        <>
          Already have an account?{' '}
          <Link to="/login" className="text-foreground underline underline-offset-4">
            Log in
          </Link>
        </>
      }
    >
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          signup.mutate(formValues(e.currentTarget))
        }}
      >
        <FormError error={signup.error} />
        <Field
          name="name"
          label="Name"
          autoComplete="name"
          required
          maxLength={100}
          error={signup.error}
        />
        <Field
          name="email"
          label="Email"
          type="email"
          autoComplete="email"
          required
          error={signup.error}
        />
        <Field
          name="password"
          label="Password"
          type="password"
          autoComplete="new-password"
          hint={passwordHint}
          required
          error={signup.error}
        />
        <Button type="submit" className="w-full" loading={signup.isPending}>
          Create account
        </Button>
      </form>
    </AuthLayout>
  )
}
