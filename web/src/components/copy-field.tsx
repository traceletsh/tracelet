import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export function useCopy(copiedMessage: string) {
  const [copied, setCopied] = useState(false)
  async function copy(value: string) {
    await navigator.clipboard.writeText(value)
    setCopied(true)
    toast.success(copiedMessage)
    setTimeout(() => setCopied(false), 2000)
  }
  return { copied, copy }
}

export function CopyField({
  value,
  label,
  copiedMessage,
  className,
}: {
  value: string
  label: string
  copiedMessage: string
  className?: string
}) {
  const { copied, copy } = useCopy(copiedMessage)
  return (
    <div className={cn('flex gap-2', className)}>
      <Input
        readOnly
        value={value}
        aria-label={label}
        className="font-mono text-xs"
        onFocus={(e) => e.target.select()}
      />
      <Button type="button" variant="outline" className="w-24" onClick={() => copy(value)}>
        {copied ? <Check /> : <Copy />} {copied ? 'Copied' : 'Copy'}
      </Button>
    </div>
  )
}
