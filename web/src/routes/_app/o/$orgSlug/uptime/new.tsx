import { useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useOrganization } from '@/components/organization-context'
import { CheckForm } from '@/components/uptime/check-form'
import { canManage } from '@/lib/auth'
import { uptimeQueryKey } from '@/lib/uptime'

export const Route = createFileRoute('/_app/o/$orgSlug/uptime/new')({
  staticData: {
    crumbs: () => [{ label: 'Uptime', to: '/o/$orgSlug/uptime' }, { label: 'New check' }],
  },
  component: NewCheck,
})

function NewCheck() {
  const org = useOrganization()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  return (
    <div className="page-narrow grid gap-6">
      <h1 className="text-2xl font-semibold tracking-tight">Add an uptime check</h1>
      {canManage(org.role) ? (
        <CheckForm
          onCancel={() =>
            void navigate({ to: '/o/$orgSlug/uptime', params: { orgSlug: org.slug } })
          }
          onSaved={(c) => {
            void queryClient.invalidateQueries({ queryKey: uptimeQueryKey(org.slug) })
            void navigate({
              to: '/o/$orgSlug/uptime/$checkId',
              params: { orgSlug: org.slug, checkId: String(c.id) },
              replace: true,
            })
          }}
        />
      ) : (
        <p className="text-sm text-muted-foreground">Only owners and admins can add checks.</p>
      )}
    </div>
  )
}
