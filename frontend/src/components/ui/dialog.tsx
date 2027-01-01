import { X } from 'lucide-react'
import { Dialog as Primitive } from 'radix-ui'
import { useRef, type ReactNode, type RefObject } from 'react'
import { cn } from '@/lib/cn'
import { Button } from './button'

const SIDES = {
  center:
    'top-[12vh] left-1/2 max-h-[76dvh] w-[calc(100vw-2rem)] max-w-lg -translate-x-1/2 rounded-lg border data-[state=open]:animate-fade-in data-[state=closed]:animate-fade-out',
  left: 'inset-y-0 left-0 w-72 max-w-[85vw] border-r data-[state=open]:animate-slide-in-left data-[state=closed]:animate-slide-out-left',
  right:
    'inset-y-0 right-0 w-80 max-w-[90vw] border-l data-[state=open]:animate-slide-in-right data-[state=closed]:animate-slide-out-right',
}

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  side?: keyof typeof SIDES
  trigger?: ReactNode
  showHeader?: boolean
  // Where focus goes on close, when the element that opened the dialog no longer exists (a menu item).
  returnFocusTo?: RefObject<HTMLElement | null>
  children: ReactNode
}

// Dialogs and drawers share one component and differ only in position.
export function Dialog({
  open,
  onOpenChange,
  title,
  side = 'center',
  trigger,
  showHeader = true,
  returnFocusTo,
  children,
}: Props) {
  // Remember the focused element so focus can return to it on close, even when opened with a shortcut.
  const returnFocus = useRef<HTMLElement | null>(null)

  return (
    <Primitive.Root open={open} onOpenChange={onOpenChange}>
      {trigger && <Primitive.Trigger asChild>{trigger}</Primitive.Trigger>}
      <Primitive.Portal>
        <Primitive.Overlay className="fixed inset-0 z-40 bg-overlay data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in" />
        <Primitive.Content
          aria-describedby={undefined}
          className={cn(
            'fixed z-50 flex flex-col overflow-hidden bg-background shadow-xl',
            SIDES[side],
          )}
          onOpenAutoFocus={() => {
            returnFocus.current = document.activeElement as HTMLElement | null
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            ;(returnFocusTo?.current ?? returnFocus.current)?.focus()
          }}
        >
          {showHeader ? (
            <div className="flex h-14 shrink-0 items-center justify-between gap-2 border-b pr-2 pl-4">
              <Primitive.Title className="font-semibold">{title}</Primitive.Title>
              <Primitive.Close asChild>
                <Button variant="ghost" size="icon" aria-label="Đóng">
                  <X className="size-4" />
                </Button>
              </Primitive.Close>
            </div>
          ) : (
            <Primitive.Title className="sr-only">{title}</Primitive.Title>
          )}
          {children}
        </Primitive.Content>
      </Primitive.Portal>
    </Primitive.Root>
  )
}
