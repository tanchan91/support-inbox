import { cn } from '@/lib/cn'

// Write out the full class names so Tailwind can detect them.
const CUSTOMER_TONES = [
  'bg-avatar-1 text-avatar-1-foreground',
  'bg-avatar-2 text-avatar-2-foreground',
  'bg-avatar-3 text-avatar-3-foreground',
  'bg-avatar-4 text-avatar-4-foreground',
  'bg-avatar-5 text-avatar-5-foreground',
  'bg-avatar-6 text-avatar-6-foreground',
]

// The same email always gives the same color.
export function customerTone(email: string): string {
  let hash = 0
  for (const char of email.trim().toLowerCase()) {
    hash = (hash * 31 + char.codePointAt(0)!) >>> 0
  }
  return CUSTOMER_TONES[hash % CUSTOMER_TONES.length]
}

// First letter of the first word and of the last word (Vietnamese names put the given name last).
function initials(name: string) {
  const words = name.normalize('NFC').trim().split(/\s+/)
  const picked = words.length > 1 ? [words[0], words[words.length - 1]] : words
  return picked.map((word) => [...word][0] ?? '').join('').toUpperCase()
}

type Props = {
  name: string
  // No email means a staff member, so use the primary color.
  customerEmail?: string
  className?: string
}

export function Avatar({ name, customerEmail, className }: Props) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'flex size-8 shrink-0 items-center justify-center rounded-full text-xs font-medium select-none',
        customerEmail ? customerTone(customerEmail) : 'bg-primary-soft text-primary',
        className,
      )}
    >
      {initials(name)}
    </span>
  )
}
