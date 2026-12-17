import { useMutation, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, redirect, useNavigate } from '@tanstack/react-router'
import { AuthLayout } from '@/components/auth-layout'
import { Field, FormError, formValues } from '@/components/form'
import { Button } from '@/components/ui/button'
import { api, isApiError } from '@/lib/api'
import { instanceQuery, type Me, meQuery, usePasswordHint } from '@/lib/auth'

export const Route = createFileRoute('/setup')({
  beforeLoad: async ({ context }) => {
    const instance = await context.queryClient.ensureQueryData(instanceQuery)
    if (!instance.needs_setup) throw redirect({ to: '/' })
  },
  component: SetupPage,
})

function SetupPage() {
  const passwordHint = usePasswordHint()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const setup = useMutation({
    mutationFn: (body: Record<string, string>) => api<Me>('POST', '/setup', body),
    // The guards read the cached instance, so it must say "set up" before navigating; an
    // invalidation would not refetch it because no component is watching it.
    onSuccess: async (me) => {
      queryClient.setQueryData(meQuery.queryKey, me)
      queryClient.setQueryData(instanceQuery.queryKey, (old) =>
        old ? { ...old, needs_setup: false } : old,
      )
      await navigate({ to: '/' })
    },
    onError: async (err) => {
      if (!isApiError(err, 'already_set_up')) return
      await queryClient.fetchQuery({ ...instanceQuery, staleTime: 0 })
      await navigate({ to: '/login' })
    },
  })

  return (
    <AuthLayout
      title="Set up Tracelet"
      description="Create the first account. It becomes the instance admin and the owner of your first organization."
      footer="You can invite your team once you're in."
    >
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          setup.mutate(formValues(e.currentTarget))
        }}
      >
        <FormError error={setup.error} />
        <Field
          name="name"
          label="Name"
          autoComplete="name"
          required
          maxLength={100}
          error={setup.error}
        />
        <Field
          name="email"
          label="Email"
          type="email"
          autoComplete="email"
          required
          error={setup.error}
        />
        <Field
          name="password"
          label="Password"
          type="password"
          autoComplete="new-password"
          hint={passwordHint}
          required
          error={setup.error}
        />
        <Button type="submit" className="w-full" loading={setup.isPending}>
          Create admin account
        </Button>
      </form>
    </AuthLayout>
  )
}
