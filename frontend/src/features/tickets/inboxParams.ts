import { useCallback } from 'react'
import { useLocation, useSearchParams } from 'react-router'
import { CircleCheck, Clock3, Inbox, MessageCircleWarning, type LucideIcon } from 'lucide-react'
import type { TicketFilter, TicketStatus } from '@/api/types'
import { TOPICS } from './labels'

export type Box = TicketStatus | 'all'

export const BOXES: { value: Box; label: string; icon: LucideIcon }[] = [
  { value: 'open', label: 'Cần trả lời', icon: MessageCircleWarning },
  { value: 'pending', label: 'Chờ khách', icon: Clock3 },
  { value: 'closed', label: 'Đã đóng', icon: CircleCheck },
  { value: 'all', label: 'Tất cả', icon: Inbox },
]

// "?box=..." for one box, other parameters are kept as they are. The default box does not need to be written in the URL.
export function searchForBox(params: URLSearchParams, box: Box): string {
  const next = new URLSearchParams(params)
  if (box === 'open') next.delete('box')
  else next.set('box', box)
  const text = next.toString()
  return text ? `?${text}` : ''
}

export const REPORTS_PATH = '/reports'

// Where the inbox links outside the list lead. The report has its own URL parameters, which mean
// nothing to the inbox, so leaving it starts from a clean inbox.
export function useInboxLinks() {
  const { pathname, search } = useLocation()
  const onReports = pathname === REPORTS_PATH
  return {
    onReports,
    search: onReports ? '' : search,
    boxLink: (box: Box) =>
      onReports
        ? { pathname: '/', search: searchForBox(new URLSearchParams(), box) }
        : { pathname, search: searchForBox(new URLSearchParams(search), box) },
  }
}

const TOPIC_PARAMS: NonNullable<TicketFilter['topic']>[] = [...TOPICS, 'none']

// The box, the search text and the filters live in the URL, so reloading, going back and sharing the link all keep them.
export function useInboxParams() {
  const [params, setParams] = useSearchParams()
  const box = BOXES.find((item) => item.value === params.get('box'))?.value ?? 'open'
  const q = params.get('q') ?? ''
  // Unknown values are ignored rather than sent to the API, which would answer 400.
  const topic = TOPIC_PARAMS.find((value) => value === params.get('topic'))
  const urgent = params.get('urgent') === '1'

  // null removes a parameter; the others are kept. replace: typing and filtering do not fill up the history.
  const update = useCallback(
    (changes: Record<string, string | null>) => {
      setParams(
        (old) => {
          const next = new URLSearchParams(old)
          for (const [key, value] of Object.entries(changes)) {
            if (value) next.set(key, value)
            else next.delete(key)
          }
          return next
        },
        { replace: true },
      )
    },
    [setParams],
  )

  const setQuery = useCallback((value: string) => update({ q: value }), [update])
  const setTopic = useCallback((value: TicketFilter['topic']) => update({ topic: value ?? null }), [update])
  const setUrgent = useCallback((value: boolean) => update({ urgent: value ? '1' : null }), [update])
  const clearFilters = useCallback(() => update({ topic: null, urgent: null }), [update])

  // What the list of the current view asks the API for.
  const filter: TicketFilter = {
    status: box === 'all' ? undefined : box,
    q: q.trim(),
    topic,
    urgent: urgent || undefined,
  }
  const isFiltered = topic !== undefined || urgent

  const search = params.toString() ? `?${params}` : ''
  return { box, q, topic, urgent, filter, isFiltered, setQuery, setTopic, setUrgent, clearFilters, params, search }
}
