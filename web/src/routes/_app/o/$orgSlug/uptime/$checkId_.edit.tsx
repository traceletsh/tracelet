import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { UptimeName } from '@/components/breadcrumbs'
import { FormError } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { CheckForm } from '@/components/uptime/check-form'
import { canManage } from '@/lib/auth'
import { ensureFound } from '@/lib/preload'
import { uptimeCheckQuery, uptimeQueryKey } from '@/lib/uptime'

export const Route = createFileRoute('/_app/o/$orgSlug/uptime/$checkId_/edit')({
  staticData: {
    crumbs: (p) => [
      { label: 'Uptime', to: '/o/$orgSlug/uptime' },
      {
        label: <UptimeName orgSlug={p.orgSlug} id={p.checkId} />,
        to: '/o/$orgSlug/uptime/$checkId',
      },
      { label: 'Edit' },
    ],
  },
  loader: ({ context, params }) =>
    ensureFound(context.queryClient, uptimeCheckQuery(params.orgSlug, params.checkId)),
  component: EditCheck,
})

function EditCheck() {
  const org = useOrganization()
  const { checkId } = Route.useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const check = useQuery(uptimeCheckQuery(org.slug, checkId))
  const c = check.data
  if (!c) return <FormError error={check.error} />
  const back = () =>
    navigate({ to: '/o/$orgSlug/uptime/$checkId', params: { orgSlug: org.slug, checkId } })
  return (
    <div className="page-narrow grid gap-6">
      <h1 className="truncate text-2xl font-semibold tracking-tight">Edit {c.name}</h1>
      {canManage(org.role) ? (
        <CheckForm
          check={c}
          onCancel={() => void back()}
          onSaved={() => {
            toast.success('Check saved.')
            void queryClient.invalidateQueries({ queryKey: uptimeQueryKey(org.slug) })
            void navigate({
              to: '/o/$orgSlug/uptime/$checkId',
              params: { orgSlug: org.slug, checkId },
              replace: true,
            })
          }}
        />
      ) : (
        <p className="text-sm text-muted-foreground">Only owners and admins can change checks.</p>
      )}
    </div>
  )
}
