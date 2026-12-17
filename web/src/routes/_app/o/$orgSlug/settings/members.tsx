import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute } from '@tanstack/react-router'
import { Check, Copy, Mail, MoreHorizontal, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Field, FormError, formValues } from '@/components/form'
import { NameAvatar } from '@/components/name-avatar'
import { RoleBadge, RoleSelect, roles } from '@/components/roles'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api } from '@/lib/api'
import { canAssign, canManage, meQuery, type Organization, type Role, useMe } from '@/lib/auth'
import { type Member, membersQuery } from '@/lib/organizations'
import { useOrganization } from '../../$orgSlug'

export const Route = createFileRoute('/_app/o/$orgSlug/settings/members')({
  component: MembersSettings,
})

interface Invite {
  id: number
  email: string
  role: Role
  invited_by_name: string
  created_at: string
  expires_at: string
  expired: boolean
}

const allRoles = roles.map((r) => r.value)

function invitesQueryKey(orgSlug: string) {
  return ['organizations', orgSlug, 'invites']
}

function MembersSettings() {
  const org = useOrganization()
  return (
    <div className="grid gap-6">
      <MembersCard org={org} />
      {canManage(org.role) && <InvitesCard org={org} />}
    </div>
  )
}

function MembersCard({ org }: { org: Organization }) {
  const me = useMe()
  const queryClient = useQueryClient()
  const members = useQuery(membersQuery(org.slug))
  const [removing, setRemoving] = useState<Member | null>(null)

  const refresh = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: membersQuery(org.slug).queryKey }),
      queryClient.invalidateQueries({ queryKey: meQuery.queryKey }),
    ])
  const changeRole = useMutation({
    mutationFn: ({ userId, role }: { userId: number; role: Role }) =>
      api<Member>('PATCH', `/organizations/${org.slug}/members/${userId}`, { role }),
    onSuccess: (m) =>
      toast.success(`${m.name} is now ${m.role === 'admin' ? 'an' : 'a'} ${m.role}.`),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (userId: number) =>
      api<void>('DELETE', `/organizations/${org.slug}/members/${userId}`),
    onSuccess: async () => {
      toast.success(`${removing?.name} was removed from ${org.name}.`)
      setRemoving(null)
      await refresh()
    },
  })

  return (
    <Card className="pb-0">
      <CardHeader>
        <CardTitle>Members</CardTitle>
        <CardDescription>
          {members.data
            ? `${members.data.length} ${members.data.length === 1 ? 'person has' : 'people have'} access to ${org.name}.`
            : `People with access to ${org.name}.`}
        </CardDescription>
        {canManage(org.role) && (
          <CardAction>
            <InviteDialog org={org} />
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={members.error ?? changeRole.error} />
        <ul className="-mx-6 divide-y border-t">
          {members.data?.map((m) => {
            const self = m.user_id === me.user.id
            const options = allRoles.filter((r) => canAssign(org.role, m.role, r))
            const removable = !self && canAssign(org.role, m.role, m.role)
            return (
              <li key={m.user_id} className="flex items-center gap-3 px-6 py-3">
                <NameAvatar name={m.name} className="size-9" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2 truncate text-sm font-medium">
                    {m.name}
                    {self && <Badge variant="secondary">You</Badge>}
                  </div>
                  <div className="truncate text-sm text-muted-foreground">{m.email}</div>
                </div>
                <div className="hidden text-sm text-muted-foreground sm:block">
                  Joined {new Date(m.joined_at).toLocaleDateString()}
                </div>
                {options.length > 1 ? (
                  <RoleSelect
                    aria-label={`Role of ${m.name}`}
                    value={m.role}
                    options={options}
                    disabled={changeRole.isPending}
                    onChange={(role) => changeRole.mutate({ userId: m.user_id, role })}
                  />
                ) : (
                  <div className="flex w-28 justify-end">
                    <RoleBadge role={m.role} />
                  </div>
                )}
                <div className="w-9">
                  {removable && (
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button variant="ghost" size="icon" aria-label={`Actions for ${m.name}`}>
                          <MoreHorizontal />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem
                          className="text-destructive focus:text-destructive"
                          onSelect={() => {
                            remove.reset()
                            setRemoving(m)
                          }}
                        >
                          Remove from organization
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  )}
                </div>
              </li>
            )
          })}
        </ul>
      </CardContent>
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => !open && setRemoving(null)}
        title={`Remove ${removing?.name}?`}
        description={`${removing?.name} will lose access to ${org.name}. You can invite them again later.`}
        confirmLabel="Remove"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => removing && remove.mutate(removing.user_id)}
      />
    </Card>
  )
}

function InviteDialog({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [role, setRole] = useState<Role>('member')
  const invite = useMutation({
    mutationFn: (body: Record<string, string>) =>
      api<{ invite: Invite; url: string }>('POST', `/organizations/${org.slug}/invites`, body),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: invitesQueryKey(org.slug) }),
  })

  function onOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      invite.reset()
      setRole('member')
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>
        <Button size="sm">
          <UserPlus /> Invite member
        </Button>
      </DialogTrigger>
      <DialogContent>
        {invite.data ? (
          <>
            <DialogHeader>
              <DialogTitle>Invite link created</DialogTitle>
              <DialogDescription>
                Send this link to {invite.data.invite.email}. It works once, expires on{' '}
                {new Date(invite.data.invite.expires_at).toLocaleDateString()}, and is shown only
                now.
              </DialogDescription>
            </DialogHeader>
            <CopyField value={invite.data.url} />
            <DialogFooter>
              <Button variant="outline" onClick={() => invite.reset()}>
                Invite someone else
              </Button>
              <Button onClick={() => onOpenChange(false)}>Done</Button>
            </DialogFooter>
          </>
        ) : (
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              invite.mutate({ ...formValues(e.currentTarget), role })
            }}
          >
            <DialogHeader>
              <DialogTitle>Invite to {org.name}</DialogTitle>
              <DialogDescription>
                You'll get a link to send them. Email delivery is coming later.
              </DialogDescription>
            </DialogHeader>
            <FormError error={invite.error} />
            <Field
              name="email"
              label="Email"
              type="email"
              placeholder="teammate@example.com"
              required
              autoFocus
              error={invite.error}
            />
            <div className="grid gap-2">
              <Label htmlFor="invite-role">Role</Label>
              <RoleSelect
                id="invite-role"
                value={role}
                options={allRoles.filter((r) => canAssign(org.role, 'member', r))}
                onChange={setRole}
              />
            </div>
            <DialogFooter>
              <Button type="submit" loading={invite.isPending}>
                Create invite link
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}

function CopyField({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex gap-2">
      <Input
        readOnly
        value={value}
        aria-label="Invite link"
        className="font-mono text-xs"
        onFocus={(e) => e.target.select()}
      />
      <Button
        type="button"
        variant="outline"
        className="w-24"
        onClick={async () => {
          await navigator.clipboard.writeText(value)
          setCopied(true)
          toast.success('Invite link copied.')
          setTimeout(() => setCopied(false), 2000)
        }}
      >
        {copied ? <Check /> : <Copy />} {copied ? 'Copied' : 'Copy'}
      </Button>
    </div>
  )
}

function InvitesCard({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const invites = useQuery({
    queryKey: invitesQueryKey(org.slug),
    queryFn: () => api<Invite[]>('GET', `/organizations/${org.slug}/invites`),
  })
  const revoke = useMutation({
    mutationFn: (id: number) => api<void>('DELETE', `/organizations/${org.slug}/invites/${id}`),
    onSuccess: () => toast.success('Invite revoked. Its link no longer works.'),
    onSettled: () => queryClient.invalidateQueries({ queryKey: invitesQueryKey(org.slug) }),
  })

  if (!invites.data?.length) return null
  return (
    <Card className="pb-0">
      <CardHeader>
        <CardTitle>Pending invites</CardTitle>
        <CardDescription>
          Lost or expired a link? Invite the same email again to get a new one.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={revoke.error} />
        <ul className="-mx-6 divide-y border-t">
          {invites.data.map((inv) => (
            <li key={inv.id} className="flex items-center gap-3 px-6 py-3">
              <span className="flex size-9 shrink-0 items-center justify-center rounded-full border border-dashed text-muted-foreground">
                <Mail className="size-4" />
              </span>
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{inv.email}</div>
                <div className="truncate text-sm text-muted-foreground">
                  {inv.invited_by_name ? `Invited by ${inv.invited_by_name}` : 'Invited'}
                  {' · '}
                  {inv.expired ? (
                    <span className="text-destructive">Expired</span>
                  ) : (
                    `expires ${new Date(inv.expires_at).toLocaleDateString()}`
                  )}
                </div>
              </div>
              <div className="flex w-28 justify-end">
                <RoleBadge role={inv.role} />
              </div>
              <Button
                variant="ghost"
                size="sm"
                loading={revoke.isPending && revoke.variables === inv.id}
                onClick={() => revoke.mutate(inv.id)}
              >
                Revoke
              </Button>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}
