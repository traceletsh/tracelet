import { ChevronRight } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { escapeHTML, highlightLines } from '@/lib/highlight'
import {
  contextLines,
  type Exception,
  type Frame,
  frameLanguage,
  frameLocation,
  hasContext,
  stackRows,
  unmappedFrame,
} from '@/lib/issues'
import { cn } from '@/lib/utils'
import { KeyValues } from './issue-bits'

// Exceptions shows a chain with the exception that was raised first and what caused it below,
// as Sentry SDKs send the cause first. With rootCause, the first cause leads instead and what
// wrapped it follows. With openRaised false, the leading exception's frames start closed, for a
// page that already shows its code.
export function Exceptions({
  exceptions,
  rootCause = false,
  platform,
  openRaised = true,
}: {
  exceptions: Exception[]
  rootCause?: boolean
  platform: string
  openRaised?: boolean
}) {
  const ordered = rootCause ? exceptions : [...exceptions].reverse()
  return (
    <div className="grid gap-6">
      {ordered.map((x, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the chain has no ids
        <div key={i} className="grid gap-3">
          {i > 0 && (
            <p className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
              {rootCause ? 'Wrapped by' : 'Caused by'}
            </p>
          )}
          <div className="grid gap-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 font-semibold wrap-anywhere">{x.type || 'Error'}</span>
              {x.mechanism?.handled === false && <Badge variant="destructive">Unhandled</Badge>}
              {x.mechanism?.type && (
                <Badge variant="outline" className="font-mono text-[11px] font-normal">
                  {x.mechanism.type}
                </Badge>
              )}
            </div>
            {x.value && (
              <p className="font-mono text-sm break-words whitespace-pre-wrap text-muted-foreground">
                {x.value}
              </p>
            )}
          </div>
          {x.stacktrace?.frames.length ? (
            <StackTrace
              frames={x.stacktrace.frames}
              rawFrames={x.stacktrace.raw_frames}
              platform={platform}
              openNearest={i > 0 || openRaised}
            />
          ) : null}
        </div>
      ))}
    </div>
  )
}

// StackTrace shows frames as source maps mapped them; with rawFrames, the frames as the SDK
// sent them are a click away.
export function StackTrace({
  frames: mapped,
  rawFrames,
  platform,
  openNearest = true,
}: {
  frames: Frame[]
  rawFrames?: Frame[]
  platform: string
  openNearest?: boolean
}) {
  const [showAll, setShowAll] = useState(false)
  const [minified, setMinified] = useState(false)
  const frames = minified && rawFrames ? rawFrames : mapped
  const rows = stackRows(frames, showAll)
  const foldable = frames.some((f) => f.in_app) && frames.some((f) => !f.in_app)
  // The frame that raised, or the app's frame nearest to it, opens on its own.
  const opened = openNearest && rows.find((r) => r.kind === 'frame' && hasContext(r.frame))
  const openIndex = opened && opened.kind === 'frame' ? opened.index : -1

  return (
    <div className="grid gap-2">
      {(foldable || rawFrames) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          {rawFrames ? (
            <fieldset className="flex rounded-md border p-0.5">
              <legend className="sr-only">Frames</legend>
              {[false, true].map((m) => (
                <Button
                  key={String(m)}
                  variant="ghost"
                  size="xs"
                  aria-pressed={minified === m}
                  className={cn(minified === m ? 'bg-muted' : 'text-muted-foreground')}
                  onClick={() => setMinified(m)}
                >
                  {m ? 'Minified' : 'Original'}
                </Button>
              ))}
            </fieldset>
          ) : (
            <span />
          )}
          {foldable && (
            <Button variant="ghost" size="xs" onClick={() => setShowAll((v) => !v)}>
              {showAll ? 'Only my code' : 'Show library frames'}
            </Button>
          )}
        </div>
      )}
      {/* Keys change with the view, so frames open afresh in the other one. */}
      <ol key={String(minified)} className="divide-y overflow-hidden rounded-lg border">
        {rows.map((row) =>
          row.kind === 'frame' ? (
            <li key={row.index}>
              <FrameView
                frame={row.frame}
                platform={platform}
                defaultOpen={row.index === openIndex}
              />
            </li>
          ) : (
            <li key={`lib-${row.frames[0].index}`}>
              <LibraryFrames frames={row.frames.map((f) => f.frame)} platform={platform} />
            </li>
          ),
        )}
      </ol>
    </div>
  )
}

// Unmapped tells why a source map did not map the frame, in a word and, on hover, in full.
function Unmapped({ frame }: { frame: Frame }) {
  const why = unmappedFrame(frame)
  if (!why) return null
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant="outline" className="shrink-0 text-[11px] font-normal text-muted-foreground">
          {why.label}
        </Badge>
      </TooltipTrigger>
      <TooltipContent className="max-w-64">{why.reason}</TooltipContent>
    </Tooltip>
  )
}

function FrameTitle({ frame }: { frame: Frame }) {
  return (
    <span className="min-w-0 truncate font-mono text-[13px]">
      <span className={cn(frame.in_app ? 'font-medium text-foreground' : 'text-muted-foreground')}>
        {frameLocation(frame)}
      </span>
      {frame.function && (
        <>
          <span className="text-muted-foreground"> in </span>
          <span className={cn(frame.in_app ? 'text-foreground' : 'text-muted-foreground')}>
            {frame.function}
          </span>
        </>
      )}
      {frame.lineno ? (
        <span className="text-muted-foreground">
          {' '}
          at line {frame.lineno}
          {frame.colno ? `:${frame.colno}` : ''}
        </span>
      ) : null}
    </span>
  )
}

function FrameView({
  frame,
  platform,
  defaultOpen,
}: {
  frame: Frame
  platform: string
  defaultOpen: boolean
}) {
  const [open, setOpen] = useState(defaultOpen)
  if (!hasContext(frame)) {
    return (
      <div className={cn('flex items-center gap-2 px-3 py-2', !frame.in_app && 'bg-muted/30')}>
        <span className="size-4 shrink-0" />
        <FrameTitle frame={frame} />
        <span className="ml-auto flex shrink-0 gap-1.5">
          <Unmapped frame={frame} />
        </span>
      </div>
    )
  }
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger
        className={cn(
          'flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-muted/50',
          !frame.in_app && 'bg-muted/30',
        )}
      >
        <ChevronRight
          className={cn(
            'size-4 shrink-0 text-muted-foreground transition-transform',
            open && 'rotate-90',
          )}
        />
        <FrameTitle frame={frame} />
        <span className="ml-auto flex shrink-0 gap-1.5">
          <Unmapped frame={frame} />
          {frame.in_app && (
            <Badge variant="secondary" className="text-[11px]">
              Your code
            </Badge>
          )}
        </span>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <FrameContext frame={frame} platform={platform} />
      </CollapsibleContent>
    </Collapsible>
  )
}

// useHighlighted returns the lines as HTML: escaped at once, colored once the highlighter loads.
function useHighlighted(lines: string[], language: string): string[] {
  const key = lines.join('\n')
  const [html, setHTML] = useState(() => lines.map(escapeHTML))
  // biome-ignore lint/correctness/useExhaustiveDependencies: key stands for lines
  useEffect(() => {
    let current = true
    setHTML(lines.map(escapeHTML))
    highlightLines(lines, language)
      .then((h) => current && setHTML(h))
      .catch(() => {})
    return () => {
      current = false
    }
  }, [key, language])
  return html
}

function FrameContext({ frame, platform }: { frame: Frame; platform: string }) {
  return (
    <div className="grid gap-3 border-t pb-3">
      <CodeLines frame={frame} platform={platform} />
      {frame.vars && Object.keys(frame.vars).length > 0 && (
        <div className="grid gap-2 px-4">
          <p className="text-xs font-medium text-muted-foreground">Local variables</p>
          <KeyValues entries={Object.entries(frame.vars)} />
        </div>
      )}
    </div>
  )
}

// CodeLines shows a frame's source around the failing line, highlighted, the line marked.
export function CodeLines({
  frame,
  platform,
  className,
}: {
  frame: Frame
  platform: string
  className?: string
}) {
  const lines = contextLines(frame)
  const html = useHighlighted(
    lines.map((l) => l.text),
    frameLanguage(frame, platform),
  )
  if (!lines.length) return null
  return (
    <pre
      className={cn(
        'overflow-x-auto bg-zinc-950 py-2 font-mono text-[13px] leading-5 text-zinc-100 [tab-size:4]',
        className,
      )}
    >
      {lines.map((l, i) => (
        <div
          // biome-ignore lint/suspicious/noArrayIndexKey: lines are positional
          key={i}
          className={cn(
            'flex min-w-fit border-l-2 border-transparent pr-4',
            l.current && 'border-red-500 bg-red-500/20',
          )}
        >
          <span
            className={cn(
              'w-14 shrink-0 pr-3 text-right text-zinc-500 select-none',
              l.current && 'text-zinc-200',
            )}
          >
            {l.number ?? ''}
          </span>
          <code
            className="whitespace-pre"
            // biome-ignore lint/security/noDangerouslySetInnerHtml: highlighting escapes the code
            dangerouslySetInnerHTML={{ __html: html[i] ?? '' }}
          />
        </div>
      ))}
    </pre>
  )
}

function LibraryFrames({ frames, platform }: { frames: Frame[]; platform: string }) {
  const [open, setOpen] = useState(false)
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger className="flex w-full items-center gap-2 bg-muted/30 px-3 py-1.5 text-left text-xs text-muted-foreground hover:bg-muted/60">
        <ChevronRight className={cn('size-4 shrink-0 transition-transform', open && 'rotate-90')} />
        {frames.length} library {frames.length === 1 ? 'frame' : 'frames'}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ol className="divide-y border-t">
          {frames.map((f, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: frames have no ids
            <li key={i}>
              <FrameView frame={f} platform={platform} defaultOpen={false} />
            </li>
          ))}
        </ol>
      </CollapsibleContent>
    </Collapsible>
  )
}
