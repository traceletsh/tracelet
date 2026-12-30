import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Field, FormError, formValues } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { TabNav } from '@/components/tab-nav'
import { Button } from '@/components/ui/button'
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
import { ApiError } from '@/lib/api'
import {
  createMonitor,
  type IntervalUnit,
  type Monitor,
  type MonitorInput,
  updateMonitor,
} from '@/lib/monitors'
import { projectsQuery } from '@/lib/projects'
import { cn } from '@/lib/utils'

const units: IntervalUnit[] = ['minute', 'hour', 'day', 'week', 'month', 'year']
type Kind = 'crontab' | 'interval' | 'none'

// MonitorForm creates a monitor, or edits the one it is given. A job that sends its own
// schedule in a check-in overrides what is set here.
export function MonitorForm({
  monitor,
  onClose,
  onSaved,
}: {
  monitor?: Monitor
  onClose: () => void
  onSaved: (m: Monitor) => void
}) {
  const org = useOrganization()
  const projects = useQuery({ ...projectsQuery(org.slug), enabled: !monitor })
  const [project, setProject] = useState(monitor?.project.slug ?? '')
  const [kind, setKind] = useState<Kind>(monitor ? (monitor.schedule?.type ?? 'none') : 'crontab')
  const [unit, setUnit] = useState<IntervalUnit>(monitor?.schedule?.unit ?? 'hour')
  const save = useMutation({
    mutationFn: (input: MonitorInput) =>
      monitor ? updateMonitor(org.slug, monitor.id, input) : createMonitor(org.slug, input),
    onSuccess: onSaved,
  })
  const projectSlug = project || projects.data?.[0]?.slug || ''
  const fieldError = (name: string) =>
    save.error instanceof ApiError ? save.error.fields[name] : undefined

  const submit = (form: HTMLFormElement) => {
    const v = formValues(form)
    const timezone = v.timezone?.trim() || 'UTC'
    const input: MonitorInput = {
      name: v.name,
      margin: Number(v.margin),
      max_runtime: Number(v.max_runtime),
      failure_threshold: Number(v.failure_threshold),
      recovery_threshold: Number(v.recovery_threshold),
    }
    if (!monitor) {
      input.project = projectSlug
      input.slug = v.slug
    }
    if (kind === 'crontab') input.schedule = { type: 'crontab', crontab: v.crontab, timezone }
    if (kind === 'interval') {
      input.schedule = { type: 'interval', every: Number(v.every), unit, timezone }
    }
    if (kind === 'none') input.clear_schedule = true
    save.mutate(input)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            submit(e.currentTarget)
          }}
        >
          <DialogHeader>
            <DialogTitle>{monitor ? `Edit ${monitor.name}` : 'Add a cron monitor'}</DialogTitle>
            {!monitor && (
              <DialogDescription>
                Jobs that check in with a new slug get a monitor on their own; add one here to be
                alerted before the first run.
              </DialogDescription>
            )}
          </DialogHeader>
          <FormError error={save.error} />
          {!monitor && (
            <div className="grid gap-2">
              <Label htmlFor="monitor-project">Project</Label>
              <Select value={projectSlug} onValueChange={setProject}>
                <SelectTrigger id="monitor-project" className="w-full">
                  <SelectValue placeholder="Choose a project" />
                </SelectTrigger>
                <SelectContent>
                  {(projects.data ?? []).map((p) => (
                    <SelectItem key={p.slug} value={p.slug}>
                      <PlatformIcon
                        platform={p.platform}
                        className="size-4 rounded-sm border-0 bg-transparent p-0 dark:bg-transparent"
                      />
                      {p.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {fieldError('project') && (
                <p className="text-sm text-destructive">{fieldError('project')}</p>
              )}
            </div>
          )}
          <Field
            name="name"
            label="Name"
            placeholder="Nightly backup"
            defaultValue={monitor?.name}
            maxLength={64}
            required
            autoFocus
            error={save.error}
          />
          {!monitor && (
            <Field
              name="slug"
              label="Slug"
              placeholder="From the name"
              hint="What the job sends as its monitor slug."
              maxLength={50}
              error={save.error}
            />
          )}

          <div className="grid gap-2">
            <Label>Schedule</Label>
            <TabNav>
              {(
                [
                  ['crontab', 'Crontab'],
                  ['interval', 'Interval'],
                  ['none', 'None'],
                ] as const
              ).map(([value, label]) => (
                <button
                  key={value}
                  type="button"
                  aria-pressed={kind === value}
                  onClick={() => setKind(value)}
                  className={cn(
                    'inline-flex h-8 flex-1 items-center justify-center rounded-md px-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground',
                    kind === value && 'bg-background text-foreground shadow-sm',
                  )}
                >
                  {label}
                </button>
              ))}
            </TabNav>
            {kind === 'none' && (
              <p className="text-sm text-muted-foreground">
                Runs are recorded and failures reported, but a run that never starts goes unnoticed.
              </p>
            )}
            {fieldError('schedule') && (
              <p className="text-sm text-destructive">{fieldError('schedule')}</p>
            )}
          </div>
          {kind === 'crontab' && (
            <Field
              name="crontab"
              label="Crontab"
              placeholder="0 3 * * *"
              defaultValue={monitor?.schedule?.crontab}
              className="font-mono"
              required
            />
          )}
          {kind === 'interval' && (
            <div className="grid grid-cols-2 gap-3">
              <Field
                name="every"
                label="Every"
                type="number"
                min={1}
                max={1000}
                defaultValue={monitor?.schedule?.every ?? 1}
                required
              />
              <div className="grid content-start gap-2">
                <Label htmlFor="monitor-unit">Unit</Label>
                <Select value={unit} onValueChange={(v) => setUnit(v as IntervalUnit)}>
                  <SelectTrigger id="monitor-unit" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {units.map((u) => (
                      <SelectItem key={u} value={u}>
                        {u[0].toUpperCase() + u.slice(1)}s
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
          )}
          {kind !== 'none' && (
            <Field
              name="timezone"
              label="Timezone"
              placeholder="UTC"
              defaultValue={monitor?.schedule?.timezone ?? 'UTC'}
              hint="An IANA name, such as Europe/Amsterdam."
            />
          )}

          <div className="grid grid-cols-2 gap-3">
            <Field
              name="margin"
              label="Late after (minutes)"
              type="number"
              min={1}
              max={1440}
              defaultValue={monitor?.margin ?? 1}
              required
              error={save.error}
            />
            <Field
              name="max_runtime"
              label="Time out after (minutes)"
              type="number"
              min={1}
              max={1440}
              defaultValue={monitor?.max_runtime ?? 30}
              required
              error={save.error}
            />
            <Field
              name="failure_threshold"
              label="Alert after failures"
              type="number"
              min={1}
              max={720}
              defaultValue={monitor?.failure_threshold ?? 1}
              required
              error={save.error}
            />
            <Field
              name="recovery_threshold"
              label="Recover after successes"
              type="number"
              min={1}
              max={720}
              defaultValue={monitor?.recovery_threshold ?? 1}
              required
              error={save.error}
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={save.isPending}>
              {monitor ? 'Save' : 'Add monitor'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
