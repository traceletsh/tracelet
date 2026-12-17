import { Badge } from '@/components/ui/badge'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import type { Role } from '@/lib/auth'

export const roles: { value: Role; label: string; description: string }[] = [
  { value: 'member', label: 'Member', description: 'Views projects and issues.' },
  { value: 'admin', label: 'Admin', description: 'Manages projects, members and settings.' },
  { value: 'owner', label: 'Owner', description: 'Full access, including other owners.' },
]

const label = (role: Role) => roles.find((r) => r.value === role)?.label ?? role

export function RoleBadge({ role }: { role: Role }) {
  return <Badge variant={role === 'owner' ? 'secondary' : 'outline'}>{label(role)}</Badge>
}

export function RoleSelect({
  value,
  options,
  onChange,
  disabled,
  id,
  name,
  'aria-label': ariaLabel,
}: {
  value: Role
  options: Role[]
  onChange?: (role: Role) => void
  disabled?: boolean
  id?: string
  name?: string
  'aria-label'?: string
}) {
  return (
    <Select
      value={value}
      name={name}
      disabled={disabled}
      onValueChange={(v) => onChange?.(v as Role)}
    >
      <SelectTrigger id={id} aria-label={ariaLabel} className="w-28">
        <SelectValue />
      </SelectTrigger>
      <SelectContent align="end" className="w-64">
        {roles
          .filter((r) => options.includes(r.value))
          .map((r) => (
            <SelectItem key={r.value} value={r.value} description={r.description}>
              {r.label}
            </SelectItem>
          ))}
      </SelectContent>
    </Select>
  )
}
