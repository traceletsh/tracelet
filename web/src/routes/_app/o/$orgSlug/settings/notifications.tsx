import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute } from '@tanstack/react-router'
import { Send } from 'lucide-react'
import { toast } from 'sonner'
import { FormError } from '@/components/form'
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
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import type { TestResult } from '@/lib/alerts'
import { api } from '@/lib/api'
import { instanceQuery, meQuery } from '@/lib/auth'
import { describeSchedule, type Notifications, notificationsQuery } from '@/lib/notifications'
import { preload } from '@/lib/preload'

export const Route = createFileRoute('/_app/o/$orgSlug/settings/notifications')({
  loader: ({ context, params }) =>
    preload(context.queryClient, notificationsQuery(params.orgSlug), instanceQuery),
  component: NotificationSettings,
})

function NotificationSettings() {
  const org = useOrganization()
  const queryClient = useQueryClient()
  const instance = useQuery(instanceQuery).data
  const me = useQuery(meQuery).data
  const settings = useQuery(notificationsQuery(org.slug))
  const update = useMutation({
    mutationFn: (on: boolean) =>
      api<Notifications>('PATCH', `/organizations/${org.slug}/notifications`, {
        weekly_summary: on,
      }),
    onSuccess: (n) => {
      queryClient.setQueryData(notificationsQuery(org.slug).queryKey, n)
      toast.success(n.weekly_summary ? 'Weekly summary is on.' : 'Weekly summary is off.')
    },
    onError: (err) => toast.error(err.message),
  })
  const preview = useMutation({
    mutationFn: () =>
      api<TestResult>('POST', `/organizations/${org.slug}/notifications/weekly-summary/preview`),
    onSuccess: (res) =>
      res.ok
        ? toast.success(`Last week's summary was sent to ${me?.user.email}.`)
        : toast.error('The summary could not be sent', { description: res.error }),
    onError: (err) => toast.error(err.message),
  })

  const summary = instance?.weekly_summary
  const available = summary?.enabled ?? false
  const on = settings.data?.weekly_summary ?? false
  return (
    <Card>
      <CardHeader>
        <CardTitle>Weekly summary</CardTitle>
        <CardDescription>
          An email about last week in {org.name}: how many events came in, new issues and
          regressions still open, the busiest issues, and what is assigned to you. Only for you;
          everyone in the organization chooses for themselves.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={settings.error} />
        <div className="flex items-start gap-3 rounded-md border px-3 py-3 has-disabled:bg-muted/40">
          <Checkbox
            id="weekly-summary"
            className="mt-0.5"
            checked={available && on}
            disabled={!available || !settings.isSuccess || update.isPending}
            onCheckedChange={(v) => update.mutate(v === true)}
          />
          <Label htmlFor="weekly-summary" className="grid min-w-0 gap-0.5 font-normal">
            <span className="font-medium">Email me a weekly summary</span>
            {available && summary && (
              <span className="text-muted-foreground">
                {describeSchedule(summary.day, summary.hour)}, to {me?.user.email}. Quiet weeks are
                skipped.
              </span>
            )}
          </Label>
        </div>
        {!available && instance && (
          <p className="text-sm text-muted-foreground">
            {instance.email_enabled ? (
              'Weekly summaries are turned off on this server.'
            ) : (
              <>
                Email is not set up on this server, so summaries cannot be sent. Whoever runs
                Tracelet can set it up with{' '}
                <code className="font-mono text-xs">TRACELET_SMTP_HOST</code> and{' '}
                <code className="font-mono text-xs">TRACELET_SMTP_FROM</code>.
              </>
            )}
          </p>
        )}
      </CardContent>
      {available && (
        <CardFooter className="justify-end">
          <Button
            variant="outline"
            size="sm"
            loading={preview.isPending}
            onClick={() => preview.mutate()}
          >
            <Send /> Send me last week's
          </Button>
        </CardFooter>
      )}
    </Card>
  )
}
