import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { cn } from '@/lib/utils'

export function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  const letters = parts.length > 1 ? parts[0][0] + parts[parts.length - 1][0] : parts[0].slice(0, 2)
  return letters.toUpperCase()
}

// NameAvatar shows initials until users and organizations can have pictures.
export function NameAvatar({
  name,
  className,
  fallbackClassName,
}: {
  name: string
  className?: string
  fallbackClassName?: string
}) {
  return (
    <Avatar className={className} aria-hidden>
      <AvatarFallback className={cn('text-xs font-medium', fallbackClassName)}>
        {initials(name)}
      </AvatarFallback>
    </Avatar>
  )
}
