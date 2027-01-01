import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { MonitorName } from '@/components/breadcrumbs'
import { MonitorForm } from '@/components/crons/monitor-form'
import { FormError } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { canManage } from '@/lib/auth'
import { monitorQuery, monitorsQueryKey } from '@/lib/monitors'
import { ensureFound } from '@/lib/preload'

export const Route = createFileRoute('/_app/o/$orgSlug/crons/$monitorId_/edit')({
  staticData: {
    crumbs: (p) => [
      { label: 'Crons', to: '/o/$orgSlug/crons' },
      {
        label: <MonitorName orgSlug={p.orgSlug} id={p.monitorId} />,
        to: '/o/$orgSlug/crons/$monitorId',
      },
      { label: 'Edit' },
    ],
  },
  loader: ({ context, params }) =>
    ensureFound(context.queryClient, monitorQuery(params.orgSlug, params.monitorId)),
  component: EditMonitor,
})

function EditMonitor() {
  const org = useOrganization()
  const { monitorId } = Route.useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const monitor = useQuery(monitorQuery(org.slug, monitorId))
  const m = monitor.data
  if (!m) return <FormError error={monitor.error} />
  const back = () =>
    navigate({
      to: '/o/$orgSlug/crons/$monitorId',
      params: { orgSlug: org.slug, monitorId },
      replace: true,
    })
  return (
    <div className="page-narrow grid gap-6">
      <h1 className="truncate text-2xl font-semibold tracking-tight">Edit {m.name}</h1>
      {canManage(org.role) ? (
        <MonitorForm
          monitor={m}
          onCancel={() =>
            void navigate({
              to: '/o/$orgSlug/crons/$monitorId',
              params: { orgSlug: org.slug, monitorId },
            })
          }
          onSaved={() => {
            toast.success('Monitor saved.')
            void queryClient.invalidateQueries({ queryKey: monitorsQueryKey(org.slug) })
            void back()
          }}
        />
      ) : (
        <p className="text-sm text-muted-foreground">Only owners and admins can change monitors.</p>
      )}
    </div>
  )
}
