import { ChartColumn, Search } from 'lucide-react'
import { Link } from 'react-router'
import { ProductMark } from '@/components/ProductMark'
import { Kbd } from '@/components/ui/kbd'
import { Tooltip } from '@/components/ui/tooltip'
import { BOXES, REPORTS_PATH, useInboxLinks, useInboxParams } from '@/features/tickets/inboxParams'
import { useTicketCounts } from '@/features/tickets/queries'
import { cn } from '@/lib/cn'
import { MOD_KEY } from '@/lib/platform'
import { AccountMenu } from './AccountMenu'

type Props = {
  // Collapses to icons only (768–1023px).
  compact: boolean
  // The drawer on a narrow screen already shows the product name at the top.
  showBrand: boolean
  onOpenPalette: () => void
  onOpenShortcuts: () => void
  onNavigate?: () => void
}

const item =
  'flex h-8 items-center gap-2 rounded-md px-2 transition-colors duration-150 hover:bg-accent max-md:h-10'

export function Sidebar({ compact, showBrand, onOpenPalette, onOpenShortcuts, onNavigate }: Props) {
  const { box } = useInboxParams()
  const { onReports, boxLink } = useInboxLinks()
  const counts = useTicketCounts().data
  const total = counts && counts.open + counts.pending + counts.closed

  const reports = (
    <Link
      to={REPORTS_PATH}
      aria-current={onReports ? 'page' : undefined}
      aria-label={compact ? 'Thời gian phản hồi' : undefined}
      className={cn(
        item,
        'text-muted-foreground hover:text-foreground',
        onReports && 'bg-accent font-medium text-foreground',
        compact && 'justify-center',
      )}
      onClick={onNavigate}
    >
      <ChartColumn className="size-4 shrink-0" aria-hidden="true" />
      {!compact && <span className="flex-1 truncate">Thời gian phản hồi</span>}
    </Link>
  )

  const search = (
    <button
      type="button"
      // Spelled out only for the icon: a label must otherwise repeat the visible text (WCAG 2.5.3).
      aria-label={compact ? 'Tìm nhanh' : undefined}
      className={cn(item, 'border bg-background text-muted-foreground', compact && 'justify-center')}
      onClick={onOpenPalette}
    >
      <Search className="size-4 shrink-0" aria-hidden="true" />
      {!compact && (
        <>
          <span className="flex-1 text-left">Tìm nhanh</span>
          <span className="max-md:hidden" aria-hidden="true">
            <Kbd>{MOD_KEY} K</Kbd>
          </span>
        </>
      )}
    </button>
  )

  return (
    <div className={'flex min-h-0 flex-1 flex-col bg-surface'}>
      {showBrand && (
        <div className={cn('flex h-14 shrink-0 items-center gap-2 px-4', compact && 'justify-center px-0')}>
          <ProductMark />
          {!compact && <span className="truncate font-semibold">Hộp thư hỗ trợ</span>}
        </div>
      )}

      <div className={cn('flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-2', !showBrand && 'pt-2')}>
        {compact ? (
          <Tooltip side="right" label="Tìm nhanh">
            {search}
          </Tooltip>
        ) : (
          search
        )}

        <nav aria-label="Hộp thư">
          <ul className="flex flex-col gap-0.5">
            {BOXES.map(({ value, label, icon: Icon }) => {
              const count = value === 'all' ? total : counts?.[value]
              const isCurrent = !onReports && box === value
              const link = (
                <Link
                  to={boxLink(value)}
                  aria-current={isCurrent ? 'true' : undefined}
                  aria-label={count === undefined ? label : `${label}, ${count}`}
                  className={cn(
                    item,
                    'relative text-muted-foreground hover:text-foreground',
                    isCurrent && 'bg-accent font-medium text-foreground',
                    compact && 'justify-center',
                  )}
                  onClick={onNavigate}
                >
                  <Icon className="size-4 shrink-0" aria-hidden="true" />
                  {!compact && <span className="flex-1 truncate">{label}</span>}
                  {/* Keeps the words apart in the visible text, which the label above has to contain. */}
                  {!compact && ' '}
                  {!compact && count !== undefined && (
                    <span
                      className={cn(
                        'text-xs tabular-nums',
                        value === 'open' && count > 0 && 'rounded bg-waiting-soft px-1.5 font-semibold text-waiting',
                      )}
                    >
                      {count}
                    </span>
                  )}
                  {compact && value === 'open' && !!count && (
                    <span className="absolute top-1 right-1 size-2 rounded-full bg-waiting" />
                  )}
                </Link>
              )
              return (
                <li key={value}>
                  {compact ? (
                    <Tooltip side="right" label={count === undefined ? label : `${label} (${count})`}>
                      {link}
                    </Tooltip>
                  ) : (
                    link
                  )}
                </li>
              )
            })}
          </ul>
        </nav>

        <nav aria-label="Báo cáo">
          {compact ? (
            <Tooltip side="right" label="Thời gian phản hồi">
              {reports}
            </Tooltip>
          ) : (
            reports
          )}
        </nav>
      </div>

      <div className="shrink-0 border-t p-2">
        <AccountMenu compact={compact} onOpenShortcuts={onOpenShortcuts} />
      </div>
    </div>
  )
}
