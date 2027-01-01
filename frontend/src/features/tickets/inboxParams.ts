import { useCallback } from 'react'
import { useSearchParams } from 'react-router'
import { CircleCheck, Clock3, Inbox, MessageCircleWarning, type LucideIcon } from 'lucide-react'
import type { TicketStatus } from '@/api/types'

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

// The box being viewed and the search text live in the URL, so reloading, going back and sharing the link all keep them.
export function useInboxParams() {
  const [params, setParams] = useSearchParams()
  const box = BOXES.find((item) => item.value === params.get('box'))?.value ?? 'open'
  const q = params.get('q') ?? ''

  const setQuery = useCallback(
    (value: string) => {
      setParams(
        (old) => {
          const next = new URLSearchParams(old)
          if (value) next.set('q', value)
          else next.delete('q')
          return next
        },
        { replace: true },
      )
    },
    [setParams],
  )

  const search = params.toString() ? `?${params}` : ''
  return { box, q, setQuery, params, search }
}
