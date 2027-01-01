import { ChartColumn, ChevronDown, ListFilter } from 'lucide-react'
import type { ReactNode } from 'react'
import { useOutletContext } from 'react-router'
import type { FirstResponseReport, FirstResponseStats } from '@/api/types'
import { EmptyState } from '@/components/EmptyState'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Skeleton } from '@/components/ui/skeleton'
import { ChannelLabel, channelName } from '@/features/tickets/ChannelLabel'
import { cn } from '@/lib/cn'
import { DailyChart } from './DailyChart'
import { formatDay } from './day'
import { formatDuration } from './duration'
import { PERIODS, useFirstResponse, useReportParams } from './useFirstResponse'

export function FirstResponsePage() {
  // The button that opens the sidebar on a narrow screen.
  const menu = useOutletContext<ReactNode>()
  const { days, channel, setDays, setChannel } = useReportParams()
  const report = useFirstResponse(days, channel)
  const { data } = report

  return (
    <main id="main" tabIndex={-1} className="flex min-h-0 min-w-0 flex-1 flex-col outline-none">
      <header className="flex h-14 shrink-0 items-center gap-2 border-b px-4">
        {menu}
        <h2 className="truncate text-base font-semibold">Thời gian phản hồi đầu tiên</h2>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto" aria-busy={report.isFetching}>
        <div className="mx-auto flex max-w-4xl flex-col gap-8 p-4 md:p-6">
          <div className="flex flex-col gap-3">
            <p className="max-w-prose text-muted-foreground">
              Tính từ tin đầu tiên của khách đến câu trả lời đầu tiên, theo ngày khách nhắn.
            </p>
            <div className="flex flex-wrap gap-2">
              <PeriodPicker value={days} onChange={setDays} />
              <ChannelPicker value={channel} options={data?.channels ?? []} onChange={setChannel} />
            </div>
          </div>

          {report.isPending && <ReportSkeleton />}
          {report.isError && !data && <ErrorNotice error={report.error} onRetry={() => report.refetch()} />}
          {data && (
            // While another period loads, the old numbers stay but are visibly not the answer yet.
            <div className={cn('flex flex-col gap-8', report.isPlaceholderData && 'opacity-50')}>
              {data.total.tickets === 0 ? (
                <EmptyState icon={ChartColumn} title="Chưa có ticket mới trong khoảng này">
                  Chọn khoảng thời gian dài hơn hoặc kênh khác.
                </EmptyState>
              ) : (
                <Overview report={data} />
              )}
              {data.channels.length > 0 && (
                <Section id="by-channel" title="Theo kênh">
                  <StatsTable
                    label="Kênh"
                    rows={data.channels.map((row) => ({ key: row.channel, name: <ChannelLabel channel={row.channel} />, stats: row }))}
                  />
                </Section>
              )}
            </div>
          )}
        </div>
      </div>
    </main>
  )
}

function Overview({ report: { total, days } }: { report: FirstResponseReport }) {
  const unanswered = total.tickets - total.answered
  return (
    <>
      <dl className="grid gap-4 sm:grid-cols-3">
        <Figure label="Trung vị" note="Một nửa số khách chờ ít hơn">
          {duration(total.medianSeconds)}
        </Figure>
        <Figure label="90% được trả lời trong" note="Cứ 10 khách thì 1 người chờ lâu hơn">
          {duration(total.p90Seconds)}
        </Figure>
        <Figure label="Chưa có trả lời" note={`Trong ${total.tickets.toLocaleString('vi-VN')} ticket mới`}>
          {unanswered.toLocaleString('vi-VN')}
        </Figure>
      </dl>

      <Section id="by-day" title="Trung vị theo ngày">
        {total.answered > 0 && <DailyChart days={days} />}
        <p className="mt-3 text-xs text-muted-foreground">
          Ticket chưa có trả lời không tính vào thời gian chờ, nên số của những ngày gần đây còn thay đổi.
        </p>
        <details className="mt-3">
          <summary className="w-fit cursor-pointer rounded font-medium text-primary">Xem số liệu từng ngày</summary>
          <div className="mt-2">
            {/* Newest first: recent days are what people look up. */}
            <StatsTable
              label="Ngày"
              rows={days.toReversed().map((day) => ({ key: day.date, name: formatDay(day.date), stats: day }))}
            />
          </div>
        </details>
      </Section>
    </>
  )
}

const duration = (seconds: number | null) => (seconds === null ? '–' : formatDuration(seconds))

function Figure({ label, note, children }: { label: string; note: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 border-l-2 pl-3">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-xl font-semibold">{children}</dd>
      <dd className="text-xs text-muted-foreground">{note}</dd>
    </div>
  )
}

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section aria-labelledby={id}>
      <h3 id={id} className="mb-4 font-semibold">
        {title}
      </h3>
      {children}
    </section>
  )
}

type Row = { key: string; name: ReactNode; stats: FirstResponseStats }

function StatsTable({ label, rows }: { label: string; rows: Row[] }) {
  const cell = 'py-2 pl-3 text-right tabular-nums'
  return (
    <table className="w-full">
      <thead className="text-xs text-muted-foreground">
        <tr className="border-b align-bottom">
          <th scope="col" className="py-2 text-left font-medium">{label}</th>
          <th scope="col" className={cn(cell, 'font-medium')}>Trung vị</th>
          <th scope="col" className={cn(cell, 'font-medium')}>90% trong</th>
          <th scope="col" className={cn(cell, 'font-medium')}>Đã trả lời</th>
        </tr>
      </thead>
      <tbody>
        {rows.map(({ key, name, stats }) => (
          <tr key={key} className="border-b last:border-b-0">
            <th scope="row" className="py-2 text-left font-normal">{name}</th>
            <td className={cell}>{duration(stats.medianSeconds)}</td>
            <td className={cell}>{duration(stats.p90Seconds)}</td>
            <td className={cell}>
              {stats.answered.toLocaleString('vi-VN')}/{stats.tickets.toLocaleString('vi-VN')}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function PeriodPicker({ value, onChange }: { value: number; onChange: (days: number) => void }) {
  return (
    <div role="group" aria-label="Khoảng thời gian" className="flex gap-1">
      {PERIODS.map((days) => (
        <Button
          key={days}
          aria-pressed={days === value}
          className="aria-pressed:border-foreground aria-pressed:bg-accent aria-pressed:font-semibold"
          onClick={() => onChange(days)}
        >
          {days} ngày
        </Button>
      ))}
    </div>
  )
}

const ALL = ''

type ChannelPickerProps = {
  value: string | null
  options: { channel: string }[]
  onChange: (channel: string | null) => void
}

function ChannelPicker({ value, options, onChange }: ChannelPickerProps) {
  const channels = options.map((option) => option.channel)
  // Still listed when it had no tickets in this period.
  if (value && !channels.includes(value)) channels.push(value)
  const current = value ? channelName(value) : 'Tất cả kênh'
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          aria-label={`Lọc theo kênh: ${current}`}
          className={cn(value && 'border-foreground bg-accent font-semibold')}
        >
          <ListFilter className="size-4" aria-hidden="true" />
          {current}
          <ChevronDown className="size-4 text-muted-foreground" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <DropdownMenuRadioGroup aria-label="Kênh" value={value ?? ALL} onValueChange={(next) => onChange(next || null)}>
          <DropdownMenuRadioItem value={ALL}>Tất cả kênh</DropdownMenuRadioItem>
          {channels.map((channel) => (
            <DropdownMenuRadioItem key={channel} value={channel}>
              {channelName(channel)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function ReportSkeleton() {
  return (
    <div role="status" className="flex flex-col gap-8">
      <span className="sr-only">Đang tải báo cáo…</span>
      <div className="grid gap-4 sm:grid-cols-3">
        {[1, 2, 3].map((item) => (
          <Skeleton key={item} className="h-16" />
        ))}
      </div>
      <Skeleton className="h-64" />
      <Skeleton className="h-40" />
    </div>
  )
}
