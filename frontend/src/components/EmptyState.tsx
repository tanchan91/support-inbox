import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

type Props = { icon: LucideIcon; title: string; children?: ReactNode }

// children: the next step (one sentence or one button).
export function EmptyState({ icon: Icon, title, children }: Props) {
  return (
    <div className="flex flex-col items-center gap-2 px-6 py-12 text-center">
      <Icon className="size-6 text-muted-foreground" strokeWidth={1.5} aria-hidden="true" />
      <p className="font-medium">{title}</p>
      {children && <div className="max-w-xs text-xs wrap-anywhere text-muted-foreground">{children}</div>}
    </div>
  )
}
