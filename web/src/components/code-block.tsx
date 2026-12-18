import { Check, Copy } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useCopy } from '@/components/copy-field'
import { Button } from '@/components/ui/button'
import { escapeHTML, highlight } from '@/lib/highlight'

export function CodeBlock({ code, language }: { code: string; language: string }) {
  const { copied, copy } = useCopy('Copied to clipboard.')
  // Plain text first; colors fill in once the highlighter has loaded.
  const [html, setHTML] = useState(() => escapeHTML(code))
  useEffect(() => {
    let current = true
    setHTML(escapeHTML(code))
    highlight(code, language)
      .then((h) => current && setHTML(h))
      .catch(() => {})
    return () => {
      current = false
    }
  }, [code, language])

  return (
    <div className="group relative overflow-hidden rounded-lg border bg-zinc-950 text-zinc-50">
      <div className="flex items-center justify-between border-b border-white/10 px-4 py-1.5">
        <span className="font-mono text-xs text-zinc-400">{language}</span>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-7 text-zinc-300 hover:bg-white/10 hover:text-zinc-50"
          onClick={() => copy(code)}
        >
          {copied ? <Check /> : <Copy />} {copied ? 'Copied' : 'Copy'}
        </Button>
      </div>
      <pre className="overflow-x-auto p-4 font-mono text-[13px] leading-relaxed [tab-size:4]">
        <code
          // biome-ignore lint/security/noDangerouslySetInnerHtml: highlight escapes the code
          dangerouslySetInnerHTML={{ __html: html }}
        />
      </pre>
    </div>
  )
}
