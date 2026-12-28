import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute } from '@tanstack/react-router'
import { BellRing, ChevronRight, Mail, MoreHorizontal, Plus, Send, Webhook } from 'lucide-react'
import type * as React from 'react'
import { useState } from 'react'
import { toast } from 'sonner'
import discordLogo from '@/assets/channels/discord.svg'
import slackLogo from '@/assets/channels/slack.svg'
import { CodeBlock } from '@/components/code-block'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyField } from '@/components/copy-field'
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
import { Checkbox } from '@/components/ui/checkbox'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  type Channel,
  type ChannelKind,
  channelKind,
  channelKinds,
  channelNames,
  channelsQuery,
  channelTarget,
  describeScope,
  describeTriggers,
  mailtoURL,
  type Rule,
  recipients,
  rulesQuery,
  type TestResult,
  webhookVerificationQuery,
} from '@/lib/alerts'
import { ApiError, api } from '@/lib/api'
import { canManage, instanceQuery, meQuery, type Organization } from '@/lib/auth'
import { preload } from '@/lib/preload'
import { type Project, projectsQuery } from '@/lib/projects'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/settings/alerts')({
  loader: ({ context, params }) => {
    const me = context.queryClient.getQueryData(meQuery.queryKey)
    const role = me?.organizations.find((o) => o.slug === params.orgSlug)?.role
    if (!role || !canManage(role)) return
    return preload(
      context.queryClient,
      channelsQuery(params.orgSlug),
      rulesQuery(params.orgSlug),
      projectsQuery(params.orgSlug),
      instanceQuery,
    )
  },
  component: AlertsSettings,
})

function AlertsSettings() {
  const org = useOrganization()
  if (!canManage(org.role)) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Alerts</CardTitle>
          <CardDescription>Only owners and admins can set up alerts.</CardDescription>
        </CardHeader>
      </Card>
    )
  }
  return (
    <div className="grid gap-6">
      <ChannelsCard org={org} />
      <RulesCard org={org} />
    </div>
  )
}

const channelLogos: Partial<Record<ChannelKind, string>> = {
  slack: slackLogo,
  discord: discordLogo,
}

function ChannelIcon({ kind, className }: { kind: ChannelKind; className?: string }) {
  const logo = channelLogos[kind]
  const Icon = kind === 'email' ? Mail : Webhook
  return (
    <span
      aria-hidden
      className={cn(
        'flex size-9 shrink-0 items-center justify-center rounded-md border',
        logo ? 'bg-white p-2 dark:bg-zinc-100' : 'bg-muted p-2 text-muted-foreground',
        className,
      )}
    >
      {logo ? (
        <img src={logo} alt="" className="size-full object-contain" />
      ) : (
        <Icon className="size-full" />
      )}
    </span>
  )
}

function DeliveryStatus({ channel }: { channel: Channel }) {
  const d = channel.last_delivery
  if (!d) return <span className="truncate">No alerts sent yet</span>
  if (d.status === 'sent') {
    return (
      <span className="inline-flex min-w-0 items-center gap-1.5">
        <span className="size-1.5 shrink-0 rounded-full bg-emerald-500" />
        <span className="truncate">Last alert delivered {timeAgo(d.at)}</span>
      </span>
    )
  }
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5 text-destructive" title={d.error}>
      <span className="size-1.5 shrink-0 rounded-full bg-destructive" />
      <span className="truncate">
        Last alert failed {timeAgo(d.at)}
        {d.error && `: ${d.error}`}
      </span>
    </span>
  )
}

function ChannelsCard({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const channels = useQuery(channelsQuery(org.slug))
  const [editing, setEditing] = useState<Channel | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Channel | null>(null)

  const refresh = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: channelsQuery(org.slug).queryKey }),
      queryClient.invalidateQueries({ queryKey: rulesQuery(org.slug).queryKey }),
    ])
  const test = useMutation({
    mutationFn: (c: Channel) =>
      api<TestResult>('POST', `/organizations/${org.slug}/alerts/channels/${c.id}/test`),
    onSuccess: (res, c) =>
      res.ok
        ? toast.success(`Test alert sent to ${c.name}.`)
        : toast.error(`${c.name} did not take the test alert`, { description: res.error }),
    onError: (err) => toast.error(err.message),
  })
  const remove = useMutation({
    mutationFn: (c: Channel) =>
      api<void>('DELETE', `/organizations/${org.slug}/alerts/channels/${c.id}`),
    onSuccess: async () => {
      toast.success(`${deleting?.name} was removed.`)
      setDeleting(null)
      await refresh()
    },
  })

  const list = channels.data ?? []
  return (
    <Card className={cn(list.length > 0 && 'pb-0')}>
      <CardHeader>
        <CardTitle>Channels</CardTitle>
        <CardDescription>Where alerts go. Send a test to check a channel works.</CardDescription>
        <CardAction>
          <Button size="sm" onClick={() => setEditing('new')}>
            <Plus /> Add channel
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={channels.error} />
        {channels.isSuccess && list.length === 0 && (
          <p className="text-sm text-muted-foreground">
            No channels yet. Add Slack, Discord, email or a webhook to start getting alerts.
          </p>
        )}
        {list.length > 0 && (
          <ul className="-mx-6 divide-y border-t">
            {list.map((c) => (
              <li key={c.id} className="flex items-center gap-3 px-6 py-3">
                <ChannelIcon kind={c.kind} />
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-medium">{c.name}</div>
                  <div className="truncate text-sm text-muted-foreground">
                    {channelKind(c.kind).label} · {channelTarget(c)}
                  </div>
                  <div className="flex min-w-0 text-sm text-muted-foreground">
                    <DeliveryStatus channel={c} />
                  </div>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  loading={test.isPending && test.variables?.id === c.id}
                  onClick={() => test.mutate(c)}
                  aria-label={`Send a test alert to ${c.name}`}
                >
                  <Send /> <span className="hidden sm:inline">Test</span>
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="ghost" size="icon" aria-label={`Actions for ${c.name}`}>
                      <MoreHorizontal />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => setEditing(c)}>Edit</DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      className="text-destructive focus:text-destructive"
                      onSelect={() => {
                        remove.reset()
                        setDeleting(c)
                      }}
                    >
                      Remove
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      <ChannelDialog
        org={org}
        channel={editing}
        onClose={() => setEditing(null)}
        onSaved={refresh}
      />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={`Remove ${deleting?.name}?`}
        description="Rules stop sending to this channel. Rules left without a channel send nothing until you give them one."
        confirmLabel="Remove"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => deleting && remove.mutate(deleting)}
      />
    </Card>
  )
}

const namePlaceholders: Record<ChannelKind, string> = {
  slack: '#alerts',
  discord: '#alerts',
  email: 'On-call team',
  webhook: 'On-call pager',
}

function ChannelDialog({
  org,
  channel,
  onClose,
  onSaved,
}: {
  org: Organization
  channel: Channel | 'new' | null
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const editing = channel !== 'new' && channel !== null ? channel : null
  const [kind, setKind] = useState<ChannelKind>('slack')
  const emailEnabled = useQuery(instanceQuery).data?.email_enabled ?? false
  const save = useMutation({
    mutationFn: (body: Record<string, string>) =>
      editing
        ? api<Channel>('PATCH', `/organizations/${org.slug}/alerts/channels/${editing.id}`, body)
        : api<Channel>('POST', `/organizations/${org.slug}/alerts/channels`, { ...body, kind }),
    onSuccess: async (c) => {
      await onSaved()
      if (editing || c.kind !== 'webhook') {
        toast.success(editing ? `${c.name} was saved.` : `${c.name} was added.`)
        close()
      }
    },
  })

  function close() {
    onClose()
    save.reset()
    setKind('slack')
  }

  const current = channelKind(editing?.kind ?? kind)
  const created = !editing && save.data
  return (
    <Dialog open={channel !== null} onOpenChange={(open) => !open && close()}>
      <DialogContent
        className={cn(
          'max-h-[90vh] overflow-y-auto',
          (created || editing?.kind === 'webhook') && 'sm:max-w-3xl',
          !(created || editing?.kind === 'webhook') && 'sm:max-w-lg',
        )}
      >
        {created ? (
          <>
            <DialogHeader>
              <DialogTitle>{created.name} was added</DialogTitle>
              <DialogDescription>
                Tracelet signs every request with this secret. Check the signature to know a request
                came from Tracelet. You can see the secret again by editing the channel.
              </DialogDescription>
            </DialogHeader>
            <div className="grid gap-2">
              <Label>Signing secret</Label>
              <CopyField
                value={created.secret ?? ''}
                label="Signing secret"
                copiedMessage="Signing secret copied."
              />
            </div>
            <WebhookVerification defaultOpen />
            <DialogFooter>
              <Button onClick={close}>Done</Button>
            </DialogFooter>
          </>
        ) : (
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              const values = formValues(e.currentTarget)
              if (current.value === 'email') values.url = mailtoURL(values.url)
              save.mutate(values)
            }}
          >
            <DialogHeader>
              <DialogTitle>{editing ? `Edit ${editing.name}` : 'Add a channel'}</DialogTitle>
              <DialogDescription>{current.hint}</DialogDescription>
            </DialogHeader>
            {!editing && (
              <fieldset className="grid grid-cols-2 gap-2">
                <legend className="sr-only">Kind</legend>
                {channelKinds.map((k) => {
                  const unavailable = k.value === 'email' && !emailEnabled
                  return (
                    <button
                      key={k.value}
                      type="button"
                      aria-pressed={kind === k.value}
                      disabled={unavailable}
                      onClick={() => {
                        setKind(k.value)
                        save.reset()
                      }}
                      className={cn(
                        'flex items-center gap-3 rounded-md border p-3 text-left text-sm font-medium outline-none transition-colors hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-60',
                        kind === k.value && 'border-primary bg-accent',
                      )}
                    >
                      <ChannelIcon kind={k.value} className="size-8" />
                      <span className="grid min-w-0 gap-0.5">
                        {k.label}
                        {unavailable && (
                          <span className="text-xs font-normal text-muted-foreground">
                            Needs SMTP on the server
                          </span>
                        )}
                      </span>
                    </button>
                  )
                })}
                {save.error instanceof ApiError && save.error.fields.kind && (
                  <p className="col-span-2 text-sm text-destructive">{save.error.fields.kind}</p>
                )}
              </fieldset>
            )}
            <FormError error={save.error} />
            <Field
              key={`name-${current.value}`}
              name="name"
              label="Name"
              placeholder={namePlaceholders[current.value]}
              defaultValue={editing?.name}
              maxLength={64}
              required
              autoFocus
              error={save.error}
            />
            <Field
              key={`url-${current.value}`}
              name="url"
              label={current.urlLabel}
              type={current.value === 'email' ? 'text' : 'url'}
              placeholder={current.placeholder}
              defaultValue={
                editing?.kind === 'email' ? recipients(editing.url).join(', ') : editing?.url
              }
              required
              error={save.error}
            />
            {editing?.secret && (
              <>
                <div className="grid gap-2">
                  <Label>Signing secret</Label>
                  <CopyField
                    value={editing.secret}
                    label="Signing secret"
                    copiedMessage="Signing secret copied."
                  />
                </div>
                <WebhookVerification />
              </>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button type="submit" loading={save.isPending}>
                {editing ? 'Save' : 'Add channel'}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}

function RulesCard({ org }: { org: Organization }) {
  const queryClient = useQueryClient()
  const rules = useQuery(rulesQuery(org.slug))
  const channels = useQuery(channelsQuery(org.slug))
  const projects = useQuery(projectsQuery(org.slug))
  const [editing, setEditing] = useState<Rule | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Rule | null>(null)

  const refresh = () => queryClient.invalidateQueries({ queryKey: rulesQuery(org.slug).queryKey })
  const toggle = useMutation({
    mutationFn: (r: Rule) =>
      api<Rule>('PATCH', `/organizations/${org.slug}/alerts/rules/${r.id}`, {
        enabled: !r.enabled,
      }),
    onSuccess: (r) => toast.success(r.enabled ? `${r.name} is on.` : `${r.name} is paused.`),
    onError: (err) => toast.error(err.message),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (r: Rule) => api<void>('DELETE', `/organizations/${org.slug}/alerts/rules/${r.id}`),
    onSuccess: async () => {
      toast.success(`${deleting?.name} was deleted.`)
      setDeleting(null)
      await refresh()
    },
  })

  const list = rules.data ?? []
  const channelList = channels.data ?? []
  const projectList = projects.data ?? []
  return (
    <Card className={cn(list.length > 0 && 'pb-0')}>
      <CardHeader>
        <CardTitle>Rules</CardTitle>
        <CardDescription>
          When to alert. A channel gets one alert per issue, however many rules match it.
        </CardDescription>
        <CardAction>
          <Button
            size="sm"
            variant={channelList.length ? 'default' : 'outline'}
            disabled={!channelList.length}
            onClick={() => setEditing('new')}
          >
            <Plus /> Add rule
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={rules.error} />
        {rules.isSuccess && list.length === 0 && (
          <p className="text-sm text-muted-foreground">
            {channelList.length
              ? 'No rules yet. Add one to be alerted about new issues, regressions or spikes.'
              : 'Add a channel first, then a rule that sends to it.'}
          </p>
        )}
        {list.length > 0 && (
          <ul className="-mx-6 divide-y border-t">
            {list.map((r) => (
              <li key={r.id} className="flex items-center gap-3 px-6 py-3">
                <span
                  aria-hidden
                  className={cn(
                    'flex size-9 shrink-0 items-center justify-center rounded-md border bg-muted text-muted-foreground',
                    r.enabled && 'text-brand',
                  )}
                >
                  <BellRing className="size-4" />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2 truncate text-sm font-medium">
                    {r.name}
                    {!r.enabled && <Badge variant="outline">Paused</Badge>}
                  </div>
                  <div className="truncate text-sm text-muted-foreground">
                    {describeTriggers(r)} in {describeScope(r.project_id, projectList)} →{' '}
                    {channelNames(r.channel_ids, channelList)}
                  </div>
                </div>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="ghost" size="icon" aria-label={`Actions for ${r.name}`}>
                      <MoreHorizontal />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => setEditing(r)}>Edit</DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => toggle.mutate(r)}>
                      {r.enabled ? 'Pause' : 'Turn on'}
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      className="text-destructive focus:text-destructive"
                      onSelect={() => {
                        remove.reset()
                        setDeleting(r)
                      }}
                    >
                      Delete
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      {editing !== null && (
        <RuleDialog
          org={org}
          rule={editing === 'new' ? null : editing}
          channels={channelList}
          projects={projectList}
          onClose={() => setEditing(null)}
          onSaved={refresh}
        />
      )}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={`Delete ${deleting?.name}?`}
        description="Its channels stop getting the alerts it sends. Alerts already on their way are still delivered."
        confirmLabel="Delete"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => deleting && remove.mutate(deleting)}
      />
    </Card>
  )
}

const allProjects = 'all'
const listFormat = new Intl.ListFormat('en', { type: 'conjunction' })

function RuleDialog({
  org,
  rule,
  channels,
  projects,
  onClose,
  onSaved,
}: {
  org: Organization
  rule: Rule | null
  channels: Channel[]
  projects: Project[]
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const [project, setProject] = useState(rule?.project_id?.toString() ?? allProjects)
  const [onNew, setOnNew] = useState(rule?.on_new_issue ?? true)
  const [onRegression, setOnRegression] = useState(rule?.on_regression ?? true)
  const [onSpike, setOnSpike] = useState(rule?.on_spike ?? false)
  const [spikeEvents, setSpikeEvents] = useState(String(rule?.spike_events ?? 100))
  const [spikeMinutes, setSpikeMinutes] = useState(String(rule?.spike_minutes ?? 10))
  const [selected, setSelected] = useState<number[]>(
    rule?.channel_ids ?? (channels.length === 1 ? [channels[0].id] : []),
  )
  const save = useMutation({
    mutationFn: (values: Record<string, string>) => {
      const body = {
        name: values.name,
        project_id: projectId,
        on_new_issue: onNew,
        on_regression: onRegression,
        on_spike: onSpike,
        ...(onSpike && {
          spike_events: Number(spikeEvents),
          spike_minutes: Number(spikeMinutes),
        }),
        channel_ids: selected,
      }
      return rule
        ? api<Rule>('PATCH', `/organizations/${org.slug}/alerts/rules/${rule.id}`, body)
        : api<Rule>('POST', `/organizations/${org.slug}/alerts/rules`, body)
    },
    onSuccess: async (r) => {
      await onSaved()
      toast.success(rule ? `${r.name} was saved.` : `${r.name} was added.`)
      onClose()
    },
  })
  const fieldError = (name: string) =>
    save.error instanceof ApiError ? save.error.fields[name] : undefined
  const triggers = describeTriggers({
    on_new_issue: onNew,
    on_regression: onRegression,
    on_spike: onSpike,
    spike_events: Number(spikeEvents),
    spike_minutes: Number(spikeMinutes),
  })
  const projectId = project === allProjects ? null : Number(project)
  const summary =
    !onNew && !onRegression && !onSpike
      ? 'Choose at least one thing to alert on.'
      : !selected.length
        ? 'Choose at least one channel to send to.'
        : `${triggers} in ${describeScope(projectId, projects)} go to ${listFormat.format(channels.filter((c) => selected.includes(c.id)).map((c) => c.name))}.`

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate(formValues(e.currentTarget))
          }}
        >
          <DialogHeader>
            <DialogTitle>{rule ? `Edit ${rule.name}` : 'Add a rule'}</DialogTitle>
            <DialogDescription>Choose what to alert on and where to send it.</DialogDescription>
          </DialogHeader>
          <FormError error={save.error} />
          <Field
            name="name"
            label="Name"
            placeholder="Production errors"
            defaultValue={rule?.name}
            maxLength={64}
            required
            autoFocus
            error={save.error}
          />
          <div className="grid gap-2">
            <Label htmlFor="rule-project">Project</Label>
            <Select value={project} onValueChange={setProject}>
              <SelectTrigger id="rule-project" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={allProjects}>All projects, including new ones</SelectItem>
                {projects.map((p) => (
                  <SelectItem key={p.id} value={p.id.toString()}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {fieldError('project_id') && (
              <p className="text-sm text-destructive">{fieldError('project_id')}</p>
            )}
          </div>
          <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Alert on</legend>
            <div className="divide-y overflow-hidden rounded-md border">
              <CheckOption
                id="rule-new"
                checked={onNew}
                onChange={setOnNew}
                label="New issues"
                description="The first time an error is seen."
              />
              <CheckOption
                id="rule-regression"
                checked={onRegression}
                onChange={setOnRegression}
                label="Regressions"
                description="A resolved issue happens again."
              />
              <CheckOption
                id="rule-spike"
                checked={onSpike}
                onChange={setOnSpike}
                label="Spikes"
                description="Many events for one issue in a short time."
              >
                {onSpike && (
                  <div className="grid gap-1.5 pl-7">
                    <div className="flex items-center gap-2 text-sm">
                      <Input
                        name="spike_events"
                        type="number"
                        inputMode="numeric"
                        min={1}
                        max={1000000}
                        required
                        value={spikeEvents}
                        onChange={(e) => setSpikeEvents(e.target.value)}
                        aria-label="Events"
                        aria-invalid={fieldError('spike_events') ? true : undefined}
                        className="h-8 w-20 bg-background"
                      />
                      <span className="shrink-0">events in</span>
                      <Input
                        name="spike_minutes"
                        type="number"
                        inputMode="numeric"
                        min={1}
                        max={1440}
                        required
                        value={spikeMinutes}
                        onChange={(e) => setSpikeMinutes(e.target.value)}
                        aria-label="Minutes"
                        aria-invalid={fieldError('spike_minutes') ? true : undefined}
                        className="h-8 w-16 bg-background"
                      />
                      <span className="shrink-0">
                        {spikeMinutes === '1' ? 'minute' : 'minutes'}
                      </span>
                    </div>
                    {fieldError('spike_events') || fieldError('spike_minutes') ? (
                      <p className="text-sm text-destructive">
                        {fieldError('spike_events') ?? fieldError('spike_minutes')}
                      </p>
                    ) : (
                      <p className="text-xs text-muted-foreground">
                        The same issue alerts again only after a cooldown.
                      </p>
                    )}
                  </div>
                )}
              </CheckOption>
            </div>
            {fieldError('triggers') && (
              <p className="text-sm text-destructive">{fieldError('triggers')}</p>
            )}
          </fieldset>
          <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Send to</legend>
            <div className="divide-y overflow-hidden rounded-md border">
              {channels.map((c) => (
                <CheckOption
                  key={c.id}
                  id={`rule-channel-${c.id}`}
                  checked={selected.includes(c.id)}
                  onChange={(on) =>
                    setSelected((s) => (on ? [...s, c.id] : s.filter((id) => id !== c.id)))
                  }
                  label={c.name}
                  description={`${channelKind(c.kind).label} · ${channelTarget(c)}`}
                  icon={<ChannelIcon kind={c.kind} className="size-7 p-1.5" />}
                />
              ))}
            </div>
            {fieldError('channel_ids') && (
              <p className="text-sm text-destructive">{fieldError('channel_ids')}</p>
            )}
          </fieldset>
          <p className="rounded-md bg-muted px-3 py-2.5 text-sm text-muted-foreground">{summary}</p>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={save.isPending}>
              {rule ? 'Save' : 'Add rule'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function CheckOption({
  id,
  checked,
  onChange,
  label,
  description,
  icon,
  children,
}: {
  id: string
  checked: boolean
  onChange: (checked: boolean) => void
  label: string
  description: string
  icon?: React.ReactNode
  children?: React.ReactNode
}) {
  return (
    <div className={cn('grid gap-3 px-3 py-2.5 transition-colors', checked && 'bg-accent/60')}>
      <div className="flex items-center gap-3">
        <Checkbox id={id} checked={checked} onCheckedChange={(v) => onChange(v === true)} />
        {icon}
        <Label htmlFor={id} className="grid min-w-0 flex-1 cursor-pointer gap-0.5 font-normal">
          <span className="truncate font-medium">{label}</span>
          <span className={cn('text-muted-foreground', icon && 'truncate')}>{description}</span>
        </Label>
      </div>
      {children}
    </div>
  )
}

// WebhookVerification explains how a receiver checks a request's signature. The snippets come
// from the server, whose tests run each one against the real signing code.
function WebhookVerification({ defaultOpen = false }: { defaultOpen?: boolean }) {
  const info = useQuery(webhookVerificationQuery)
  const [language, setLanguage] = useState(0)
  const v = info.data
  return (
    <Collapsible defaultOpen={defaultOpen} className="grid gap-3 rounded-md border p-4">
      <CollapsibleTrigger className="group flex items-center gap-2 text-left text-sm font-medium outline-none focus-visible:underline">
        <ChevronRight className="size-4 transition-transform group-data-[state=open]:rotate-90" />
        Verifying requests
      </CollapsibleTrigger>
      <CollapsibleContent className="grid min-w-0 gap-3 text-sm">
        <FormError error={info.error} />
        {v && (
          <>
            <p className="text-muted-foreground">Every request carries two headers:</p>
            <dl className="grid gap-2">
              <div className="grid gap-0.5">
                <dt className="font-mono text-xs">
                  {v.signature_header}: t=1767225600,v1=5257a869…
                </dt>
                <dd className="text-muted-foreground">
                  <span className="font-mono text-xs">t</span> is when it was sent, in Unix seconds.{' '}
                  <span className="font-mono text-xs">v1</span> is the hex HMAC-SHA256, made with
                  the signing secret, of <span className="font-mono text-xs">t</span>, a dot, and
                  the raw request body.
                </dd>
              </div>
              <div className="grid gap-0.5">
                <dt className="font-mono text-xs">{v.delivery_header}: 42</dt>
                <dd className="text-muted-foreground">
                  The same on every retry of an alert, so you can skip one you already handled. Test
                  alerts get their own, starting with test-.
                </dd>
              </div>
            </dl>
            <p className="text-muted-foreground">
              To check a request, compute the HMAC yourself from the raw body, before parsing the
              JSON, and compare it with <span className="font-mono text-xs">v1</span> in constant
              time. Reject requests older than {v.tolerance_seconds / 60} minutes, so a captured one
              cannot be replayed.
            </p>
            <div className="flex gap-1" role="tablist" aria-label="Language">
              {v.snippets.map((s, i) => (
                <Button
                  key={s.language}
                  type="button"
                  role="tab"
                  aria-selected={language === i}
                  size="sm"
                  variant={language === i ? 'secondary' : 'ghost'}
                  onClick={() => setLanguage(i)}
                >
                  {s.label}
                </Button>
              ))}
            </div>
            <CodeBlock code={v.snippets[language].code} language={v.snippets[language].language} />
          </>
        )}
      </CollapsibleContent>
    </Collapsible>
  )
}
