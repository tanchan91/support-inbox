import { Command } from 'cmdk'
import { ChartColumn, LogOut, Monitor, Moon, Search, Sun, Ticket as TicketIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { Dialog } from '@/components/ui/dialog'
import { useLogout } from '@/features/auth/useAuth'
import { BOXES, REPORTS_PATH, useInboxLinks } from '@/features/tickets/inboxParams'
import { useTicketSearch } from '@/features/tickets/queries'
import { StatusBadge } from '@/features/tickets/StatusBadge'
import { THEME_OPTIONS, useTheme } from '@/hooks/theme'

const THEME_ICONS = { light: Sun, dark: Moon, system: Monitor }

type Props = { open: boolean; onOpenChange: (open: boolean) => void }

export function CommandPalette({ open, onOpenChange }: Props) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="Tìm nhanh" showHeader={false}>
      {/* Only mounted when open, so the search text and query are reset each time. */}
      <PaletteContent close={() => onOpenChange(false)} />
    </Dialog>
  )
}

function PaletteContent({ close }: { close: () => void }) {
  const [text, setText] = useState('')
  const tickets = useTicketSearch(text.trim())
  const { boxLink, search } = useInboxLinks()
  const navigate = useNavigate()
  const { setTheme } = useTheme()
  const logout = useLogout()

  const commands = [
    ...BOXES.map(({ value, label, icon }) => ({
      label: `Mở hộp ${label}`,
      icon,
      run: () => navigate(boxLink(value)),
    })),
    { label: 'Mở báo cáo thời gian phản hồi', icon: ChartColumn, run: () => navigate(REPORTS_PATH) },
    ...THEME_OPTIONS.map(({ value, label }) => ({
      label: `Giao diện: ${label}`,
      icon: THEME_ICONS[value],
      run: () => setTheme(value),
    })),
    { label: 'Đăng xuất', icon: LogOut, run: () => logout.mutate() },
  ].filter((command) => command.label.toLowerCase().includes(text.trim().toLowerCase()))

  function select(action: () => void) {
    close()
    action()
  }

  return (
    // The server filters tickets, but the commands are filtered above, so turn off cmdk's own filter.
    <Command shouldFilter={false} label="Tìm nhanh" className="flex min-h-0 flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b px-4">
        <Search className="size-4 text-muted-foreground" aria-hidden="true" />
        <Command.Input
          value={text}
          onValueChange={setText}
          placeholder="Tìm ticket hoặc lệnh…"
          maxLength={100}
          className="h-12 min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground max-md:text-base"
        />
      </div>
      <Command.List className="max-h-[60dvh] overflow-y-auto p-1">
        <Command.Empty className="p-6 text-center text-muted-foreground">
          {tickets.isFetching ? 'Đang tìm…' : 'Không có kết quả.'}
        </Command.Empty>
        {tickets.isError && <p className="p-2 text-destructive">{tickets.error.message}</p>}
        {!!tickets.data?.length && (
          <Group heading="Ticket">
            {tickets.data.slice(0, 6).map((ticket) => (
              <Item
                key={ticket.id}
                value={`ticket-${ticket.id}`}
                onSelect={() => select(() => navigate({ pathname: `/tickets/${ticket.id}`, search }))}
              >
                <TicketIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <span className="min-w-0 flex-1 truncate">
                  {ticket.customerName}
                  <span className="text-muted-foreground"> · {ticket.subject}</span>
                </span>
                <StatusBadge status={ticket.status} />
              </Item>
            ))}
          </Group>
        )}
        {/* Wait for tickets to load so the row selected by default is a ticket, not a command. */}
        {!tickets.isPending && commands.length > 0 && (
          <Group heading="Lệnh">
            {commands.map(({ label, icon: Icon, run }) => (
              <Item key={label} value={label} onSelect={() => select(run)}>
                <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                {label}
              </Item>
            ))}
          </Group>
        )}
      </Command.List>
    </Command>
  )
}

function Group({ heading, children }: { heading: string; children: ReactNode }) {
  return (
    <Command.Group
      heading={heading}
      className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 [&_[cmdk-group-heading]]:text-xs [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"
    >
      {children}
    </Command.Group>
  )
}

function Item({ value, onSelect, children }: { value: string; onSelect: () => void; children: ReactNode }) {
  return (
    <Command.Item
      value={value}
      onSelect={onSelect}
      className="flex h-9 cursor-pointer items-center gap-2 rounded-md px-2 data-[selected=true]:bg-accent max-md:h-10"
    >
      {children}
    </Command.Item>
  )
}
