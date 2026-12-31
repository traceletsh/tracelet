import { useState } from 'react'
import { Segmented } from '@/components/segmented'
import { SetupGuides } from '@/components/setup-guides'
import type { OtelTransport } from '@/lib/traces'

// OtelGuides shows the OpenTelemetry guides for one transport at a time; the language picked
// stays when the transport changes.
export function OtelGuides({ transports }: { transports: OtelTransport[] }) {
  const [picked, setPicked] = useState<string | null>(null)
  const transport = transports.find((t) => t.id === picked) ?? transports[0]
  if (!transport) return null
  return (
    <div className="grid gap-6">
      {transports.length > 1 && (
        <Segmented
          label="Transport"
          size="sm"
          value={transport.id}
          onValueChange={setPicked}
          options={transports.map((t) => ({ value: t.id, label: t.label }))}
        />
      )}
      <SetupGuides guides={transport.guides} label="Language" />
    </div>
  )
}
