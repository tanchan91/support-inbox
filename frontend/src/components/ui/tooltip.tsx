import { Tooltip as Primitive } from 'radix-ui'
import type { ReactNode } from 'react'

type Props = {
  label: ReactNode
  side?: 'top' | 'right' | 'bottom' | 'left'
  children: ReactNode
}

// children must be an element that accepts a ref (button, a).
export function Tooltip({ label, side = 'bottom', children }: Props) {
  return (
    <Primitive.Root>
      <Primitive.Trigger asChild>{children}</Primitive.Trigger>
      <Primitive.Portal>
        <Primitive.Content
          side={side}
          sideOffset={6}
          className="z-50 animate-fade-in rounded-md bg-foreground px-2 py-1 text-xs text-background shadow-md"
        >
          {label}
        </Primitive.Content>
      </Primitive.Portal>
    </Primitive.Root>
  )
}
