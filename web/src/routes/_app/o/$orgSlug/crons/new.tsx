import { useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { MonitorForm } from '@/components/crons/monitor-form'
import { useOrganization } from '@/components/organization-context'
import { canManage } from '@/lib/auth'
import { monitorsQueryKey } from '@/lib/monitors'

export const Route = createFileRoute('/_app/o/$orgSlug/crons/new')({
  staticData: {
    crumbs: () => [{ label: 'Crons', to: '/o/$orgSlug/crons' }, { label: 'New monitor' }],
  },
  component: NewMonitor,
})

function NewMonitor() {
  const org = useOrganization()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  return (
    <div className="page-narrow grid gap-6">
      <div className="grid gap-1.5">
        <h1 className="text-2xl font-semibold tracking-tight">Add a cron monitor</h1>
        <p className="text-sm text-muted-foreground">
          Jobs that check in with a new slug get a monitor on their own; add one here to be alerted
          before the first run.
        </p>
      </div>
      {canManage(org.role) ? (
        <MonitorForm
          onCancel={() => void navigate({ to: '/o/$orgSlug/crons', params: { orgSlug: org.slug } })}
          onSaved={(m) => {
            void queryClient.invalidateQueries({ queryKey: monitorsQueryKey(org.slug) })
            void navigate({
              to: '/o/$orgSlug/crons/$monitorId',
              params: { orgSlug: org.slug, monitorId: String(m.id) },
              replace: true,
            })
          }}
        />
      ) : (
        <p className="text-sm text-muted-foreground">Only owners and admins can add monitors.</p>
      )}
    </div>
  )
}
