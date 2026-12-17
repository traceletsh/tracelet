import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { AuthLayout } from '@/components/auth-layout'
import { Field, FormError, formValues } from '@/components/form'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { meQuery, type Role, usePasswordHint } from '@/lib/auth'

interface InviteInfo {
  organization: { slug: string; name: string }
  email: string
  role: Role
  invited_by_name: string
  user_exists: boolean
}

export const Route = createFileRoute('/invite/$token')({
  component: InvitePage,
})

function InvitePage() {
  const { token } = Route.useParams()
  const invite = useQuery({
    queryKey: ['invite', token],
    queryFn: () => api<InviteInfo>('GET', `/invites/${token}`),
    retry: false,
  })
  const me = useQuery(meQuery)

  if (invite.isPending || me.isPending) {
    return <AuthLayout title="Loading invite…">{null}</AuthLayout>
  }
  if (invite.isError) {
    return (
      <AuthLayout title="Invite not available" description={invite.error.message}>
        <Button asChild variant="outline" className="w-full">
          <Link to="/">Go to Tracelet</Link>
        </Button>
      </AuthLayout>
    )
  }

  const info = invite.data
  const description = (
    <>
      {info.invited_by_name || 'Someone'} invited <strong>{info.email}</strong> to join{' '}
      <strong>{info.organization.name}</strong> as {info.role === 'admin' ? 'an' : 'a'} {info.role}.
    </>
  )
  const title = `Join ${info.organization.name}`

  if (me.data) {
    if (me.data.user.email !== info.email) {
      return (
        <AuthLayout title={title} description={description}>
          <p className="text-sm text-muted-foreground">
            You are logged in as {me.data.user.email}. Log out, then open this link again to accept
            it as {info.email}.
          </p>
        </AuthLayout>
      )
    }
    return (
      <AuthLayout title={title} description={description}>
        <Accept token={token} />
      </AuthLayout>
    )
  }

  if (info.user_exists) {
    return (
      <AuthLayout title={title} description={description}>
        <Button asChild className="w-full">
          <Link to="/login" search={{ redirect: `/invite/${token}` }}>
            Log in to accept
          </Link>
        </Button>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout title={title} description={description}>
      <Accept token={token} createAccount />
    </AuthLayout>
  )
}

function Accept({ token, createAccount = false }: { token: string; createAccount?: boolean }) {
  const passwordHint = usePasswordHint()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const accept = useMutation({
    mutationFn: (body?: Record<string, string>) =>
      api<{ organization: { slug: string } }>('POST', `/invites/${token}/accept`, body),
    onSuccess: async ({ organization }) => {
      await queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
      await navigate({ to: '/o/$orgSlug', params: { orgSlug: organization.slug } })
    },
  })

  if (!createAccount) {
    return (
      <div className="grid gap-4">
        <FormError error={accept.error} />
        <Button onClick={() => accept.mutate(undefined)} loading={accept.isPending}>
          Accept invite
        </Button>
      </div>
    )
  }

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        accept.mutate(formValues(e.currentTarget))
      }}
    >
      <FormError error={accept.error} />
      <Field
        name="name"
        label="Your name"
        autoComplete="name"
        required
        maxLength={100}
        error={accept.error}
      />
      <Field
        name="password"
        label="Choose a password"
        type="password"
        autoComplete="new-password"
        hint={passwordHint}
        required
        error={accept.error}
      />
      <Button type="submit" loading={accept.isPending}>
        Create account and join
      </Button>
    </form>
  )
}
