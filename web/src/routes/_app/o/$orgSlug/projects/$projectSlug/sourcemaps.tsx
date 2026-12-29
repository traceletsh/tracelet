import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { ChevronRight, FileCode2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { CodeBlock } from '@/components/code-block'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { FormError } from '@/components/form'
import { useOrganization } from '@/components/organization-context'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { canManage } from '@/lib/auth'
import { preload } from '@/lib/preload'
import {
  type Bundle,
  bundleFilesQuery,
  bundlesQuery,
  bundlesQueryKey,
  deleteBundle,
  fileTypeLabels,
  formatBytes,
  sourceMapSetupQuery,
} from '@/lib/sourcemaps'
import { timeAgo } from '@/lib/time'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug/projects/$projectSlug/sourcemaps')({
  loader: ({ context, params }) =>
    Promise.all([
      preload(context.queryClient, sourceMapSetupQuery(params.orgSlug, params.projectSlug)),
      context.queryClient.prefetchInfiniteQuery(bundlesQuery(params.orgSlug, params.projectSlug)),
    ]),
  component: SourceMaps,
})

function SourceMaps() {
  const { orgSlug, projectSlug } = Route.useParams()
  const bundles = useInfiniteQuery(bundlesQuery(orgSlug, projectSlug))
  const first = bundles.data?.pages[0]
  const empty = first?.count === 0
  return (
    <div className="grid w-full max-w-4xl gap-6">
      {/* With nothing uploaded yet, how to upload comes first. */}
      {empty && <SetupCard />}
      <BundlesCard />
      {first && !empty && <SetupCard />}
    </div>
  )
}

function BundlesCard() {
  const { orgSlug, projectSlug } = Route.useParams()
  const org = useOrganization()
  const queryClient = useQueryClient()
  const bundles = useInfiniteQuery(bundlesQuery(orgSlug, projectSlug))
  const [deleting, setDeleting] = useState<Bundle | null>(null)
  const remove = useMutation({
    mutationFn: (b: Bundle) => deleteBundle(orgSlug, projectSlug, b.id),
    onSuccess: async () => {
      toast.success('The bundle was deleted.')
      setDeleting(null)
      await queryClient.invalidateQueries({ queryKey: bundlesQueryKey(orgSlug, projectSlug) })
    },
  })

  const first = bundles.data?.pages[0]
  const list = bundles.data?.pages.flatMap((p) => p.bundles) ?? []
  return (
    <Card className={cn(list.length > 0 && !bundles.hasNextPage && 'pb-0')}>
      <CardHeader>
        <CardTitle>Uploaded bundles</CardTitle>
        <CardDescription>
          {first && first.count > 0 ? (
            <>
              {first.count.toLocaleString()} {first.count === 1 ? 'bundle' : 'bundles'},{' '}
              {formatBytes(first.size)}. Bundles not used for {first.retention_days} days are
              deleted.
            </>
          ) : (
            'Each build uploads a bundle of its minified files and their source maps, so stack traces show your own code.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FormError error={bundles.error} />
        {bundles.isPending && <Skeleton className="h-24" />}
        {first?.count === 0 && (
          <p className="text-sm text-muted-foreground">Nothing uploaded yet.</p>
        )}
        {list.length > 0 && (
          <ul className={cn('-mx-6 divide-y border-t', bundles.hasNextPage && 'border-b')}>
            {list.map((b) => (
              <BundleRow
                key={b.id}
                bundle={b}
                canDelete={canManage(org.role)}
                onDelete={() => {
                  remove.reset()
                  setDeleting(b)
                }}
              />
            ))}
          </ul>
        )}
        {bundles.hasNextPage && (
          <Button
            variant="outline"
            className="justify-self-center"
            loading={bundles.isFetchingNextPage}
            onClick={() => bundles.fetchNextPage()}
          >
            Show more
          </Button>
        )}
      </CardContent>
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={
          deleting?.release ? `Delete the bundle of ${deleting.release}?` : 'Delete this bundle?'
        }
        description={
          deleting && deleting.projects > 1
            ? 'New events of this project are no longer mapped with it. It stays with the other projects it was uploaded for.'
            : 'New events are no longer mapped with it; events already stored keep their stack traces. This cannot be undone.'
        }
        confirmLabel="Delete"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => deleting && remove.mutate(deleting)}
      />
    </Card>
  )
}

function BundleRow({
  bundle: b,
  canDelete,
  onDelete,
}: {
  bundle: Bundle
  canDelete: boolean
  onDelete: () => void
}) {
  const [open, setOpen] = useState(false)
  const files = `${b.file_count.toLocaleString()} ${b.file_count === 1 ? 'file' : 'files'}`
  const debugIDs =
    b.debug_ids > 0
      ? ` · ${b.debug_ids.toLocaleString()} debug ${b.debug_ids === 1 ? 'ID' : 'IDs'}`
      : ''
  return (
    <li>
      <div className="flex items-center gap-3 px-6 py-3">
        <button
          type="button"
          onClick={() => setOpen(!open)}
          aria-expanded={open}
          aria-label={open ? 'Hide files' : 'Show files'}
          className="flex min-w-0 flex-1 items-center gap-3 rounded-md text-left outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
        >
          <ChevronRight
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform',
              open && 'rotate-90',
            )}
          />
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-center gap-2">
              <span className={cn('truncate text-sm font-medium', b.release && 'font-mono')}>
                {b.release || 'No release'}
              </span>
              {b.dist && <Badge variant="outline">{b.dist}</Badge>}
            </div>
            <div className="truncate text-sm text-muted-foreground">
              {files} · {formatBytes(b.size)}
              {debugIDs}
            </div>
            <div className="truncate text-sm text-muted-foreground">
              Uploaded {timeAgo(b.created_at)}
              {b.token_name && ` with ${b.token_name}`} ·{' '}
              {b.last_used_at ? `last used ${timeAgo(b.last_used_at)}` : 'not used yet'}
            </div>
          </div>
        </button>
        {canDelete && (
          <Button variant="outline" size="sm" onClick={onDelete}>
            Delete
          </Button>
        )}
      </div>
      {open && <BundleFiles bundle={b} />}
    </li>
  )
}

function BundleFiles({ bundle }: { bundle: Bundle }) {
  const { orgSlug, projectSlug } = Route.useParams()
  const files = useQuery(bundleFilesQuery(orgSlug, projectSlug, bundle.id))
  if (files.isPending) return <Skeleton className="mx-6 mb-3 h-16" />
  if (files.error) {
    return (
      <div className="px-6 pb-3">
        <FormError error={files.error} />
      </div>
    )
  }
  const { files: list, total } = files.data
  return (
    <div className="px-6 pb-3 pl-13">
      <ul className="grid gap-1 rounded-md border bg-muted/40 p-2 text-sm">
        {list.map((f) => (
          <li key={f.path} className="flex min-w-0 items-center gap-2 px-1">
            <FileCode2 className="size-4 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1 truncate font-mono text-xs" title={f.url}>
              {f.url}
            </span>
            <span className="shrink-0 text-xs text-muted-foreground">
              {fileTypeLabels[f.type] ?? f.type} · {formatBytes(f.size)}
            </span>
          </li>
        ))}
      </ul>
      {total > list.length && (
        <p className="mt-2 text-xs text-muted-foreground">
          The first {list.length.toLocaleString()} of {total.toLocaleString()} files, by URL.
        </p>
      )}
    </div>
  )
}

function SetupCard() {
  const { orgSlug, projectSlug } = Route.useParams()
  const setup = useQuery(sourceMapSetupQuery(orgSlug, projectSlug))
  const [picked, setPicked] = useState<string | null>(null)
  const guides = setup.data ?? []
  const guide = guides.find((g) => g.id === picked) ?? guides[0]
  return (
    <Card>
      <CardHeader>
        <CardTitle>Upload source maps</CardTitle>
        <CardDescription>
          Use the Sentry bundler plugins or sentry-cli with an{' '}
          <Link
            to="/o/$orgSlug/settings/tokens"
            params={{ orgSlug }}
            className="text-foreground underline underline-offset-4"
          >
            organization token
          </Link>
          . Events find their source maps by the debug IDs these tools add to your files.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <FormError error={setup.error} />
        {setup.isPending && <Skeleton className="h-48" />}
        {guide && (
          <>
            <div className="flex flex-wrap gap-2" role="tablist" aria-label="Uploader">
              {guides.map((g) => (
                <button
                  key={g.id}
                  type="button"
                  role="tab"
                  aria-selected={g.id === guide.id}
                  onClick={() => setPicked(g.id)}
                  className={cn(
                    'rounded-md border px-2.5 py-1.5 text-sm transition-colors outline-none hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50',
                    g.id === guide.id && 'border-primary bg-accent font-medium',
                  )}
                >
                  {g.label}
                </button>
              ))}
            </div>
            <ol className="grid gap-6">
              {guide.steps.map((step, i) => (
                <li key={step.title} className="grid gap-3">
                  <div className="flex items-start gap-3">
                    <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium">
                      {i + 1}
                    </span>
                    <div className="grid gap-0.5">
                      <h3 className="text-sm font-medium">{step.title}</h3>
                      {step.description && (
                        <p className="text-sm text-muted-foreground">{step.description}</p>
                      )}
                    </div>
                  </div>
                  <CodeBlock code={step.code} language={step.language} />
                </li>
              ))}
            </ol>
          </>
        )}
      </CardContent>
    </Card>
  )
}
