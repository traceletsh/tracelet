import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute } from '@tanstack/react-router'
import { KeyRound, Plus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { CodeBlock } from '@/components/code-block'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Field, FormError, formValues } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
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
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { api } from '@/lib/api'
import { canManage, meQuery, type Organization } from '@/lib/auth'
import { preload } from '@/lib/preload'
import { timeAgo } from '@/lib/time'
import { describeExpiry, expiryOptions, isExpired, type Token, tokensQuery } from '@/lib/tokens'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/settings/tokens')({
  loader: ({ context, params }) => {
    const me = context.queryClient.getQueryData(meQuery.queryKey)
    const role = me?.organizations.find((o) => o.slug === params.orgSlug)?.role
    if (!role || !canManage(role)) return
    return preload(context.queryClient, tokensQuery(params.orgSlug))
  },
  component: TokenSettings,
})

function TokenSettings() {
  const org = useOrganization()
  if (!canManage(org.role)) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>API tokens</CardTitle>
          <CardDescription>Only owners and admins can manage API tokens.</CardDescription>
        </CardHeader>
      </Card>
    )
  }
  return <TokensCard org={org} />
}

function TokensCard({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const tokens = useQuery(tokensQuery(org.slug))
  const [creating, setCreating] = useState(false)
  const [revoking, setRevoking] = useState<Token | null>(null)
  const refresh = () => queryClient.invalidateQueries({ queryKey: tokensQuery(org.slug).queryKey })
  const revoke = useMutation({
    mutationFn: (t: Token) => api<void>('DELETE', `/organizations/${org.slug}/tokens/${t.id}`),
    onSuccess: async () => {
      toast.success(`${revoking?.name} was revoked.`)
      setRevoking(null)
      await refresh()
    },
  })

  const list = tokens.data ?? []
  return (
    <Card className={cn(list.length > 0 && 'pb-0')}>
      <CardHeader>
        <CardTitle>API tokens</CardTitle>
        <CardDescription>
          Tokens let your builds upload source maps with sentry-cli or a bundler plugin. They act
          for the whole organization, not for the person who made them.
        </CardDescription>
        <CardAction>
          <Button size="sm" onClick={() => setCreating(true)}>
            <Plus /> Create token
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={tokens.error} />
        {tokens.isSuccess && list.length === 0 && (
          <p className="text-sm text-muted-foreground">No tokens yet.</p>
        )}
        {list.length > 0 && (
          <ul className="-mx-6 divide-y border-t">
            {list.map((t) => (
              <li key={t.id} className="flex items-center gap-3 px-6 py-3">
                <span
                  aria-hidden
                  className="flex size-9 shrink-0 items-center justify-center rounded-md border bg-muted text-muted-foreground"
                >
                  <KeyRound className="size-4" />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-sm font-medium">{t.name}</span>
                    <code className="shrink-0 text-xs text-muted-foreground">
                      …{t.last_characters}
                    </code>
                    {isExpired(t) && <Badge variant="destructive">Expired</Badge>}
                  </div>
                  <div className="truncate text-sm text-muted-foreground">
                    {t.last_used_at ? `Last used ${timeAgo(t.last_used_at)}` : 'Never used'} ·{' '}
                    {describeExpiry(t.expires_at)}
                  </div>
                  <div className="truncate text-sm text-muted-foreground">
                    Created {timeAgo(t.created_at)}
                    {t.created_by && ` by ${t.created_by.name}`}
                  </div>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    revoke.reset()
                    setRevoking(t)
                  }}
                  aria-label={`Revoke ${t.name}`}
                >
                  Revoke
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      {creating && (
        <CreateTokenDialog org={org} onClose={() => setCreating(false)} onCreated={refresh} />
      )}
      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(open) => !open && setRevoking(null)}
        title={`Revoke ${revoking?.name}?`}
        description="Builds that use this token can no longer upload source maps. This cannot be undone."
        confirmLabel="Revoke"
        pending={revoke.isPending}
        error={revoke.error}
        onConfirm={() => revoking && revoke.mutate(revoking)}
      />
    </Card>
  )
}

function CreateTokenDialog({
  org,
  onClose,
  onCreated,
}: {
  org: Organization
  onClose: () => void
  onCreated: () => Promise<unknown>
}) {
  const [expiry, setExpiry] = useState('365')
  const create = useMutation({
    mutationFn: (name: string) =>
      api<Token>('POST', `/organizations/${org.slug}/tokens`, {
        name,
        expires_in_days: expiryOptions.find((o) => o.value === expiry)?.days ?? null,
      }),
    onSuccess: onCreated,
  })
  const created = create.data

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className={cn(created ? 'sm:max-w-2xl' : 'sm:max-w-lg')}>
        {created ? (
          <>
            <DialogHeader>
              <DialogTitle>{created.name} was created</DialogTitle>
              <DialogDescription>
                Copy it now: the token is not shown again. Add these variables to your CI so
                sentry-cli and the bundler plugins upload to this server.
              </DialogDescription>
            </DialogHeader>
            <CodeBlock code={created.env ?? ''} language="shell" />
            <DialogFooter>
              <Button onClick={onClose}>Done</Button>
            </DialogFooter>
          </>
        ) : (
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              create.mutate(formValues(e.currentTarget).name ?? '')
            }}
          >
            <DialogHeader>
              <DialogTitle>Create a token</DialogTitle>
              <DialogDescription>
                Name it after where it is used, so you know what breaks if you revoke it.
              </DialogDescription>
            </DialogHeader>
            <FormError error={create.error} />
            <Field
              name="name"
              label="Name"
              placeholder="GitHub Actions"
              maxLength={64}
              required
              autoFocus
              error={create.error}
            />
            <div className="grid gap-2">
              <Label htmlFor="token-expiry">Expires after</Label>
              <Select value={expiry} onValueChange={setExpiry}>
                <SelectTrigger id="token-expiry" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {expiryOptions.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" loading={create.isPending}>
                Create token
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
