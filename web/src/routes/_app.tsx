import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Outlet, redirect } from '@tanstack/react-router'
import { instanceQuery, meQuery } from '@/lib/auth'

// Every page below this layout requires a logged-in user.
export const Route = createFileRoute('/_app')({
  beforeLoad: async ({ context, location }) => {
    const instance = await context.queryClient.ensureQueryData(instanceQuery)
    if (instance.needs_setup) throw redirect({ to: '/setup' })
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (!me) throw redirect({ to: '/login', search: { redirect: location.href } })
  },
  component: LoggedIn,
})

function LoggedIn() {
  const { data: me } = useQuery(meQuery)
  return me ? <Outlet /> : null
}
