import type { ComponentProps } from 'react'
import { cn } from '@/lib/cn'

export function Input({ className, ...props }: ComponentProps<'input'>) {
  return (
    <input
      className={cn(
        'h-9 w-full min-w-0 rounded-md border border-control bg-background px-3 placeholder:text-muted-foreground max-md:h-10 max-md:text-base',
        className,
      )}
      {...props}
    />
  )
}
