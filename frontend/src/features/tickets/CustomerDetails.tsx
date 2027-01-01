import { ChevronDown } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import type { Ticket, Topic } from '@/api/types'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Avatar } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Skeleton } from '@/components/ui/skeleton'
import { useNow } from '@/hooks/useNow'
import { formatFull, formatRelative, formatStamp } from '@/lib/time'
import { ChannelLabel } from './ChannelLabel'
import { CopyEmailButton } from './CopyEmailButton'
import { useInboxParams } from './inboxParams'
import { NO_TOPIC_LABEL, TOPIC_LABELS, TOPICS } from './labels'
import { useCustomerTickets, useSetLabels } from './queries'
import { StatusBadge } from './StatusBadge'

// Content of the "Customer info" area; the outer frame (column or drawer) is decided by the caller.
export function CustomerDetails({ ticket }: { ticket: Ticket }) {
  const now = useNow()
  const time = (iso: string) => (
    <time dateTime={iso} title={formatFull(iso)} className="tabular-nums">
      {formatStamp(iso, now)}
    </time>
  )

  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <div className="flex flex-col items-center border-b px-4 py-6 text-center">
        <Avatar name={ticket.customerName} customerEmail={ticket.customerEmail} className="size-14 text-base" />
        <p className="mt-3 max-w-full text-base font-semibold wrap-anywhere">{ticket.customerName}</p>
        <div className="flex max-w-full items-center justify-center gap-1">
          <p className="min-w-0 text-xs wrap-anywhere text-muted-foreground">{ticket.customerEmail}</p>
          <CopyEmailButton email={ticket.customerEmail} />
        </div>
        {ticket.channel === 'web' && (
          <p className="mt-1 text-xs text-muted-foreground">Email do khách tự nhập, chưa xác minh</p>
        )}
      </div>

      <Section id="ticket-info" title="Ticket này">
        <dl className="space-y-1 text-xs">
          <Row label="Trạng thái">
            <StatusBadge status={ticket.status} />
          </Row>
          <LabelRows ticket={ticket} />
          <Row label="Kênh">
            <ChannelLabel channel={ticket.channel} />
          </Row>
          <Row label="Mã">
            <span className="tabular-nums">#{ticket.id}</span>
          </Row>
          <Row label="Tạo lúc">{time(ticket.createdAt)}</Row>
          <Row label="Tin cuối">{time(ticket.lastMessageAt)}</Row>
        </dl>
      </Section>

      <OtherTickets ticket={ticket} now={now} />
    </div>
  )
}

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section className="border-b p-4 last:border-b-0" aria-labelledby={id}>
      <h3 id={id} className="mb-3 text-xs font-semibold">
        {title}
      </h3>
      {children}
    </section>
  )
}

// The two labels the AI picks and the agent can correct, whatever the status of the ticket.
function LabelRows({ ticket }: { ticket: Ticket }) {
  const setLabels = useSetLabels(ticket.id)

  // Choosing the shown value confirms it, which keeps the AI from changing it later. One an agent already set is saved.
  function setTopic(value: string) {
    const topic = value as Topic
    if (topic !== ticket.topic || ticket.topicBy !== 'agent') setLabels.mutate({ topic })
  }
  function setUrgent(value: string) {
    const urgent = value === 'true'
    if (urgent !== ticket.urgent || ticket.urgentBy !== 'agent') setLabels.mutate({ urgent })
  }

  return (
    <>
      <Row label="Chủ đề">
        <LabelMenu
          label="Chủ đề"
          text={ticket.topic ? TOPIC_LABELS[ticket.topic] : NO_TOPIC_LABEL}
          byAi={ticket.topicBy === 'ai'}
          value={ticket.topic ?? ''}
          options={TOPICS.map((topic) => ({ value: topic, label: TOPIC_LABELS[topic] }))}
          onChange={setTopic}
        />
      </Row>
      <Row label="Mức độ">
        <LabelMenu
          label="Mức độ"
          text={ticket.urgent ? 'Gấp' : ticket.urgentBy ? 'Bình thường' : 'Chưa đánh giá'}
          byAi={ticket.urgentBy === 'ai'}
          value={ticket.urgentBy ? String(ticket.urgent) : ''}
          options={[
            { value: 'true', label: 'Gấp' },
            { value: 'false', label: 'Bình thường' },
          ]}
          onChange={setUrgent}
        />
      </Row>
    </>
  )
}

type LabelMenuProps = {
  label: string
  text: string
  byAi: boolean
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}

function LabelMenu({ label, text, byAi, value, options, onChange }: LabelMenuProps) {
  return (
    <span className="flex min-w-0 flex-wrap items-center justify-end gap-x-2">
      {byAi && <span className="text-muted-foreground">AI chọn</span>}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button className="h-7 max-w-full min-w-0 gap-1 px-2 text-xs max-md:h-10" aria-label={`${label}: ${text}`}>
            <span className="truncate">{text}</span>
            <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuRadioGroup aria-label={label} value={value} onValueChange={onChange}>
            {options.map((option) => (
              <DropdownMenuRadioItem key={option.value} value={option.value}>
                {option.label}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-7 items-center justify-between gap-4">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 justify-end text-right">{children}</dd>
    </div>
  )
}

function OtherTickets({ ticket, now }: { ticket: Ticket; now: number }) {
  const query = useCustomerTickets(ticket.customerEmail)
  const { search } = useInboxParams()
  const others = query.data?.filter((item) => item.id !== ticket.id)

  return (
    <Section id="other-tickets" title="Ticket khác của khách">
      {query.isPending && <Skeleton className="h-12" />}
      {query.isError && !query.data && (
        <ErrorNotice className="text-xs" error={query.error} onRetry={() => query.refetch()} />
      )}
      {others?.length === 0 && <p className="text-xs text-muted-foreground">Đây là ticket duy nhất của khách.</p>}
      <ul className="-mx-2 space-y-1">
        {others?.map((item) => (
          <li key={item.id}>
            <Link
              to={{ pathname: `/tickets/${item.id}`, search }}
              className="block rounded-md px-2 py-2 hover:bg-accent"
            >
              <span className="block truncate">{item.subject}</span>
              <span className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
                <StatusBadge status={item.status} />
                <time
                  dateTime={item.lastMessageAt}
                  title={formatFull(item.lastMessageAt)}
                  className="ml-auto tabular-nums"
                >
                  {formatRelative(item.lastMessageAt, now)}
                </time>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Section>
  )
}
