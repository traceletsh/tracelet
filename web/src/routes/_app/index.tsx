import { createFileRoute, redirect } from '@tanstack/react-router'
import { AuthLayout } from '@/components/auth-layout'
import { CreateOrganizationForm } from '@/components/create-organization-form'
import { Button } from '@/components/ui/button'
import { useLogout } from '@/components/use-logout'
import { meQuery } from '@/lib/auth'

export const Route = createFileRoute('/_app/')({
  beforeLoad: async ({ context }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    const first = me?.organizations[0]
    if (first) throw redirect({ to: '/o/$orgSlug', params: { orgSlug: first.slug } })
  },
  component: NoOrganization,
})

function NoOrganization() {
  const logout = useLogout()
  return (
    <AuthLayout
      title="Create an organization"
      description="You are not a member of any organization yet. Create one, or ask a teammate for an invite."
    >
      <div className="grid gap-4">
        <CreateOrganizationForm />
        <Button variant="ghost" onClick={() => logout.mutate()}>
          Log out
        </Button>
      </div>
    </AuthLayout>
  )
}
