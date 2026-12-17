import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Field, FormError, formValues } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { api } from '@/lib/api'
import { canManage, meQuery, type Organization, useMe } from '@/lib/auth'
import { isOnlyOwner, membersQuery } from '@/lib/organizations'
import { preload } from '@/lib/preload'

export const Route = createFileRoute('/_app/o/$orgSlug/settings/')({
  loader: ({ context, params }) => preload(context.queryClient, membersQuery(params.orgSlug)),
  component: GeneralSettings,
})

function GeneralSettings() {
  const org = useOrganization()
  return (
    <div className="grid gap-6">
      <OrganizationCard org={org} />
      <LeaveCard org={org} />
    </div>
  )
}

function OrganizationCard({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const editable = canManage(org.role)
  const [dirty, setDirty] = useState(false)
  const update = useMutation({
    mutationFn: (body: Record<string, string>) =>
      api<Organization>('PATCH', `/organizations/${org.slug}`, body),
    onSuccess: async (o) => {
      setDirty(false)
      toast.success('Organization saved.')
      if (o.slug !== org.slug) {
        await navigate({ to: '/o/$orgSlug/settings', params: { orgSlug: o.slug }, replace: true })
        queryClient.removeQueries({ queryKey: ['organizations', org.slug] })
      }
      await queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
    },
  })
  const onChange = () => {
    setDirty(true)
    update.reset()
  }

  return (
    <Card className="overflow-hidden pb-0">
      <form
        className="contents"
        onSubmit={(e) => {
          e.preventDefault()
          update.mutate(formValues(e.currentTarget))
        }}
      >
        <CardHeader>
          <CardTitle>Organization</CardTitle>
          <CardDescription>How the organization is shown and found.</CardDescription>
        </CardHeader>
        <CardContent className="grid max-w-md gap-4">
          <FormError error={update.error} />
          <Field
            key={`name-${org.name}`}
            name="name"
            label="Name"
            defaultValue={org.name}
            required
            maxLength={32}
            disabled={!editable}
            error={update.error}
            onChange={onChange}
          />
          <Field
            key={`slug-${org.slug}`}
            name="slug"
            label="URL name"
            defaultValue={org.slug}
            hint="Used in this organization's links. Changing it breaks links people saved."
            required
            maxLength={32}
            disabled={!editable}
            error={update.error}
            onChange={onChange}
            className="font-mono"
          />
        </CardContent>
        <CardFooter className="justify-end border-t bg-muted/40 py-4 [.border-t]:pt-4">
          {editable ? (
            <Button type="submit" size="sm" disabled={!dirty} loading={update.isPending}>
              Save
            </Button>
          ) : (
            <p className="mr-auto text-sm text-muted-foreground">
              Only owners and admins can change the organization.
            </p>
          )}
        </CardFooter>
      </form>
    </Card>
  )
}

function LeaveCard({ org }: { org: Organization }) {
  const me = useMe()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const members = useQuery(membersQuery(org.slug))
  const [confirming, setConfirming] = useState(false)
  const leave = useMutation({
    mutationFn: () => api<void>('DELETE', `/organizations/${org.slug}/members/${me.user.id}`),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
      await navigate({ to: '/' })
    },
  })

  if (!members.data) return null
  const onlyOwner = isOnlyOwner(members.data, me.user.id)

  return (
    <Card
      className={onlyOwner ? 'border-destructive/40' : 'overflow-hidden border-destructive/40 pb-0'}
    >
      <CardHeader>
        <CardTitle>Leave organization</CardTitle>
        <CardDescription>
          {onlyOwner ? (
            <>
              You are the only owner of {org.name}. To leave, first{' '}
              <Link
                to="/o/$orgSlug/settings/members"
                params={{ orgSlug: org.slug }}
                className="text-foreground underline underline-offset-4"
              >
                make someone else an owner
              </Link>
              .
            </>
          ) : (
            `You will lose access to ${org.name} until someone invites you again.`
          )}
        </CardDescription>
      </CardHeader>
      {!onlyOwner && (
        <CardFooter className="justify-end border-t border-destructive/20 bg-destructive/5 py-4 [.border-t]:pt-4">
          <Button
            variant="destructive"
            size="sm"
            onClick={() => {
              leave.reset()
              setConfirming(true)
            }}
          >
            Leave {org.name}
          </Button>
        </CardFooter>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={`Leave ${org.name}?`}
        description="You will lose access right away. Someone will have to invite you again to come back."
        confirmLabel="Leave organization"
        pending={leave.isPending}
        error={leave.error}
        onConfirm={() => leave.mutate()}
      />
    </Card>
  )
}
