import { Menu, Search, WifiOff } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Outlet, useMatch } from 'react-router'
import { Tooltip as TooltipPrimitive } from 'radix-ui'
import { Toaster, toast } from 'sonner'
import { ProductMark } from '@/components/ProductMark'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { DraftsProvider } from '@/features/tickets/DraftsProvider'
import { TicketList } from '@/features/tickets/TicketList'
import { useTheme } from '@/hooks/theme'
import { useConnectionLost } from '@/hooks/useConnectionLost'
import { useIsDesktop, useIsTabletUp } from '@/hooks/useMediaQuery'
import { useShortcuts } from '@/hooks/useShortcuts'
import { cn } from '@/lib/cn'
import { CommandPalette } from './CommandPalette'
import { ShortcutsDialog } from './ShortcutsDialog'
import { Sidebar } from './Sidebar'

export function InboxLayout() {
  const isTabletUp = useIsTabletUp()
  const isDesktop = useIsDesktop()
  // On a narrow screen only one column is shown: the conversation if there is a ticket, otherwise the list.
  const hasSelection = useMatch('/tickets/:ticketId') !== null
  const connectionLost = useConnectionLost()
  const { isDark } = useTheme()
  const [overlay, setOverlay] = useState<'palette' | 'shortcuts' | null>(null)
  const [navOpen, setNavOpen] = useState(false)

  useShortcuts({
    'mod+k': () => setOverlay('palette'),
    '?': () => setOverlay('shortcuts'),
  })

  // When signing out, do not leave old notifications behind.
  useEffect(() => () => void toast.dismiss(), [])

  function open(next: 'palette' | 'shortcuts') {
    setNavOpen(false)
    setOverlay(next)
  }

  const sidebar = (
    <Sidebar
      compact={isTabletUp && !isDesktop}
      showBrand={isTabletUp}
      onOpenPalette={() => open('palette')}
      onOpenShortcuts={() => open('shortcuts')}
      onNavigate={() => setNavOpen(false)}
    />
  )

  return (
    <DraftsProvider>
      <TooltipPrimitive.Provider delayDuration={300}>
        <a
          href="#main"
          className="sr-only z-50 rounded-md bg-primary px-3 py-2 text-primary-foreground focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
        >
          Bỏ qua đến nội dung
        </a>
        <div className="flex h-dvh flex-col">
          <h1 className="sr-only">Hộp thư hỗ trợ</h1>
          <div role="status">
            {connectionLost && (
              <p className="flex items-center justify-center gap-2 border-b bg-surface py-1 text-xs text-destructive">
                <WifiOff className="size-3.5" aria-hidden="true" />
                Mất kết nối, đang thử lại
              </p>
            )}
          </div>

          <div className="flex min-h-0 flex-1">
            {isTabletUp && <aside className="flex w-14 shrink-0 flex-col border-r lg:w-58">{sidebar}</aside>}
            <TicketList
              className={cn('w-full md:w-90 md:shrink-0', hasSelection && 'max-md:hidden')}
              leading={
                !isTabletUp && (
                  <Dialog
                    side="left"
                    title={
                      <span className="flex items-center gap-2">
                        <ProductMark />
                        Hộp thư hỗ trợ
                      </span>
                    }
                    open={navOpen}
                    onOpenChange={setNavOpen}
                    trigger={
                      <Button variant="ghost" size="icon" className="-ml-2" aria-label="Mở menu">
                        <Menu className="size-5" />
                      </Button>
                    }
                  >
                    {sidebar}
                  </Dialog>
                )
              }
              trailing={
                !isTabletUp && (
                  <Button variant="ghost" size="icon" className="-mr-2" aria-label="Tìm nhanh" onClick={() => open('palette')}>
                    <Search className="size-5" />
                  </Button>
                )
              }
            />
            <Outlet />
          </div>
        </div>

        <CommandPalette open={overlay === 'palette'} onOpenChange={(value) => setOverlay(value ? 'palette' : null)} />
        <ShortcutsDialog open={overlay === 'shortcuts'} onOpenChange={(value) => setOverlay(value ? 'shortcuts' : null)} />
        <Toaster
          theme={isDark ? 'dark' : 'light'}
          position="top-center"
          offset={{ top: 64 }}
          mobileOffset={{ top: 64 }}
          containerAriaLabel="Thông báo"
          toastOptions={{
            classNames: {
              toast: '!bg-background !text-foreground !border-border !rounded-lg !font-sans',
              description: '!text-muted-foreground line-clamp-1 wrap-anywhere',
              actionButton: '!bg-primary !text-primary-foreground !h-8 !rounded-md !px-3',
              error: '!text-destructive',
            },
          }}
        />
      </TooltipPrimitive.Provider>
    </DraftsProvider>
  )
}
