import { useMutation, useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { Field, FormError, formValues } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import { Segmented } from '@/components/segmented'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ApiError } from '@/lib/api'
import { projectsQuery } from '@/lib/projects'
import { formatDuration } from '@/lib/traces'
import {
  createUptimeCheck,
  type IntervalUnit,
  intervalUnits,
  splitInterval,
  statusChoice,
  statusPresets,
  testUptimeCheck,
  type UptimeCheck,
  type UptimeInput,
  type UptimeResult,
  updateUptimeCheck,
} from '@/lib/uptime'
import { ResultLabel } from './status'

// CheckForm adds an uptime check, or edits the one it is given.
export function CheckForm({
  check,
  onCancel,
  onSaved,
}: {
  check?: UptimeCheck
  onCancel: () => void
  onSaved: (c: UptimeCheck) => void
}) {
  const org = useOrganization()
  const projects = useQuery({ ...projectsQuery(org.slug), enabled: !check })
  const [project, setProject] = useState(check?.project.slug ?? '')
  const [unit, setUnit] = useState(splitInterval(check?.interval ?? 60).unit)
  const [method, setMethod] = useState<'GET' | 'HEAD'>(check?.method ?? 'GET')
  const [trace, setTrace] = useState(check?.trace_requests ?? false)
  const [statuses, setStatuses] = useState(statusChoice(check?.expected_status ?? '200-299'))
  const form = useRef<HTMLFormElement>(null)
  const projectSlug = project || projects.data?.[0]?.slug || ''

  const read = (el: HTMLFormElement): UptimeInput => {
    const v = formValues(el)
    const input: UptimeInput = {
      name: v.name,
      url: v.url,
      method,
      interval: Number(v.every) * intervalUnits[unit],
      timeout: Number(v.timeout),
      expected_status: statuses === 'custom' ? v.expected_status : statusPresets[statuses],
      body_contains: method === 'GET' ? v.body_contains : '',
      environment: v.environment,
      trace_requests: trace,
      failure_threshold: Number(v.failure_threshold),
      recovery_threshold: Number(v.recovery_threshold),
    }
    if (!check) input.project = projectSlug
    return input
  }
  const save = useMutation({
    mutationFn: (input: UptimeInput) =>
      check ? updateUptimeCheck(org.slug, check.id, input) : createUptimeCheck(org.slug, input),
    onSuccess: onSaved,
  })
  const test = useMutation({
    mutationFn: (input: UptimeInput) =>
      testUptimeCheck(org.slug, { ...input, project: check?.project.slug ?? projectSlug }),
  })
  const error = save.error ?? test.error
  const fieldError = (name: string) => (error instanceof ApiError ? error.fields[name] : undefined)

  return (
    <form
      ref={form}
      className="grid gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        test.reset()
        save.mutate(read(e.currentTarget))
      }}
    >
      <FormError error={error} />
      <Card>
        <CardHeader>
          <CardTitle>Request</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-4">
          {!check && (
            <div className="grid gap-2">
              <Label htmlFor="uptime-project">Project</Label>
              <Select value={projectSlug} onValueChange={setProject}>
                <SelectTrigger id="uptime-project" className="w-full">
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
              {fieldError('project') ? (
                <p className="text-sm text-destructive">{fieldError('project')}</p>
              ) : (
                <p className="text-sm text-muted-foreground">Its issues open in this project.</p>
              )}
            </div>
          )}
          <Field
            name="url"
            label="URL"
            type="url"
            placeholder="https://example.com/health"
            defaultValue={check?.url}
            maxLength={2048}
            required
            autoFocus
            error={error}
          />
          <Field
            name="name"
            label="Name"
            placeholder="From the URL"
            defaultValue={check?.name}
            maxLength={64}
            error={error}
          />
          <div className="grid gap-4 sm:grid-cols-3">
            <div className="grid content-start gap-2">
              <Label>Method</Label>
              <Segmented
                label="Method"
                value={method}
                onValueChange={setMethod}
                options={[
                  { value: 'GET', label: 'GET' },
                  { value: 'HEAD', label: 'HEAD' },
                ]}
                className="w-full [&>*]:flex-1"
              />
            </div>
            <div className="grid content-start gap-2">
              <Label htmlFor="uptime-every">Check every</Label>
              <div className="flex gap-2">
                <Input
                  id="uptime-every"
                  name="every"
                  type="number"
                  min={1}
                  max={86400}
                  defaultValue={splitInterval(check?.interval ?? 60).every}
                  required
                  aria-invalid={fieldError('interval') ? true : undefined}
                  className="w-20"
                />
                <Select value={unit} onValueChange={(u) => setUnit(u as IntervalUnit)}>
                  <SelectTrigger aria-label="Unit" className="min-w-0 flex-1">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="second">Seconds</SelectItem>
                    <SelectItem value="minute">Minutes</SelectItem>
                    <SelectItem value="hour">Hours</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              {fieldError('interval') && (
                <p className="text-sm text-destructive">{fieldError('interval')}</p>
              )}
            </div>
            <Field
              name="timeout"
              label="Time out after (seconds)"
              type="number"
              min={1}
              max={60}
              defaultValue={check?.timeout ?? 10}
              required
              error={error}
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>When is it OK?</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-4">
          <div className="grid gap-2">
            <Label>Expected status</Label>
            <Segmented
              label="Expected status"
              value={statuses}
              onValueChange={setStatuses}
              options={[
                { value: '2xx', label: 'Any 2xx' },
                { value: '2xx-3xx', label: '2xx or 3xx' },
                { value: 'custom', label: 'Custom' },
              ]}
              className="w-full sm:w-auto sm:justify-self-start [&>*]:flex-1"
            />
            {statuses !== 'custom' && fieldError('expected_status') && (
              <p className="text-sm text-destructive">{fieldError('expected_status')}</p>
            )}
          </div>
          {statuses === 'custom' && (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field
                name="expected_status"
                label="Status codes"
                placeholder="200, 204, 301"
                defaultValue={
                  check && statusChoice(check.expected_status) === 'custom'
                    ? check.expected_status
                    : ''
                }
                hint="Codes and ranges, separated by commas, such as 200-204, 301."
                required
                error={error}
              />
            </div>
          )}
          {method === 'GET' && (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field
                name="body_contains"
                label="Response must contain"
                placeholder="Optional"
                defaultValue={check?.body_contains}
                maxLength={200}
                error={error}
              />
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Alerting</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              name="failure_threshold"
              label="Down after failures in a row"
              type="number"
              min={1}
              max={720}
              defaultValue={check?.failure_threshold ?? 2}
              required
              error={error}
            />
            <Field
              name="recovery_threshold"
              label="Up after successes in a row"
              type="number"
              min={1}
              max={720}
              defaultValue={check?.recovery_threshold ?? 1}
              required
              error={error}
            />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              name="environment"
              label="Environment"
              defaultValue={check?.environment ?? 'production'}
              hint="The environment of the issues the check opens."
              maxLength={64}
              required
              error={error}
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardContent>
          <div className="flex items-start gap-3">
            <Checkbox
              id="uptime-trace"
              className="mt-0.5"
              checked={trace}
              onCheckedChange={(v) => setTrace(v === true)}
            />
            <Label htmlFor="uptime-trace" className="grid min-w-0 gap-1 leading-normal font-normal">
              <span className="font-medium">Link results to traces</span>
              <span className="text-muted-foreground">
                If this service sends traces to Tracelet, see what it did for each check. Adds{' '}
                <code className="font-mono text-xs">traceparent</code> and{' '}
                <code className="font-mono text-xs">sentry-trace</code> headers to the request.
              </span>
            </Label>
          </div>
        </CardContent>
      </Card>

      {test.data && <TestResult result={test.data} />}
      <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-between">
        <Button
          type="button"
          variant="outline"
          loading={test.isPending}
          onClick={() => {
            if (!form.current?.reportValidity()) return
            save.reset()
            test.mutate(read(form.current))
          }}
        >
          Test
        </Button>
        <div className="flex flex-col-reverse gap-2 sm:flex-row">
          <Button type="button" variant="outline" onClick={onCancel}>
            Cancel
          </Button>
          <Button type="submit" loading={save.isPending}>
            {check ? 'Save' : 'Add check'}
          </Button>
        </div>
      </div>
    </form>
  )
}

function TestResult({ result }: { result: UptimeResult }) {
  return (
    <div className="grid gap-1 rounded-md border bg-muted/40 px-3 py-2.5" role="status">
      <div className="flex items-center gap-3 text-sm">
        <ResultLabel result={result} />
        {result.status_code && <span className="tabular-nums">{result.status_code}</span>}
        <span className="text-muted-foreground tabular-nums">
          {formatDuration(result.duration_ms)}
        </span>
      </div>
      {result.detail && <p className="text-sm text-muted-foreground">{result.detail}</p>}
    </div>
  )
}
