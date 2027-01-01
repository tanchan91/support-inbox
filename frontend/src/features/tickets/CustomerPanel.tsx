import { PanelRight } from 'lucide-react'
import { useState } from 'react'
import type { Ticket } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Tooltip } from '@/components/ui/tooltip'
import { useIsWide } from '@/hooks/useMediaQuery'
import { readStorage, writeStorage } from '@/lib/storage'
import { CustomerDetails } from './CustomerDetails'

const KEY = 'inbox.customerPanel'
const TITLE = 'Thông tin khách'

// From 1280px it is a column that can be shown or hidden (the choice is remembered); narrower, it is a drawer on the right.
export function useCustomerPanel() {
  const isWide = useIsWide()
  const [columnOpen, setColumnOpen] = useState(() => readStorage(KEY) !== 'closed')
  const [drawerOpen, setDrawerOpen] = useState(false)

  function toggleColumn() {
    writeStorage(KEY, columnOpen ? 'closed' : 'open')
    setColumnOpen(!columnOpen)
  }

  return { isWide, columnOpen, toggleColumn, drawerOpen, setDrawerOpen }
}

type Panel = ReturnType<typeof useCustomerPanel>

export function CustomerPanelToggle({ panel, ticket }: { panel: Panel; ticket: Ticket }) {
  const button = (
    <Button variant="ghost" size="icon" aria-label={TITLE}>
      <PanelRight className="size-4" />
    </Button>
  )

  if (panel.isWide) {
    return (
      <Tooltip label={panel.columnOpen ? 'Ẩn thông tin khách' : 'Hiện thông tin khách'}>
        <Button
          variant="ghost"
          size="icon"
          aria-label={TITLE}
          aria-pressed={panel.columnOpen}
          className="aria-pressed:bg-accent aria-pressed:text-foreground"
          onClick={panel.toggleColumn}
        >
          <PanelRight className="size-4" />
        </Button>
      </Tooltip>
    )
  }
  return (
    <Dialog
      side="right"
      title={TITLE}
      open={panel.drawerOpen}
      onOpenChange={panel.setDrawerOpen}
      trigger={button}
    >
      {/* Switching to another ticket from the drawer recreates Conversation, and the drawer closes by itself. */}
      <CustomerDetails ticket={ticket} />
    </Dialog>
  )
}

export function CustomerPanelColumn({ panel, ticket }: { panel: Panel; ticket: Ticket }) {
  if (!panel.isWide || !panel.columnOpen) return null
  return (
    <aside aria-label={TITLE} className="flex w-75 shrink-0 flex-col border-l">
      <h2 className="flex h-14 shrink-0 items-center border-b px-4 font-semibold">{TITLE}</h2>
      <CustomerDetails ticket={ticket} />
    </aside>
  )
}
